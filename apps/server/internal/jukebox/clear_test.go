package jukebox

import (
	"testing"

	"github.com/nexdynamic/fair-play/internal/devmock"
)

func TestClearRemovesOnlyYourWaitingRequests(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	pat, _ := h.join("Pat")
	for _, choice := range []struct{ token, uri string }{
		{alex, "tidal://song/1001"}, {alex, "tidal://song/1002"}, {pat, "tidal://song/1003"},
	} {
		if r := h.post("/api/request", choice.token, M{"track": devmock.SongItem(devmock.MustTrack(choice.uri))}); r.Status != 200 {
			t.Fatalf("request: %+v", r)
		}
	}
	r := h.post("/api/clear", alex, M{})
	if r.Status != 200 {
		t.Fatalf("clear: %+v", r)
	}
	queue, _ := r.Body["queue"].([]any)
	if len(queue) != 1 || Str(queue[0].(map[string]any), "name") != "Pat" {
		t.Fatalf("queue after clear: %v", queue)
	}
	if r := h.post("/api/clear", "", M{}); r.Status == 200 {
		t.Fatalf("clear without a person: %+v", r)
	}
}

func TestRequestsKeepTheSourceExplicitFlag(t *testing.T) {
	h := newHarness(t)
	alex, _ := h.join("Alex")
	marked := devmock.SongItem(devmock.MustTrack("tidal://song/1001"))
	marked["explicit"] = true
	plain := devmock.SongItem(devmock.MustTrack("tidal://song/1002"))
	plain["explicit"] = "yes"
	r := h.post("/api/requests", alex, M{"tracks": []any{marked, plain}})
	if r.Status != 200 {
		t.Fatalf("request: %+v", r)
	}
	queue, _ := r.Body["queue"].([]any)
	if len(queue) != 2 {
		t.Fatalf("queue: %v", queue)
	}
	first := Obj(queue[0].(map[string]any), "track")
	second := Obj(queue[1].(map[string]any), "track")
	if first["explicit"] != true || second["explicit"] != nil {
		t.Fatalf("explicit flags: %v / %v", first["explicit"], second["explicit"])
	}
}
