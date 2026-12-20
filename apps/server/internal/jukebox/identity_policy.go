package jukebox

// Identity policy: the configured roles, the sign-in methods an instance
// offers, rate limits on everything that signs people in, and the guard that
// stops an administrator removing their own way back in.

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// identityState is the server's identity machinery.
type identityState struct {
	limits *limiter

	stepsMu sync.Mutex
	steps   []SetupStep

	// changed is closed and replaced whenever who may do what changes (a
	// setting, a role, a suspension, revoked sessions), so live streams
	// re-check their access.
	changedMu sync.Mutex
	changed   chan struct{}

	inactiveMu sync.RWMutex
	inactive   map[string]bool // suspended or removed people
}

// bindIdentity readies the identity state of a new server.
func (s *Server) bindIdentity() error {
	s.ident = &identityState{limits: newLimiter(s.Cfg.Now), changed: make(chan struct{}), inactive: map[string]bool{}}
	s.ident.steps = identitySteps()
	if err := s.loadInactive(); err != nil {
		return err
	}
	// PocketBase's emails (password reset, verification) link to its app URL.
	if origin := s.Cfg.PublicOrigin; origin != "" && !s.Cfg.ReadOnly && s.App.Settings().Meta.AppURL != origin {
		updated, err := s.App.Settings().Clone()
		if err != nil {
			return err
		}
		updated.Meta.AppURL = origin
		if err := s.App.Save(updated); err != nil {
			return err
		}
	}
	s.Settings.Watch(func(settings.Snapshot) {
		if err := applyPeopleAuth(s.App, s.Settings); err != nil {
			s.App.Logger().Error("people auth settings", "error", err)
		}
		s.accessChanged()
	})
	return nil
}

// googleWorkspaceEnv reads the environment, with the deployment's
// GOOGLE_WORKSPACE_DOMAIN standing in for FAIRPLAY_AUTH_GOOGLE_WORKSPACE: an
// instance configured before the setting existed keeps its restriction, and
// it stays locked to the deployment.
func googleWorkspaceEnv(google GoogleConfig, getenv func(string) (string, bool)) func(string) (string, bool) {
	return func(key string) (string, bool) {
		var value string
		var ok bool
		if getenv != nil {
			value, ok = getenv(key)
		} else {
			value, ok = lookupEnv(key)
		}
		if !ok && key == "FAIRPLAY_AUTH_GOOGLE_WORKSPACE" && google.Domain != "" {
			return google.Domain, true
		}
		return value, ok
	}
}

// Roles is the instance's role configuration.
func (s *Server) Roles() access.Configured {
	return access.Configured{
		Member:     access.Permissions(s.Settings.List(settings.RolesMember)),
		Guest:      access.Permissions(s.Settings.List(settings.RolesGuest)),
		PublicRead: s.Settings.Bool(settings.AccessPublicRead),
	}
}

// accessChanged wakes everything holding access granted earlier.
func (s *Server) accessChanged() {
	s.ident.changedMu.Lock()
	close(s.ident.changed)
	s.ident.changed = make(chan struct{})
	s.ident.changedMu.Unlock()
}

// accessChanges is closed at the next access change.
func (s *Server) accessChanges() <-chan struct{} {
	s.ident.changedMu.Lock()
	defer s.ident.changedMu.Unlock()
	return s.ident.changed
}

func (s *Server) loadInactive() error {
	var rows []struct {
		ID string `db:"id"`
	}
	if err := s.App.RecordQuery(People).Select("id").Where(dbx.Not(activeExpr())).All(&rows); err != nil {
		return err
	}
	inactive := map[string]bool{}
	for _, row := range rows {
		inactive[row.ID] = true
	}
	s.ident.inactiveMu.Lock()
	s.ident.inactive = inactive
	s.ident.inactiveMu.Unlock()
	return nil
}

// Inactive reports a suspended or removed person. Background work acting for
// a person (scheduled music accounts) checks it.
func (s *Server) Inactive(id string) bool {
	if s.ident == nil || id == "" {
		return false
	}
	s.ident.inactiveMu.RLock()
	defer s.ident.inactiveMu.RUnlock()
	return s.ident.inactive[id]
}

// ---------------------------------------------------------------------------
// Sign-in methods

// Method names, as /api/auth/methods and profiles report them.
const (
	MethodGuest    = "guest"
	MethodPassword = "password"
	MethodGoogle   = "google"
)

// authView is the sign-in policy as some settings would make it: the
// running values, optionally with proposed changes.
type authView struct {
	guests, password, google, verification bool
	workspace, allowed                     []string
	registration                           string
	defaultRole                            access.Role
}

