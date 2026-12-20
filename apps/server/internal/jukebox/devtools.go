package jukebox

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/devtrace"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Developer tools: the live event stream and the figures behind the
// developer console. Both are read-only and need a person signed in to the
// jukebox; the stream runs only while a console is open.

// devWatchers caps how many consoles can stream at once.
const devWatchers = 6

// traceRequests records every API request: who, what, how long, and its
// status. It ties the work a request causes (searches, calls out) to it.
func (s *Server) traceRequests(e *core.RequestEvent) error {
	path := e.Request.URL.Path
	if !strings.HasPrefix(path, "/api/") || path == "/api/events" || path == "/api/realtime" || strings.HasPrefix(path, "/api/dev/") {
		return e.Next()
	}
	key := devtrace.BrowserKey(e.Request)
	person := firstName(e.Auth)
	if person != "" {
		devtrace.Default.SeeBrowser(key, person)
	} else {
		person = devtrace.Default.BrowserName(key) // artwork and other requests sent without credentials
	}
	origin := devtrace.Origin{Trace: devtrace.NewTrace(), Person: person}
	e.Request = e.Request.WithContext(devtrace.With(e.Request.Context(), origin))
	if e.Request.Method != http.MethodGet {
		// What a change causes without a context (saving, publishing, Volumio's answer) joins its trace.
		defer devtrace.Default.Enter(origin)()
	}
	label := e.Request.Method + " " + path
	kind := requestKind(path)
	if q := e.Request.URL.Query().Get("q"); q != "" && kind == devtrace.KindSearch {
		label += " “" + q + "”"
	}
	span := devtrace.Default.Begin(devtrace.Event{Kind: kind, From: "browsers", To: "api", Label: label, Trace: origin.Trace, Person: origin.Person})
	start := time.Now()
	err := e.Next()
	elapsed := time.Since(start)
	status := e.Status()
	if status == 0 && err != nil {
		status = http.StatusInternalServerError
		var apiErr *PlayerError
		if errors.As(err, &apiErr) && apiErr.Status > 0 {
			status = apiErr.Status
		}
	}
	devtrace.Default.Request(elapsed, status >= 500)
	if status >= 500 {
		kind = devtrace.KindError
	}
	if status > 0 {
		label = fmt.Sprintf("%d %s", status, label)
	}
	devtrace.Default.Emit(devtrace.Event{Kind: kind, From: "browsers", To: "api", Label: label, Trace: origin.Trace, Person: origin.Person,
		Ms: devtrace.Ms(elapsed), Span: span, Phase: "end", Detail: map[string]any{"method": e.Request.Method, "path": path, "status": status}})
	return err
}

func requestKind(path string) string {
	switch {
	case strings.HasPrefix(path, "/api/search"), strings.HasPrefix(path, "/api/browse"):
		return devtrace.KindSearch
	case strings.HasPrefix(path, "/api/player"), strings.HasPrefix(path, "/api/queue"), strings.HasPrefix(path, "/api/request"), strings.HasPrefix(path, "/api/volume"), strings.HasPrefix(path, "/api/vibes"):
		return devtrace.KindPlayback
	}
	return devtrace.KindData
}

func firstName(person *core.Record) string {
	if person == nil || person.Collection().Name != People {
		return ""
	}
	name, _, _ := strings.Cut(strings.TrimSpace(person.GetString("name")), " ")
	return name
}

// developer returns the person asking, who must have joined the jukebox.
func developer(e *core.RequestEvent) error {
	if e.Auth == nil || e.Auth.Collection().Name != People {
		return playerErr("Join the jukebox to use the developer tools.", 403, "developer_sign_in")
	}
	return nil
}

// devEvents streams the trace as server-sent events: the recent backlog
// first, then each event as it happens, until the console closes.
func (s *Server) devEvents(e *core.RequestEvent) error {
	if err := developer(e); err != nil {
		return s.replyError(e, err, "")
	}
	if devtrace.Default.Watchers() >= devWatchers {
		return reply(e, http.StatusTooManyRequests, M{"error": "Too many developer consoles are open.", "code": "busy"})
	}
	w := e.Response
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	events, stop := devtrace.Default.Subscribe()
	defer stop()
	// The console closes when its access goes (a role, a suspension, revoked sessions).
	ctx, cancel := s.whileAllowed(e, access.Need(access.DiagnosticsRead), nil)
	defer cancel()
	send := func(name string, data any) bool {
		raw, _ := json.Marshal(data)
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, raw); err != nil {
			return false
		}
		return http.NewResponseController(w).Flush() == nil
	}
	if !send("backlog", devtrace.Default.Recent(300)) {
		return nil
	}
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-beat.C:
			if _, err := fmt.Fprint(w, ": beat\n\n"); err != nil || http.NewResponseController(w).Flush() != nil {
				return nil
			}
		case ev := <-events:
			if !send("trace", ev) {
				return nil
			}
		}
	}
}

