package jukebox

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"os"
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/mails"
	"github.com/pocketbase/pocketbase/tools/security"
	"golang.org/x/oauth2"
)

// Identity: everyone is a record in the people auth collection, owned by its
// stable record id. A guest is created by /api/join and known only by the
// PocketBase auth token its browser holds. A person becomes an account by
// signing in with Google (PocketBase's OAuth2 flow, sent with the guest's
// token) or by registering an email and password (/api/auth/register): both
// upgrade the guest's record in place, so requests, likes, music accounts and
// history stay theirs. Signing in to an account that already exists moves the
// guest's waiting requests to it instead.
//
// Who may sign in how is policy (identity_policy.go); invitations are in
// invitations.go, people management in people.go.

var errJoinFirst = &UserError{Msg: "Add your name first."}

var lookupEnv = os.LookupEnv

// legacyDigest is the Python server's device digest of a browser token.
func legacyDigest(token any) (string, bool) {
	text, ok := token.(string)
	if !ok || len(text) < 20 || len(text) > 200 {
		return "", false
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:]), true
}

// Person is the request's person: the active PocketBase auth record. body is
// unused; legacy browser tokens are exchanged only by /api/me.
func (s *Server) Person(e *core.RequestEvent, _ M) (*core.Record, error) {
	if person := s.Actor(e).Person; person != nil {
		return person, nil
	}
	return nil, errJoinFirst
}

// Profile is a person as they see themselves (with their email), with their
// role, what it lets them do and how they can sign in.
func (s *Server) Profile(person *core.Record) M {
	role := access.RoleOf(person)
	identities := []string{}
	if person.GetBool(fieldPasswordSet) {
		identities = append(identities, MethodPassword)
	}
	if auths, err := s.App.FindAllExternalAuthsByRecord(person); err == nil {
		for _, a := range auths {
			identities = append(identities, a.Provider())
		}
	}
	return M{"id": person.Id, "name": person.GetString("name"), "guest": person.GetBool("guest"),
		"fullName": person.GetString("fullName"), "email": person.Email(), "avatar": s.avatar(person),
		"verified": person.Verified(), "identities": identities,
		"role": string(role), "permissions": s.Grants(role).List()}
}

// WithToken adds a fresh auth token, so a browser keeps (or first gets) a PocketBase session.
func (s *Server) WithToken(person *core.Record) (M, error) {
	token, err := person.NewAuthToken()
	if err != nil {
		return nil, err
	}
	return With(s.Profile(person), "token", token), nil
}

func (s *Server) avatar(person *core.Record) string {
	if picture := person.GetString("picture"); picture != "" {
		return s.AvatarURL(picture)
	}
	return ""
}

// Who is the public identity of people shown in the queue: never their email.
func (s *Server) Who(ids []string) (M, error) {
	seen, unique := map[string]bool{}, []string{}
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	out := M{}
	if len(unique) == 0 {
		return out, nil
	}
	records, err := s.App.FindRecordsByIds(People, unique)
	if err != nil {
		return nil, err
	}
	for _, r := range records {
		out[r.Id] = M{"name": r.GetString("name"), "guest": r.GetBool("guest"),
			"fullName": r.GetString("fullName"), "avatar": s.avatar(r)}
	}
	return out, nil
}