func (s *Server) authView(changes map[string]any) authView {
	get := func(key string) any {
		if v, ok := changes[key]; ok {
			if v == nil {
				return s.Settings.Default(key)
			}
			return v
		}
		return s.Settings.Running(key)
	}
	b := func(key string) bool { v, _ := get(key).(bool); return v }
	l := func(key string) []string { v, _ := get(key).([]string); return v }
	str := func(key string) string { v, _ := get(key).(string); return v }
	return authView{
		guests: b(settings.AccessGuests), password: b(settings.AuthPassword),
		google:       b(settings.AuthGoogle) && s.Cfg.Google.Enabled(),
		verification: b(settings.AuthEmailVerification),
		workspace:    l(settings.AuthGoogleWorkspace), allowed: l(settings.AuthAllowedDomains),
		registration: str(settings.AuthRegistration), defaultRole: access.Role(str(settings.AuthDefaultRole)),
	}
}

// emailDelivery reports whether PocketBase can send email (SMTP is set up).
func (s *Server) emailDelivery() bool { return s.App.Settings().SMTP.Enabled }

func domainOf(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at < 0 {
		return ""
	}
	return strings.ToLower(email[at+1:])
}

func inDomains(domain string, list []string) bool {
	if len(list) == 0 {
		return true
	}
	for _, d := range list {
		if strings.EqualFold(d, domain) {
			return true
		}
	}
	return false
}

// authMethods is what the sign-in screen may offer.
func (s *Server) authMethods(*core.RequestEvent) (any, error) {
	view := s.authView(nil)
	email := s.emailDelivery()
	return M{
		"guest": view.guests, "password": view.password, "google": view.google,
		"googleConfigured": s.Cfg.Google.Enabled(),
		"registration":     view.registration,
		"emailDelivery":    email,
		"passwordReset":    view.password && email,
		"verification":     view.password && view.verification && email,
	}, nil
}

// viableMethods are the ways person could sign in again under view: guests'
// browser sessions don't count, as a lost browser can't be recovered.
func (s *Server) viableMethods(app core.App, person *core.Record, view authView) []string {
	if person == nil || person.GetString(access.StatusField) != access.Active || person.Email() == "" {
		return nil
	}
	var out []string
	if view.password && person.GetBool(fieldPasswordSet) && (!view.verification || person.Verified()) {
		out = append(out, MethodPassword)
	}
	if view.google && (len(view.workspace) == 0 || inDomains(domainOf(person.Email()), view.workspace)) {
		auths, err := app.FindAllExternalAuthsByRecord(person)
		if err == nil {
			for _, a := range auths {
				if a.Provider() == MethodGoogle {
					out = append(out, MethodGoogle)
					break
				}
			}
		}
	}
	return out
}

// errLockout refuses a change that would leave the acting administrator
// with no way to sign in.
var errLockout = &PlayerError{Msg: "That would leave you no way to sign in.", Status: http.StatusConflict, Code: "sign_in_lockout"}

// keepsSignIn refuses settings changes that take away the actor's last
// viable sign-in method. A person with none to begin with (a guest who
// claimed the instance) isn't stopped: they are setting sign-in up.
func (s *Server) keepsSignIn(actor *core.Record, changes map[string]any) error {
	if actor == nil {
		return nil
	}
	relevant := false
	for key := range changes {
		relevant = relevant || strings.HasPrefix(key, "auth.") || key == settings.AccessGuests
	}
	if !relevant {
		return nil
	}
	fresh, err := s.App.FindRecordById(People, actor.Id)
	if err != nil {
		return err
	}
	before := s.viableMethods(s.App, fresh, s.authView(nil))
	after := s.viableMethods(s.App, fresh, s.authView(changes))
	if len(before) > 0 && len(after) == 0 {
		return errLockout
	}
	return nil
}

