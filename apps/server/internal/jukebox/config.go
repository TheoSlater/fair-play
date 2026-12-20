package jukebox

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/listenbrainz"
	"github.com/nexdynamic/fair-play/internal/providers/tidal"
)

// Services are the Volumio services Fair Play knows, by Volumio service key.
// The custom catalogue's name comes from its settings (Server.ServiceName).
var Services = map[string]string{
	"tidal": "Tidal", "soundcloud": "SoundCloud", "ytmusic": "YouTube Music",
	"spop": "Spotify", "spotify": "Spotify",
}

// SearchPlugins maps a Fair Play source to the Volumio plugin that searches it.
var SearchPlugins = map[string]string{"spotify": "spop", "tidal": "tidal", "ytmusic": "ytmusic", "soundcloud": "soundcloud"}

// Config is everything read from the environment, so tests can build their own.
type Config struct {
	Root    string // the checkout or service working directory
	DataDir string // PocketBase data directory
	// Volumio is the REST base URL, no trailing slash. Empty uses the
	// player.volumioUrl setting (VOLUMIO_URL sets and locks it).
	Volumio string
	// SocketURL is Volumio's Socket.IO address; empty is player.volumioSocketUrl, then Volumio.
	SocketURL    string
	Transports   []string
	Host         string
	Port         int
	ReadOnly     bool
	PublicOrigin string
	// PublicOrigins are every origin the page is served from
	// (JUKEBOX_PUBLIC_ORIGIN, comma-separated); PublicOrigin is the first.
	PublicOrigins []string
	StaticRoot    string
	// DisabledServices are switched off by the deployment
	// (JUKEBOX_DISABLED_SERVICES), whatever the services.<id>.enabled settings say.
	DisabledServices map[string]bool
	// TrustedProxies are the reverse proxies whose X-Forwarded-Proto and
	// X-Forwarded-Host are believed (JUKEBOX_TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
	ArtExtraHosts  map[string]bool
	SpotifyDaemon  string
	SpotifyConfig  string
	Journal        bool
	Google         GoogleConfig
	Discogs        discogs.Config
	LastFM         LastFMConfig
	ListenBrainz   listenbrainz.Config
	Tidal          TidalConfig
	ReccoBeats     ReccoBeatsConfig
	// Now is the wall clock (tests move it).
	Now func() time.Time
	// Getenv reads the environment's enforced settings (FAIRPLAY_*); nil is os.LookupEnv.
	Getenv func(string) (string, bool)
}

// GoogleConfig turns on Google Workspace sign-in through PocketBase's OAuth2.
type GoogleConfig struct {
	ClientID, ClientSecret, Domain string
	// Overrides for the dev/test stand-in; empty means Google's own endpoints.
	AuthURL, TokenURL, UserInfoURL string
}

// Enabled reports whether sign-in is configured.
func (g GoogleConfig) Enabled() bool { return g.ClientID != "" && g.ClientSecret != "" }

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func set(csv string) map[string]bool {
	out := map[string]bool{}
	for _, part := range strings.Split(csv, ",") {
		if p := strings.ToLower(strings.TrimSpace(part)); p != "" {
			out[p] = true
		}
	}
	return out
}