// Join names this browser's person, creating a guest when it has none. A
// new guest needs guests switched on, or an invitation (body "invitation").
func (s *Server) Join(e *core.RequestEvent, body M) (M, error) {
	name := Clean(body["name"], 40)
	if name == "" {
		return nil, userErr("Enter your name.")
	}
	s.identityMu.Lock()
	defer s.identityMu.Unlock()
	if current := s.Actor(e).Person; current != nil {
		person, err := s.App.FindRecordById(People, current.Id)
		if err != nil {
			return nil, err
		}
		person.Set("name", name)
		if err := s.App.Save(person); err != nil {
			return nil, err
		}
		return s.WithToken(person)
	}
	if err := s.limited(e, limitJoin); err != nil {
		return nil, err
	}
	token := Str(body, "invitation")
	if token == "" && !s.Settings.Bool(settings.AccessGuests) {
		return nil, &PlayerError{Msg: "Sign in to join.", Status: 403, Code: "guests_off"}
	}
	var person *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		var invitation *core.Record
		if token != "" {
			var err error
			if invitation, err = s.redeemInvitation(tx, token, ""); err != nil {
				return err
			}
		}
		people, err := tx.FindCollectionByNameOrId(People)
		if err != nil {
			return err
		}
		person = core.NewRecord(people)
		person.Set("guest", true)
		person.Set("name", name)
		person.SetRandomPassword()
		if err := tx.Save(person); err != nil {
			return err
		}
		if invitation != nil {
			return s.applyInvitation(tx, person, invitation, MethodGuest)
		}
		return nil
	})
	if r, ok := asRefusal(err); ok {
		return nil, refusalError(r, http.StatusForbidden)
	}
	if err != nil {
		return nil, err
	}
	return s.WithToken(person)
}

// Me is this browser's profile with a refreshed token. A browser from the
// Python server, with no PocketBase session yet, sends its old device token
// once: it is exchanged for a session and forgotten.
func (s *Server) Me(e *core.RequestEvent, body M) (M, error) {
	if person := s.Actor(e).Person; person != nil {
		return s.WithToken(person)
	}
	digest, ok := legacyDigest(body["token"])
	if !ok {
		return nil, errJoinFirst
	}
	if err := s.limited(e, limitLegacy); err != nil {
		return nil, err
	}
	var person *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		var row struct {
			Person string `db:"person"`
		}
		if err := tx.DB().Select("person").From(LegacyDevices).Where(dbx.HashExp{"token": digest}).One(&row); err != nil {
			return err
		}
		found, err := tx.FindRecordById(People, row.Person)
		if err != nil {
			return err
		}
		if found.GetString(access.StatusField) != access.Active {
			return sql.ErrNoRows
		}
		person = found
		_, err = tx.DB().Delete(LegacyDevices, dbx.HashExp{"token": digest}).Execute()
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errJoinFirst
	}
	if err != nil {
		return nil, err
	}
	return s.WithToken(person)
}

// register makes an email and password account, upgrading the caller's
// guest record in place when there is one.
func (s *Server) register(e *core.RequestEvent, body M) (any, error) {
	view := s.authView(nil)
	if !view.password {
		return nil, refusalError(refuseMethod, http.StatusForbidden)
	}
	email := strings.ToLower(strings.TrimSpace(Str(body, "email")))
	if err := s.limited(e, limitRegister, "email:"+email); err != nil {
		return nil, err
	}
	if address, err := mail.ParseAddress(email); err != nil || address.Address != email || len(email) > 254 {
		return nil, userErr("Enter a valid email address.")
	}
	password := Str(body, "password")
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	name := Clean(body["name"], 40)
	token := Str(body, "invitation")
	caller := s.Actor(e).Person
	if caller != nil && !caller.GetBool("guest") {
		return nil, userErr("You already have an account.")
	}
	if name == "" && caller != nil {
		name = caller.GetString("name")
	}
	if name == "" {
		return nil, userErr("Enter your name.")
	}
	s.identityMu.Lock()
	defer s.identityMu.Unlock()
	var person *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		var invitation *core.Record
		if token != "" {
			var err error
			if invitation, err = s.redeemInvitation(tx, token, email); err != nil {
				return err
			}
		}
		if err := s.registrationAllowed(view, email, invitation != nil); err != nil {
			return err
		}
		if _, err := tx.FindAuthRecordByEmail(People, email); err == nil {
			return &PlayerError{Msg: "An account already uses that email. Sign in instead.", Status: http.StatusConflict, Code: "email_taken"}
		}
		if caller != nil {
			fresh, err := tx.FindRecordById(People, caller.Id)
			if err != nil {
				return err
			}
			person = fresh
		} else {
			people, err := tx.FindCollectionByNameOrId(People)
			if err != nil {
				return err
			}
			person = core.NewRecord(people)
		}
		person.Set("name", name)
		person.Set("guest", false)
		person.SetEmail(email)
		person.SetVerified(false)
		person.SetPassword(password)
		person.Set(fieldPasswordSet, true)
		if invitation == nil && view.defaultRole == access.Guest {
			person.Set(access.RoleField, string(access.Guest))
		} else if access.RoleOf(person) == access.Guest && invitation == nil {
			person.Set(access.RoleField, "") // the guest's default no longer applies
		}
		if err := tx.Save(person); err != nil {
			return err
		}
		if invitation != nil {
			return s.applyInvitation(tx, person, invitation, MethodPassword)
		}
		return nil
	})
	if r, ok := asRefusal(err); ok {
		return nil, refusalError(r, http.StatusForbidden)
	}
	if err != nil {
		return nil, err
	}
	s.queueChanged()
	if view.verification && s.emailDelivery() {
		if err := mails.SendRecordVerification(s.App, person); err != nil {
			s.App.Logger().Error("verification email", "error", err)
		}
		return M{"verify": true, "email": email}, nil
	}
	return s.WithToken(person)
}

