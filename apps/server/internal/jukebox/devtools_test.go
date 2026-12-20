package jukebox

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/devtrace"
)

func TestDeveloperToolsNeedSomeoneWhoJoined(t *testing.T) {
	h := newHarness(t, func(*Config) {})
	for _, path := range []string{"/api/dev/stats", "/api/dev/events"} {
		if res := h.do(http.MethodGet, path, "", nil); res.Status != http.StatusForbidden {
			t.Fatalf("GET %s without joining = %d", path, res.Status)
		}
	}
	// Guests don't see the console: it names everyone's searches.
	guest, _ := h.join("Gus")
	if res := h.get("/api/dev/stats", guest); res.Status != http.StatusForbidden {
		t.Fatalf("guest stats = %d", res.Status)
	}
	token := h.member("Priya Shah")
	res := h.get("/api/dev/stats", token)
	if res.Status != http.StatusOK || Obj(res.Body, "slots")["total"] != float64(searchSlots) || Obj(res.Body, "traffic") == nil || res.Body["matching"] == nil {
		t.Fatalf("stats = %d %v", res.Status, res.Body)
	}
}

func TestRequestsAreTracedWithWhoAskedAndTheirStatus(t *testing.T) {
	h := newHarness(t, func(*Config) {})
	token, _ := h.join("Priya Shah")
	h.get("/api/queue", token)
	var found *devtrace.Event
	for _, e := range devtrace.Default.Recent(50) {
		if e.Detail["path"] == "/api/queue" && e.Person == "Priya" {
			found = &e
		}
	}
	if found == nil || found.From != "browsers" || found.To != "api" || found.Detail["status"] != http.StatusOK || found.Trace == "" || found.Ms == nil {
		t.Fatalf("no trace for the queue request: %+v", found)
	}
}

func TestPlaybackChangesAreTransitions(t *testing.T) {
	before := len(devtrace.Default.Transitions())
	tracePlayback(M{"mode": "waiting", "phase": "waiting"}, M{"mode": "starting", "phase": "dispatching"})
	tracePlayback(M{"mode": "starting", "phase": "dispatching"}, M{"mode": "starting", "phase": "retry"})
	got := devtrace.Default.Transitions()
	if len(got) != before+1 {
		t.Fatalf("transitions %v", got)
	}
	last := got[len(got)-1]
	if last.From != "waiting" || last.To != "starting" || last.Reason != "dispatching" {
		t.Fatalf("transition %+v", last)
	}
}

func TestPublishesNameTheirCauseAndOnlyWhatChanged(t *testing.T) {
	var revision int
	live := NewLiveState()
	sent := map[string]any{}
	live.BindLive("", func(changes M) (int, []string) {
		var keys []string
		for k, v := range changes {
			if !reflect.DeepEqual(sent[k], v) {
				sent[k] = v
				keys = append(keys, k)
			}
		}
		if keys != nil {
			revision++
		}
		return revision, keys
	})
	leave := devtrace.Default.Enter(devtrace.Origin{Trace: "cause-1"})
	live.Update(M{"queue": M{"items": []any{1}}})
	live.Update(M{"queue": M{"items": []any{1}}}) // unchanged: not published
	leave()
	var publishes []devtrace.Event
	for _, e := range devtrace.Default.Recent(50) {
		if e.Trace == "cause-1" {
			publishes = append(publishes, e)
		}
	}
	if len(publishes) != 1 || publishes[0].Label != "Publish queue" || devtrace.Default.PublishedTrace(revision) != "cause-1" {
		t.Fatalf("publishes %+v", publishes)
	}
}

func TestPlayerUpdatesThatOnlyMoveThePositionAsExpectedAreHeldBack(t *testing.T) {
	now := time.Unix(1000, 0)
	live := NewLiveState()
	live.now = func() time.Time { return now }
	var sent []M
	live.Bind("", func(changes M) { sent = append(sent, changes) })
	player := func(status string, seek float64) M {
		return M{"status": status, "title": "Night Ferry", "seek": seek, "sampleAgeMs": 0.0, "sequence": seek}
	}
	live.Update(M{"player": player("play", 10000)})
	now = now.Add(15 * time.Second)
	live.Update(M{"player": player("play", 25200)}) // where browsers already show it
	now = now.Add(15 * time.Second)
	live.Update(M{"player": player("play", 90000)}) // someone seeked
	live.Update(M{"player": player("pause", 90000)})
	now = now.Add(15 * time.Second)
	live.Update(M{"player": player("pause", 90000)}) // paused: nothing moved
	now = now.Add(3 * time.Minute)
	live.Update(M{"player": player("pause", 90000)}) // refreshed now and then regardless
	if len(sent) != 4 {
		t.Fatalf("sent %d player updates, want 4: %v", len(sent), sent)
	}
}
