package jukebox

import "testing"

func TestProviderIssueSurvivesRetryAndClearsOnProviderRecovery(t *testing.T) {
	h := newHarness(t)
	engine := h.server.Engine
	track := M{"uri": "spotify:track:example", "title": "Spotify test track", "service": "spop"}
	current := M{"id": 0, "track": track, "observed": false}
	engine.Save("enabled", true, "current", current)
	const message = "Spotify is disconnected."
	if err := engine.retryProviderStartup(message); err != nil {
		t.Fatal(err)
	}
	engine.Save("error", "") // The retry clears the transient status line.
	queue, err := h.server.GetQueue()
	if err != nil {
		t.Fatal(err)
	}
	issue := Obj(Obj(queue, "playback"), "providerIssue")
	if Str(issue, "message") != message || Str(issue, "service") != "spotify" {
		t.Fatalf("provider issue = %v", issue)
	}

	tidal := M{"uri": "tidal://song/1", "title": "Tidal test track", "service": "tidal"}
	engine.Save("current", With(current, "track", tidal))
	if err := engine.observe(With(tidal, "status", "play")); err != nil {
		t.Fatal(err)
	}
	if Obj(engine.Snapshot(), "providerIssue") == nil {
		t.Fatal("another provider's playback cleared the error")
	}

	engine.Save("current", current)
	if err := engine.observe(With(track, "status", "play")); err != nil {
		t.Fatal(err)
	}
	if Obj(engine.Snapshot(), "providerIssue") != nil {
		t.Fatal("provider recovery left the error active")
	}
}
