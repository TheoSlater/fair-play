package listenbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := New(Config{Token: "user-token", Origin: server.URL})
	waits := &[]time.Duration{}
	client.wait = func(_ context.Context, delay time.Duration) error {
		*waits = append(*waits, delay)
		return nil
	}
	return client, waits
}

func TestLookupIsPositionalAndSkipsUnsendableQueries(t *testing.T) {
	client, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Recordings []map[string]string `json:"recordings"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/1/metadata/lookup/" || r.Header.Get("Authorization") != "Token user-token" || len(body.Recordings) != 2 {
			t.Errorf("request %s %v %v", r.URL.Path, r.Header, body)
		}
		if _, ok := body.Recordings[1]["release_name"]; ok {
			t.Errorf("an overlong release should be dropped: %v", body.Recordings[1])
		}
		_, _ = w.Write([]byte(`[{"index":0,"artist_name_arg":"A"},{"index":1,"recording_mbid":"r2","recording_name":"T2","artist_credit_name":"B"}]`))
	})
	matches, err := client.Lookup(context.Background(), []Query{
		{Artist: "A", Title: "T1"},
		{Artist: "", Title: "No artist"},
		{Artist: "B", Title: "T2", Album: strings.Repeat("x", 300)},
	}, nil)
	if err != nil || len(matches) != 3 || matches[0] != nil || matches[1] != nil || matches[2] == nil || matches[2].RecordingMBID != "r2" {
		t.Fatalf("matches %+v err %v", matches, err)
	}
}

func TestRateLimitHeadersPaceRequests(t *testing.T) {
	var calls atomic.Int32
	client, waits := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Limit", "10")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-In", "7")
		_, _ = w.Write([]byte(`{}`))
	})
	activity := []Activity{}
	report := func(a Activity) { activity = append(activity, a) }
	for range 2 {
		if _, err := client.Recordings(context.Background(), []string{"a"}, report); err != nil {
			t.Fatal(err)
		}
	}
	if len(*waits) != 1 || (*waits)[0] < 6*time.Second || (*waits)[0] > 7*time.Second {
		t.Fatalf("waits = %v, want one wait for the 7s reset", *waits)
	}
	if activity[2].Stage != "rate_limit" || activity[2].Quota == nil || activity[2].Quota.Remaining != 0 {
		t.Fatalf("activity = %+v", activity)
	}
}

func TestTooManyRequestsRetriesTheSameRequest(t *testing.T) {
	var calls atomic.Int32
	var always atomic.Bool
	client, waits := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "10")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset-In", "3")
		if calls.Add(1) == 1 || always.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"a":{"tag":{"recording":[{"tag":"house","count":2}]}}}`))
	})
	found, err := client.Recordings(context.Background(), []string{"a"}, nil)
	if err != nil || calls.Load() != 2 || len(found["a"].Recording) != 1 || len(*waits) != 1 || (*waits)[0] < 2*time.Second {
		t.Fatalf("found %v err %v calls %d waits %v", found, err, calls.Load(), *waits)
	}

	// Persistent 429s give up for now instead of hammering the service.
	always.Store(true)
	if _, err := client.Recordings(context.Background(), []string{"a"}, nil); !errors.Is(err, ErrCoolingDown) {
		t.Fatalf("persistent 429: %v", err)
	}
}

func TestErrorsNeverContainTheToken(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable, http.StatusBadRequest} {
		client, _ := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"user-token"}`))
		})
		_, err := client.Recordings(context.Background(), []string{"a"}, nil)
		if err == nil || strings.Contains(err.Error(), "user-token") {
			t.Fatalf("HTTP %d: %v", status, err)
		}
		if status == http.StatusUnauthorized && !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("401: %v", err)
		}
		if status != http.StatusBadRequest && client.CoolingUntil().IsZero() {
			t.Fatalf("HTTP %d should cool down", status)
		}
	}
}

func TestSearchUsesTheSingleLookup(t *testing.T) {
	client, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || q.Get("artist_name") != "RY X" || q.Get("recording_name") != "Oceans" || q.Get("release_name") != "Oceans" ||
			r.Header.Get("Authorization") != "Token user-token" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		if q.Get("release_name") == "Oceans" && q.Get("artist_name") == "RY X" {
			_, _ = w.Write([]byte(`{"recording_mbid":"r","recording_name":"Oceans","artist_credit_name":"RY X & Ólafur Arnalds"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	match, err := client.Search(context.Background(), Query{Artist: "RY X", Title: "Oceans", Album: "Oceans"}, nil)
	if err != nil || match == nil || match.RecordingMBID != "r" || Judge(Query{Artist: "RY X", Title: "Oceans"}, match) != Accepted {
		t.Fatalf("match %+v err %v", match, err)
	}
}