// checkPassword is the password rule for every way of choosing one.
func checkPassword(password string) error {
	if n := len([]rune(password)); n < 10 || len(password) > 71 {
		return userErr("Use a password of 10 to 71 characters.")
	}
	return nil
}

// setPassword lets a person with an account choose or change their password.
func (s *Server) setPassword(e *core.RequestEvent, body M) (any, error) {
	actor := s.Actor(e).Person
	if actor == nil {
		return nil, errJoinFirst
	}
	if !s.Settings.Bool(settings.AuthPassword) {
		return nil, refusalError(refuseMethod, http.StatusForbidden)
	}
	if err := s.limited(e, limitPassword, "person:"+actor.Id); err != nil {
		return nil, err
	}
	person, err := s.App.FindRecordById(People, actor.Id)
	if err != nil {
		return nil, err
	}
	if person.GetBool("guest") || person.Email() == "" {
		return nil, userErr("Register an account to choose a password.")
	}
	if person.GetBool(fieldPasswordSet) && !person.ValidatePassword(Str(body, "current")) {
		return nil, &PlayerError{Msg: "Your current password isn't right.", Status: http.StatusForbidden, Code: "wrong_password"}
	}
	password := Str(body, "password")
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	person.SetPassword(password)
	person.Set(fieldPasswordSet, true)
	if err := s.App.Save(person); err != nil {
		return nil, err
	}
	// The new token key signs out every other browser; this one continues.
	return s.WithToken(person)
}

// signIn starts the browser's PKCE flow using the same provider as PocketBase.
func (s *Server) signIn(e *core.RequestEvent, _ M) (any, error) {
	if !s.authView(nil).google {
		return nil, userErr("Google sign-in isn’t set up.")
	}
	if err := s.limited(e, limitOAuth); err != nil {
		return nil, err
	}
	collection, err := s.App.FindCollectionByNameOrId(People)
	if err != nil {
		return nil, err
	}
	config, ok := collection.OAuth2.GetProviderConfig("google")
	if !ok {
		return nil, userErr("Google sign-in isn’t set up.")
	}
	provider, err := config.InitProvider()
	if err != nil {
		return nil, err
	}
	state, verifier := security.RandomString(32), security.RandomString(43)
	redirect := s.origin(e) + "/auth/google/callback"
	options := []oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("redirect_uri", redirect),
		oauth2.SetAuthURLParam("prompt", "select_account"),
		oauth2.S256ChallengeOption(verifier),
	}
	if workspace := s.Settings.List(settings.AuthGoogleWorkspace); len(workspace) == 1 {
		options = append(options, oauth2.SetAuthURLParam("hd", workspace[0]))
	} else if len(workspace) > 1 {
		options = append(options, oauth2.SetAuthURLParam("hd", "*"))
	}
	return M{"url": provider.BuildAuthURL(state, options...), "state": state, "codeVerifier": verifier, "redirectURL": redirect}, nil
}