// checkAuthChange refuses settings that can't work here: verification
// without email delivery.
func (s *Server) checkAuthChange(changes map[string]any) error {
	if on, _ := changes[settings.AuthEmailVerification].(bool); on && !s.emailDelivery() {
		return &PlayerError{Msg: "Email verification needs email delivery (SMTP) set up first.", Status: http.StatusConflict, Code: "email_off"}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Rate limits

// limiter counts attempts per scope and key in fixed windows.
type limiter struct {
	mu      sync.Mutex
	now     func() time.Time
	windows map[string]*window
	sweep   time.Time
}

type window struct {
	start time.Time
	count int
}

func newLimiter(now func() time.Time) *limiter {
	if now == nil {
		now = time.Now
	}
	return &limiter{now: now, windows: map[string]*window{}}
}

// limit is how many attempts a scope allows per window.
type limit struct {
	scope string
	max   int
	every time.Duration
}

// The limits on signing in. Keys are the client's address (PocketBase's
// RealIP, which trusts proxy headers only as its settings say), and for
// password sign-in also the account.
var (
	limitJoin     = limit{"join", 30, 10 * time.Minute}
	limitRegister = limit{"register", 10, time.Hour}
	limitPassword = limit{"password", 20, 10 * time.Minute}
	limitAccount  = limit{"password-account", 10, 15 * time.Minute}
	limitReset    = limit{"reset", 10, time.Hour}
	limitInvite   = limit{"invitation", 30, 10 * time.Minute}
	limitClaim    = limit{"claim", 10, 10 * time.Minute}
	limitOAuth    = limit{"oauth", 30, 10 * time.Minute}
	limitLegacy   = limit{"legacy", 30, 10 * time.Minute}
	// Not sign-in, but public or cheap to call and costly to answer.
	limitArt     = limit{"art", 600, time.Minute}         // artwork fetches (cache misses)
	limitPreview = limit{"vibe-preview", 60, time.Minute} // Vibe Studio previews rank the whole library
)

// limiterWindows bounds the limiter's memory: past it, windows that have
// ended are dropped at once rather than at the hourly sweep.
const limiterWindows = 100000

// allow counts an attempt and reports whether it is within the limit.
func (l *limiter) allow(rule limit, key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	// No rule's window is longer than an hour, so older windows are over.
	if now.Sub(l.sweep) > time.Hour || len(l.windows) >= limiterWindows {
		for k, w := range l.windows {
			if now.Sub(w.start) > time.Hour {
				delete(l.windows, k)
			}
		}
		l.sweep = now
	}
	id := rule.scope + "\x00" + key
	w := l.windows[id]
	if w == nil || now.Sub(w.start) >= rule.every {
		w = &window{start: now}
		l.windows[id] = w
	}
	w.count++
	return w.count <= rule.max
}

var errRateLimited = &PlayerError{Msg: "Too many attempts. Wait a few minutes and try again.", Status: http.StatusTooManyRequests, Code: "rate_limited"}

// limited counts an attempt from the request's address (and any extra keys).
func (s *Server) limited(e *core.RequestEvent, rule limit, keys ...string) error {
	if !s.ident.limits.allow(rule, "ip:"+e.RealIP()) {
		return errRateLimited
	}
	for _, key := range keys {
		if key != "" && !s.ident.limits.allow(rule, key) {
			return errRateLimited
		}
	}
	return nil
}

// ---------------------------------------------------------------------------

// refusal is a sign-in refusal with a code the browser maps to its message.
type refusal struct{ code, msg string }

func (r *refusal) Error() string { return r.msg }

var (
	refuseMethod       = &refusal{"method_off", "That way of signing in is switched off."}
	refuseDomain       = &refusal{"domain", "That account's domain can't sign in here."}
	refuseUnverified   = &refusal{"unverified", "That account's email isn't verified."}
	refuseInvitation   = &refusal{"invitation_required", "You need an invitation to join."}
	refuseClosed       = &refusal{"registration_closed", "New accounts aren't being made."}
	refuseSuspended    = &refusal{"suspended", "This account is suspended."}
	refuseInviteEmail  = &refusal{"invitation_email", "This invitation is for a different email address."}
	refuseInviteState  = &refusal{"invitation_invalid", "This invitation can't be used."}
	refuseEmailOff     = &refusal{"email_off", "Email isn't set up here. Ask an administrator to reset your password."}
	refuseEmailChanges = &refusal{"email_change_off", "Email changes aren't available."}
)

func asRefusal(err error) (*refusal, bool) {
	var r *refusal
	return r, errors.As(err, &r)
}

// refusalError turns a refusal into Fair Play's error reply.
func refusalError(r *refusal, status int) error {
	return &PlayerError{Msg: r.msg, Status: status, Code: r.code}
}

// registrationAllowed applies the registration policy to a new account
// (or a guest becoming one) with this email.
func (s *Server) registrationAllowed(view authView, email string, invited bool) error {
	switch view.registration {
	case settings.RegistrationClosed:
		return refuseClosed
	case settings.RegistrationInvitation:
		if !invited {
			return refuseInvitation
		}
	}
	if !invited && !inDomains(domainOf(email), view.allowed) {
		return refuseDomain
	}
	return nil
}
