package reccobeats

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	site := httptest.NewServer(h)
	t.Cleanup(site.Close)
	return New(Config{Origin: site.URL, Wait: func(context.Context, time.Duration) error { return nil }}, site.Client())
}

func TestByIDsReadsFeatures(t *testing.T) {
	var asked string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path + "?" + r.URL.Query().Get("ids")
		w.Write([]byte(`{"content":[{"href":"https://open.spotify.com/track/0VjIjW4GlUZAMYd2vXMi3b","isrc":"usug11904206",
			"acousticness":0.00143,"danceability":0.513,"energy":0.73,"instrumentalness":9.54E-5,"key":1,"liveness":0.0897,
			"loudness":-5.94,"mode":1,"speechiness":0.0598,"tempo":171.001,"valence":0.334},
			{"href":"https://open.spotify.com/track/3Ert1JLHhpHMtYJIh5uiJR","isrc":"GBAHS1600463","energy":1.4,"key":-1,"mode":0,"tempo":96}]}`))
	})
	got, err := c.ByIDs(context.Background(), []string{"0VjIjW4GlUZAMYd2vXMi3b", "3Ert1JLHhpHMtYJIh5uiJR"})
	if err != nil {
		t.Fatal(err)
	}
	if asked != "/v1/audio-features?0VjIjW4GlUZAMYd2vXMi3b,3Ert1JLHhpHMtYJIh5uiJR" {
		t.Fatalf("asked %s", asked)
	}
	if len(got) != 2 {
		t.Fatalf("got %d", len(got))
	}
	a := got[0]
	if a.SpotifyID != "0VjIjW4GlUZAMYd2vXMi3b" || a.ISRC != "USUG11904206" || a.Key != 1 || a.Mode != 1 || a.Tempo != 171.001 || a.Energy != 0.73 || a.Valence != 0.334 {
		t.Fatalf("first = %+v", a)
	}
	if b := got[1]; b.Key != -1 || b.Mode != 0 || b.Energy != 1 {
		t.Fatalf("second = %+v", b)
	}
}

func TestBatchLimitsAndValidation(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"content":[]}`)) })
	ids := make([]string, MaxIDs+1)
	for i := range ids {
		ids[i] = "0VjIjW4GlUZAMYd2vXMi3b"
	}
	if _, err := c.ByIDs(context.Background(), ids); err == nil {
		t.Fatal("too many IDs accepted")
	}
	if _, err := c.ByIDs(context.Background(), []string{"spotify:track:x"}); err == nil {
		t.Fatal("malformed ID accepted")
	}
	if _, err := c.ByISRCs(context.Background(), []string{"US-UG1-19-04206"}); err == nil {
		t.Fatal("dashed ISRC accepted")
	}
	if got, err := c.ByISRCs(context.Background(), []string{"USUG11904206"}); err != nil || len(got) != 0 {
		t.Fatalf("empty = %v %v", got, err)
	}
}

func TestRateLimitPauses(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if _, err := c.ByIDs(context.Background(), []string{"0VjIjW4GlUZAMYd2vXMi3b"}); !errors.Is(err, ErrCoolingDown) {
		t.Fatalf("err = %v", err)
	}
	if until := time.Until(c.CoolingUntil()); until < 110*time.Second || until > 121*time.Second {
		t.Fatalf("cooling %v", until)
	}
	if _, err := c.ByIDs(context.Background(), []string{"0VjIjW4GlUZAMYd2vXMi3b"}); !errors.Is(err, ErrCoolingDown) || calls != 1 {
		t.Fatalf("second call reached the API: %v, %d calls", err, calls)
	}
}

func TestSpotifyID(t *testing.T) {
	for in, want := range map[string]string{
		"spotify:track:0VjIjW4GlUZAMYd2vXMi3b":                          "0VjIjW4GlUZAMYd2vXMi3b",
		"https://open.spotify.com/track/0VjIjW4GlUZAMYd2vXMi3b":         "0VjIjW4GlUZAMYd2vXMi3b",
		"https://open.spotify.com/intl-de/track/0VjIjW4GlUZAMYd2vXMi3b": "0VjIjW4GlUZAMYd2vXMi3b",
		"spotify:album:0VjIjW4GlUZAMYd2vXMi3b":                          "",
		"tidal://track/1234":                                            "",
	} {
		if got := SpotifyID(in); got != want {
			t.Errorf("%s = %q", in, got)
		}
	}
	if !strings.Contains(apiOrigin, "reccobeats") {
		t.Fatal("origin")
	}
}