// signOut forgets a legacy browser token. A PocketBase session ends when the
// browser drops its token; /api/me/sessions/revoke ends all of them.
func (s *Server) signOut(_ *core.RequestEvent, body M) (any, error) {
	if digest, ok := legacyDigest(body["token"]); ok {
		s.mu.Lock()
		_, err := s.App.DB().Delete(LegacyDevices, dbx.HashExp{"token": digest}).Execute()
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	return M{"signedOut": true}, nil
}

// signInRefused answers like PocketBase's own errors, plus a code the browser maps to its message.
func signInRefused(e *core.RequestEvent, r *refusal) error {
	return e.JSON(http.StatusForbidden, M{"status": http.StatusForbidden, "message": r.msg, "code": r.code, "data": M{}})
}

// hookError answers from inside a PocketBase hook: PocketBase shows only
// its own errors, so Fair Play's are written as JSON in its shape.
func hookError(e *core.RequestEvent, err error) error {
	var p *PlayerError
	if errors.As(err, &p) {
		return e.JSON(p.Status, M{"status": p.Status, "message": p.Msg, "code": p.Code, "data": M{}})
	}
	return err
}

func rawString(raw map[string]any, key string) string {
	text, _ := raw[key].(string)
	return text
}

func truncate(text string, n int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > n {
		runes = runes[:n]
	}
	return string(runes)
}

const signInKey = "fairplay.sign-in"

// signInState carries what the OAuth2 check decided to the auth response.
type signInState struct {
	google            bool
	fullName, picture string
	guestID           string       // a guest whose waiting requests follow the person
	invitation        *core.Record // reserved; applied once the record exists
}

// BindSignIn installs the checks on PocketBase's own auth routes: Google
// (OAuth2), password sign-in, refreshing a session, password reset and
// email verification, and email changes (refused).
func (s *Server) BindSignIn(app core.App) {
	app.OnRecordAuthWithOAuth2Request(People).BindFunc(func(e *core.RecordAuthWithOAuth2RequestEvent) error {
		if err := s.limited(e.RequestEvent, limitOAuth); err != nil {
			return hookError(e.RequestEvent, err)
		}
		state, err := s.checkGoogle(e)
		if r, ok := asRefusal(err); ok {
			return signInRefused(e.RequestEvent, r)
		}
		if err != nil {
			return err
		}
		e.Set(signInKey, state)
		if err := e.Next(); err != nil {
			if state.invitation != nil {
				s.releaseInvitation(state.invitation.Id)
			}
			return err
		}
		return nil
	})
	app.OnRecordAuthWithPasswordRequest(People).BindFunc(func(e *core.RecordAuthWithPasswordRequestEvent) error {
		if !s.Settings.Bool(settings.AuthPassword) {
			return signInRefused(e.RequestEvent, refuseMethod)
		}
		if err := s.limited(e.RequestEvent, limitPassword, "account:"+strings.ToLower(e.Identity)); err != nil {
			return hookError(e.RequestEvent, err)
		}
		state := signInState{}
		if e.Auth != nil && e.Auth.Collection().Name == People && e.Auth.GetBool("guest") {
			state.guestID = e.Auth.Id
		}
		e.Set(signInKey, state)
		return e.Next()
	})
	app.OnRecordAuthRequest(People).BindFunc(func(e *core.RecordAuthRequestEvent) error {
		if e.Record.GetString(access.StatusField) != access.Active {
			return signInRefused(e.RequestEvent, refuseSuspended)
		}
		if e.AuthMethod == core.MFAMethodPassword {
			if !e.Record.GetBool(fieldPasswordSet) {
				return signInRefused(e.RequestEvent, refuseMethod)
			}
			if s.Settings.Bool(settings.AuthEmailVerification) && !e.Record.Verified() {
				return signInRefused(e.RequestEvent, refuseUnverified)
			}
		}
		state, ok := e.Get(signInKey).(signInState)
		if !ok {
			return e.Next()
		}
		person, err := s.completeSignIn(e.App, e.Record.Id, state)
		if err != nil {
			return err
		}
		e.Record = person
		e.Meta = nil // The browser needs only the PocketBase token.
		s.queueChanged()
		return e.Next()
	})
	app.OnRecordAuthRefreshRequest(People).BindFunc(func(e *core.RecordAuthRefreshRequestEvent) error {
		if e.Record.GetString(access.StatusField) != access.Active {
			return signInRefused(e.RequestEvent, refuseSuspended)
		}
		return e.Next()
	})
	app.OnRecordRequestPasswordResetRequest(People).BindFunc(func(e *core.RecordRequestPasswordResetRequestEvent) error {
		if !s.emailDelivery() {
			return e.JSON(http.StatusConflict, M{"status": http.StatusConflict, "message": refuseEmailOff.msg, "code": refuseEmailOff.code, "data": M{}})
		}
		if err := s.limited(e.RequestEvent, limitReset, "account:"+e.Record.Id); err != nil {
			return hookError(e.RequestEvent, err)
		}
		if e.Record.GetString(access.StatusField) != access.Active || e.Record.GetBool("guest") {
			return e.NoContent(http.StatusNoContent) // as PocketBase answers for unknown addresses
		}
		return e.Next()
	})
	app.OnRecordConfirmPasswordResetRequest(People).BindFunc(func(e *core.RecordConfirmPasswordResetRequestEvent) error {
		if e.Record.GetString(access.StatusField) != access.Active {
			return signInRefused(e.RequestEvent, refuseSuspended)
		}
		e.Record.Set(fieldPasswordSet, true)
		return e.Next()
	})
	app.OnRecordRequestVerificationRequest(People).BindFunc(func(e *core.RecordRequestVerificationRequestEvent) error {
		if !s.emailDelivery() {
			return e.JSON(http.StatusConflict, M{"status": http.StatusConflict, "message": "Email isn't set up here.", "code": "email_off", "data": M{}})
		}
		if err := s.limited(e.RequestEvent, limitReset, "account:"+e.Record.Id); err != nil {
			return hookError(e.RequestEvent, err)
		}
		return e.Next()
	})
	app.OnRecordRequestEmailChangeRequest(People).BindFunc(func(e *core.RecordRequestEmailChangeRequestEvent) error {
		return signInRefused(e.RequestEvent, refuseEmailChanges)
	})
	// Any change to a person (role, status, token key) re-checks live access.
	app.OnRecordAfterUpdateSuccess(People).BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetString(access.StatusField) != e.Record.Original().GetString(access.StatusField) {
			if err := s.loadInactive(); err != nil {
				s.App.Logger().Error("inactive people", "error", err)
			}
		}
		s.accessChanged()
		return e.Next()
	})
}

