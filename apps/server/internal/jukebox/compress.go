package jukebox

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/devtrace"
	"github.com/pocketbase/pocketbase/core"
)

// Responses go out gzipped to browsers that accept it: the library list is
// about a quarter of its size compressed, the app's script about a third.

// gzipMin is the smallest body worth compressing.
const gzipMin = 1024

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") && strings.ReplaceAll(strings.TrimSpace(q), " ", "") != "q=0" {
			return true
		}
	}
	return false
}

func gzipBytes(body []byte, level int) []byte {
	var buf bytes.Buffer
	if level == gzip.BestSpeed {
		w := gzipWriters.Get().(*gzip.Writer)
		w.Reset(&buf)
		_, _ = w.Write(body)
		_ = w.Close()
		gzipWriters.Put(w)
		return buf.Bytes()
	}
	w, _ := gzip.NewWriterLevel(&buf, level)
	_, _ = w.Write(body)
	_ = w.Close()
	return buf.Bytes()
}

// sendBody writes body, gzipped when the browser accepts it and it is worth
// it; zipped, when given, is body already compressed.
func sendBody(e *core.RequestEvent, status int, kind string, body, zipped []byte) error {
	h := e.Response.Header()
	h.Add("Vary", "Accept-Encoding")
	if len(body) < gzipMin || !acceptsGzip(e.Request) {
		return e.Blob(status, kind, body)
	}
	if zipped == nil {
		zipped = gzipBytes(body, gzip.BestSpeed)
	}
	h.Set("Content-Encoding", "gzip")
	return e.Blob(status, kind, zipped)
}

func compressible(kind string) bool {
	return strings.HasPrefix(kind, "text/") || strings.Contains(kind, "javascript") || strings.Contains(kind, "json") || strings.Contains(kind, "svg") || strings.Contains(kind, "xml")
}

// staticCache keeps each built file's bytes, compressed once, until the file changes.
type staticEntry struct {
	modified time.Time
	size     int64
	body     []byte
	zipped   []byte
}

var staticCache sync.Map // path → staticEntry

func readStatic(file, kind string) (body, zipped []byte, err error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, nil, err
	}
	if cached, ok := staticCache.Load(file); ok {
		entry := cached.(staticEntry)
		if entry.modified.Equal(info.ModTime()) && entry.size == info.Size() {
			return entry.body, entry.zipped, nil
		}
	}
	body, err = os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	if compressible(kind) && len(body) >= gzipMin {
		zipped = gzipBytes(body, gzip.BestCompression)
	}
	staticCache.Store(file, staticEntry{modified: info.ModTime(), size: info.Size(), body: body, zipped: zipped})
	return body, zipped, nil
}

// libraryCache keeps the encoded library list for the burst of browsers that
// reload it together after a change. It is keyed by the library revision and
// the enabled sources, and kept for libraryFresh at most, so changes that
// don't publish a revision (a rename, a new match) still show within seconds.
type libraryCache struct {
	mu       sync.Mutex
	key      string
	built    time.Time
	body     []byte
	zipped   []byte
	building chan struct{}
}

const libraryFresh = 10 * time.Second

// sendLibrary serves the library list, building it at most once at a time.
func (s *Server) sendLibrary(e *core.RequestEvent) error {
	metadata := e.Request.URL.Query().Get("view") == "catalogue"
	key := fmt.Sprint(metadata, " ", s.libraryRevision.Load(), " ", s.SessionKey())
	if !metadata {
		key += fmt.Sprint(" ", s.voteRevision.Load())
	}
	c := &s.libraryCache
	if metadata {
		c = &s.catalogueCache
	}
	for {
		c.mu.Lock()
		if c.key == key && time.Since(c.built) < libraryFresh {
			body, zipped := c.body, c.zipped
			c.mu.Unlock()
			return replyJSON(e, body, zipped)
		}
		if c.building == nil {
			break
		}
		wait := c.building
		c.mu.Unlock()
		select {
		case <-wait:
		case <-e.Request.Context().Done():
			return e.Request.Context().Err()
		}
	}
	done := make(chan struct{})
	c.building = done
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.building = nil
		c.mu.Unlock()
		close(done)
	}()

	started := time.Now()
	data, err := s.library(!metadata)
	if err != nil {
		return s.replyError(e, err, "Fair Play hit a problem. It has been logged; try again in a moment.")
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(data); err != nil {
		return err
	}
	body := bytes.TrimRight(buf.Bytes(), "\n")
	zipped := gzipBytes(body, gzip.BestSpeed)
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindData, From: "db", To: "api",
		Label: "Build library snapshot", Ms: devtrace.Ms(time.Since(started)),
		Detail: M{"catalogue": metadata, "bytes": len(body), "gzipBytes": len(zipped)}})
	c.mu.Lock()
	c.key, c.built, c.body, c.zipped = key, time.Now(), body, zipped
	c.mu.Unlock()
	return replyJSON(e, body, zipped)
}

// forgetLibrary drops the cached list after a change made here.
func (s *Server) forgetLibrary() {
	for _, cache := range []*libraryCache{&s.libraryCache, &s.catalogueCache} {
		cache.mu.Lock()
		cache.key = ""
		cache.mu.Unlock()
	}
}
