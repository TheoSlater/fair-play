package jukebox

// Metadata services (Discogs, ListenBrainz, Last.fm) as providers, and the
// library's background-work policies.
//
// Each metadata service is configured on its own: on or off, and its
// credentials, held server-side as secret settings (or the deployment's
// older variables, which lock them). Credentials never leave the server:
// status and errors pass through redact first. Changes take effect at the
// next start (Restart settings), because the enrichment worker holds its
// clients for its whole run.
//
// Library policies are live: tagging new tracks, matching tracks across
// services, and how often synced playlists refresh. Background work keeps
// yielding to people (search slots, see sources.go) and pauses, never
// restarts: switching a policy back on continues where it stopped, without
// refetching the library.

import (
	"regexp"
	"strings"
	"time"

	"github.com/nexdynamic/fair-play/internal/settings"
)

// applyMetadataSettings fills the metadata clients' configuration from the
// provider settings. A token the deployment passed in (Config, from its
// environment) stays; an administrator can still switch the service off.
func applyMetadataSettings(cfg *Config, store *settings.Store) {
	if store == nil {
		return
	}
	if !store.Bool(settings.DiscogsEnabled) {
		cfg.Discogs.Token = ""
	} else if cfg.Discogs.Token == "" {
		cfg.Discogs.Token = strings.TrimSpace(store.Secret(settings.DiscogsToken))
	}
	if cfg.Discogs.Contact == "" {
		cfg.Discogs.Contact = store.String(settings.DiscogsContact)
	}
	if !store.Bool(settings.ListenBrainzEnabled) {
		cfg.ListenBrainz.Token = ""
	} else if cfg.ListenBrainz.Token == "" {
		cfg.ListenBrainz.Token = strings.TrimSpace(store.Secret(settings.ListenBrainzToken))
	}
	if cfg.ListenBrainz.Contact == "" {
		cfg.ListenBrainz.Contact = store.String(settings.ListenBrainzContact)
	}
	if !store.Bool(settings.LastFMEnabled) {
		cfg.LastFM.APIKey = ""
	} else if cfg.LastFM.APIKey == "" {
		cfg.LastFM.APIKey = strings.TrimSpace(store.Secret(settings.LastFMKey))
	}
}

// secrets are every credential this server holds, for redaction.
func (s *Server) secrets() []string {
	out := []string{s.Cfg.Discogs.Token, s.Cfg.ListenBrainz.Token, s.Cfg.LastFM.APIKey, s.Cfg.Google.ClientSecret}
	if s.Providers != nil {
		for _, key := range []string{settings.DiscogsToken, settings.ListenBrainzToken, settings.LastFMKey} {
			out = append(out, s.Providers.Secret(key))
		}
	}
	return out
}

// redact removes credentials from text meant for people: each secret's
// value, and anything after token=, key=, authorization: and the like.
func redact(text string, secrets ...string) string {
	for _, secret := range secrets {
		if len(strings.TrimSpace(secret)) >= 4 {
			text = strings.ReplaceAll(text, secret, "[hidden]")
		}
	}
	return credentialPattern.ReplaceAllString(text, "$1=[hidden]")
}

var credentialPattern = regexp.MustCompile(`(?i)\b(token|api_key|apikey|key|authorization|password|secret|cookie)\s*[=:]\s*[^\s&,;"']+`)

// activityLocked is a service's activity record; hold s.prov.mu.
func (s *Server) activityLocked(name string) *ServiceActivity {
	a := s.prov.activity[name]
	if a == nil {
		a = &ServiceActivity{State: "idle"}
		s.prov.activity[name] = a
	}
	return a
}

func (s *Server) activitySnapshot(name string) ServiceActivity {
	s.prov.mu.Lock()
	defer s.prov.mu.Unlock()
	return *s.activityLocked(name)
}

