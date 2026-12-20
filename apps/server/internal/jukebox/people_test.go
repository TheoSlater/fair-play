package jukebox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// admin is a joined administrator's token and id.
func (h *harness) admin(name string) (string, string) {
	h.t.Helper()
	token, profile := h.join(name)
	if err := access.Grant(h.app, Str(profile, "id")); err != nil {
		h.t.Fatal(err)
	}
	return token, Str(profile, "id")
}

func (h *harness) set(key string, value any) {
	h.t.Helper()
	if err := h.server.Settings.Set(key, value, ""); err != nil {
		h.t.Fatal(key, err)
	}
}

func (h *harness) person(id string) *core.Record {
	h.t.Helper()
	p, err := h.app.FindRecordById(People, id)
	if err != nil {
		h.t.Fatal(err)
	}
	return p
}

func TestPermissionBypassAttempts(t *testing.T) {
	h := newHarness(t)
	adminToken, adminID := h.admin("Ada")
	guest, guestProfile := h.join("Gus")
	guestID := Str(guestProfile, "id")

	for _, path := range []string{"/api/admin/people", "/api/admin/invitations", "/api/admin/roles", "/api/admin/settings"} {
		if r := h.get(path, ""); r.Status != http.StatusUnauthorized {
			t.Errorf("anonymous %s: %d", path, r.Status)
		}
		if r := h.get(path, guest); r.Status != http.StatusForbidden {
			t.Errorf("guest %s: %d", path, r.Status)
		}
	}
	// A guest can't make themselves anything, nor anyone else.
	if r := h.post("/api/admin/people/role", guest, M{"id": guestID, "role": "admin"}); r.Status != http.StatusForbidden {
		t.Fatalf("guest self-promotion: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/admin/invitations", guest, M{"role": "admin"}); r.Status != http.StatusForbidden {
		t.Fatalf("guest invitation: %d", r.Status)
	}
	// An administrator can't change their own role.
	if r := h.post("/api/admin/people/role", adminToken, M{"id": adminID, "role": "member"}); Str(r.Body, "code") != "self" {
		t.Fatalf("admin self-demotion: %d %v", r.Status, r.Body)
	}
	// Protected permissions can't be given to configurable roles.
	if r := h.post("/api/admin/settings", adminToken, M{"key": settings.RolesMember, "value": []any{"queue.read", "roles.assign"}}); r.Status != 400 {
		t.Fatalf("member given roles.assign: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/admin/settings", adminToken, M{"key": settings.RolesGuest, "value": []any{"queue.read", "nope.nothing"}}); r.Status != 400 {
		t.Fatalf("unknown permission: %d", r.Status)
	}

	// Guests configured without requests lose them everywhere at once.
	if r := h.post("/api/admin/settings", adminToken, M{"key": settings.RolesGuest, "value": []any{"queue.read", "library.read"}}); r.Status != 200 {
		t.Fatalf("configure guests: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/request", guest, M{"track": track}); r.Status != http.StatusForbidden {
		t.Fatalf("restricted guest requested: %d %v", r.Status, r.Body)
	}
	me := h.post("/api/me", guest, M{})
	if perms := List(me.Body, "permissions"); len(perms) != 2 {
		t.Fatalf("profile shows configured permissions: %v", perms)
	}
	// A member given a moderator's permission uses it; roles nest no further.
	member, memberProfile := h.join("Mo")
	if r := h.post("/api/admin/people/role", adminToken, M{"id": Str(memberProfile, "id"), "role": "member"}); r.Status != 200 {
		t.Fatalf("make member: %d %v", r.Status, r.Body)
	}
	if r := h.get("/api/admin/people", member); r.Status != http.StatusForbidden {
		t.Fatal("member listed people")
	}
	// Admin is never configurable, and the last active administrator stays.
	if _, ok := h.server.Settings.Registry().Lookup("roles.admin"); ok {
		t.Fatal("admin role is configurable")
	}
	if err := access.Revoke(h.app, adminID); err == nil {
		t.Fatal("the last administrator was revoked")
	}
	second, secondID := h.admin("Bea")
	if r := h.post("/api/admin/people/suspend", second, M{"id": adminID}); r.Status != 200 {
		t.Fatalf("suspend another admin: %d %v", r.Status, r.Body)
	}
	if err := access.Revoke(h.app, secondID); err == nil {
		t.Fatal("the last active administrator was revoked while the other is suspended")
	}
	// A suspended administrator's token no longer works.
	if r := h.get("/api/admin/people", adminToken); r.Status != http.StatusUnauthorized {
		t.Fatalf("suspended admin: %d", r.Status)
	}
	// PocketBase's own record API exposes neither people nor invitations.
	for _, c := range []string{People, Invitations, InvitationUses} {
		if r := h.get("/api/collections/"+c+"/records", second); len(List(r.Body, "items")) != 0 {
			t.Fatalf("%s listed through PocketBase: %v", c, r.Body)
		}
	}
}

func TestRevokedSessionsAndLiveStreams(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	token, profile := h.join("Rex")
	id := Str(profile, "id")
	other := h.post("/api/me", token, M{}) // a second browser's session
	second := Str(other.Body, "token")

	// Your own: every other browser is signed out, this one continues.
	mine := h.post("/api/me/sessions/revoke", token, M{})
	fresh := Str(mine.Body, "token")
	if mine.Status != 200 || h.post("/api/me", second, M{}).Status != 400 || h.post("/api/me", fresh, M{}).Status != 200 {
		t.Fatalf("own revoke: %v", mine.Body)
	}
	// An administrator's: every session ends.
	if r := h.post("/api/admin/people/revoke-sessions", adminToken, M{"id": id}); r.Status != 200 {
		t.Fatalf("revoke: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/me", fresh, M{}); r.Status != 400 {
		t.Fatalf("revoked session still works: %d", r.Status)
	}

	// A live stream ends when its access goes.
	h.server.Stream = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	policy := access.Need(access.QueueRead)
	done := make(chan struct{})
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/api/events", nil)
		e := &core.RequestEvent{App: h.app}
		e.Request, e.Response = req, httptest.NewRecorder()
		_ = h.server.serveLive(e, policy)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	h.set(settings.InstanceName, "Still public") // unrelated: the stream stays
	select {
	case <-done:
		t.Fatal("stream ended on an unrelated change")
	case <-time.After(50 * time.Millisecond):
	}
	h.set(settings.AccessPublicRead, false)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("anonymous stream outlived public listening")
	}
	// A person's stream ends with their sessions.
	h.set(settings.AccessPublicRead, true)
	again, againProfile := h.join("Ria")
	_ = again
	person := h.person(Str(againProfile, "id"))
	if !h.server.stillAllowed(policy, person.Id, person.TokenKey()) {
		t.Fatal("active person refused")
	}
	person.RefreshTokenKey()
	if err := h.app.Save(person); err != nil {
		t.Fatal(err)
	}
	if h.server.stillAllowed(policy, person.Id, h.person(person.Id).TokenKey()+"old") {
		t.Fatal("a revoked session stayed allowed")
	}
}

func TestSuspendedPeople(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	token, profile := h.join("Priya")
	signed := h.signIn(token, "dev-priya")
	token = Str(signed.Body, "token")
	id := Str(profile, "id")
	if r := h.post("/api/request", token, M{"track": track}); r.Status != 200 {
		t.Fatalf("request: %v", r.Body)
	}
	exec(t, h.app, `INSERT INTO source_access (id, source, session, enabled, owner, schedule) VALUES ('srcaccess000009', 'tidal', '', 0, {:id}, 'weekdays')`, dbx.Params{"id": id})

	r := h.post("/api/admin/people/suspend", adminToken, M{"id": id})
	if r.Status != 200 || Str(r.Body, "status") != access.Suspended {
		t.Fatalf("suspend: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/me", token, M{}); r.Status != 400 {
		t.Fatalf("suspended session: %d", r.Status)
	}
	if len(List(h.get("/api/queue", "").Body, "queue")) != 0 {
		t.Fatal("suspended person's requests still wait")
	}
	if !h.server.Inactive(id) || h.server.accountOn(accountRow{Owner: id, Schedule: "weekdays"}) {
		t.Fatal("a suspended person's scheduled account still switches on")
	}
	if r := h.signIn("", "dev-priya"); r.Status != http.StatusForbidden || Str(r.Body, "code") != "suspended" {
		t.Fatalf("suspended Google sign-in: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/admin/people/reactivate", adminToken, M{"id": id}); r.Status != 200 || Str(r.Body, "status") != "active" {
		t.Fatalf("reactivate: %v", r.Body)
	}
	back := h.signIn("", "dev-priya")
	if back.Status != 200 || Str(Obj(back.Body, "record"), "id") != id {
		t.Fatalf("reactivated sign-in: %d %v", back.Status, back.Body)
	}
}

func TestRemovingAPersonKeepsHistory(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	token, profile := h.join("Priya")
	h.signIn(token, "dev-priya")
	id := Str(profile, "id")
	exec(t, h.app, `INSERT INTO plays (id, startedAt, endedAt, person, session, trackKey) VALUES ('play00000000077', 1, 2, {:id}, '2026-12-04', 'k')`, dbx.Params{"id": id})
	exec(t, h.app, `INSERT INTO track_likes (id, trackKey, person, votedAt) VALUES ('like00000000077', 'k', {:id}, 1)`, dbx.Params{"id": id})

	if r := h.post("/api/admin/people/remove", adminToken, M{"id": id}); Str(r.Body, "code") != "confirm" {
		t.Fatalf("removed without confirmation: %v", r.Body)
	}
	r := h.post("/api/admin/people/remove", adminToken, M{"id": id, "confirm": "Priya"})
	if r.Status != 200 || Str(r.Body, "status") != access.Removed || Str(r.Body, "name") != RemovedName || Str(r.Body, "email") != "" {
		t.Fatalf("remove: %d %v", r.Status, r.Body)
	}
	person := h.person(id)
	if links, _ := h.app.FindAllExternalAuthsByRecord(person); len(links) != 0 {
		t.Fatal("Google link kept")
	}
	var n struct {
		N int `db:"n"`
	}
	_ = h.app.DB().NewQuery(`SELECT (SELECT count(*) FROM plays WHERE person = {:id}) + (SELECT count(*) FROM track_likes WHERE person = {:id}) AS n`).Bind(dbx.Params{"id": id}).One(&n)
	if n.N != 2 {
		t.Fatalf("history lost: %d", n.N)
	}
	who, _ := h.server.Who([]string{id})
	if Str(Obj(who, id), "name") != RemovedName {
		t.Fatalf("history shows: %v", who)
	}
	// Signing in with the same Google account makes a new person.
	again := h.signIn("", "dev-priya")
	if again.Status != 200 || Str(Obj(again.Body, "record"), "id") == id {
		t.Fatalf("removed account came back: %d %v", again.Status, again.Body)
	}
	// Removed people are hidden unless asked for.
	list := h.get("/api/admin/people", adminToken)
	for _, item := range List(list.Body, "items") {
		if Str(item.(M), "id") == id {
			t.Fatal("removed person listed")
		}
	}
	if r := h.get("/api/admin/people?status=removed", adminToken); len(List(r.Body, "items")) != 1 {
		t.Fatalf("removed filter: %v", r.Body)
	}
}

func TestPeopleListAndRenames(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	priya, profile := h.join("Priya")
	priya = Str(h.signIn(priya, "dev-priya").Body, "token")
	h.join("Gus")
	if r := h.post("/api/request", priya, M{"track": track}); r.Status != 200 {
		t.Fatalf("request: %v", r.Body)
	}
	// Renaming keeps everything owned by id.
	if r := h.post("/api/join", priya, M{"name": "P"}); r.Status != 200 {
		t.Fatalf("rename: %v", r.Body)
	}
	queue := List(h.get("/api/queue", "").Body, "queue")
	if len(queue) != 1 || Str(queue[0].(M), "person") != Str(profile, "id") {
		t.Fatalf("rename broke the queue: %v", queue)
	}

	all := h.get("/api/admin/people", adminToken)
	if all.Status != 200 || ToFloat(all.Body["total"]) != 3 {
		t.Fatalf("people: %d %v", all.Status, all.Body)
	}
	accounts := h.get("/api/admin/people?kind=account", adminToken)
	items := List(accounts.Body, "items")
	if len(items) != 1 || Str(items[0].(M), "email") != "priya@example.com" ||
		Str(List(items[0].(M), "identities")[0].(M), "provider") != "google" {
		t.Fatalf("accounts: %v", accounts.Body)
	}
	if r := h.get("/api/admin/people?kind=guest&q=gu", adminToken); ToFloat(r.Body["total"]) != 1 {
		t.Fatalf("guest search: %v", r.Body)
	}
	if r := h.get("/api/admin/people?role=admin", adminToken); ToFloat(r.Body["total"]) != 1 {
		t.Fatalf("role filter: %v", r.Body)
	}
	if r := h.get("/api/admin/people?role=owner", adminToken); r.Status != 400 {
		t.Fatalf("bad role filter: %d", r.Status)
	}
	roles := h.get("/api/admin/roles", adminToken)
	if len(List(roles.Body, "roles")) != 3 || len(List(roles.Body, "permissions")) != len(access.Registry) {
		t.Fatalf("roles: %v", roles.Body)
	}
}

func TestConcurrentInvitationRedemption(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	h.set(settings.AccessGuests, false)
	made := h.post("/api/admin/invitations", adminToken, M{"role": "member", "maxUses": 3})
	token := Str(made.Body, "token")
	if made.Status != 200 || token == "" || Str(made.Body, "link") == "" {
		t.Fatalf("invite: %d %v", made.Status, made.Body)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	ok, refused := 0, 0
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := h.post("/api/join", "", M{"name": "Guest " + string(rune('A'+i)), "invitation": token})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Status == 200 && Str(r.Body, "role") == "member":
				ok++
			case r.Status == 403 && Str(r.Body, "code") == "invitation_used":
				refused++
			default:
				t.Errorf("unexpected: %d %v", r.Status, r.Body)
			}
		}()
	}
	wg.Wait()
	if ok != 3 || refused != 17 {
		t.Fatalf("redeemed %d, refused %d", ok, refused)
	}
	var uses []struct {
		N int `db:"n"`
	}
	_ = h.app.DB().NewQuery(`SELECT count(*) AS n FROM invitation_uses`).All(&uses)
	if uses[0].N != 3 {
		t.Fatalf("uses recorded: %d", uses[0].N)
	}
	if r := h.get("/api/invitations/"+token, ""); Str(r.Body, "state") != InvitationUsed {
		t.Fatalf("preview: %v", r.Body)
	}
}

func TestInvitationStates(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	h.set(settings.AccessGuests, false)
	if r := h.get("/api/invitations/not-a-real-token", ""); Str(r.Body, "state") != InvitationInvalid || r.Status != 200 {
		t.Fatalf("invalid: %v", r.Body)
	}
	revoked := h.post("/api/admin/invitations", adminToken, M{"role": "guest"})
	if r := h.post("/api/admin/invitations/revoke", adminToken, M{"id": Str(Obj(revoked.Body, "invitation"), "id")}); Str(r.Body, "state") != InvitationRevoked {
		t.Fatalf("revoke: %v", r.Body)
	}
	if r := h.post("/api/join", "", M{"name": "X", "invitation": Str(revoked.Body, "token")}); Str(r.Body, "code") != "invitation_revoked" {
		t.Fatalf("revoked join: %v", r.Body)
	}
	short := h.post("/api/admin/invitations", adminToken, M{"role": "guest", "expiresInHours": 1})
	preview := h.get("/api/invitations/"+Str(short.Body, "token"), "")
	if Str(preview.Body, "state") != InvitationValid || Str(preview.Body, "role") != "guest" || Obj(preview.Body, "methods") == nil {
		t.Fatalf("valid preview: %v", preview.Body)
	}
	later := h.server.Cfg.Now().Add(2 * time.Hour)
	h.server.Cfg.Now = func() time.Time { return later }
	if r := h.post("/api/join", "", M{"name": "X", "invitation": Str(short.Body, "token")}); Str(r.Body, "code") != "invitation_expired" {
		t.Fatalf("expired join: %v", r.Body)
	}
	// Reusable links need the policy; email invitations are single-use and checked.
	if r := h.post("/api/admin/invitations", adminToken, M{"role": "member", "maxUses": 0}); Str(r.Body, "code") != "reusable_off" {
		t.Fatalf("reusable without policy: %v", r.Body)
	}
	h.set(settings.AuthReusableInvitations, true)
	if r := h.post("/api/admin/invitations", adminToken, M{"role": "member", "maxUses": 0}); r.Status != 200 {
		t.Fatalf("reusable: %v", r.Body)
	}
	forPriya := h.post("/api/admin/invitations", adminToken, M{"role": "member", "email": "priya@example.com"})
	if r := h.post("/api/join", "", M{"name": "Not Priya", "invitation": Str(forPriya.Body, "token")}); Str(r.Body, "code") != "invitation_email" {
		t.Fatalf("email invitation as a guest: %v", r.Body)
	}
	// Admin invitations only from people who cover the role (a member can't invite at all).
	if r := h.get("/api/admin/invitations", adminToken); len(List(r.Body, "items")) != 4 {
		t.Fatalf("list: %v", r.Body)
	}
}

func TestGuestUpgradesKeepHistory(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	h.set(settings.AuthPassword, true)
	token, profile := h.join("Gus")
	id := Str(profile, "id")
	if r := h.post("/api/request", token, M{"track": track}); r.Status != 200 {
		t.Fatalf("request: %v", r.Body)
	}
	exec(t, h.app, `INSERT INTO plays (id, startedAt, endedAt, person, session, trackKey) VALUES ('play00000000088', 1, 2, {:id}, '2026-12-04', 'k')`, dbx.Params{"id": id})
	invite := h.post("/api/admin/invitations", adminToken, M{"role": "member", "email": "gus@example.org"})
	reg := h.post("/api/auth/register", token, M{"email": "Gus@Example.org", "password": "correct horse battery", "invitation": Str(invite.Body, "token")})
	if reg.Status != 200 || Str(reg.Body, "id") != id || Bool(reg.Body, "guest") || Str(reg.Body, "role") != "member" {
		t.Fatalf("register: %d %v", reg.Status, reg.Body)
	}
	queue := List(h.get("/api/queue", "").Body, "queue")
	if len(queue) != 1 || Str(queue[0].(M), "person") != id {
		t.Fatalf("requests lost: %v", queue)
	}
	if h.person(id).GetString(fieldInvitation) == "" {
		t.Fatal("invitation not recorded")
	}
	// Password sign-in, from a new browser.
	signed := h.post("/api/collections/people/auth-with-password", "", M{"identity": "gus@example.org", "password": "correct horse battery"})
	if signed.Status != 200 || Str(Obj(signed.Body, "record"), "id") != id {
		t.Fatalf("password sign-in: %d %v", signed.Status, signed.Body)
	}
	// A guest in another browser signing in brings their waiting requests along.
	other, _ := h.join("Laptop")
	h.post("/api/request", other, M{"track": trackN(2)})
	moved := h.do(http.MethodPost, "/api/collections/people/auth-with-password", other, M{"identity": "gus@example.org", "password": "correct horse battery"})
	if moved.Status != 200 {
		t.Fatalf("guest browser sign-in: %v", moved.Body)
	}
	for _, item := range List(h.get("/api/queue", "").Body, "queue") {
		if Str(item.(M), "person") != id {
			t.Fatalf("guest's request stayed behind: %v", item)
		}
	}
}

func TestRegistrationPolicy(t *testing.T) {
	h := newHarness(t)
	body := M{"name": "Nia", "email": "nia@example.org", "password": "long enough password"}
	if r := h.post("/api/auth/register", "", body); Str(r.Body, "code") != "method_off" {
		t.Fatalf("password off: %v", r.Body)
	}
	h.set(settings.AuthPassword, true)
	h.set(settings.AuthAllowedDomains, []string{"example.com"})
	if r := h.post("/api/auth/register", "", body); Str(r.Body, "code") != "domain" {
		t.Fatalf("other domain: %v", r.Body)
	}
	h.set(settings.AuthAllowedDomains, []string{})
	h.set(settings.AuthRegistration, settings.RegistrationInvitation)
	if r := h.post("/api/auth/register", "", body); Str(r.Body, "code") != "invitation_required" {
		t.Fatalf("invitation mode: %v", r.Body)
	}
	// Google follows the same policy for new accounts; existing ones still sign in.
	if r := h.signIn("", "dev-sam"); Str(r.Body, "code") != "invitation_required" {
		t.Fatalf("new Google account in invitation mode: %d %v", r.Status, r.Body)
	}
	h.set(settings.AuthRegistration, settings.RegistrationOpen)
	h.set(settings.AuthDefaultRole, "guest")
	r := h.post("/api/auth/register", "", body)
	if r.Status != 200 || Str(r.Body, "role") != "guest" || Bool(r.Body, "guest") {
		t.Fatalf("open registration with guest default: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/auth/register", "", body); Str(r.Body, "code") != "email_taken" {
		t.Fatalf("duplicate: %v", r.Body)
	}
	if r := h.post("/api/auth/register", "", M{"name": "Z", "email": "z@example.org", "password": "short"}); r.Status != 400 {
		t.Fatalf("short password: %v", r.Body)
	}
	h.set(settings.AuthRegistration, settings.RegistrationClosed)
	if r := h.signIn("", "dev-sam"); Str(r.Body, "code") != "registration_closed" {
		t.Fatalf("closed: %v", r.Body)
	}
	// Verification on: unverified password accounts can't sign in. Needs email.
	if err := h.server.checkAuthChange(map[string]any{settings.AuthEmailVerification: true}); err == nil {
		t.Fatal("verification allowed without email delivery")
	}
	h.set(settings.AuthEmailVerification, true)
	if r := h.post("/api/collections/people/auth-with-password", "", M{"identity": "nia@example.org", "password": "long enough password"}); Str(r.Body, "code") != "unverified" {
		t.Fatalf("unverified sign-in: %d %v", r.Status, r.Body)
	}
	h.set(settings.AuthPassword, false)
	if r := h.post("/api/collections/people/auth-with-password", "", M{"identity": "nia@example.org", "password": "long enough password"}); r.Status < 400 {
		t.Fatalf("password sign-in while off: %d", r.Status)
	}
	// Without email, reset is refused plainly.
	h.set(settings.AuthPassword, true)
	if r := h.post("/api/collections/people/request-password-reset", "", M{"email": "nia@example.org"}); Str(r.Body, "code") != "email_off" {
		t.Fatalf("reset without email: %d %v", r.Status, r.Body)
	}
	methods := h.get("/api/auth/methods", "").Body
	if !Bool(methods, "password") || Bool(methods, "passwordReset") || !Bool(methods, "google") {
		t.Fatalf("methods: %v", methods)
	}
}

func TestInvitedGoogleSignIn(t *testing.T) {
	h := newHarness(t)
	adminToken, _ := h.admin("Ada")
	h.set(settings.AuthRegistration, settings.RegistrationInvitation)
	invite := h.post("/api/admin/invitations", adminToken, M{"role": "admin", "email": "sam@example.com"})
	r := h.signInWith("", "dev-sam", M{"invitation": Str(invite.Body, "token")})
	if r.Status != 200 {
		t.Fatalf("invited sign-in: %d %v", r.Status, r.Body)
	}
	sam := h.person(Str(Obj(r.Body, "record"), "id"))
	if access.RoleOf(sam) != access.Administrator {
		t.Fatalf("invited role: %s", access.RoleOf(sam))
	}
	if r := h.get("/api/invitations/"+Str(invite.Body, "token"), ""); Str(r.Body, "state") != InvitationUsed {
		t.Fatalf("invitation spent: %v", r.Body)
	}
	// A failed sign-in gives its reserved use back.
	other := h.post("/api/admin/invitations", adminToken, M{"role": "member", "email": "nobody@example.com"})
	if r := h.signInWith("", "dev-priya", M{"invitation": Str(other.Body, "token")}); Str(r.Body, "code") != "invitation_email" {
		t.Fatalf("wrong email: %v", r.Body)
	}
	if r := h.get("/api/invitations/"+Str(other.Body, "token"), ""); Str(r.Body, "state") != InvitationValid {
		t.Fatalf("use not given back: %v", r.Body)
	}
}

func TestAdminKeepsAWayToSignIn(t *testing.T) {
	h := newHarness(t)
	token, profile := h.join("Ada")
	signed := h.signIn(token, "dev-priya")
	token = Str(signed.Body, "token")
	if err := access.Grant(h.app, Str(profile, "id")); err != nil {
		t.Fatal(err)
	}
	r := h.post("/api/admin/settings", token, M{"key": settings.AuthGoogle, "value": false})
	if r.Status != http.StatusConflict || Str(r.Body, "code") != "sign_in_lockout" {
		t.Fatalf("switched off the only method: %d %v", r.Status, r.Body)
	}
	h.set(settings.AuthPassword, true)
	chosen := h.post("/api/me/password", token, M{"password": "a fine long password"})
	if chosen.Status != 200 {
		t.Fatalf("set password: %d %v", chosen.Status, chosen.Body)
	}
	token = Str(chosen.Body, "token")
	if r := h.post("/api/admin/settings", token, M{"key": settings.AuthGoogle, "value": false}); r.Status != 200 {
		t.Fatalf("with a password left: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/admin/settings", token, M{"key": settings.AuthPassword, "value": false}); Str(r.Body, "code") != "sign_in_lockout" {
		t.Fatalf("switched off the last method: %v", r.Body)
	}
}

func TestSetupLifecycle(t *testing.T) {
	h := newHarness(t)
	state := h.get("/api/setup", "")
	if Bool(state.Body, "complete") || Bool(state.Body, "admin") || Bool(state.Body, "claimable") {
		t.Fatalf("fresh: %v", state.Body)
	}
	var code string
	h.server.bootstrap, code = access.NewBootstrap()
	if !Bool(h.get("/api/setup", "").Body, "claimable") {
		t.Fatal("not claimable with a code")
	}
	// Steps need an administrator: a visitor can't touch them.
	visitor, _ := h.join("Visitor")
	if r := h.post("/api/setup/steps/instance", visitor, M{"values": M{settings.InstanceName: "Mine"}}); r.Status != http.StatusForbidden {
		t.Fatalf("visitor saved a step: %d", r.Status)
	}
	claim := M{"code": "wrong", "name": "Ada", "email": "ada@example.org", "password": "a long password here"}
	if r := h.post("/api/setup/claim", "", claim); Str(r.Body, "code") != "bad_code" {
		t.Fatalf("wrong code: %v", r.Body)
	}
	claim["code"] = code
	claimed := h.post("/api/setup/claim", "", claim)
	admin := Str(claimed.Body, "token")
	if claimed.Status != 200 || Str(claimed.Body, "role") != "admin" || !h.server.Settings.Bool(settings.AuthPassword) {
		t.Fatalf("claim: %d %v", claimed.Status, claimed.Body)
	}
	if r := h.post("/api/setup/claim", "", M{"code": code, "name": "Eve", "email": "eve@example.org", "password": "another long one"}); Str(r.Body, "code") != "setup_claimed" {
		t.Fatalf("second claim: %v", r.Body)
	}
	if r := h.post("/api/setup/complete", admin, M{}); Str(r.Body, "code") != "setup_incomplete" {
		t.Fatalf("completed early: %v", r.Body)
	}
	steps := h.get("/api/setup", admin)
	if len(List(List(steps.Body, "steps")[1].(M), "settings")) != 3 {
		t.Fatalf("admin sees step settings: %v", steps.Body)
	}
	if r := h.post("/api/setup/steps/instance", admin, M{"values": M{settings.InstanceName: "Studio", settings.TermsRoom: "studio"}}); r.Status != 200 {
		t.Fatalf("instance step: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/setup/steps/sign-in", admin, M{"values": M{settings.InstanceName: "Sneaky"}}); r.Status != 400 {
		t.Fatalf("a step saved another step's setting: %d", r.Status)
	}
	if r := h.post("/api/setup/steps/sign-in", admin, M{"values": M{settings.AuthPassword: false}}); Str(r.Body, "code") != "sign_in_lockout" {
		t.Fatalf("setup locked the admin out: %v", r.Body)
	}
	// Invalid values save nothing at all.
	if r := h.post("/api/setup/steps/sign-in", admin, M{"values": M{settings.AccessGuests: false, settings.AuthRegistration: "maybe"}}); r.Status != 400 || !h.server.Settings.Bool(settings.AccessGuests) {
		t.Fatalf("partial save: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/setup/steps/sign-in", admin, M{"values": M{settings.AuthRegistration: "invitation"}}); r.Status != 200 {
		t.Fatalf("sign-in step: %v", r.Body)
	}
	// Resumable: the done steps are stored.
	if done := h.server.Settings.List(settings.SetupSteps); len(done) != 2 {
		t.Fatalf("steps done: %v", done)
	}
	if r := h.post("/api/setup/complete", admin, M{}); r.Status != 200 || !Bool(r.Body, "complete") {
		t.Fatalf("complete: %v", r.Body)
	}
	if r := h.post("/api/setup/steps/instance", admin, M{"values": M{settings.InstanceName: "Again"}}); Str(r.Body, "code") != "setup_complete" {
		t.Fatalf("setup after completion: %v", r.Body)
	}
	// Other parts of Fair Play add steps; bad ones are refused.
	if err := h.server.RegisterSetupStep(SetupStep{ID: StepAdmin, Title: "Again"}); err == nil {
		t.Fatal("duplicate step")
	}
	if err := h.server.RegisterSetupStep(SetupStep{ID: "player", Title: "Player", Settings: []string{"player.nothing"}}); err == nil {
		t.Fatal("step with an unknown setting")
	}
}

func TestLegacyBrowserTokensRetire(t *testing.T) {
	h := newHarness(t)
	legacy := "a-browser-token-from-the-python-server"
	// Joining with a legacy token in the body no longer records it.
	joined := h.post("/api/join", "", M{"name": "New", "token": legacy})
	var n struct {
		N int `db:"n"`
	}
	_ = h.app.DB().NewQuery(`SELECT count(*) AS n FROM legacy_devices`).One(&n)
	if joined.Status != 200 || n.N != 0 {
		t.Fatalf("legacy device recorded: %d", n.N)
	}
	_, old := h.join("Old timer")
	digest, _ := legacyDigest(legacy)
	exec(t, h.app, `INSERT INTO legacy_devices (token, person) VALUES ({:token}, {:person})`, dbx.Params{"token": digest, "person": Str(old, "id")})
	// A legacy token no longer acts for anyone outside the exchange.
	if r := h.post("/api/request", "", M{"track": track, "token": legacy}); r.Status != 400 {
		t.Fatalf("legacy token requested: %d %v", r.Status, r.Body)
	}
	me := h.post("/api/me", "", M{"token": legacy})
	if me.Status != 200 || Str(me.Body, "id") != Str(old, "id") {
		t.Fatalf("exchange: %v", me.Body)
	}
	if again := h.post("/api/me", "", M{"token": legacy}); again.Status != 400 {
		t.Fatal("a legacy token was exchanged twice")
	}
}

func TestSignInIsRateLimited(t *testing.T) {
	h := newHarness(t)
	limited := false
	for range limitJoin.max + 1 {
		if r := h.post("/api/join", "", M{"name": "Flood"}); r.Status == http.StatusTooManyRequests {
			limited = Str(r.Body, "code") == "rate_limited"
		}
	}
	if !limited {
		t.Fatal("joins were not limited")
	}
	h.set(settings.AuthPassword, true)
	limited = false
	for range limitPassword.max + 1 {
		r := h.post("/api/collections/people/auth-with-password", "", M{"identity": "x@example.org", "password": "wrong password!"})
		limited = limited || r.Status == http.StatusTooManyRequests
		if r.Status != http.StatusTooManyRequests && r.Status != 400 {
			t.Fatalf("attempt: %d %v", r.Status, r.Body)
		}
	}
	if !limited {
		t.Fatal("password attempts were not limited")
	}
}

func TestEachPublicOriginAnswersForItself(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.PublicOrigins = []string{"https://jukebox.example.org", "https://radio.example.net"}
		c.PublicOrigin = c.PublicOrigins[0]
	})
	req := httptest.NewRequest(http.MethodPost, "https://radio.example.net/api/sign-in", nil)
	e := &core.RequestEvent{App: h.app}
	e.Request = req
	if got := h.server.origin(e); got != "https://radio.example.net" {
		t.Fatalf("origin: %s", got)
	}
	e.Request = httptest.NewRequest(http.MethodPost, "http://unknown.example/api/sign-in", nil)
	if got := h.server.origin(e); got != "https://jukebox.example.org" {
		t.Fatalf("fallback origin: %s", got)
	}
}

// signInWith is harness.signIn with PocketBase createData (an invitation).
func (h *harness) signInWith(token, account string, create M) response {
	h.t.Helper()
	provider := h.post("/api/sign-in", token, M{}).Body
	redirect := Str(provider, "redirectURL")
	choose := h.google.URL + "/choose?" + url.Values{"account": {account}, "redirect_uri": {redirect},
		"state": {Str(provider, "state")}}.Encode()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(choose)
	if err != nil {
		h.t.Fatal(err)
	}
	resp.Body.Close()
	location, _ := url.Parse(resp.Header.Get("Location"))
	return h.post("/api/collections/people/auth-with-oauth2", token, M{"provider": "google", "createData": create,
		"code": location.Query().Get("code"), "codeVerifier": Str(provider, "codeVerifier"), "redirectURL": redirect})
}
