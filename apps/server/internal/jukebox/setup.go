package jukebox

// Setup: the first run of a new instance.
//
// An instance is unconfigured until setup.completed is on. Its first
// administrator is whoever redeems the one-time bootstrap code printed at
// start (foundations.md); nobody else can touch setup, because every step
// needs settings.manage and the code works once, only while no administrator
// exists. Steps are typed and resumable: each records itself in setup.steps
// as it is saved, so a reload or restart picks up where it stopped. Once
// complete, setup is locked and administrators use the settings instead.
//
// Other parts of Fair Play add their own steps with RegisterSetupStep (the
// player and music providers do).

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"slices"
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/pocketbase/core"
)

// SetupStep is one step of first-run setup.
type SetupStep struct {
	ID       string
	Title    string
	Required bool
	// Settings are the keys the step saves; the screen shows them as fields.
	Settings []string
	// Done reports a step complete by itself (an administrator exists). Nil:
	// the step is done once saved.
	Done func(s *Server) bool
	// Apply saves the step. Nil saves Settings from the posted values, all
	// or nothing, after the same checks as the settings API.
	Apply func(s *Server, e *core.RequestEvent, values M) error
	// Check is run by the default Apply before anything is saved.
	Check func(s *Server, values map[string]any) error
}

// Identity's setup steps.
const (
	StepAdmin    = "admin"
	StepInstance = "instance"
	StepTime     = "time"
	StepSignIn   = "sign-in"
)

func identitySteps() []SetupStep {
	return []SetupStep{
		{ID: StepAdmin, Title: "Administrator", Required: true,
			Done: func(s *Server) bool { admins, err := access.Admins(s.App); return err == nil && len(admins) > 0 }},
		{ID: StepInstance, Title: "Name", Settings: []string{settings.InstanceName, settings.InstanceDescription, settings.TermsRoom}},
		{ID: StepTime, Title: "Time and language", Settings: []string{settings.InstanceTimezone, settings.InstanceLocale}},
		{ID: StepSignIn, Title: "Sign-in", Required: true, Settings: []string{
			settings.AccessGuests, settings.AccessPublicRead, settings.AuthPassword, settings.AuthGoogle,
			settings.AuthGoogleWorkspace, settings.AuthAllowedDomains, settings.AuthRegistration, settings.AuthDefaultRole,
			settings.AuthEmailVerification}},
	}
}

// RegisterSetupStep adds a step after identity's. Call it before serving.
func (s *Server) RegisterSetupStep(step SetupStep) error {
	if step.ID == "" || step.Title == "" {
		return errors.New("setup step needs an id and a title")
	}
	for _, key := range step.Settings {
		if _, ok := s.Settings.Registry().Lookup(key); !ok {
			return fmt.Errorf("setup step %s: unknown setting %s", step.ID, key)
		}
	}
	s.ident.stepsMu.Lock()
	defer s.ident.stepsMu.Unlock()
	for _, existing := range s.ident.steps {
		if existing.ID == step.ID {
			return fmt.Errorf("setup step %s registered twice", step.ID)
		}
	}
	s.ident.steps = append(s.ident.steps, step)
	return nil
}

func (s *Server) setupSteps() []SetupStep {
	s.ident.stepsMu.Lock()
	defer s.ident.stepsMu.Unlock()
	return slices.Clone(s.ident.steps)
}

func (s *Server) stepDone(step SetupStep) bool {
	if step.Done != nil {
		return step.Done(s)
	}
	return slices.Contains(s.Settings.List(settings.SetupSteps), step.ID)
}

// SetupComplete reports a configured instance.
func (s *Server) SetupComplete() bool { return s.Settings.Bool(settings.SetupCompleted) }

var errSetupLocked = &PlayerError{Msg: "Setup is complete. Change this in settings.", Status: http.StatusConflict, Code: "setup_complete"}

