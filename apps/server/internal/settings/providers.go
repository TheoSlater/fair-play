package settings

// Provider settings: music services, the custom catalogue, metadata
// services, library policies and the player's endpoints. They live in the
// same app_settings collection as the instance settings but in their own
// registry (Providers), so the server opens them as a second Store and the
// admin API serves them on their own route. See docs/generalisation/providers.md.

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Music services Fair Play can play through Volumio, in display order.
var StreamServices = []string{"tidal", "spotify", "ytmusic", "soundcloud"}

// Keys of the provider settings. Per-service keys come from ServiceKey.
const (
	CatalogueEnabled      = "catalogue.enabled"
	CatalogueName         = "catalogue.name"
	CatalogueService      = "catalogue.service"
	CatalogueIcon         = "catalogue.icon"
	CatalogueOrigin       = "catalogue.origin"
	CatalogueCollection   = "catalogue.collection"
	CatalogueCollectionID = "catalogue.collectionId"
	CatalogueFields       = "catalogue.fields"
	CatalogueRefresh      = "catalogue.refresh"
	CatalogueMaxRecords   = "catalogue.maxRecords"
	CatalogueAllowPrivate = "catalogue.allowPrivate"

	DiscogsEnabled      = "metadata.discogs.enabled"
	DiscogsToken        = "metadata.discogs.token"
	DiscogsContact      = "metadata.discogs.contact"
	ListenBrainzEnabled = "metadata.listenbrainz.enabled"
	ListenBrainzToken   = "metadata.listenbrainz.token"
	ListenBrainzContact = "metadata.listenbrainz.contact"
	LastFMEnabled       = "metadata.lastfm.enabled"
	LastFMKey           = "metadata.lastfm.apiKey"

	LibraryAutoTag      = "library.autoTag"
	LibraryMatchSources = "library.matchSources"
	LibrarySyncEvery    = "library.syncEvery"

	PlayerVolumioURL    = "player.volumioUrl"
	PlayerVolumioSocket = "player.volumioSocketUrl"
	HostFeatures        = "host.features"
)

// Account modes for a music service.
const (
	AccountShared   = "shared"
	AccountPersonal = "personal"
	ClaimAnyone     = "anyone"
	ClaimAdmins     = "admins"
)

// ServiceKey is a music service's setting: "enabled", "account" or "claim".
func ServiceKey(service, field string) string { return "services." + service + "." + field }

// CatalogueIcons are the built-in icons a catalogue may use. No uploaded or
// remote images: the page's CSP and the artwork proxy stay as they are.
var CatalogueIcons = []string{"note", "branch", "mic", "disc", "wave", "radio"}

// CatalogueFieldNames are the catalogue record fields Fair Play reads.
var CatalogueFieldNames = []string{"title", "kind", "published", "recordedAt", "duration", "slug", "audio", "note", "tags"}

// DefaultCatalogueFields maps each field to the record field of a PocketBase
// recordings collection laid out like Merge Conflict's.
var DefaultCatalogueFields = map[string]string{"title": "title", "kind": "kind", "published": "published",
	"recordedAt": "recordedAt", "duration": "durationSeconds", "slug": "slug", "audio": "audio", "note": "note", "tags": "tags"}

// MergeConflictPreset is the office catalogue, applied by MERGE_CONFLICT_ORIGIN.
var MergeConflictPreset = map[string]string{
	CatalogueName: "Merge Conflict", CatalogueService: "merge-conflict", CatalogueIcon: "branch",
	CatalogueCollection: "sessions", CatalogueCollectionID: "pbc_3660498186", CatalogueMaxRecords: "5000",
}

