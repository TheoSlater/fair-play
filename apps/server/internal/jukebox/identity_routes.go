package jukebox

import (
	"net/http"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// identityRoutes registers sign-in, invitations, people management and
// setup (docs/generalisation/identity.md).
func (s *Server) identityRoutes(r *router.Router[*core.RequestEvent]) {
	need := access.Need
	s.handle(r, http.MethodGet, "/api/auth/methods", access.Open("which sign-in methods the instance offers"), s.get(s.authMethods))
	s.handle(r, http.MethodPost, "/api/auth/register", access.Open("creates an account under the registration policy; rate-limited"), s.post(s.register))
	s.handle(r, http.MethodPost, "/api/me/password", access.Open("the caller's own password; refuses without an account"), s.post(s.setPassword))
	s.handle(r, http.MethodPost, "/api/me/sessions/revoke", access.Open("signs the caller out everywhere else; refuses without a person"), s.post(s.revokeMySessions))

	s.handle(r, http.MethodGet, "/api/invitations/{token}", access.Open("the holder of a link sees its state; rate-limited"), s.get(s.previewInvitation))
	s.handle(r, http.MethodPost, "/api/invitations/accept", access.Open("applies an invitation to the caller; refuses without a person"), s.post(s.acceptInvitation))
	s.handle(r, http.MethodGet, "/api/admin/invitations", need(access.InvitationsManage), s.get(s.listInvitations))
	s.handle(r, http.MethodPost, "/api/admin/invitations", need(access.InvitationsManage).Explain("only roles the inviter covers"), s.post(s.createInvitation))
	s.handle(r, http.MethodPost, "/api/admin/invitations/revoke", need(access.InvitationsManage), s.post(s.revokeInvitation))

	s.handle(r, http.MethodGet, "/api/admin/people", need(access.PeopleManage), s.get(s.listPeople))
	s.handle(r, http.MethodGet, "/api/admin/roles", need(access.RolesAssign), s.get(s.rolesView))
	s.handle(r, http.MethodPost, "/api/admin/people/role", need(access.RolesAssign).Explain("not your own; only roles you cover; keeps an administrator"), s.post(s.assignRole))
	s.handle(r, http.MethodPost, "/api/admin/people/suspend", need(access.PeopleManage).Explain("not yourself; only people you cover"), s.post(s.setStatus(access.Suspended)))
	s.handle(r, http.MethodPost, "/api/admin/people/reactivate", need(access.PeopleManage).Explain("not yourself; only people you cover"), s.post(s.setStatus(access.Active)))
	s.handle(r, http.MethodPost, "/api/admin/people/revoke-sessions", need(access.PeopleManage).Explain("not yourself; only people you cover"), s.post(s.revokeSessions))
	s.handle(r, http.MethodPost, "/api/admin/people/remove", need(access.PeopleManage).Explain("anonymises; needs their name to confirm"), s.post(s.removePerson))
	s.handle(r, http.MethodPost, "/api/admin/people/password-link", need(access.PeopleManage).Explain("not yourself; only people you cover"), s.post(s.passwordResetLink))

	s.handle(r, http.MethodGet, "/api/setup", access.Open("whether setup is done; step settings only for administrators"), s.get(s.setupState))
	s.handle(r, http.MethodPost, "/api/setup/claim", access.Open("needs the one-time bootstrap code, only while no administrator exists; rate-limited"), s.post(s.setupClaim))
	s.handle(r, http.MethodPost, "/api/setup/steps/{id}", need(access.SettingsManage).Explain("until setup is complete"), s.post(s.saveSetupStep))
	s.handle(r, http.MethodPost, "/api/setup/complete", need(access.SettingsManage), s.post(s.completeSetup))
}
