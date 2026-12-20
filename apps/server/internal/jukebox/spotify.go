package jukebox

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/nexdynamic/fair-play/internal/volumio"
)

const spotifyResponseLimit = 131072

var (
	spotifyTrack    = regexp.MustCompile(`^spotify:track:[A-Za-z0-9]{22}$`)
	spotifyAutoplay = regexp.MustCompile(`(?m)^\s*disable_autoplay:\s*(true|false)\s*(?:#.*)?$`)
)

type spotifyObserver struct {
	origin, events, config string
	client                 *http.Client

	mu              sync.Mutex
	changed         chan struct{}
	cancel          context.CancelFunc
	done            chan struct{}
	connected       bool
	publish         func(M)
	proof           M
	sequence, epoch int
	statusRevision  int
	statusReceived  float64
	latestStatus    M
}

func newSpotify(origin, config string) (*spotifyObserver, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		return nil, spotifyError("The Spotify daemon must be a configured loopback origin.")
	}
	origin = strings.TrimRight(origin, "/")
	return &spotifyObserver{
		origin: origin, events: "ws:" + strings.TrimPrefix(origin, "http:") + "/events", config: config,
		client:  &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		changed: make(chan struct{}),
	}, nil
}

func spotifyError(message string) error {
	return &KindError{Kind: ErrSpotifyUnavailable, Msg: message}
}

func (s *spotifyObserver) enabled() (bool, error) {
	f, err := os.Open(s.config)
	if err != nil {
		return false, spotifyError("Spotify autoplay configuration is unavailable. No daemon settings were changed.")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 32769))
	if err != nil {
		return false, spotifyError("Spotify autoplay configuration is unavailable. No daemon settings were changed.")
	}
	if len(raw) > 32768 {
		return false, spotifyError("Spotify configuration exceeds the read limit.")
	}
	matches := spotifyAutoplay.FindAllSubmatch(raw, -1)
	if len(matches) != 1 {
		return false, spotifyError("Spotify autoplay configuration could not be verified.")
	}
	return string(matches[0][1]) == "false", nil
}

func (s *spotifyObserver) status() (M, error) {
	unavailable := spotifyError("The Spotify daemon has no readable active session. Fair Play did not start or restart it.")
	resp, err := s.client.Get(s.origin + "/status")
	if err != nil {
		return nil, unavailable
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, spotifyResponseLimit+1))
	var status M
	if err != nil || resp.StatusCode != http.StatusOK || len(raw) > spotifyResponseLimit || json.Unmarshal(raw, &status) != nil || status == nil {
		return nil, unavailable
	}
	return status, nil
}

func (s *spotifyObserver) Prepare(seed M, publish func(M)) (M, error) {
	enabled, err := s.enabled()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, spotifyError("Spotify native autoplay is disabled in Volumio. Enable it in Spotify settings during a maintenance window; Fair Play will not restart the daemon.")
	}
	status, err := s.status()
	if err != nil {
		return nil, err
	}
	if Str(status, "play_origin") != "go-librespot" || Str(Obj(status, "track"), "uri") != Str(seed, "uri") || status["stopped"] == true {
		return nil, spotifyError("Spotify playback is not owned by the current Fair Play request.")
	}
	if err := s.Start(publish); err != nil {
		return nil, err
	}
	latest, err := s.status()
	if err == nil {
		uri := Str(Obj(latest, "track"), "uri")
		if uri != Str(seed, "uri") {
			s.mu.Lock()
			confirmed := s.matches(uri)
			s.mu.Unlock()
			if !confirmed {
				err = spotifyError("Spotify changed tracks before native radio ownership could be established.")
			}
		}
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return M{"kind": "spotify-native", "status": "armed", "service": seed["service"], "seed": seed,
		"current": nil, "tracks": []any{}, "changed": false, "baseline": []any{}, "observerEpoch": s.Epoch(),
		"message": "Spotify manages upcoming recommendations internally; only confirmed radio playback is exposed."}, nil
}

func (s *spotifyObserver) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *spotifyObserver) accept(raw []byte) {
	var event M
	if len(raw) > spotifyResponseLimit || json.Unmarshal(raw, &event) != nil {
		return
	}
	kind, data := Str(event, "type"), Obj(event, "data")
	if Truthy(event["data"]) && data == nil {
		return
	}
	switch kind {
	case "inactive":
		data = nil
	case "stopped":
		data = M{"play_origin": data["play_origin"]}
	case "playing", "paused":
		for _, key := range []string{"uri", "context_uri", "play_origin"} {
			if _, ok := data[key].(string); !ok {
				return
			}
		}
	default:
		return
	}

	s.mu.Lock()
	if !s.connected {
		s.mu.Unlock()
		return
	}
	s.statusReceived = 0
	s.sequence++
	proof := M{"type": kind, "uri": data["uri"], "context": data["context_uri"], "origin": data["play_origin"], "resume": data["resume"] == true,
		"received": volumio.Monotonic(), "epoch": s.epoch, "sequence": s.sequence}
	s.proof = proof
	publish := s.publish
	s.notify()
	s.mu.Unlock()
	if publish != nil {
		publish(Clone(proof))
	}
}

func (s *spotifyObserver) matches(uri string) bool {
	p := s.proof
	return s.connected && Str(p, "uri") == uri && Str(p, "origin") == "go-librespot" &&
		strings.HasPrefix(Str(p, "context"), "spotify:station:") && volumio.Monotonic()-Num(p, "received") <= 10 &&
		in(Str(p, "type"), "playing", "paused") && spotifyTrack.MatchString(uri)
}

