package devmock

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Dev is every mock the development runner needs (dev/run.py), on loopback.
type Dev struct {
	Volumio, Spotify, Google *Server
	Socket                   *SocketMock
}

// StartDev starts the mocks as dev/run.py does: Volumio REST on mockPort,
// Socket.IO on socketPort, go-librespot on spotifyPort, Google on googlePort
// (pass 0 for each to use mockPort+100/+200/+300), and loads
// "Saltwater Hours" playing.
func StartDev(mockPort, socketPort, spotifyPort, googlePort int) (*Dev, error) {
	if socketPort == 0 {
		socketPort = mockPort + 100
	}
	if spotifyPort == 0 {
		spotifyPort = mockPort + 200
	}
	if googlePort == 0 {
		googlePort = mockPort + 300
	}
	addr := func(port int) string { return "127.0.0.1:" + strconv.Itoa(port) }
	d := &Dev{}
	var err error
	if d.Spotify, err = StartSpotify(addr(spotifyPort)); err != nil {
		return nil, fmt.Errorf("mock spotify: %w", err)
	}
	// The Google mock's server also answers as Last.fm under /lastfm/ and as
	// ListenBrainz under /listenbrainz/.
	google, lastfm, listenbrainz := GoogleHandler(), LastFMHandler(), &ListenBrainz{}
	if d.Google, err = serve(addr(googlePort), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/lastfm/") {
			lastfm.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/listenbrainz/") {
			listenbrainz.ServeHTTP(w, r)
			return
		}
		google.ServeHTTP(w, r)
	})); err != nil {
		d.Close()
		return nil, fmt.Errorf("mock google: %w", err)
	}
	if d.Socket, err = StartSocket(addr(socketPort)); err != nil {
		d.Close()
		return nil, fmt.Errorf("mock socket: %w", err)
	}
	if d.Volumio, err = StartVolumio(addr(mockPort)); err != nil {
		d.Close()
		return nil, fmt.Errorf("mock volumio: %w", err)
	}
	SetTrack(MustTrack("tidal://song/1001"))
	return d, nil
}

// Env is the environment dev/run.py gave the app for these mocks (minus
// JUKEBOX_*, the database and the Spotify daemon config file).
func (d *Dev) Env() map[string]string {
	return map[string]string{
		"VOLUMIO_URL":              d.Volumio.URL,
		"VOLUMIO_SOCKET_URL":       d.Socket.URL,
		"VOLUMIO_SOCKET_TRANSPORT": "polling",
		"SPOTIFY_DAEMON_URL":       d.Spotify.URL,
		"JUKEBOX_VOLUMIO_JOURNAL":  "0",
		"GOOGLE_CLIENT_ID":         "dev-client",
		"GOOGLE_CLIENT_SECRET":     "dev-secret",
		"GOOGLE_WORKSPACE_DOMAIN":  "example.com",
		"MERGE_CONFLICT_ORIGIN":    MergeConflictOrigin(),
		"GOOGLE_AUTH_URL":          d.Google.URL + "/auth",
		"GOOGLE_TOKEN_URL":         d.Google.URL + "/token",
		"GOOGLE_USERINFO_URL":      d.Google.URL + "/userinfo",
		// Genres come from ListenBrainz, as in the office. Set LASTFM_API_KEY=dev-lastfm
		// and LASTFM_API_URL=<google>/lastfm/2.0/ to try Last.fm instead.
		"LISTENBRAINZ_URL":   d.Google.URL + "/listenbrainz",
		"LISTENBRAINZ_TOKEN": "dev-listenbrainz",
	}
}

// Close stops every mock that started.
func (d *Dev) Close() {
	for _, s := range []*Server{d.Volumio, d.Spotify, d.Google} {
		if s != nil {
			_ = s.Close()
		}
	}
	if d.Socket != nil {
		_ = d.Socket.Close()
	}
}