// metadataStatuses are Discogs, ListenBrainz and Last.fm as providers, with
// what the enrichment worker is doing.
func (s *Server) metadataStatuses() []ProviderStatus {
	activity := s.taggingSnapshot()
	counts, _ := s.taggingCounts()
	autoTag := s.libraryPolicy(settings.LibraryAutoTag)
	secretSet := func(key string) bool {
		if s.Providers == nil {
			return false
		}
		for _, entry := range s.Providers.Describe() {
			if entry.Key == key {
				return entry.Set
			}
		}
		return false
	}
	enabled := func(key string) bool { return s.Providers == nil || s.Providers.Bool(key) }
	state := func(running bool) string {
		switch {
		case !running:
			return "off"
		case !autoTag:
			return "paused"
		case activity.Current != nil:
			return "working"
		}
		return "idle"
	}
	discogs := ProviderStatus{ID: "discogs", Name: "Discogs", Kind: ProviderMetadata, Capabilities: []string{CapGenres},
		Supported: true, Installed: Yes, Configured: s.Cfg.Discogs.Token != "" || secretSet(settings.DiscogsToken),
		Enabled: enabled(settings.DiscogsEnabled), Available: s.discogs != nil, Authenticated: Unknown,
		Locked: s.lockedKeys(settings.DiscogsEnabled, settings.DiscogsToken, settings.DiscogsContact)}
	discogsDetail := M{"tagged": counts.Discogs, "noMatch": counts.NoMatch}
	if activity.Quota != nil {
		discogsDetail["quota"] = activity.Quota
	}
	discogs.Status = &ServiceActivity{State: state(s.discogs != nil), Detail: discogsDetail}

	brainz := ProviderStatus{ID: "listenbrainz", Name: "ListenBrainz", Kind: ProviderMetadata,
		Capabilities: []string{CapGenres, CapRecordingID}, Supported: true, Installed: Yes,
		Configured: s.Cfg.ListenBrainz.Token != "" || secretSet(settings.ListenBrainzToken),
		Enabled:    enabled(settings.ListenBrainzEnabled), Available: s.brainz != nil, Authenticated: Unknown,
		Locked: s.lockedKeys(settings.ListenBrainzEnabled, settings.ListenBrainzToken, settings.ListenBrainzContact)}
	brainzStatus := &ServiceActivity{State: state(s.brainz != nil), Detail: M{"queued": counts.Brainz, "resolved": counts.Resolved}}
	if lb := activity.ListenBrainz; lb != nil {
		brainzStatus.Detail["totals"] = lb.Totals
		if lb.Quota != nil {
			brainzStatus.Detail["quota"] = lb.Quota
		}
		if lb.Error != "" {
			brainzStatus.LastError, brainzStatus.ErrorAt = redact(lb.Error, s.secrets()...), lb.ErrorAt
		}
		if lb.Stage == "rate_limit" || lb.Stage == "cooling" {
			brainzStatus.State = "cooling"
		}
	}
	if s.brainz != nil {
		if until := s.brainz.CoolingUntil(); until.After(time.Now()) {
			brainzStatus.State, brainzStatus.CoolingUntil = "cooling", float64(until.Unix())
		}
		if counts.Resolved > 0 {
			brainz.Authenticated = Yes
		}
	}
	brainz.Status = brainzStatus

	lastfm := ProviderStatus{ID: "lastfm", Name: "Last.fm", Kind: ProviderMetadata, Capabilities: []string{CapGenres},
		Supported: true, Installed: Yes, Configured: s.Cfg.LastFM.APIKey != "" || secretSet(settings.LastFMKey),
		Enabled: enabled(settings.LastFMEnabled), Available: s.Cfg.LastFM.Enabled(), Authenticated: Unknown,
		Locked: s.lockedKeys(settings.LastFMEnabled, settings.LastFMKey)}
	lastfm.Status = &ServiceActivity{State: state(s.Cfg.LastFM.Enabled())}
	if counts.Discogs > 0 {
		discogs.Authenticated = Yes
	}
	for _, st := range []*ProviderStatus{&discogs, &brainz, &lastfm} {
		switch {
		case !st.Enabled:
			st.Reason = "off"
		case !st.Configured:
			st.Reason = "not_configured"
		case !st.Available:
			st.Reason = "restart"
		}
	}
	return []ProviderStatus{discogs, brainz, lastfm}
}

// libraryPolicy reads a library policy (on when there are no provider settings).
func (s *Server) libraryPolicy(key string) bool {
	return s.Providers == nil || s.Providers.Bool(key)
}

// syncInterval is how often synced playlists refresh; zero is never.
func (s *Server) syncInterval() time.Duration {
	if s.Providers == nil {
		return syncEvery
	}
	switch s.Providers.String(settings.LibrarySyncEvery) {
	case "off":
		return 0
	case "1h":
		return time.Hour
	case "24h":
		return 24 * time.Hour
	}
	return syncEvery
}

// LibraryWork is the background library work, for admins.
type LibraryWork struct {
	AutoTag      bool            `json:"autoTag"`
	MatchSources bool            `json:"matchSources"`
	SyncEvery    string          `json:"syncEvery"`
	Counts       any             `json:"counts"`
	Matching     MatchingCounts  `json:"matching"`
	Activity     taggingActivity `json:"activity"`
}

// MatchingCounts is how far cross-service matching has got.
type MatchingCounts struct {
	Matched int `db:"matched" json:"matched"`
	Missed  int `db:"missed" json:"missed"`
}

func (s *Server) libraryWork() (LibraryWork, error) {
	counts, err := s.taggingCounts()
	if err != nil {
		return LibraryWork{}, err
	}
	var matching MatchingCounts
	if err := s.db().NewQuery(`SELECT count(*) FILTER (WHERE matched = 1) AS matched,
		count(*) FILTER (WHERE matched = 0) AS missed FROM track_links`).One(&matching); err != nil {
		return LibraryWork{}, err
	}
	every := "6h"
	if s.Providers != nil {
		every = s.Providers.String(settings.LibrarySyncEvery)
	}
	return LibraryWork{AutoTag: s.libraryPolicy(settings.LibraryAutoTag), MatchSources: s.libraryPolicy(settings.LibraryMatchSources),
		SyncEvery: every, Counts: counts, Matching: matching, Activity: s.taggingSnapshot()}, nil
}