// Providers is the registry of provider settings.
func Providers() *Registry {
	defs := []Definition{}
	names := map[string]string{"tidal": "Tidal", "spotify": "Spotify", "ytmusic": "YouTube Music", "soundcloud": "SoundCloud"}
	for _, service := range StreamServices {
		name := names[service]
		defs = append(defs,
			Definition{Key: ServiceKey(service, "enabled"), Kind: KindBool, Scope: Admin, Label: name, Default: true},
			Definition{Key: ServiceKey(service, "account"), Kind: KindEnum, Scope: Admin, Label: name + " account",
				Description: "Shared, or one person's own account that they switch on.", Default: AccountShared,
				Options: []string{AccountShared, AccountPersonal}},
			Definition{Key: ServiceKey(service, "claim"), Kind: KindEnum, Scope: Admin, Label: name + " owner",
				Description: "Who may take an unowned personal account.", Default: ClaimAnyone,
				Options: []string{ClaimAnyone, ClaimAdmins}},
		)
	}
	defs = append(defs,
		Definition{Key: CatalogueEnabled, Kind: KindBool, Scope: Admin, Label: "Catalogue", Default: false},
		Definition{Key: CatalogueName, Kind: KindString, Scope: Admin, Label: "Catalogue name", Default: "", Max: 40},
		Definition{Key: CatalogueService, Kind: KindString, Scope: Admin, Label: "Catalogue id",
			Description: "Stored with every track from it. Changing it orphans those tracks.", Default: "catalogue", Max: 32, Check: serviceID},
		Definition{Key: CatalogueIcon, Kind: KindEnum, Scope: Admin, Label: "Catalogue icon", Default: "note", Options: CatalogueIcons},
		Definition{Key: CatalogueOrigin, Kind: KindString, Scope: Admin, Label: "Catalogue address",
			Description: "The PocketBase server's origin, such as https://recordings.example.com.", Default: "", Max: 200, Check: catalogueOrigin},
		Definition{Key: CatalogueCollection, Kind: KindString, Scope: Admin, Label: "Collection", Default: "", Max: 64, Check: identifier(CatalogueCollection, true)},
		Definition{Key: CatalogueCollectionID, Kind: KindString, Scope: Admin, Label: "Collection id",
			Description: "Records must carry this collection id. Empty accepts the collection's own.", Default: "", Max: 64, Check: identifier(CatalogueCollectionID, true)},
		Definition{Key: CatalogueFields, Kind: KindText, Scope: Admin, Label: "Field names",
			Description: "JSON from Fair Play's names to the collection's. Empty uses the defaults.", Default: "", Max: 2000, Check: catalogueFields},
		Definition{Key: CatalogueRefresh, Kind: KindEnum, Scope: Admin, Label: "Catalogue refresh", Default: "5m",
			Options: []string{"5m", "15m", "1h", "6h"}},
		Definition{Key: CatalogueMaxRecords, Kind: KindEnum, Scope: Admin, Label: "Catalogue size limit", Default: "1000",
			Options: []string{"500", "1000", "5000"}},
		Definition{Key: CatalogueAllowPrivate, Kind: KindBool, Scope: Admin, Label: "Allow a private address",
			Description: "Lets the catalogue live on this network. Loopback and link-local stay refused.", Default: false},

		Definition{Key: DiscogsEnabled, Kind: KindBool, Scope: Admin, Label: "Discogs", Default: true, Restart: true},
		Definition{Key: DiscogsToken, Kind: KindString, Scope: Admin, Label: "Discogs token", Max: 200, Secret: true, Restart: true},
		Definition{Key: DiscogsContact, Kind: KindString, Scope: Admin, Label: "Discogs contact", Default: "", Max: 200, Restart: true},
		Definition{Key: ListenBrainzEnabled, Kind: KindBool, Scope: Admin, Label: "ListenBrainz", Default: true, Restart: true},
		Definition{Key: ListenBrainzToken, Kind: KindString, Scope: Admin, Label: "ListenBrainz token", Max: 200, Secret: true, Restart: true},
		Definition{Key: ListenBrainzContact, Kind: KindString, Scope: Admin, Label: "ListenBrainz contact", Default: "", Max: 200, Restart: true},
		Definition{Key: LastFMEnabled, Kind: KindBool, Scope: Admin, Label: "Last.fm", Default: true, Restart: true},
		Definition{Key: LastFMKey, Kind: KindString, Scope: Admin, Label: "Last.fm API key", Max: 200, Secret: true, Restart: true},

		Definition{Key: LibraryAutoTag, Kind: KindBool, Scope: Admin, Label: "Tag new tracks",
			Description: "Look up genres for library tracks in the background.", Default: true},
		Definition{Key: LibraryMatchSources, Kind: KindBool, Scope: Admin, Label: "Match across services",
			Description: "Find library tracks on the other services so they play when one is off.", Default: true},
		Definition{Key: LibrarySyncEvery, Kind: KindEnum, Scope: Admin, Label: "Synced playlists",
			Description: "How often synced playlists are refreshed.", Default: "6h", Options: []string{"off", "1h", "6h", "24h"}},

		Definition{Key: PlayerVolumioURL, Kind: KindString, Scope: Admin, Label: "Volumio address",
			Description: "Empty until you choose your player.", Default: "", Max: 200, Restart: true, Check: volumioURL(false)},
		Definition{Key: PlayerVolumioSocket, Kind: KindString, Scope: Admin, Label: "Volumio live address",
			Description: "Empty uses the Volumio address.", Default: "", Max: 200, Restart: true, Check: volumioURL(false)},
		Definition{Key: HostFeatures, Kind: KindEnum, Scope: Admin, Label: "Volumio host features",
			Description: "Spotify radio, the provider journal and plugin settings need Fair Play on the Volumio device. Auto turns them on when Volumio is on loopback.",
			Default:     "auto", Options: []string{"auto", "on", "off"}, Restart: true},
	)
	return NewRegistry(defs...)
}

