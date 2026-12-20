package jukebox

// Setup steps for the player and providers. The setup lifecycle (identity
// session) owns the step interface and the order of the whole flow; these
// steps are self-contained so it can adopt them as they are: each has a
// stable id, says whether setup needs it, whether it is done, and which
// route finishes it.

import "github.com/nexdynamic/fair-play/internal/settings"

// ProviderSetupStep is one provider step of setting up an instance.
type ProviderSetupStep struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Required bool   `json:"required"`
	Done     bool   `json:"done"`
	// State: done, todo, attention (was working, isn't now) or skipped.
	State string `json:"state"`
	// Problem is a short code for what is missing, when not done.
	Problem string `json:"problem,omitempty"`
	// Settings are the provider settings the step writes.
	Settings []string `json:"settings,omitempty"`
	// Test is the {kind} to POST to /api/admin/providers/test, if any.
	Test string `json:"test,omitempty"`
}

func stepState(done, required, attention bool) string {
	switch {
	case done:
		return "done"
	case attention:
		return "attention"
	case !required:
		return "skipped"
	}
	return "todo"
}

// ProviderSetupSteps are the player, music services, personal accounts, the
// custom catalogue and the metadata services, in that order.
func (s *Server) ProviderSetupSteps() []ProviderSetupStep {
	player := s.playerStatus()
	playerDone := player.Connected || player.SourcesCheckedAt > 0
	steps := []ProviderSetupStep{{ID: "player", Title: "Player", Required: true, Done: playerDone,
		Settings: []string{settings.PlayerVolumioURL, settings.PlayerVolumioSocket, settings.HostFeatures}, Test: "volumio"}}
	if s.Cfg.Volumio == "" {
		steps[0].Problem = "not_configured"
	} else if !playerDone {
		steps[0].Problem = "unreachable"
	}

	sources := s.EnabledSources(nil)
	servicesDone := len(sources) > 0
	services := ProviderSetupStep{ID: "services", Title: "Music services", Required: true, Done: servicesDone}
	for _, svc := range StreamServices {
		services.Settings = append(services.Settings, settings.ServiceKey(svc.ID, "enabled"), settings.ServiceKey(svc.ID, "account"),
			settings.ServiceKey(svc.ID, "claim"))
	}
	if !servicesDone {
		services.Problem = "no_service"
	}
	steps = append(steps, services)

	rows, _ := s.accountRows()
	accounts := ProviderSetupStep{ID: "accounts", Title: "Personal accounts", Done: true}
	for _, source := range s.personalSources() {
		if rows[source].Owner == "" {
			accounts.Done, accounts.Problem = false, "no_owner"
		}
	}
	steps = append(steps, accounts)

	catalogue := ProviderSetupStep{ID: "catalogue", Title: "Catalogue", Done: true, Test: "catalogue",
		Settings: []string{settings.CatalogueEnabled, settings.CatalogueName, settings.CatalogueService, settings.CatalogueIcon,
			settings.CatalogueOrigin, settings.CatalogueCollection, settings.CatalogueCollectionID, settings.CatalogueFields,
			settings.CatalogueRefresh, settings.CatalogueMaxRecords, settings.CatalogueAllowPrivate}}
	attention := false
	if st, ok := s.catalogueStatus(); ok && st.Enabled {
		catalogue.Done = st.Configured && st.Reason == ""
		catalogue.Problem = st.Reason
		attention = st.Reason == "unreachable"
	}
	catalogue.State = stepState(catalogue.Done, false, attention)
	steps = append(steps, catalogue)

	metadata := ProviderSetupStep{ID: "metadata", Title: "Genres and matching",
		Settings: []string{settings.DiscogsEnabled, settings.DiscogsToken, settings.DiscogsContact, settings.ListenBrainzEnabled,
			settings.ListenBrainzToken, settings.ListenBrainzContact, settings.LastFMEnabled, settings.LastFMKey,
			settings.LibraryAutoTag, settings.LibraryMatchSources, settings.LibrarySyncEvery}}
	for _, st := range s.metadataStatuses() {
		metadata.Done = metadata.Done || st.Available
	}
	steps = append(steps, metadata)

	for i := range steps {
		if steps[i].State == "" {
			steps[i].State = stepState(steps[i].Done, steps[i].Required, false)
		}
	}
	return steps
}
