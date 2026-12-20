package jukebox

import (
	"context"
	"net/http"
	osexec "os/exec"
	"time"
)

type spotifyRecovery struct {
	status  func() int
	restart func() error
}

// The local API explicitly answers 204 for no session. Never infer logout
// from a busy player, a network error or a slow track.
func (s *spotifyObserver) sessionStatus() int {
	resp, err := s.client.Get(s.origin + "/status")
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func restartSpotify() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return osexec.CommandContext(ctx, "/usr/bin/sudo", "-n", "/bin/systemctl", "--no-block", "restart", "go-librespot-daemon.service").Run()
}

// The dispatch and its queued journal event can report the same failure.
func (e *Playback) missingSpotifySession() error {
	current := e.current()
	if Bool(current, "spotify_recovering") {
		return nil
	}
	if Bool(current, "spotify_session_retried") {
		return e.spotifyUnavailable()
	}
	issue := Obj(e.state, "providerIssue")
	if Str(issue, "service") == "spotify" {
		issue = nil
	}
	e.Save("current", With(current, "spotify_recovering", true, "retry_at", e.s.Wall()+1, "spotify_startup_timeout", nil),
		"mode", "starting", "message", "Reconnecting Spotify to retry the same track…", "error", "", "providerIssue", issue)
	return nil
}

func (e *Playback) spotifyUnavailable() error {
	const reason = "Spotify still has no active session. Check the Spotify plugin in Volumio and re-authorize if needed."
	e.Save("providerIssue", M{"service": "spotify", "message": reason})
	return e.retryStartup(reason)
}

// CheckRetry has rechecked ownership, source availability and live playback.
// Use its timer instead of sleeping under the playback lock. Volumio needs
// time to reopen the daemon websocket and initialise its controls.
func (e *Playback) checkSpotifySession() error {
	current := e.current()
	now := e.s.Wall()
	if r := e.spotifyRecovery; r != nil {
		code := r.status()
		until := Num(current, "spotify_wait_until")
		if until == 0 && code == http.StatusNoContent && now >= Num(e.state, "spotify_restart_after") {
			e.Save("spotify_restart_after", now+300)
			if err := r.restart(); err != nil {
				e.logf("spotify_session_restart failed: %v", err)
			} else {
				e.logf("spotify_session_restart request=%v", current["id"])
				e.Save("current", With(current, "retry_at", now+12, "spotify_wait_until", now+24))
				return nil
			}
		}
		if code != http.StatusOK && now < until {
			e.Save("current", With(current, "retry_at", now+2))
			return nil
		}
	}
	e.logf("spotify_session_retry request=%v", current["id"])
	return e.startReserved(With(current, "spotify_recovering", nil, "spotify_wait_until", nil, "retry_at", nil,
		"retry_reason", nil, "spotify_session_retried", true, "startup_retried", true))
}
