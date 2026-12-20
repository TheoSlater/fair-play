package devtrace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRingKeepsTheNewestAndFansOut(t *testing.T) {
	tr := New()
	events, stop := tr.Subscribe()
	defer stop()
	for i := 0; i < ringSize+5; i++ {
		tr.Emit(Event{Label: "e"})
	}
	recent := tr.Recent(ringSize * 2)
	if len(recent) != ringSize || recent[len(recent)-1].ID != ringSize+5 {
		t.Fatalf("ring kept %d, last id %d", len(recent), recent[len(recent)-1].ID)
	}
	if got := len(events); got == 0 {
		t.Fatal("subscriber got nothing")
	}
	stop()
	if tr.Watchers() != 0 {
		t.Fatal("stop did not unsubscribe")
	}
}

func TestHoldersAndTraffic(t *testing.T) {
	tr := New()
	release := tr.Hold("Ed")
	tr.Hold("Matcher")
	if got := tr.Holders(); len(got) != 2 || got[0] != "Ed" {
		t.Fatalf("holders %v", got)
	}
	release()
	release()
	if got := tr.Holders(); len(got) != 1 || got[0] != "Matcher" {
		t.Fatalf("holders after release %v", got)
	}
	for _, d := range []time.Duration{10, 20, 30, 40, 1000} {
		tr.Request(d*time.Millisecond, false)
	}
	tr.Call("volumio", 50*time.Millisecond, false)
	tr.Call("discogs", time.Second, true)
	traffic := tr.Traffic()
	if traffic.InP50 != 30 || traffic.InP95 != 1000 || traffic.VolumioMs != 50 || traffic.Errors != 1 || traffic.ErrorsBy["services"] != 1 {
		t.Fatalf("traffic %+v", traffic)
	}
}

func TestTransportRecordsHostAndPathOnly(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer site.Close()
	before := Default.Recent(1)
	client := &http.Client{Transport: Transport(http.DefaultTransport)}
	req, _ := http.NewRequestWithContext(With(context.Background(), Origin{Trace: "abc", From: "tagger"}), "GET", site.URL+"/database/search?token=secret", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	after := Default.Recent(1)
	if len(after) == 0 || (len(before) > 0 && after[0].ID == before[0].ID) {
		t.Fatal("no event recorded")
	}
	e := after[0]
	if strings.Contains(e.Label, "secret") || e.Trace != "abc" || e.From != "tagger" || !strings.HasPrefix(e.Label, "204 GET") {
		t.Fatalf("event %+v", e)
	}
}

func TestNodeNamesKnownHosts(t *testing.T) {
	SetHost("192.0.2.10", "volumio")
	for host, want := range map[string]string{"api.discogs.com": "discogs", "api.listenbrainz.org": "listenbrainz", "ws.audioscrobbler.com": "lastfm", "openapi.tidal.com": "tidal", "auth.tidal.com": "tidal", "api.reccobeats.com": "reccobeats", "oauth2.googleapis.com": "google", "192.0.2.10": "volumio", "i.scdn.co": "art"} {
		if got, _ := Node(host); got != want {
			t.Errorf("%s: %s, want %s", host, got, want)
		}
	}
}

func TestWorkWithoutContextJoinsTheOneCauseRunning(t *testing.T) {
	tr := New()
	leave := tr.Enter(Origin{Trace: "req", Person: "Ed"})
	tr.Emit(Event{From: "engine", Label: "Save"})
	tr.Emit(Event{From: "tagger", Label: "own work"})
	other := tr.Enter(Origin{Trace: "other"})
	tr.Emit(Event{From: "engine", Label: "ambiguous"})
	other()
	leave()
	tr.Emit(Event{From: "engine", Label: "after"})
	got := tr.Recent(10)
	if got[0].Trace != "req" || got[0].Person != "Ed" {
		t.Fatalf("engine work under one cause: %+v", got[0])
	}
	for _, e := range got[1:] {
		if e.Trace != "" {
			t.Fatalf("%q should have no trace, got %q", e.Label, e.Trace)
		}
	}
}

func TestStartsGoToConsolesButNotTheRing(t *testing.T) {
	tr := New()
	events, stop := tr.Subscribe()
	defer stop()
	span := tr.Begin(Event{From: "api", To: "art", Label: "GET"})
	tr.Emit(Event{From: "api", To: "art", Label: "200 GET", Span: span, Phase: "end"})
	start := <-events
	if start.Phase != "start" || start.Span != span {
		t.Fatalf("start %+v", start)
	}
	if recent := tr.Recent(10); len(recent) != 1 || recent[0].Span != span {
		t.Fatalf("ring %+v", recent)
	}
}

func TestPublishedTracesAndBrowserNames(t *testing.T) {
	tr := New()
	tr.Published(7, "abc")
	if tr.PublishedTrace(7) != "abc" || tr.PublishedTrace(71) != "" {
		t.Fatal("published trace lookup")
	}
	r := httptest.NewRequest("GET", "/api/events", nil)
	r.Header.Set("User-Agent", "Firefox")
	tr.SeeBrowser(BrowserKey(r), "Ed")
	if tr.BrowserName(BrowserKey(r)) != "Ed" {
		t.Fatal("browser name")
	}
	if got := Summary(map[string]any{"items": []any{1, 2}, "mode": "queue"}).(map[string]any); got["mode"] != "queue" || got["items"].(map[string]any)["count"] != 2 {
		t.Fatalf("summary %v", got)
	}
}