// wait also wakes on shutdown. Predicates run under the observer lock.
func (s *spotifyObserver) wait(timeout time.Duration, predicate func() bool) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		s.mu.Lock()
		ready, open, changed := predicate(), s.cancel != nil, s.changed
		s.mu.Unlock()
		if ready || !open {
			return ready
		}
		select {
		case <-changed:
		case <-timer.C:
			return false
		}
	}
}

func (s *spotifyObserver) Confirms(uri string) bool {
	return s.wait(time.Second, func() bool { return s.matches(uri) })
}

func (s *spotifyObserver) AtBoundary(uri string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Str(s.proof, "uri") == uri && Str(s.proof, "type") == "playing" && !Bool(s.proof, "resume")
}

func (s *spotifyObserver) PlaybackState(raw M, owned string) (M, error) {
	if Bool(raw, "volatile") || !in(Str(raw, "service"), "spop", "spotify") {
		return raw, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	latest, current := Str(Obj(s.latestStatus, "track"), "uri"), Str(s.proof, "uri")
	if s.latestStatus == nil || (current != "" && current != latest) || s.statusReceived == 0 || volumio.Monotonic()-s.statusReceived >= 1 {
		status, err := s.status()
		if err != nil {
			return nil, err
		}
		s.latestStatus, s.statusReceived = status, volumio.Monotonic()
		s.statusRevision++
	}
	value := s.latestStatus
	if Str(value, "play_origin") != "go-librespot" {
		return With(raw, "_spotify_external", true), nil
	}
	track := Obj(value, "track")
	uri := Str(track, "uri")
	if !spotifyTrack.MatchString(uri) || (!s.matches(uri) && uri != owned) {
		return raw, nil
	}
	duration, validDuration := spotifyTiming(track["duration"])
	seek, validSeek := spotifyTiming(track["position"])
	if !validDuration || !validSeek {
		return nil, spotifyError("Spotify returned invalid playback timing.")
	}
	artists := []string{}
	for _, artist := range List(track, "artist_names") {
		if name, ok := artist.(string); ok {
			artists = append(artists, name)
		}
	}
	status := "play"
	if value["stopped"] == true {
		status = "stop"
	} else if value["paused"] == true {
		status = "pause"
	}
	genres := trackGenres(track["genre"], track["genres"])
	if uri == Str(raw, "uri") {
		genres = trackGenres(genres, raw["genre"], raw["genres"])
	}
	return With(raw, "uri", uri, "service", "spop", "title", Str(track, "name"), "artist", strings.Join(artists, ", "),
		"genre", nil, "genres", genres,
		"album", Str(track, "album_name"), "albumart", track["album_cover_url"], "status", status,
		"seek", max(0, seek), "duration", max(0, min(86400, duration/1000)), "_received", s.statusReceived,
		"_spotify_revision", s.statusRevision, "_spotify_epoch", s.epoch), nil
}

func spotifyTiming(value any) (float64, bool) {
	if !Truthy(value) {
		return 0, true
	}
	switch x := value.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	case bool:
		return 1, true
	default:
		return 0, false
	}
}

func (s *spotifyObserver) NextTrack(t Transport) error {
	s.mu.Lock()
	connected, before, sequence := s.connected, Str(s.proof, "uri"), s.sequence
	s.mu.Unlock()
	if !connected {
		return spotifyError("Spotify native events are reconnecting. Try again in a moment.")
	}
	if err := t.Emit("callMethod", M{"endpoint": "music_service/spop", "method": "next", "data": M{}}); err != nil {
		return transportError(err)
	}
	if !s.wait(6*time.Second, func() bool {
		p := s.proof
		return s.connected && s.sequence > sequence && Str(p, "origin") == "go-librespot" &&
			(Str(p, "type") == "stopped" || (Str(p, "uri") != before && strings.HasPrefix(Str(p, "context"), "spotify:station:")))
	}) {
		return spotifyError("Spotify did not confirm skipping its radio track.")
	}
	return nil
}

func (s *spotifyObserver) Start(publish func(M)) error {
	s.mu.Lock()
	s.publish = publish
	if s.cancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel, s.done, s.proof = cancel, make(chan struct{}), nil
		s.epoch++
		go s.run(ctx, s.done)
	}
	s.mu.Unlock()
	if s.wait(2*time.Second, func() bool { return s.connected }) {
		return nil
	}
	s.Close()
	return spotifyError("Spotify native event stream is unavailable. No daemon was restarted.")
}

func (s *spotifyObserver) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	for backoff := time.Second; ctx.Err() == nil; backoff = min(15*time.Second, backoff*2) {
		dial, cancel := context.WithTimeout(ctx, time.Second)
		conn, _, err := websocket.Dial(dial, s.events, &websocket.DialOptions{HTTPClient: s.client})
		cancel()
		if err == nil {
			conn.SetReadLimit(spotifyResponseLimit)
			s.mu.Lock()
			s.connected = ctx.Err() == nil
			s.notify()
			s.mu.Unlock()
			backoff = time.Second
			for ctx.Err() == nil {
				kind, raw, err := conn.Read(ctx)
				if err != nil {
					break
				}
				if kind == websocket.MessageText {
					s.accept(raw)
				}
			}
			_ = conn.CloseNow()
		}
		s.mu.Lock()
		s.connected, s.proof = false, nil
		s.notify()
		s.mu.Unlock()
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (s *spotifyObserver) Close() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	if cancel != nil {
		cancel()
		s.connected = false
		s.notify()
	}
	s.mu.Unlock()
	if done != nil {
		<-done
		s.mu.Lock()
		if s.done == done {
			s.done, s.cancel = nil, nil
			s.notify()
		}
		s.mu.Unlock()
	}
}

func (s *spotifyObserver) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected
}
func (s *spotifyObserver) Epoch() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.epoch
}
func (s *spotifyObserver) StatusRevision() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusRevision
}