// setupState is where setup stands. Anyone may ask whether it is done;
// only administrators see the steps' settings.
func (s *Server) setupState(e *core.RequestEvent) (any, error) {
	admins, err := access.Admins(s.App)
	if err != nil {
		return nil, err
	}
	actor := s.Actor(e)
	describe := map[string]settings.Entry{}
	if actor.Grants.Has(access.SettingsRead) {
		for _, entry := range s.Settings.Describe() {
			describe[entry.Key] = entry
		}
	}
	steps := []M{}
	for _, step := range s.setupSteps() {
		entry := M{"id": step.ID, "title": step.Title, "required": step.Required, "done": s.stepDone(step)}
		if len(describe) > 0 {
			fields := []settings.Entry{}
			for _, key := range step.Settings {
				fields = append(fields, describe[key])
			}
			entry["settings"] = fields
		}
		steps = append(steps, entry)
	}
	return M{"complete": s.SetupComplete(), "admin": len(admins) > 0,
		"claimable": len(admins) == 0 && s.bootstrap.Live(), "steps": steps}, nil
}

// setupClaim makes the first administrator with the bootstrap code. Body:
// code, and either name, email and password for a new password account
// (password sign-in is switched on), or nothing more to make the person
// already signed in here the administrator.
func (s *Server) setupClaim(e *core.RequestEvent, body M) (any, error) {
	if err := s.limited(e, limitClaim); err != nil {
		return nil, err
	}
	admins, err := access.Admins(s.App)
	if err != nil {
		return nil, err
	}
	if len(admins) > 0 {
		s.bootstrap.Retire()
		return nil, &PlayerError{Msg: "This instance already has an administrator.", Status: http.StatusConflict, Code: "setup_claimed"}
	}
	caller := s.Actor(e).Person
	email := strings.ToLower(strings.TrimSpace(Str(body, "email")))
	password := Str(body, "password")
	name := Clean(body["name"], 40)
	account := email != "" || password != ""
	if account {
		if address, err := mail.ParseAddress(email); err != nil || address.Address != email {
			return nil, userErr("Enter a valid email address.")
		}
		if err := checkPassword(password); err != nil {
			return nil, err
		}
		if caller != nil && !caller.GetBool("guest") {
			return nil, userErr("You're signed in already. Claim without an email and password.")
		}
		if name == "" && caller != nil {
			name = caller.GetString("name")
		}
		if name == "" {
			return nil, userErr("Enter your name.")
		}
		if s.Settings.Locked(settings.AuthPassword) && !s.Settings.Bool(settings.AuthPassword) {
			return nil, &PlayerError{Msg: "The server's environment switches password sign-in off.", Status: http.StatusConflict, Code: "setting_locked"}
		}
		if _, err := s.App.FindAuthRecordByEmail(People, email); err == nil {
			return nil, &PlayerError{Msg: "An account already uses that email.", Status: http.StatusConflict, Code: "email_taken"}
		}
	} else if caller == nil {
		return nil, errJoinFirst
	}
	if !s.bootstrap.Redeem(Str(body, "code")) {
		return nil, &PlayerError{Msg: "That code didn't work.", Status: http.StatusForbidden, Code: "bad_code"}
	}
	var person *core.Record
	err = s.App.RunInTransaction(func(tx core.App) error {
		if account {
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
			person.SetPassword(password)
			person.Set(fieldPasswordSet, true)
			if err := tx.Save(person); err != nil {
				return err
			}
		} else {
			person = caller
		}
		return access.Grant(tx, person.Id)
	})
	if err != nil {
		// The code is spent; offer another so setup can continue.
		if offerErr := s.offerBootstrap(); offerErr != nil {
			s.App.Logger().Error("bootstrap code", "error", offerErr)
		}
		return nil, err
	}
	if account && !s.Settings.Bool(settings.AuthPassword) {
		if err := s.Settings.Set(settings.AuthPassword, true, person.Id); err != nil {
			return nil, err
		}
	}
	s.App.Logger().Info("administrator added with the bootstrap code", "person", person.Id)
	fresh, err := s.App.FindRecordById(People, person.Id)
	if err != nil {
		return nil, err
	}
	return s.WithToken(fresh)
}

