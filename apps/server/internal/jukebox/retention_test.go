package jukebox

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
)

func (h *harness) insert(collection string, fields M) *core.Record {
	h.t.Helper()
	c, err := h.app.FindCollectionByNameOrId(collection)
	if err != nil {
		h.t.Fatal(err)
	}
	record := core.NewRecord(c)
	record.Load(fields)
	if err := h.app.Save(record); err != nil {
		h.t.Fatal(collection, err)
	}
	return record
}

func (h *harness) count(collection string) int {
	h.t.Helper()
	n, err := h.app.CountRecords(collection)
	if err != nil {
		h.t.Fatal(err)
	}
	return int(n)
}

func TestRetentionDeletesOnlyWhatIsOlderThanAllowed(t *testing.T) {
	h := newHarness(t)
	now := h.server.Cfg.Now()
	ago := func(days int) float64 { return float64(now.Add(-time.Duration(days)*24*time.Hour).UnixNano()) / 1e9 }
	current := h.server.QueueSession()
	h.insert(Plays, M{"startedAt": ago(40), "endedAt": ago(40) + 200, "person": "p1", "trackKey": "a"})
	h.insert(Plays, M{"startedAt": ago(40), "endedAt": 0, "person": "p1", "trackKey": "open"}) // still playing
	h.insert(Plays, M{"startedAt": ago(2), "endedAt": ago(2) + 200, "person": "p1", "trackKey": "b"})
	h.insert(PlayEvents, M{"at": ago(40), "kind": "skip", "person": "p1"})
	h.insert(PlayEvents, M{"at": ago(1), "kind": "skip", "person": "p1"})
	h.insert(Requests, M{"person": "p1", "session": "2026-10-01", "created": ago(60), "track": track, "number": 901})
	h.insert(Requests, M{"person": "p1", "session": current, "created": ago(60), "track": track, "number": 902}) // the running session
	h.insert(Turns, M{"person": "p1", "session": "2026-10-01", "sequence": 1})
	h.insert(Turns, M{"person": "p1", "session": current, "sequence": 1})
	h.insert("track_likes", M{"trackKey": "a", "person": "p1", "votedAt": ago(400)})
	h.insert("track_likes", M{"trackKey": "b", "person": "p1", "votedAt": ago(3)})

	// Nothing is deleted while retention is off (the default).
	if out, err := h.server.ApplyRetention(); err != nil || out != (RetentionResult{}) {
		t.Fatalf("retention off: %v %v", out, err)
	}
	h.set(settings.RetentionPlays, 30)
	h.set(settings.RetentionRequests, 30)
	h.set(settings.RetentionLikes, 365)
	out, err := h.server.ApplyRetention()
	if err != nil {
		t.Fatal(err)
	}
	want := RetentionResult{Plays: 1, PlayEvents: 1, Requests: 1, Turns: 1, Likes: 1}
	if out != want {
		t.Fatalf("deleted %+v, want %+v", out, want)
	}
	if h.count(Plays) != 2 || h.count(PlayEvents) != 1 || h.count(Requests) != 1 || h.count(Turns) != 1 || h.count("track_likes") != 1 {
		t.Fatal("retention deleted the wrong records")
	}
	// Running again changes nothing.
	if out, _ := h.server.ApplyRetention(); out != (RetentionResult{}) {
		t.Fatalf("second run: %+v", out)
	}
}

func TestRetentionRoute(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	memberToken, _ := h.join("Gus")
	if r := h.post("/api/admin/data/retention", memberToken, M{}); r.Status != http.StatusForbidden {
		t.Fatalf("non-admin ran retention: %d", r.Status)
	}
	if r := h.post("/api/admin/data/retention", adminToken, M{}); r.Status != 200 {
		t.Fatalf("retention: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/admin/settings", adminToken, M{"key": settings.RetentionLogs, "value": 0}); r.Status != http.StatusBadRequest {
		t.Fatalf("0 log days (PocketBase would stop logging): %d", r.Status)
	}
}

// TestLogRetentionFollowsTheSetting runs before any request: PocketBase's
// logger reads its settings without a lock while a settings save writes them
// (a PocketBase race its own admin UI shares), which -race would report.
func TestLogRetentionFollowsTheSetting(t *testing.T) {
	h := newHarness(t)
	h.set(settings.RetentionLogs, 12)
	if err := h.server.applyLogRetention(); err != nil || h.app.Settings().Logs.MaxDays != 12 {
		t.Fatalf("log days: %d %v", h.app.Settings().Logs.MaxDays, err)
	}
}

func TestPersonExport(t *testing.T) {
	h := newHarness(t)
	adminToken, adminID := h.admin("Ada")
	token, profile := h.join("Priya")
	id := Str(profile, "id")
	otherToken, _ := h.join("Gus")
	if r := h.post("/api/request", token, M{"track": track}); r.Status != 200 {
		t.Fatalf("request: %v", r.Body)
	}
	h.insert("track_likes", M{"trackKey": "a", "person": id, "votedAt": 1})
	h.insert(Plays, M{"startedAt": 1, "endedAt": 2, "vibeBy": id, "trackKey": "a"})
	h.insert(Invitations, M{"tokenHash": strings.Repeat("a", 64), "role": "member", "createdBy": id})

	mine := h.get("/api/me/export", token)
	if mine.Status != 200 || !strings.Contains(mine.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("own export: %d %v", mine.Status, mine.Body)
	}
	data := Obj(mine.Body, "data")
	if Obj(mine.Body, "person")["name"] != "Priya" || len(data[Requests].([]any)) != 1 || len(data["track_likes"].([]any)) != 1 || len(data[Plays].([]any)) != 1 {
		t.Fatalf("own export: %v", mine.Body)
	}
	if invitation := data[Invitations].([]any)[0].(map[string]any); invitation["tokenHash"] != nil {
		t.Fatal("export carries an invitation's token hash")
	}
	if r := h.get("/api/me/export", ""); r.Status == 200 {
		t.Fatal("anonymous export")
	}
	// Someone else's data needs data.manage.
	if r := h.get("/api/admin/people/export?id="+id, otherToken); r.Status != http.StatusForbidden {
		t.Fatalf("export of someone else: %d", r.Status)
	}
	// A removed person's history stays exportable, anonymised.
	if r := h.post("/api/admin/people/remove", adminToken, M{"id": id, "confirm": "Priya"}); r.Status != 200 {
		t.Fatalf("remove: %d %v", r.Status, r.Body)
	}
	r := h.get("/api/admin/people/export?id="+id, adminToken)
	if r.Status != 200 || Obj(r.Body, "person")["name"] != RemovedName || Obj(r.Body, "person")["email"] != "" || len(Obj(r.Body, "data")["track_likes"].([]any)) != 1 {
		t.Fatalf("removed export: %d %v", r.Status, r.Body)
	}
	if r := h.get("/api/admin/people/export?id=nobody", adminToken); r.Status != http.StatusNotFound {
		t.Fatalf("unknown person: %d", r.Status)
	}
	_ = adminID
}