type matchingSource struct {
	Source  string `json:"source"`
	Total   int    `db:"total" json:"total"`
	Matched int    `db:"matched" json:"matched"`
	Missed  int    `db:"missed" json:"missed"`
	On      bool   `json:"on"`
}

// devStats is everything the console's overview needs, read now.
func (s *Server) devStats(e *core.RequestEvent) (any, error) {
	if err := developer(e); err != nil {
		return nil, err
	}
	enabled := map[string]bool{}
	for _, source := range s.EnabledSources(nil) {
		enabled[source] = true
	}
	matching := []matchingSource{}
	for _, source := range []string{"spotify", "tidal", "ytmusic", "soundcloud"} {
		if _, ok := SearchPlugins[source]; !ok {
			continue
		}
		services := []string{source, source}
		if source == "spotify" {
			services = []string{"spop", "spotify"}
		}
		row := matchingSource{Source: source, On: enabled[source]}
		err := s.db().NewQuery(`SELECT count(*) AS total,
			count(*) FILTER (WHERE l.matched = 1) AS matched,
			count(*) FILTER (WHERE l.matched = 0) AS missed
			FROM library_tracks t LEFT JOIN track_links l ON l.trackKey = t.trackKey AND l.service = {:target}
			WHERE t.removed = 0 AND json_extract(t.track, '$.service') NOT IN ({:a}, {:b}, 'merge-conflict')`).
			Bind(dbx.Params{"target": source, "a": services[0], "b": services[1]}).One(&row)
		if err != nil {
			return nil, fmt.Errorf("read matching: %w", err)
		}
		matching = append(matching, row)
	}
	state := s.Engine.Snapshot()
	current := Obj(state, "current")
	volumio := M{"connected": s.Engine.Connected()}
	if s.Live != nil {
		if received := s.Live.Received(); received > 0 {
			volumio["lastUpdate"] = s.Mono() - received
		}
	}
	browsers := 0
	if stream, ok := s.Stream.(interface{ Clients() int }); ok {
		browsers = stream.Clients()
	}
	viewers := []string{}
	if stream, ok := s.Stream.(interface{ Viewers() []*http.Request }); ok {
		for _, r := range stream.Viewers() {
			viewers = append(viewers, devtrace.Default.BrowserName(devtrace.BrowserKey(r)))
		}
		sort.Strings(viewers)
	}
	live := M{}
	if stream, ok := s.Stream.(interface {
		Read(int, time.Duration) (int, map[string]any, time.Time)
	}); ok {
		_, snapshot, _ := stream.Read(-1, 0)
		// Only the fields the viewer's own live stream would carry.
		view := s.liveView(s.Actor(e).Grants)
		for k, v := range snapshot {
			if view[k] {
				live[k] = devtrace.Summary(v)
			}
		}
	}
	system := devtrace.ReadSystem(s.App.DataDir())
	if !s.Actor(e).Grants.Has(access.SettingsRead) {
		system.DiskPath = "" // the server's file layout is for administrators
	}
	return M{
		"serverTime":  s.Wall(),
		"system":      system,
		"traffic":     devtrace.Default.Traffic(),
		"slots":       M{"total": searchSlots, "holders": devtrace.Default.Holders()},
		"searches":    devtrace.Default.Searches(),
		"transitions": devtrace.Default.Transitions(),
		"matching":    matching,
		"profiles":    s.profileStatus(),
		"features":    s.featureStatus(),
		"browsers":    browsers,
		"viewers":     viewers,
		"live":        live,
		"volumio":     volumio,
		"engine": M{
			"mode": Str(state, "mode"), "phase": Str(state, "phase"),
			"title": Str(Obj(current, "track"), "title"), "artist": Str(Obj(current, "track"), "artist"), "requester": Str(current, "name"),
			"service": Str(Obj(current, "track"), "service"), "error": Str(state, "error"),
		},
	}, nil
}

// machineState names the playback state the console's diagram draws.
func machineState(state M) string {
	mode := Str(state, "mode")
	if mode == "" {
		mode = "off"
	}
	return mode
}

// tracePlayback reports a change of playback state, with the phase that
// explains it when that isn't the state's usual one.
func tracePlayback(before, after M) {
	from, to := machineState(before), machineState(after)
	phase := Str(after, "phase")
	if from != to {
		reason := ""
		if phase != modePhases[to] {
			reason = phase
		}
		devtrace.Default.Transition(from, to, reason)
		return
	}
	if was := Str(before, "phase"); was != phase && phase != "" {
		devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindPlayback, From: "engine", To: "engine", Label: to + ": " + strings.ReplaceAll(phase, "_", " "),
			Detail: M{"state": to, "from": was, "phase": phase}})
	}
}

func countResults(data M) int {
	n := 0
	for _, l := range List(Obj(data, "navigation"), "lists") {
		if list, ok := l.(M); ok {
			n += len(List(list, "items"))
		}
	}
	return n
}