// saveSetupStep saves one step. Path: id. Body: values {key: value}.
func (s *Server) saveSetupStep(e *core.RequestEvent, body M) (any, error) {
	if s.SetupComplete() {
		return nil, errSetupLocked
	}
	id := e.Request.PathValue("id")
	var step *SetupStep
	for _, candidate := range s.setupSteps() {
		if candidate.ID == id {
			step = &candidate
			break
		}
	}
	if step == nil {
		return nil, &PlayerError{Msg: "No such step.", Status: http.StatusNotFound, Code: "not_found"}
	}
	values, _ := body["values"].(map[string]any)
	var err error
	switch {
	case step.Apply != nil:
		err = step.Apply(s, e, values)
	case len(step.Settings) > 0:
		err = s.applySettings(e, step, values)
	}
	if err != nil {
		return nil, err
	}
	if step.Done == nil {
		done := s.Settings.List(settings.SetupSteps)
		if !slices.Contains(done, step.ID) {
			if err := s.Settings.Set(settings.SetupSteps, append(slices.Clone(done), step.ID), s.Actor(e).Person.Id); err != nil {
				return nil, err
			}
		}
	}
	return s.setupState(e)
}

// applySettings validates every value first, then saves them.
func (s *Server) applySettings(e *core.RequestEvent, step *SetupStep, values map[string]any) error {
	checked := map[string]any{}
	for key, raw := range values {
		if !slices.Contains(step.Settings, key) {
			return userErr("Choose a setting from this step.")
		}
		if s.Settings.Locked(key) {
			continue // the environment decides; nothing to save
		}
		value, err := s.Settings.Check(key, raw)
		if err != nil {
			return settingError(err)
		}
		checked[key] = value
	}
	if err := s.checkSettingChanges(e, checked); err != nil {
		return err
	}
	if step.Check != nil {
		if err := step.Check(s, checked); err != nil {
			return err
		}
	}
	by := s.Actor(e).Person.Id
	for _, key := range step.Settings {
		if value, ok := checked[key]; ok {
			if err := s.Settings.Set(key, value, by); err != nil {
				return settingError(err)
			}
		}
	}
	return nil
}

// checkSettingChanges is every cross-setting check on a set of changes:
// email verification needs email, and the actor keeps a way to sign in.
func (s *Server) checkSettingChanges(e *core.RequestEvent, changes map[string]any) error {
	if err := s.checkAuthChange(changes); err != nil {
		return err
	}
	return s.keepsSignIn(s.Actor(e).Person, changes)
}

// settingError is a settings store error as a reply.
func settingError(err error) error {
	var invalid *settings.Invalid
	switch {
	case errors.Is(err, settings.ErrUnknown):
		return userErr("Choose a setting.")
	case errors.Is(err, settings.ErrLocked):
		return &PlayerError{Msg: "The server's environment sets this.", Status: http.StatusConflict, Code: "setting_locked"}
	case errors.As(err, &invalid):
		return userErr("%s", invalid.Msg)
	}
	return err
}

// completeSetup locks setup once every required step is done.
func (s *Server) completeSetup(e *core.RequestEvent, _ M) (any, error) {
	if s.SetupComplete() {
		return nil, errSetupLocked
	}
	for _, step := range s.setupSteps() {
		if step.Required && !s.stepDone(step) {
			return nil, &PlayerError{Msg: step.Title + " isn't done yet.", Status: http.StatusConflict, Code: "setup_incomplete"}
		}
	}
	if err := s.Settings.Set(settings.SetupCompleted, true, s.Actor(e).Person.Id); err != nil {
		return nil, settingError(err)
	}
	return s.setupState(e)
}
