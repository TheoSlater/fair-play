package jukebox

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

func TestAdminLogsArePermissionedBoundedAndRedacted(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	memberToken, _ := h.join("Gus")
	for i, entry := range []*core.Log{
		{Message: "GET /api/events", Level: 0, Data: types.JSONMap[any]{"url": "/api/events?ticket=abc123&x=1", "status": 200}},
		{Message: "enrichment failed", Level: 4, Data: types.JSONMap[any]{"error": "HTTP 503"}},
	} {
		entry.Id = "testlog" + string(rune('a'+i))
		entry.Created = types.NowDateTime()
		if err := h.app.AuxSave(entry); err != nil {
			t.Fatal(i, err)
		}
	}
	if r := h.get("/api/admin/logs", ""); r.Status == http.StatusOK {
		t.Fatal("anonymous caller read the logs")
	}
	if r := h.get("/api/admin/logs", memberToken); r.Status != http.StatusForbidden {
		t.Fatalf("non-admin: %d", r.Status)
	}
	r := h.get("/api/admin/logs", adminToken)
	items, _ := r.Body["items"].([]any)
	if r.Status != 200 || len(items) < 2 {
		t.Fatalf("logs: %d %v", r.Status, r.Body)
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		if data, _ := item["data"].(map[string]any); data != nil && data["url"] != nil {
			if url := data["url"].(string); url != "/api/events?ticket=redacted&x=1" {
				t.Fatalf("url not redacted: %q", url)
			}
		}
	}
	r = h.get("/api/admin/logs?level=warn&q=enrichment", adminToken)
	if items, _ := r.Body["items"].([]any); r.Status != 200 || len(items) != 1 {
		t.Fatalf("filtered: %d %v", r.Status, r.Body)
	}
	for _, bad := range []string{"?page=0", "?page=99999", "?level=loud", "?q=" + strings.Repeat("a", 201)} {
		if r := h.get("/api/admin/logs"+bad, adminToken); r.Status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, r.Status)
		}
	}
}
