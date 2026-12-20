package jukebox

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/netguard"
)

const (
	artMaxBytes   = 4_000_000
	artCacheBytes = 24_000_000
)

var artTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true, "image/avif": true}

// Artwork is only ever fetched from Volumio's own /albumart endpoint or over
// HTTPS from the image CDNs that Volumio's streaming plugins return. Anything
// else is "no artwork", so /api/art cannot become a general fetcher.
func (s *Server) artHostAllowed(host string) bool {
	host = strings.TrimRight(strings.ToLower(host), ".")
	if s.Cfg.ArtExtraHosts[host] {
		return true
	}
	for _, p := range ArtHostPatterns {
		if p.MatchString(host) {
			return true
		}
	}
	return false
}

// ArtSource returns a canonical, fetchable artwork reference, or "" for none.
//
// Accepted forms: Volumio-relative "/albumart?…" paths (also absolute URLs on
// the Volumio origin), and http(s) URLs on an allowlisted image CDN, always
// upgraded to HTTPS. Volumio's "/albumart?sourceicon=…" values are service logos.
func (s *Server) ArtSource(raw any) string {
	text, ok := raw.(string)
	if !ok {
		return ""
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 2000 {
		return ""
	}
	for _, c := range text {
		if c < 33 {
			return ""
		}
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return ""
	}
	port := parsed.Port()
	if port != "" {
		for _, c := range port {
			if c < '0' || c > '9' {
				return ""
			}
		}
	}
	volumio, _ := url.Parse(s.Cfg.Volumio)
	if (parsed.Scheme == "http" || parsed.Scheme == "https") && volumio != nil && strings.EqualFold(parsed.Host, volumio.Host) {
		parsed.Scheme, parsed.Host = "", ""
	}
	if parsed.Scheme == "" && parsed.Host == "" {
		if parsed.Path != "/albumart" || parsed.RawQuery == "" {
			return ""
		}
		q, err := url.ParseQuery(parsed.RawQuery)
		if err != nil {
			return ""
		}
		// Only the parameters Volumio's own artwork URLs carry reach it.
		for key := range q {
			if !albumartParams[key] {
				return ""
			}
		}
		return "/albumart?" + parsed.RawQuery
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || (port != "" && port != "80" && port != "443") {
		return ""
	}
	if !s.artHostAllowed(parsed.Hostname()) {
		return ""
	}
	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	out := "https://" + strings.ToLower(parsed.Hostname()) + path
	if parsed.RawQuery != "" {
		out += "?" + parsed.RawQuery
	}
	return out
}

// ArtURL is the same-origin URL the browser uses for a canonical artwork reference.
func ArtURL(source string) string {
	if source == "" {
		return ""
	}
	return "/api/art?src=" + url.QueryEscape(source)
}

// WithArt copies a stored track with its browser-facing artwork URL attached.
func (s *Server) WithArt(track M) M {
	out := M{}
	for k, v := range track {
		if k != "art" {
			out[k] = v
		}
	}
	out["art"] = ArtURL(s.ArtSource(track["albumart"]))
	return out
}

// AvatarURL serves a Google profile photo through the artwork proxy like any cover.
func (s *Server) AvatarURL(picture string) string { return ArtURL(s.ArtSource(picture)) }

func (s *Server) artFetchURL(source string) string {
	if strings.HasPrefix(source, "/") {
		return s.Cfg.Volumio + source
	}
	return source
}

// publicHost refuses CDN names that resolve to private, loopback or link-local space.
var publicHost = func(host string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		ip := a.IP
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
			ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || !ip.IsGlobalUnicast() {
			return false
		}
	}
	return true
}

type artEntry struct {
	source string
	body   []byte
	kind   string
}

type artCache struct {
	mu    sync.Mutex
	order *list.List
	items map[string]*list.Element
	bytes int
}

func newArtCache() *artCache {
	return &artCache{order: list.New(), items: map[string]*list.Element{}}
}

func (c *artCache) get(source string) (artEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[source]; ok {
		c.order.MoveToBack(el)
		return el.Value.(artEntry), true
	}
	return artEntry{}, false
}

func (c *artCache) put(e artEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.items[e.source]; ok {
		c.bytes -= len(old.Value.(artEntry).body)
		c.order.Remove(old)
	}
	c.items[e.source] = c.order.PushBack(e)
	c.bytes += len(e.body)
	for c.bytes > artCacheBytes && c.order.Len() > 0 {
		oldest := c.order.Front()
		c.bytes -= len(oldest.Value.(artEntry).body)
		delete(c.items, oldest.Value.(artEntry).source)
		c.order.Remove(oldest)
	}
}

// albumartParams are the query parameters of Volumio's /albumart URLs.
var albumartParams = map[string]bool{"web": true, "path": true, "icon": true, "cacheid": true, "metadata": true, "size": true}

// cachedArt reports artwork served from the cache, without a fetch.
func (s *Server) cachedArt(source string) bool {
	_, ok := s.art.get(source)
	return ok
}

// FetchArt fetches an image for a canonical source, with a small bounded LRU cache.
func (s *Server) FetchArt(source string) ([]byte, string, error) {
	if e, ok := s.art.get(source); ok {
		return e.body, e.kind, nil
	}
	target := s.artFetchURL(source)
	if !strings.HasPrefix(source, "/") {
		u, _ := url.Parse(target)
		if u == nil || !publicHost(u.Hostname()) {
			return nil, "", errors.New("artwork host is not public")
		}
	}
	client := &http.Client{Timeout: 8 * time.Second}
	if !strings.HasPrefix(source, "/") {
		// Public artwork hosts: the address actually dialled is checked too,
		// so a name that changes its answer after publicHost can't reach
		// this machine or its network.
		client = netguard.Policy{Timeout: 8 * time.Second}.Client()
	}
	// Follow redirects only to destinations that pass the same checks.
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("too many redirects")
		}
		next := s.ArtSource(req.URL.String())
		if next == "" || (!strings.HasPrefix(next, "/") && !publicHost(req.URL.Hostname())) {
			return errors.New("redirect refused")
		}
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "FairPlay/1.0")
	req.Header.Set("Accept", "image/avif,image/webp,image/*")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !artTypes[kind] {
		return nil, "", errors.New("not an image")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, artMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) == 0 || len(body) > artMaxBytes {
		return nil, "", errors.New("artwork too large")
	}
	s.art.put(artEntry{source: source, body: body, kind: kind})
	return body, kind, nil
}
