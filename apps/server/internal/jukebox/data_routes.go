package jukebox

import (
	"net/http"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// dataRoutes registers logs, retention and data export
// (docs/generalisation/hardening.md).
func (s *Server) dataRoutes(r *router.Router[*core.RequestEvent]) {
	need := access.Need
	s.handle(r, http.MethodGet, "/api/admin/logs", need(access.LogsRead).Explain("secret query parameters redacted"), s.get(s.adminLogs))
	s.handle(r, http.MethodGet, "/api/me/export", access.Open("the caller's own data; refuses without a person"), s.myExport)
	s.handle(r, http.MethodGet, "/api/admin/people/export", need(access.DataManage).Explain("anyone's data, removed people included; logged"), s.personExport)
	s.handle(r, http.MethodPost, "/api/admin/data/retention", need(access.DataManage).Explain("applies the retention settings now"), s.post(s.runRetentionNow))
}
