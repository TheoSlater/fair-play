package tidal

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func noWait(context.Context, time.Duration) error { return nil }

const tracksBody = `{"data":[
 {"id":"77246844","type":"tracks","attributes":{"title":"Night Ferry","version":"Extended Mix","isrc":"gbxyz2400001",
  "duration":"PT4M34S","explicit":false,"popularity":0.42,"bpm":122.0,"key":"FSharp","keyScale":"MINOR",
  "toneTags":["Groovy","Uplifting"],"mediaTags":["LOSSLESS"]},
  "relationships":{"artists":{"data":[{"id":"9","type":"artists"}]}}},
 {"id":"5","type":"tracks","attributes":{"title":"Bare","duration":"PT3M","explicit":false,"popularity":0.1,"key":"UNKNOWN","keyScale":"UNKNOWN","mediaTags":[]}}
],"included":[{"id":"9","type":"artists","attributes":{"name":"The Halyards"}}]}`

func fake(t *testing.T, tokens *atomic.Int32, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			tokens.Add(1)
			if user, pass, ok := r.BasicAuth(); !ok || user != "id" || pass != "secret" || r.FormValue("grant_type") != "client_credentials" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":86400}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return New(Config{ClientID: "id", ClientSecret: "secret", Origin: srv.URL, AuthURL: srv.URL + "/token", Wait: noWait}, nil)
}

func TestTracksBatchAndMapping(t *testing.T) {
	var tokens atomic.Int32
	var query string
	c := fake(t, &tokens, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write([]byte(tracksBody))
	})
	got, err := c.Tracks(context.Background(), []string{"77246844", "5"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "filter%5Bid%5D=77246844&filter%5Bid%5D=5") || !strings.Contains(query, "countryCode=US") {
		t.Errorf("query %s", query)
	}
	if len(got) != 2 {
		t.Fatalf("%d tracks", len(got))
	}
	a := got[0]
	if a.ISRC != "GBXYZ2400001" || a.BPM != 122 || a.Key != "FSharp" || a.KeyScale != "MINOR" || a.Duration != 274 ||
		a.Popularity != 0.42 || len(a.Tones) != 2 || len(a.Artists) != 1 || a.Artists[0] != "The Halyards" || a.Version != "Extended Mix" {
		t.Errorf("%+v", a)
	}
	if b := got[1]; b.Key != "" || b.KeyScale != "" || b.BPM != 0 || b.Duration != 180 {
		t.Errorf("unknowns not cleared: %+v", b)
	}
	// The token is cached.
	if _, err := c.TracksByISRC(context.Background(), []string{"GBXYZ2400001"}); err != nil {
		t.Fatal(err)
	}
	if tokens.Load() != 1 {
		t.Errorf("%d token requests", tokens.Load())
	}
	if _, err := c.Tracks(context.Background(), make([]string, 21)); err == nil {
		t.Error("accepted 21 IDs")
	}
}

func TestSearchKeepsTidalsRanking(t *testing.T) {
	var tokens atomic.Int32
	c := fake(t, &tokens, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/searchResults" || r.URL.Query().Get("filter[query]") != "halyards night ferry" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"data":{"id":"q","type":"searchResults","attributes":{},"relationships":{"tracks":{"data":[{"id":"2","type":"tracks"},{"id":"1","type":"tracks"}]}}},
		"included":[{"id":"1","type":"tracks","attributes":{"title":"One"}},{"id":"2","type":"tracks","attributes":{"title":"Two"}}]}`))
	})
	got, err := c.Search(context.Background(), "halyards night ferry")
	if err != nil || len(got) != 2 || got[0].ID != "2" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestCoolsDownOnTooManyRequestsAndRefusesBadCredentials(t *testing.T) {
	var tokens atomic.Int32
	var calls atomic.Int32
	c := fake(t, &tokens, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if _, err := c.Tracks(context.Background(), []string{"1"}); !errors.Is(err, ErrCoolingDown) {
		t.Fatalf("got %v", err)
	}
	if until := time.Until(c.CoolingUntil()); until < 25*time.Second || until > 31*time.Second {
		t.Errorf("cooling %v", until)
	}
	// While cooling down, nothing is sent.
	if _, err := c.Tracks(context.Background(), []string{"1"}); !errors.Is(err, ErrCoolingDown) || calls.Load() != 1 {
		t.Errorf("%v after %d calls", err, calls.Load())
	}
	bad := New(Config{ClientID: "id", ClientSecret: "wrong", Origin: c.cfg.Origin, AuthURL: c.cfg.AuthURL, Wait: noWait}, nil)
	if _, err := bad.Tracks(context.Background(), []string{"1"}); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("bad credentials gave %v", err)
	}
}

func TestIDFromURI(t *testing.T) {
	for uri, want := range map[string]string{"tidal://song/77246844": "77246844", "tidal://track/12": "12",
		"spotify:track:x": "", "tidal://song/abc": "", "tidal://album/1": ""} {
		if got := IDFromURI(uri); got != want {
			t.Errorf("%s → %q", uri, got)
		}
	}
}

func TestFieldStatesTellRedactedFromEmpty(t *testing.T) {
	got := fieldStates([]byte(`{"title":"x","bpm":0,"key":"UNKNOWN","toneTags":["Happy"]}`))
	want := map[string]string{"bpm": FieldEmpty, "key": FieldEmpty, "keyScale": FieldAbsent, "toneTags": FieldSet}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}
	if s := fieldStates([]byte(`{"bpm":121.5,"key":"Eb","keyScale":"MINOR","toneTags":[]}`)); s["bpm"] != FieldSet || s["keyScale"] != FieldSet || s["toneTags"] != FieldEmpty {
		t.Fatalf("set fields = %v", s)
	}
}

func TestAccessTierReadsOnlyTheTierClaim(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"at":"THIRD_PARTY","scope":"","type":"o2_access"}`))
	if tier := accessTier("h." + payload + ".sig"); tier != "THIRD_PARTY" {
		t.Fatalf("tier = %q", tier)
	}
	if accessTier("opaque-token") != "" || accessTier("a.!!!.c") != "" {
		t.Fatal("a non-JWT token has no tier")
	}
}
