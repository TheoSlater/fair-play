package jukebox

// Deployment portability: where the player is, which features need Fair
// Play on the player's own machine, and reverse proxies.
//
// Volumio's REST and Socket.IO addresses may be local or remote
// (player.volumioUrl, player.volumioSocketUrl, or VOLUMIO_URL and
// VOLUMIO_SOCKET_URL). Three features only work on the Volumio device itself
// and are host capabilities: native Spotify radio (the go-librespot daemon on
// loopback and its config file), the provider-error journal (journalctl) and
// reading local plugin configuration. host.features "auto" turns them on
// when the player is on loopback; a remote or containerised install switches
// them off cleanly, and the rest of Fair Play is unchanged.
//
// The loopback-only rule for the Spotify daemon stays: these capabilities
// only decide whether Fair Play tries, never where it may connect.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	osexec "os/exec"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
)

// HostCapabilities are the features that need Fair Play on the Volumio device.
type HostCapabilities struct {
	// Mode is host.features: auto, on or off.
	Mode string `json:"mode"`
	// Local is whether Fair Play counts as running on the player's machine.
	Local bool `json:"local"`
	// SpotifyRadio: the go-librespot daemon and its config file are reachable.
	SpotifyRadio bool `json:"spotifyRadio"`
	// Journal: journalctl can follow Volumio's provider errors.
	Journal bool `json:"journal"`
	// PluginConfig: local plugin configuration files can be read.
	PluginConfig bool `json:"pluginConfig"`
}

// loopbackURL reports an address on this machine.
func loopbackURL(raw string) bool {
	host := raw
	if i := strings.Index(raw, "://"); i >= 0 {
		host = raw[i+3:]
	}
	host = strings.SplitN(host, "/", 2)[0]
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// readable reports a regular file this process can open.
var readable = func(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	return err == nil && info.Mode().IsRegular()
}

// journalctlFound reports journalctl on the PATH.
var journalctlFound = func() bool {
	_, err := osexec.LookPath("journalctl")
	return err == nil
}

// detectHost works out the host capabilities once, at start.
func (s *Server) detectHost() HostCapabilities {
	mode := "auto"
	if s.Providers != nil {
		mode = s.Providers.String(settings.HostFeatures)
	}
	host := HostCapabilities{Mode: mode}
	switch mode {
	case "on":
		host.Local = true
	case "off":
		host.Local = false
	default:
		host.Local = loopbackURL(s.Cfg.Volumio)
	}
	if !host.Local {
		return host
	}
	host.PluginConfig = readable(s.Cfg.SpotifyConfig)
	host.SpotifyRadio = loopbackURL(s.Cfg.SpotifyDaemon) && host.PluginConfig
	host.Journal = s.Cfg.Journal && journalctlFound()
	return host
}

// noSpotify stands in for the go-librespot observer where the host has none:
// native Spotify radio is simply unavailable, and nothing is contacted.
type noSpotify struct{}

var errNoSpotifyHost = spotifyError("Spotify radio needs Fair Play on the Volumio device.")

func (noSpotify) Prepare(M, func(M)) (M, error)              { return nil, errNoSpotifyHost }
func (noSpotify) Confirms(string) bool                       { return false }
func (noSpotify) AtBoundary(string) bool                     { return false }
func (noSpotify) PlaybackState(state M, _ string) (M, error) { return state, nil }
func (noSpotify) NextTrack(Transport) error                  { return errNoSpotifyHost }
func (noSpotify) Start(func(M)) error                        { return errNoSpotifyHost }
func (noSpotify) Close()                                     {}
func (noSpotify) Connected() bool                            { return false }
func (noSpotify) Epoch() any                                 { return 0 }
func (noSpotify) StatusRevision() int                        { return 0 }

// ---- Reverse proxies ----

// parseTrustedProxies reads JUKEBOX_TRUSTED_PROXIES: addresses or CIDR
// ranges of the reverse proxies whose X-Forwarded-Proto and
// X-Forwarded-Host Fair Play believes. Empty trusts no proxy.
func parseTrustedProxies(csv string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(csv, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(part); err == nil {
			out = append(out, prefix.Masked())
			continue
		}
		ip, err := netip.ParseAddr(part)
		if err != nil {
			return nil, errors.New("JUKEBOX_TRUSTED_PROXIES must list IP addresses or CIDR ranges")
		}
		out = append(out, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
	}
	return out, nil
}

// fromTrustedProxy reports a request whose direct peer is a trusted proxy.
func (s *Server) fromTrustedProxy(r *http.Request) bool {
	if len(s.Cfg.TrustedProxies) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	for _, prefix := range s.Cfg.TrustedProxies {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// requestOrigin is the origin a page was loaded from: the configured public
// origin, else what a trusted proxy says, else the request's own host.
func (s *Server) requestOrigin(e *core.RequestEvent) string {
	// Each configured origin answers for its own host, so OAuth callbacks and
	// links work on whichever one the browser used.
	for _, origin := range s.Cfg.PublicOrigins {
		if u, err := url.Parse(origin); err == nil && strings.EqualFold(u.Host, e.Request.Host) {
			return origin
		}
	}
	if s.Cfg.PublicOrigin != "" {
		return s.Cfg.PublicOrigin
	}
	r := e.Request
	scheme, host := "http", r.Host
	if s.fromTrustedProxy(r) {
		if proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])); proto == "https" || proto == "http" {
			scheme = proto
		}
		if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" && !strings.ContainsAny(forwarded, "/\\@ ") {
			host = forwarded
		}
	}
	return scheme + "://" + host
}

