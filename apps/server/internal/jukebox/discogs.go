package jukebox

import (
	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/pocketbase/dbx"
)

func (s *Server) startDiscogs() {
	if !s.Cfg.Discogs.Enabled() {
		return
	}
	s.discogs = discogs.New(s.Cfg.Discogs)
	s.spotifyVibes.singles = s.discogs.Singles

	// Revisit all older results that did not come from Discogs. Pending and
	// failed tracks are already scheduled by the worker.
	_, err := s.db().NewQuery(`UPDATE library_tracks SET enrichment = 'retag', enrichAttempts = 0, enrichAfter = 0
		WHERE removed = 0 AND genreEdited = 0 AND discogsUrl = ''
		  AND enrichment IN ('done', 'none') AND tagRules < {:rules}`).
		Bind(dbx.Params{"rules": discogsTagRules}).Execute()
	if err != nil {
		s.App.Logger().Warn("genres", "error", "Could not schedule the library retag for Discogs", "detail", err.Error())
	}
}