// ConfigFromEnv loads the server configuration from the environment.
func ConfigFromEnv(root string) (Config, error) {
	data := filepath.Join(root, "data")
	cfg := Config{
		Root:             root,
		DataDir:          env("JUKEBOX_DATA", filepath.Join(data, "pb_data")),
		Volumio:          strings.TrimRight(os.Getenv("VOLUMIO_URL"), "/"),
		Host:             env("JUKEBOX_HOST", "127.0.0.1"),
		ReadOnly:         os.Getenv("JUKEBOX_READ_ONLY") == "1",
		PublicOrigins:    publicOrigins(os.Getenv("JUKEBOX_PUBLIC_ORIGIN")),
		DisabledServices: set(os.Getenv("JUKEBOX_DISABLED_SERVICES")),
		ArtExtraHosts:    set(os.Getenv("JUKEBOX_ART_HOSTS")),
		SpotifyDaemon:    env("SPOTIFY_DAEMON_URL", "http://127.0.0.1:9879"),
		SpotifyConfig:    env("SPOTIFY_DAEMON_CONFIG", "/data/go-librespot/config.yml"),
		Google: GoogleConfig{
			ClientID: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")), ClientSecret: strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
			Domain:  strings.ToLower(strings.TrimSpace(os.Getenv("GOOGLE_WORKSPACE_DOMAIN"))),
			AuthURL: os.Getenv("GOOGLE_AUTH_URL"), TokenURL: os.Getenv("GOOGLE_TOKEN_URL"), UserInfoURL: os.Getenv("GOOGLE_USERINFO_URL"),
		},
		Discogs: discogs.Config{Token: strings.TrimSpace(os.Getenv("DISCOGS_TOKEN")),
			Contact: strings.TrimSpace(os.Getenv("DISCOGS_CONTACT")), Gap: 1100 * time.Millisecond},
		LastFM: LastFMConfig{APIKey: strings.TrimSpace(os.Getenv("LASTFM_API_KEY")), URL: os.Getenv("LASTFM_API_URL")},
		// The token stays server-side: it is sent only to ListenBrainz and never logged.
		ListenBrainz: listenbrainz.Config{Token: strings.TrimSpace(os.Getenv("LISTENBRAINZ_TOKEN")),
			Contact: strings.TrimSpace(os.Getenv("LISTENBRAINZ_CONTACT")), Origin: os.Getenv("LISTENBRAINZ_URL"),
			Gap: 1100 * time.Millisecond},
		// Client credentials stay server-side and are never logged or sent to browsers.
		Tidal: TidalConfig{Config: tidal.Config{ClientID: strings.TrimSpace(os.Getenv("TIDAL_CLIENT_ID")),
			ClientSecret: strings.TrimSpace(os.Getenv("TIDAL_CLIENT_SECRET")), Country: strings.TrimSpace(os.Getenv("TIDAL_COUNTRY")),
			Origin: os.Getenv("TIDAL_API_URL"), AuthURL: os.Getenv("TIDAL_AUTH_URL")}, Scope: tidalScope(os.Getenv("TIDAL_ENRICH_SCOPE"))},
		ReccoBeats: reccoBeatsConfig(),
		Now:        time.Now,
	}
	if len(cfg.PublicOrigins) > 0 {
		cfg.PublicOrigin = cfg.PublicOrigins[0]
	}
	cfg.SocketURL = strings.TrimRight(os.Getenv("VOLUMIO_SOCKET_URL"), "/")
	cfg.Transports = strings.Split(env("VOLUMIO_SOCKET_TRANSPORT", "websocket"), ",")
	if _, err := fmt.Sscanf(env("JUKEBOX_PORT", "8787"), "%d", &cfg.Port); err != nil {
		return cfg, fmt.Errorf("JUKEBOX_PORT: %w", err)
	}
	_, systemd := os.Stat("/run/systemd/system")
	journal := "0"
	if systemd == nil {
		journal = "1"
	}
	cfg.Journal = env("JUKEBOX_VOLUMIO_JOURNAL", journal) == "1"
	cfg.StaticRoot = env("JUKEBOX_STATIC", filepath.Join(root, "apps", "web", "dist"))
	var err error
	if cfg.TrustedProxies, err = parseTrustedProxies(os.Getenv("JUKEBOX_TRUSTED_PROXIES")); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// publicOrigins parses a comma-separated list of page origins.
func publicOrigins(csv string) []string {
	var out []string
	for _, part := range strings.Split(csv, ",") {
		if origin := strings.TrimRight(strings.TrimSpace(part), "/"); origin != "" {
			out = append(out, origin)
		}
	}
	return out
}

// LegacySourceOwners reads a source-owners.json that older versions used to
// name music-account owners: source -> display name. A missing file is
// none. Only the migration to accounts by person id reads it.
func LegacySourceOwners(path string) (map[string]string, error) {
	owners := map[string]string{}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return owners, nil
	} else if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("source-owners.json must map source keys to owner names (use spotify, not spop)")
	}
	for source, owner := range parsed {
		name, ok := owner.(string)
		if _, known := streamService(source); !known || !ok || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("source-owners.json must map source keys to owner names (use spotify, not spop)")
		}
		owners[source] = name
	}
	return owners, nil
}

// ArtHostPatterns are the image CDNs Volumio's streaming plugins return.
var ArtHostPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^resources\.tidal\.com$`),
	regexp.MustCompile(`^i\d\.sndcdn\.com$`),
	regexp.MustCompile(`^lh\d\.googleusercontent\.com$`),
	regexp.MustCompile(`^yt\d\.(?:ggpht|googleusercontent)\.com$`),
	regexp.MustCompile(`^i\d?\.ytimg\.com$`),
	regexp.MustCompile(`^(?:i|mosaic|t)\.scdn\.co$`),
	regexp.MustCompile(`^image-cdn-[a-z]{2}\.spotifycdn\.com$`),
}