// ---- The playback engine ----

// PlaybackEngine is what Fair Play needs from a player. Volumio is the only
// one; the interface marks the seam where another engine would fit. An
// engine plays URIs its own plugins understand, reports state on a live
// connection (Transport) and answers searches and browsing for its music
// sources. Everything else (the fair queue, accounts, the library,
// matching) is the engine's caller.
type PlaybackEngine interface {
	// Kind names the engine ("volumio").
	Kind() string
	// Endpoints are where it lives, for diagnostics; no credentials.
	Endpoints() EngineEndpoints
	// Sources lists the music services it has installed and active.
	Sources(ctx context.Context) (map[string]bool, error)
	// Live is its live connection, once started.
	Live() Transport
}

// EngineEndpoints are a player's addresses.
type EngineEndpoints struct {
	REST   string `json:"rest"`
	Live   string `json:"live"`
	Remote bool   `json:"remote"`
}

// volumioEngine is the Volumio PlaybackEngine.
type volumioEngine struct{ s *Server }

func (v volumioEngine) Kind() string { return "volumio" }
func (v volumioEngine) Endpoints() EngineEndpoints {
	return EngineEndpoints{REST: v.s.Cfg.Volumio, Live: v.s.Cfg.SocketURL, Remote: !loopbackURL(v.s.Cfg.Volumio)}
}
func (v volumioEngine) Sources(context.Context) (map[string]bool, error) {
	if err := v.s.detectPlugins(); err != nil {
		return nil, err
	}
	v.s.prov.mu.RLock()
	defer v.s.prov.mu.RUnlock()
	out := map[string]bool{}
	for k, on := range v.s.prov.plugins {
		out[k] = on
	}
	return out, nil
}
func (v volumioEngine) Live() Transport { return v.s.Live }

// Player is the playback engine.
func (s *Server) Player() PlaybackEngine { return volumioEngine{s} }

// probeVolumio checks that an address answers like Volumio, for setup. It
// reads only getState, follows no redirect and reports only what it found:
// reachable, and whether the answer looked like Volumio's.
func probeVolumio(ctx context.Context, address string) M {
	base, err := settings.CheckVolumioURL(address)
	if err != nil {
		return M{"ok": false, "error": "Use an address such as http://volumio.local."}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/getState", nil)
	if err != nil {
		return M{"ok": false, "error": "Use an address such as http://volumio.local."}
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return M{"ok": false, "error": "Nothing answered at that address."}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var state M
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &state) != nil || state["status"] == nil {
		return M{"ok": false, "error": "That address answered, but not like Volumio."}
	}
	return M{"ok": true, "remote": !loopbackURL(base)}
}

// deploymentConfig fills what the deployment left to the provider settings:
// the player's addresses and the metadata services' credentials.
func deploymentConfig(cfg Config, store *settings.Store) Config {
	if cfg.Volumio == "" {
		cfg.Volumio = strings.TrimRight(store.String(settings.PlayerVolumioURL), "/")
	}
	if cfg.SocketURL == "" {
		cfg.SocketURL = strings.TrimRight(store.String(settings.PlayerVolumioSocket), "/")
	}
	if cfg.SocketURL == "" {
		cfg.SocketURL = cfg.Volumio
	}
	if len(cfg.Transports) == 0 {
		cfg.Transports = []string{"websocket"}
	}
	applyMetadataSettings(&cfg, store)
	return cfg
}