// LegacyEnv maps a provider setting's FAIRPLAY_* name to the deployment
// variables Fair Play read before these settings existed, so an existing
// deployment keeps its values (and they stay locked). lookup is the
// environment (os.LookupEnv in production).
func LegacyEnv(lookup func(string) (string, bool)) func(string) (string, bool) {
	if lookup == nil {
		return nil
	}
	simple := map[string]string{
		Definition{Key: DiscogsToken}.EnvName():        "DISCOGS_TOKEN",
		Definition{Key: DiscogsContact}.EnvName():      "DISCOGS_CONTACT",
		Definition{Key: ListenBrainzToken}.EnvName():   "LISTENBRAINZ_TOKEN",
		Definition{Key: ListenBrainzContact}.EnvName(): "LISTENBRAINZ_CONTACT",
		Definition{Key: LastFMKey}.EnvName():           "LASTFM_API_KEY",
		Definition{Key: PlayerVolumioURL}.EnvName():    "VOLUMIO_URL",
		Definition{Key: PlayerVolumioSocket}.EnvName(): "VOLUMIO_SOCKET_URL",
	}
	preset := map[string]string{Definition{Key: CatalogueEnabled}.EnvName(): "true"}
	for key, value := range MergeConflictPreset {
		preset[Definition{Key: key}.EnvName()] = value
	}
	return func(name string) (string, bool) {
		if v, ok := lookup(name); ok {
			return v, true
		}
		if legacy, ok := simple[name]; ok {
			if v, ok := lookup(legacy); ok && strings.TrimSpace(v) != "" {
				return v, true
			}
			return "", false
		}
		if origin, ok := lookup("MERGE_CONFLICT_ORIGIN"); ok && strings.TrimSpace(origin) != "" {
			if name == (Definition{Key: CatalogueOrigin}).EnvName() {
				return origin, true
			}
			if v, ok := preset[name]; ok {
				return v, true
			}
		}
		if csv, ok := lookup("JUKEBOX_DISABLED_SERVICES"); ok {
			for _, service := range strings.Split(csv, ",") {
				service = strings.ToLower(strings.TrimSpace(service))
				if service == "spop" {
					service = "spotify"
				}
				if service != "" && name == (Definition{Key: ServiceKey(service, "enabled")}).EnvName() {
					return "false", true
				}
			}
		}
		return "", false
	}
}

