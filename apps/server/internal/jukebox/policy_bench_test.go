package jukebox

import (
	"fmt"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Benchmarks for the paths the playback policy touches. Run against main with
// the same file to compare (docs/generalisation/playback.md has the numbers).

func benchQueue() ([]Request, map[string]int) {
	var requests []Request
	for i := range 300 {
		requests = append(requests, Request{ID: int64(i + 1), Person: fmt.Sprintf("p%d", i%25), Slot: float64(i + 1)})
	}
	turns := map[string]int{}
	for i := range 20 {
		turns[fmt.Sprintf("p%d", i)] = i + 1
	}
	return requests, turns
}

func BenchmarkSchedule(b *testing.B) {
	requests, turns := benchQueue()
	b.ReportAllocs()
	for b.Loop() {
		Schedule(requests, turns)
	}
}

// benchHarness is a harness for benchmarks (no *testing.T).
func benchHarness(b *testing.B) *Server {
	cfg := Config{Root: b.TempDir(), DataDir: b.TempDir(), Volumio: "http://127.0.0.1:1", StaticRoot: b.TempDir(),
		ArtExtraHosts: map[string]bool{}, DisabledServices: map[string]bool{},
		Now: func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }}
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: cfg.DataDir})
	if err := app.Bootstrap(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.ResetBootstrapState() })
	if err := Prepare(app, cfg.Google); err != nil {
		b.Fatal(err)
	}
	s, err := New(cfg, app)
	if err != nil {
		b.Fatal(err)
	}
	return s
}

func benchPeople(b *testing.B, s *Server, n int) []string {
	people, err := s.App.FindCollectionByNameOrId(People)
	if err != nil {
		b.Fatal(err)
	}
	ids := make([]string, n)
	for i := range ids {
		record := core.NewRecord(people)
		record.Set("name", fmt.Sprintf("Person %d", i))
		record.Set("guest", true)
		record.SetEmail(fmt.Sprintf("p%d@example.com", i))
		record.SetPassword("benchmark-password")
		record.Set("created", types.NowDateTime())
		if err := s.App.Save(record); err != nil {
			b.Fatal(err)
		}
		ids[i] = record.Id
	}
	return ids
}

// BenchmarkAddRequest is one request into a queue of 100 waiting.
func BenchmarkAddRequest(b *testing.B) {
	s := benchHarness(b)
	people := benchPeople(b, s, 10)
	for i := range 100 {
		if err := s.addRequests(people[i%10], []M{pick(i)}, false); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if err := s.addRequests(people[i%10], []M{pick(1000 + i)}, false); err != nil {
			b.Fatal(err)
		}
		i++
	}
}

// BenchmarkWaiting is the fair queue of 200 requests, read from the database.
func BenchmarkWaiting(b *testing.B) {
	s := benchHarness(b)
	people := benchPeople(b, s, 20)
	for i := range 200 {
		if err := s.addRequests(people[i%20], []M{pick(i)}, false); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := s.waiting(); err != nil {
			b.Fatal(err)
		}
	}
}