// checkGoogle applies the sign-in policy to a Google identity before
// PocketBase links or creates a record, and decides which record it is.
func (s *Server) checkGoogle(e *core.RecordAuthWithOAuth2RequestEvent) (signInState, error) {
	view := s.authView(nil)
	state := signInState{google: true}
	if !view.google {
		return state, refuseMethod
	}
	raw := e.OAuth2User.RawUser
	email := strings.ToLower(e.OAuth2User.Email)
	if verified, _ := raw["email_verified"].(bool); !verified || email == "" {
		return state, refuseUnverified
	}
	if len(view.workspace) > 0 && !inDomains(rawString(raw, "hd"), view.workspace) {
		return state, refuseDomain
	}
	token, _ := e.CreateData["invitation"].(string)

	s.identityMu.Lock()
	defer s.identityMu.Unlock()
	var guest *core.Record
	if e.Auth != nil && e.Auth.Collection().Name == People && e.Auth.GetBool("guest") {
		current, err := s.App.FindRecordById(People, e.Auth.Id)
		if err != nil {
			return state, err
		}
		if current.GetBool("guest") && current.GetString(access.StatusField) == access.Active {
			guest = current
		}
	}
	link, err := e.App.FindFirstExternalAuthByExpr(dbx.HashExp{
		"collectionRef": e.Collection.Id, "provider": e.ProviderName, "providerId": e.OAuth2User.Id})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, err
	}
	var account *core.Record
	switch {
	case link != nil:
		account = e.Record // PocketBase found the linked record
	default:
		// An account with this (verified) email: Google joins it.
		if byEmail, err := e.App.FindAuthRecordByEmail(People, email); err == nil {
			account = byEmail
		}
	}
	if account != nil {
		if account.GetString(access.StatusField) != access.Active {
			return state, refuseSuspended
		}
		e.Record, e.IsNewRecord = account, false
		if guest != nil && guest.Id != account.Id {
			state.guestID = guest.Id
		}
	} else {
		// A new account: a guest upgrading, or someone new. Either is registration.
		e.Record, e.IsNewRecord = guest, guest == nil
	}
	if token != "" {
		invitation, err := s.reserveInvitation(token, email)
		if err != nil {
			return state, err
		}
		state.invitation = invitation
	}
	if account == nil {
		if err := s.registrationAllowed(view, email, state.invitation != nil); err != nil {
			if state.invitation != nil {
				s.releaseInvitation(state.invitation.Id)
			}
			return state, err
		}
	}

	fullName := truncate(e.OAuth2User.Name, 80)
	if fullName == "" {
		fullName = truncate(strings.Split(email, "@")[0], 80)
	}
	first := truncate(strings.Split(fullName, " ")[0], 40)
	if given := truncate(rawString(raw, "given_name"), 40); given != "" {
		first = given
	}
	if first == "" {
		first = "Someone"
	}
	state.fullName, state.picture = fullName, truncate(e.OAuth2User.AvatarURL, 2000)
	create := map[string]any{"name": first, "fullName": state.fullName, "picture": state.picture, "guest": false}
	if state.invitation == nil && view.defaultRole == access.Guest {
		create[access.RoleField] = string(access.Guest)
	}
	e.CreateData = create
	return state, nil
}

