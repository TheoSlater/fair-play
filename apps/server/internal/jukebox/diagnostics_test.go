package jukebox

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

func TestDiagnosticsReportsTaggingAndFailuresWithoutRawLogData(t *testing.T) {
	h := newHarness(t, func(cfg *Config) { cfg.LastFM.APIKey = "private-provider-key" })
	now := h.server.Wall()
	for _, track := range []struct {
		id, status string
		after      float64
	}{
		{"tagged", "none", 0}, {"unmatched", "none", 0}, {"pending", "pending", 0}, {"failed", "failed", now + 60},
	} {
		fields := dbx.Params{
			"id": track.id, "trackKey": track.id, "track": jsonText(M{"title": track.id}),
			"enrichment": track.status, "enrichAfter": track.after, "addedAt": now - 10,
		}
		if track.id == "tagged" {
			fields["genres"] = jsonText([]string{"House"})
			fields["genreEdited"] = true
		}
		_, err := h.server.db().Insert("library_tracks", fields).Execute()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range []string{"enrichment", "an unrelated message"} {
		if _, err := h.app.AuxDB().Insert(core.LogsTableName, dbx.Params{
			"id": message, "level": 4, "created": "2026-12-04 10:00:00.000Z",
			"message": message, "data": jsonText(M{"error": "private-provider-key"}),
		}).Execute(); err != nil {
			t.Fatal(err)
		}
	}

	res := h.get("/api/diagnostics", h.developer())
	if res.Status != http.StatusOK {
		_, err := h.server.diagnostics(nil)
		t.Fatalf("GET diagnostics = %d, body %v, error %v", res.Status, res.Body, err)
	}
	tags := Obj(res.Body, "tagging")
	if Str(tags, "source") != "Last.fm" || tags["tagged"] != float64(1) || tags["noMatch"] != float64(1) || tags["ready"] != float64(1) ||
		tags["waiting"] != float64(1) || tags["failed"] != float64(1) || tags["nextRetry"] != now+60 {
		t.Fatalf("tagging status = %v", tags)
	}
	failures, ok := res.Body["failures"].([]any)
	if !ok || len(failures) != 1 || Obj(M{"row": failures[0]}, "row")["title"] != "failed" {
		t.Fatalf("failures = %v", res.Body["failures"])
	}
	logs, ok := res.Body["logs"].([]any)
	if !ok || len(logs) != 1 || Obj(M{"row": logs[0]}, "row")["area"] != "enrichment" || strings.Contains(jsonText(res.Body), "private-provider-key") {
		t.Fatalf("unsafe or unexpected log output: %v", logs)
	}
	logResponse := h.do(http.MethodGet, "/api/logs", "", nil)
	if logResponse.Status != http.StatusUnauthorized || strings.Contains(jsonText(logResponse.Body), "private-provider-key") {
		t.Fatalf("public logs response = %d %v", logResponse.Status, logResponse.Body)
	}
	admins, err := h.app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	admin := core.NewRecord(admins)
	admin.SetEmail("admin@example.com")
	admin.SetPassword("diagnostics-test-password")
	if err := h.app.Save(admin); err != nil {
		t.Fatal(err)
	}
	token, err := admin.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	filter := url.QueryEscape(`level = 4 && (message ~ "unrelated" || data ~ "unrelated" || id = "unrelated")`)
	raw := h.do(http.MethodGet, "/api/logs?page=1&perPage=25&sort=-created,-id&filter="+filter, token, nil)
	items, _ := raw.Body["items"].([]any)
	if raw.Status != http.StatusOK || len(items) != 1 || !strings.Contains(jsonText(items[0]), "private-provider-key") {
		t.Fatalf("superuser logs response = %d %v", raw.Status, raw.Body)
	}
}
