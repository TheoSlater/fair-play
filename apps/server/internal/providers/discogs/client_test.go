package discogs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookupChecksReleaseAndTrackVersion(t *testing.T) {
	const editions = `{"pagination":{"pages":1},"results":[
		{"id":1,"master_id":20,"title":"DJ Koze - Pick Up"},
		{"id":2,"master_id":20,"title":"DJ Koze (2) - Pick Up"},
		{"id":3,"master_id":21,"title":"DJ Koze - Pick Up","format":["Compilation"]}]}`
	const master = `{"title":"Pick Up","artists":[{"name":"DJ Koze"}],"styles":["Disco"],
		"tracklist":[{"position":"A","type_":"track","title":"Pick Up (Extended Mix)"},
		{"position":"B","type_":"track","title":"Pick Up"}]}`
	for _, tc := range []struct {
		name, artist, album, title, search, detail string
		want                                       string
	}{
		{"same master", "DJ Koze", "Pick Up", "Pick Up", editions, master, "https://www.discogs.com/master/20"},
		{"different version", "DJ Koze", "Pick Up", "Pick Up (Remix)", editions, master, ""},
		{"similar artist", "Good Luck", "Good Luck", "4 Ever",
			`{"results":[{"id":1,"title":"Goodluck (2) - Goodluck"}]}`, "", ""},
		{"ambiguous", "DJ Koze", "Pick Up", "Pick Up", `{"results":[{"id":1,"title":"DJ Koze - Pick Up"},{"id":2,"title":"DJ Koze - Pick Up"}]}`, "", ""},
		{"incomplete search", "DJ Koze", "Pick Up", "Pick Up", `{"pagination":{"pages":2},"results":[{"id":1,"title":"DJ Koze - Pick Up"}]}`, "", ""},
		{"standalone", "DJ Koze", "Pick Up", "Pick Up", `{"results":[{"id":1,"title":"DJ Koze - Pick Up"}]}`, master,
			"https://www.discogs.com/release/1"},
		{"compilation detail", "DJ Koze", "Pick Up", "Pick Up", `{"results":[{"id":1,"title":"DJ Koze - Pick Up"}]}`,
			`{"title":"Pick Up","artists":[{"name":"DJ Koze"}],"formats":[{"descriptions":["Compilation"]}],
			 "styles":["Disco"],"tracklist":[{"position":"1","title":"Pick Up"}]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Discogs token=example" || r.URL.Query().Has("token") {
					t.Error("token must be sent by header only")
				}
				switch r.URL.Path {
				case "/database/search":
					if r.URL.Query().Get("artist") != tc.artist || r.URL.Query().Get("release_title") != tc.album {
						t.Errorf("search = %s", r.URL.RawQuery)
					}
					fmt.Fprint(w, tc.search)
				case "/masters/20", "/releases/1":
					if tc.detail == "" {
						t.Error("ambiguous candidate should not be fetched")
					}
					fmt.Fprint(w, tc.detail)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer host.Close()
			c := New(Config{Token: "example", Origin: host.URL})
			match, err := c.Lookup(context.Background(), tc.artist, tc.album, tc.title, nil)
			if err != nil || tc.want == "" && match != nil || tc.want != "" && (match == nil || match.URL != tc.want) {
				t.Fatalf("match = %+v, %v; want %q", match, err, tc.want)
			}
		})
	}
}

func TestQuotaExhaustionAnd429WaitOnTheSameLookup(t *testing.T) {
	var calls atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("X-Discogs-Ratelimit", "60")
			w.Header().Set("X-Discogs-Ratelimit-Used", "60")
			w.Header().Set("X-Discogs-Ratelimit-Remaining", "0")
			fmt.Fprint(w, `{"results":[{"id":1,"title":"Artist - Album"}]}`)
		case 2:
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			if r.URL.Path != "/releases/1" {
				t.Errorf("retried a different request: %s", r.URL.Path)
			}
			fmt.Fprint(w, `{"title":"Album","artists":[{"name":"Artist"}],"styles":["Disco"],"tracklist":[{"position":"1","title":"Track"}]}`)
		default:
			t.Error("unexpected extra request")
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer host.Close()
	c := New(Config{Token: "example", Origin: host.URL})
	now := time.Now()
	c.now = func() time.Time { return now }
	var delays []time.Duration
	c.wait = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		now = now.Add(delay)
		return nil
	}
	var quotaWaits int
	match, err := c.Lookup(context.Background(), "Artist", "Album", "Track", func(activity Activity) {
		if activity.Stage == "rate_limit" {
			quotaWaits++
		}
	})
	if err != nil || match == nil || calls.Load() != 3 || quotaWaits != 2 {
		t.Fatalf("lookup = %+v, %v; calls=%d; quota waits=%d", match, err, calls.Load(), quotaWaits)
	}
	if len(delays) != 2 || delays[0] != time.Minute || delays[1] != 2*time.Minute {
		t.Fatalf("waits = %v", delays)
	}
}

func TestQuotaPacingAndCancellation(t *testing.T) {
	client := New(Config{Gap: time.Second})
	now := time.Now()
	headers := http.Header{}
	headers.Set("X-Discogs-Ratelimit", "60")
	headers.Set("X-Discogs-Ratelimit-Used", "57")
	headers.Set("X-Discogs-Ratelimit-Remaining", "3")
	client.updateQuota(headers, now, now)
	if got := client.next.Sub(now); got != 15*time.Second {
		t.Fatalf("quota pace = %s", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.wait = func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}
	if _, err := client.Lookup(ctx, "Artist", "Album", "Track", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled lookup = %v", err)
	}
}

func TestArtistStylesKeepsOwnReleasesOncePerMaster(t *testing.T) {
	for _, tc := range []struct {
		name, results string
		want          int
	}{
		{"own releases", `[
			{"id":1,"master_id":10,"title":"Marlow Vance - A","style":["Deep House"]},
			{"id":2,"master_id":10,"title":"Marlow Vance - A","style":["Techno"]},
			{"id":3,"title":"Marlow Vance - B","genre":["Electronic"]},
			{"id":4,"title":"Marlow Vance - Mix","format":["CD","Mixed"],"style":["Disco"]},
			{"id":5,"title":"Marlow Vance & Friend - C","style":["Disco"]},
			{"id":6,"title":"Various - D","style":["Disco"]}]`, 2},
		{"numbered artists", `[
			{"id":1,"title":"Marlow Vance - A","style":["Deep House"]},
			{"id":2,"title":"Marlow Vance (2) - B","style":["Rock"]}]`, 0},
		{"none", `[]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/database/search" || r.URL.Query().Get("artist") != "Marlow Vance" || r.URL.Query().Get("type") != "release" {
					t.Errorf("unexpected request %s", r.URL)
				}
				fmt.Fprintf(w, `{"results":%s}`, tc.results)
			}))
			defer host.Close()
			releases, err := New(Config{Token: "example", Origin: host.URL}).ArtistStyles(context.Background(), "Marlow Vance", nil)
			if err != nil || len(releases) != tc.want {
				t.Fatalf("releases %v err %v", releases, err)
			}
			if tc.want == 2 && (releases[0][0] != "Deep House" || releases[1][0] != "Electronic") {
				t.Fatalf("labels %v", releases)
			}
		})
	}
}

func TestSinglesUsesPrimaryStyleAndDecade(t *testing.T) {
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("style") != "deep house" || q.Get("format") != "Single" || q.Get("type") != "master" {
			t.Error(q)
		}
		fmt.Fprint(w, `{"results":[
{"title":"Artist - Other","style":["House","Deep House"],"year":"1994"},
{"title":"Artist - Multiple","style":["Deep House","House"],"year":"1994"},
{"title":"Artist - Outside","style":["Deep House"],"year":"2000"},
{"title":"Artist - Live","style":["Deep House"],"year":"1999","format":["Mixed"]},
{"title":"Artist (2) - Exact","style":["Deep House"],"year":"1999"}]}`)
	}))
	defer host.Close()
	got, err := New(Config{Token: "example", Origin: host.URL}).Singles(context.Background(), "deep house", "1990-1999")
	if err != nil || len(got) != 2 || got[0] != (Single{"Artist", "Exact"}) || got[1].Title != "Multiple" {
		t.Fatalf("%v %v", got, err)
	}
}
