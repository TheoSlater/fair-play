package devmock

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// MergeConflictCollection is merge_conflict.COLLECTION.
const MergeConflictCollection = "pbc_3660498186"

// MergeConflictRecords are the offline PocketBase fixtures (RECORDS).
var MergeConflictRecords = []map[string]any{
	{"id": strings.Repeat("m", 15), "collectionId": MergeConflictCollection, "published": true, "title": "Office rehearsal — November",
		"kind": "session", "recordedAt": "2026-11-11 12:00:00.000Z", "durationSeconds": 2100,
		"audio": "office_rehearsal.mp3", "note": "A full rehearsal, including the opening jam.", "tags": []any{"rehearsal", "ambient"}},
	{"id": strings.Repeat("w", 15), "collectionId": MergeConflictCollection, "published": true, "title": "The afternoon cut",
		"kind": "cut", "recordedAt": "2026-11-10 12:00:00.000Z", "durationSeconds": 234,
		"audio": "afternoon_cut.wav", "note": "A short cut from the session.", "tags": []any{"live", "cut"}},
	{"id": strings.Repeat("n", 15), "collectionId": MergeConflictCollection, "published": true, "title": "Quiet room",
		"kind": "session", "recordedAt": "2026-11-09 12:00:00.000Z", "durationSeconds": 1200,
		"audio": "quiet_room.flac", "note": "", "tags": nil, "waveformPeaks": nil},
}

// MergeConflictError mirrors merge_conflict.SourceError.
type MergeConflictError struct {
	Message string
	Status  int
	Code    string
}

func (e *MergeConflictError) Error() string { return e.Message }

// MergeConflictJSON is mock_json: the fixture answer for a PocketBase path
// (".../records" pages two at a time; ".../records/<id>" one record).
func MergeConflictJSON(path string, params map[string]string) (map[string]any, error) {
	if strings.HasSuffix(path, "/records") {
		page := 1
		if p, ok := params["page"]; ok {
			n, err := strconv.Atoi(p)
			if err != nil {
				return nil, err
			}
			page = n
		}
		items := []any{}
		for i := (page - 1) * 2; i < page*2 && i >= 0 && i < len(MergeConflictRecords); i++ {
			items = append(items, copyMap(MergeConflictRecords[i]))
		}
		return map[string]any{"page": page, "perPage": 2, "totalPages": 2, "items": items}, nil
	}
	id := path[strings.LastIndex(path, "/")+1:]
	for _, record := range MergeConflictRecords {
		if record["id"] == id {
			return copyMap(record), nil
		}
	}
	return nil, &MergeConflictError{"Recording no longer published.", 400, "recording_unavailable"}
}

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// MergeConflictOrigin is merge_conflict.ORIGIN (MERGE_CONFLICT_ORIGIN env).
func MergeConflictOrigin() string {
	origin := os.Getenv("MERGE_CONFLICT_ORIGIN")
	if origin == "" {
		origin = "https://merge-conflict.example.test"
	}
	return strings.TrimRight(origin, "/")
}

var audioFilename = regexp.MustCompile(`(?i)^[A-Za-z0-9][A-Za-z0-9_.-]{0,239}\.(mp3|wav|flac|m4a)$`)

// MergeConflictAudioURLs are the stream URLs the mock player accepts for
// web radio: audio_url(normalise(r)) for each fixture record.
func MergeConflictAudioURLs() []string {
	var out []string
	for _, r := range MergeConflictRecords {
		id, _ := r["id"].(string)
		audio, _ := r["audio"].(string)
		if !audioFilename.MatchString(audio) || strings.Contains(audio, "..") {
			continue
		}
		out = append(out, MergeConflictOrigin()+"/api/files/"+MergeConflictCollection+"/"+id+"/"+pyQuote(audio))
	}
	return out
}

// MergeConflictClient serves the catalogue and audio metadata from fixtures.
func MergeConflictClient() *http.Client {
	return &http.Client{Transport: mergeConflictTransport{}}
}

type mergeConflictTransport struct{}

func (mergeConflictTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res := &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: http.NoBody, Request: req}
	switch req.Method {
	case http.MethodGet:
		params := map[string]string{}
		for key := range req.URL.Query() {
			params[key] = req.URL.Query().Get(key)
		}
		value, err := MergeConflictJSON(req.URL.Path, params)
		if err != nil {
			return res, nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		res.StatusCode = http.StatusOK
		res.Body = io.NopCloser(bytes.NewReader(raw))
	case http.MethodHead:
		for _, allowed := range MergeConflictAudioURLs() {
			if req.URL.String() == allowed {
				res.StatusCode = http.StatusOK
				res.Header.Set("Content-Type", "audio/mpeg")
				break
			}
		}
	}
	return res, nil
}