var (
	serviceIDPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	identifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

// ReservedServices are ids a catalogue may not take: Volumio's own services
// and the keys Fair Play uses for them.
var ReservedServices = map[string]bool{"tidal": true, "spotify": true, "spop": true, "ytmusic": true, "soundcloud": true,
	"webradio": true, "mpd": true, "all": true, "library": true, "upnp": true, "radio": true}

func serviceID(v any) (any, error) {
	id := v.(string)
	if !serviceIDPattern.MatchString(id) {
		return nil, &Invalid{Key: CatalogueService, Msg: "Use 2–32 lowercase letters, digits and hyphens."}
	}
	if ReservedServices[id] {
		return nil, &Invalid{Key: CatalogueService, Msg: "That id belongs to another service."}
	}
	return id, nil
}

func identifier(key string, optional bool) func(any) (any, error) {
	return func(v any) (any, error) {
		name := v.(string)
		if name == "" && optional {
			return "", nil
		}
		if !identifierPattern.MatchString(name) {
			return nil, &Invalid{Key: key, Msg: "Use letters, digits and underscores."}
		}
		return name, nil
	}
}

// CheckOrigin validates a catalogue origin: https (or http when private
// addresses are allowed, checked at connect time), a host, nothing else.
func CheckOrigin(raw string) (string, error) {
	origin := strings.TrimRight(strings.TrimSpace(raw), "/")
	bad := &Invalid{Key: CatalogueOrigin, Msg: "Use an origin such as https://recordings.example.com."}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return "", bad
	}
	host := u.Hostname()
	if host == "" || strings.ContainsAny(host, "%") {
		return "", bad
	}
	if port := u.Port(); port != "" {
		if n, err := net.LookupPort("tcp", port); err != nil || n < 1 || n > 65535 {
			return "", bad
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

func catalogueOrigin(v any) (any, error) {
	if v.(string) == "" {
		return "", nil
	}
	return CheckOrigin(v.(string))
}

// ParseCatalogueFields is the stored field mapping over the defaults.
func ParseCatalogueFields(raw string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range DefaultCatalogueFields {
		out[k] = v
	}
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	var given map[string]string
	if err := json.Unmarshal([]byte(raw), &given); err != nil {
		return nil, &Invalid{Key: CatalogueFields, Msg: "Field names must be a JSON object of names."}
	}
	known := map[string]bool{}
	for _, name := range CatalogueFieldNames {
		known[name] = true
	}
	for k, v := range given {
		if !known[k] {
			return nil, &Invalid{Key: CatalogueFields, Msg: "Unknown field " + k + "."}
		}
		if v == "" && (k == "title" || k == "recordedAt" || k == "duration" || k == "audio" || k == "published") {
			return nil, &Invalid{Key: CatalogueFields, Msg: "The " + k + " field is required."}
		}
		if v != "" && !identifierPattern.MatchString(v) {
			return nil, &Invalid{Key: CatalogueFields, Msg: "Field names use letters, digits and underscores."}
		}
		out[k] = v
	}
	return out, nil
}

func catalogueFields(v any) (any, error) {
	raw := v.(string)
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	fields, err := ParseCatalogueFields(raw)
	if err != nil {
		return nil, err
	}
	encoded, _ := json.Marshal(fields) // keys sorted

	return string(encoded), nil
}

// CheckVolumioURL validates a Volumio REST or Socket.IO address: http(s), a
// host, an optional port, no path or credentials. Local and remote players
// are both allowed: Volumio usually lives on the local network.
func CheckVolumioURL(raw string) (string, error) {
	value := strings.TrimRight(strings.TrimSpace(raw), "/")
	bad := &Invalid{Key: PlayerVolumioURL, Msg: "Use an address such as http://volumio.local."}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", bad
	}
	return value, nil
}

func volumioURL(required bool) func(any) (any, error) {
	return func(v any) (any, error) {
		if v.(string) == "" && !required {
			return "", nil
		}
		return CheckVolumioURL(v.(string))
	}
}