// completeSignIn updates the person after PocketBase signed them in: Google
// profile details, the invitation's role, the guest's waiting requests.
func (s *Server) completeSignIn(app core.App, id string, state signInState) (*core.Record, error) {
	var person *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		// Reload after the OAuth2 transaction so saving a guest's new email
		// cannot rotate the token key a second time.
		fresh, err := tx.FindRecordById(People, id)
		if err != nil {
			return err
		}
		person = fresh
		if state.google {
			wasGuest := person.GetBool("guest")
			person.Set("fullName", state.fullName)
			person.Set("picture", state.picture)
			person.Set("guest", false)
			if wasGuest && state.invitation == nil {
				if s.Settings.String(settings.AuthDefaultRole) == string(access.Guest) {
					person.Set(access.RoleField, string(access.Guest))
				} else if access.Role(person.GetString(access.RoleField)) == access.Guest {
					person.Set(access.RoleField, "")
				}
			}
			if err := tx.Save(person); err != nil {
				return err
			}
		}
		if state.invitation != nil {
			method := MethodPassword
			if state.google {
				method = MethodGoogle
			}
			if err := s.applyInvitation(tx, person, state.invitation, method); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if state.guestID != "" && state.guestID != person.Id {
		if err := s.moveRequests(app, state.guestID, person.Id); err != nil {
			return nil, err
		}
	}
	return person, nil
}

func (s *Server) moveRequests(app core.App, from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return app.RunInTransaction(func(tx core.App) error {
		params := dbx.Params{"person": to, "guest": from}
		if _, err := tx.DB().NewQuery(`UPDATE requests SET person = {:person} WHERE person = {:guest} AND played IN (0, -1)`).Bind(params).Execute(); err != nil {
			return err
		}
		_, err := tx.DB().NewQuery(`UPDATE OR IGNORE turns SET person = {:person} WHERE person = {:guest}`).Bind(params).Execute()
		return err
	})
}
