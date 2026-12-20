package jukebox

// HTTP routes for providers, the player and setup. Everything an
// administrator can see or change about music services, the catalogue,
// metadata services and the player is here; the wave 3 admin UI builds on
// it (apps/web/src/lib/api/providers.ts).

import (
	"errors"
	"net/http"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

func (s *Server) providerRoutes(r *router.Router[*core.RequestEvent]) {
	need := access.Need
	s.handle(r, http.MethodGet, "/api/services", need(access.LibraryRead).Explain("names, icons and capabilities only"),
		s.get(func(*core.RequestEvent) (any, error) { return M{"services": s.PublicServices()}, nil }))
	s.handle(r, http.MethodGet, "/api/catalogue", need(access.SearchUse), s.get(func(*core.RequestEvent) (any, error) {
		service := s.catalogueService()
		if service == "" || !s.ServiceEnabled(service) {
			return nil, &PlayerError{Msg: "This catalogue is switched off.", Status: http.StatusForbidden, Code: "source_disabled"}
		}
		return s.Merge.Catalogue()
	}))
	s.handle(r, http.MethodGet, "/api/admin/providers", need(access.ProvidersManage), s.get(s.adminProviders))
	s.handle(r, http.MethodPost, "/api/admin/providers/refresh", need(access.ProvidersManage), s.post(func(e *core.RequestEvent, _ M) (any, error) {
		_ = s.detectPlugins() // an unreachable player is reported in the answer
		s.servicesChanged()
		return s.adminProviders(e)
	}))
	s.handle(r, http.MethodGet, "/api/admin/providers/settings", need(access.ProvidersManage), s.get(s.providerSettings))
	s.handle(r, http.MethodPost, "/api/admin/providers/settings", need(access.ProvidersManage), s.post(s.changeProviderSetting))
	s.handle(r, http.MethodPost, "/api/admin/providers/test", need(access.ProvidersManage).Explain("reads only; never follows a redirect"),
		s.post(s.testProvider))
	s.handle(r, http.MethodPost, "/api/admin/accounts/owner", need(access.AccountsManage), s.post(func(e *core.RequestEvent, body M) (any, error) {
		source := ServiceKey(AnyStr(body["source"]))
		person := AnyStr(body["person"])
		s.Engine.gate.Lock()
		err := s.assignOwner(source, person)
		s.Engine.gate.Unlock()
		if err != nil {
			return nil, err
		}
		s.accountsChanged()
		return s.adminProviders(e)
	}))
	s.handle(r, http.MethodGet, "/api/admin/setup/providers", need(access.ProvidersManage), s.get(func(e *core.RequestEvent) (any, error) {
		return M{"steps": s.ProviderSetupSteps()}, nil
	}))
}

// adminProviders is every provider's state, the player, the host and the
// library's background work. No credential is ever included.
func (s *Server) adminProviders(*core.RequestEvent) (any, error) {
	providers, err := s.ProviderStatuses()
	if err != nil {
		return nil, err
	}
	work, err := s.libraryWork()
	if err != nil {
		return nil, err
	}
	return M{"providers": providers, "player": s.playerStatus(), "host": s.prov.host, "library": work}, nil
}

// PlayerStatus is the playback engine as an administrator sees it.
type PlayerStatus struct {
	Kind      string          `json:"kind"`
	Endpoints EngineEndpoints `json:"endpoints"`
	Connected bool            `json:"connected"`
	// SourcesCheckedAt is when the player last listed its music sources.
	SourcesCheckedAt float64  `json:"sourcesCheckedAt,omitempty"`
	SourcesError     string   `json:"sourcesError,omitempty"`
	Sources          []string `json:"sources"`
	Locked           []string `json:"locked,omitempty"`
}

func (s *Server) playerStatus() PlayerStatus {
	engine := s.Player()
	status := PlayerStatus{Kind: engine.Kind(), Endpoints: engine.Endpoints(), Sources: []string{},
		Locked: s.lockedKeys(settings.PlayerVolumioURL, settings.PlayerVolumioSocket, settings.HostFeatures)}
	if s.Live != nil {
		if client, ok := s.Live.(*volumioTransport); ok {
			status.Connected = client.Connected()
		}
	}
	s.prov.mu.RLock()
	defer s.prov.mu.RUnlock()
	if !s.prov.checked.IsZero() {
		status.SourcesCheckedAt = float64(s.prov.checked.Unix())
	}
	status.SourcesError = s.prov.checkErr
	for _, svc := range StreamServices {
		if s.prov.plugins[svc.ID] {
			status.Sources = append(status.Sources, svc.ID)
		}
	}
	return status
}

func (s *Server) providerSettings(*core.RequestEvent) (any, error) {
	return M{"revision": s.Providers.Revision(), "settings": s.Providers.Describe()}, nil
}

// changeProviderSetting stores {key, value} or resets {key, reset: true}.
func (s *Server) changeProviderSetting(e *core.RequestEvent, body M) (any, error) {
	if s.Cfg.ReadOnly {
		return nil, userErr("Settings are read-only here.")
	}
	key := Str(body, "key")
	by := ""
	if actor := ActorOf(e); actor != nil && actor.Person != nil {
		by = actor.Person.Id
	}
	var err error
	if Bool(body, "reset") {
		err = s.Providers.Reset(key, by)
	} else if value, ok := body["value"]; ok {
		err = s.Providers.Set(key, value, by)
	} else {
		return nil, userErr("Choose a value or reset to the default.")
	}
	var invalid *settings.Invalid
	switch {
	case errors.Is(err, settings.ErrUnknown):
		return nil, userErr("Choose a setting.")
	case errors.Is(err, settings.ErrLocked):
		return nil, &PlayerError{Msg: "The server's environment sets this.", Status: http.StatusConflict, Code: "setting_locked"}
	case errors.As(err, &invalid):
		return nil, userErr("%s", invalid.Msg)
	case err != nil:
		return nil, err
	}
	return s.providerSettings(e)
}

// testProvider checks a connection for setup: {kind: "volumio", url} probes
// an address; {kind: "catalogue"} loads the catalogue as configured.
func (s *Server) testProvider(e *core.RequestEvent, body M) (any, error) {
	switch Str(body, "kind") {
	case "volumio":
		address := Str(body, "url")
		if address == "" {
			address = s.Cfg.Volumio
		}
		return probeVolumio(e.Request.Context(), address), nil
	case "catalogue":
		c := s.catalogue()
		if c == nil {
			return M{"ok": false, "error": "There is no catalogue."}, nil
		}
		return c.test(e.Request.Context()), nil
	}
	return nil, userErr("Choose what to test.")
}
