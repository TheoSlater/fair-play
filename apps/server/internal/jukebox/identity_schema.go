package jukebox

// Identity schema: the people fields and collections behind accounts,
// suspension, invitations and setup (docs/generalisation/identity.md).

import (
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Collections and people fields added by the identity migration.
const (
	Invitations    = "invitations"
	InvitationUses = "invitation_uses"

	// people.status: "" active, "suspended" or "removed" (access.StatusField).
	fieldStatusAt    = "statusAt"    // when the status last changed (Unix seconds)
	fieldPasswordSet = "passwordSet" // the person chose a password (not the random one every record has)
	fieldInvitedBy   = "invitedBy"   // who made the invitation the person joined with
	fieldInvitation  = "invitation"  // the invitation the person joined with
)

// identityMigration adds the people fields, the invitation collections, and
// marks an instance that already has people as set up: it was configured
// before setup existed, and its people must not see a setup screen.
func identityMigration(tx core.App) error {
	people, err := tx.FindCollectionByNameOrId(People)
	if err != nil {
		return err
	}
	for _, field := range []core.Field{
		&core.TextField{Name: access.StatusField, Max: 16},
		&core.NumberField{Name: fieldStatusAt},
		&core.BoolField{Name: fieldPasswordSet},
		&core.TextField{Name: fieldInvitedBy, Max: 24},
		&core.TextField{Name: fieldInvitation, Max: 15},
	} {
		if people.Fields.GetByName(field.GetName()) == nil {
			people.Fields.Add(field)
		}
	}
	if err := tx.Save(people); err != nil {
		return err
	}
	if _, err := tx.FindCollectionByNameOrId(Invitations); err != nil {
		invitations := core.NewBaseCollection(Invitations)
		invitations.Fields.Add(
			// sha256 of the token, hex. The token itself is never stored.
			&core.TextField{Name: "tokenHash", Required: true, Min: 64, Max: 64},
			&core.TextField{Name: "role", Required: true, Max: 16},
			&core.TextField{Name: "email", Max: 254},
			&core.TextField{Name: "note", Max: 80},
			&core.NumberField{Name: "expiresAt"},
			// 0: any number of uses (a reusable link).
			&core.NumberField{Name: "maxUses", OnlyInt: true},
			&core.NumberField{Name: "uses", OnlyInt: true},
			&core.NumberField{Name: "revokedAt"},
			&core.TextField{Name: "revokedBy", Max: 24},
			&core.TextField{Name: "createdBy", Max: 24},
			&core.NumberField{Name: "createdAt"},
			&core.NumberField{Name: "sentAt"},
		)
		invitations.AddIndex("idx_invitations_token", true, "tokenHash", "")
		// Rules nil: only Fair Play's routes and superusers.
		if err := tx.Save(invitations); err != nil {
			return err
		}
	}
	if _, err := tx.FindCollectionByNameOrId(InvitationUses); err != nil {
		uses := core.NewBaseCollection(InvitationUses)
		uses.Fields.Add(
			&core.TextField{Name: "invitation", Required: true, Max: 15},
			&core.TextField{Name: "person", Max: 24},
			&core.TextField{Name: "method", Max: 16},
			&core.NumberField{Name: "at"},
		)
		uses.AddIndex("idx_invitation_uses_invitation", false, "invitation", "")
		if err := tx.Save(uses); err != nil {
			return err
		}
	}
	existing, err := tx.CountRecords(People)
	if err != nil {
		return err
	}
	if existing == 0 {
		return nil
	}
	store, err := settings.Open(tx, settings.Instance(), settings.Options{Getenv: noEnv})
	if err != nil {
		return err
	}
	return store.Set(settings.SetupCompleted, true, "")
}

func noEnv(string) (string, bool) { return "", false }

// applyPeopleAuth configures PocketBase's auth for people from the instance
// settings: password sign-in, how long sessions last, where its emails link
// to. Google is configured by EnsureSchema from the deployment. Runs at
// start and after the settings change; saves only when something differs.
func applyPeopleAuth(app core.App, store *settings.Store) error {
	people, err := app.FindCollectionByNameOrId(People)
	if err != nil {
		return err
	}
	changed := false
	setBool := func(target *bool, value bool) {
		if *target != value {
			*target, changed = value, true
		}
	}
	setBool(&people.PasswordAuth.Enabled, store.Bool(settings.AuthPassword))
	if !equalStrings(people.PasswordAuth.IdentityFields, []string{"email"}) {
		people.PasswordAuth.IdentityFields, changed = []string{"email"}, true
	}
	setBool(&people.OTP.Enabled, false)
	setBool(&people.MFA.Enabled, false)
	setBool(&people.AuthAlert.Enabled, false)
	if seconds := int64(store.Int(settings.AuthSessionHours)) * 3600; seconds > 0 && people.AuthToken.Duration != seconds {
		people.AuthToken.Duration, changed = seconds, true
	}
	for _, template := range []struct {
		body *string
		from string
		to   string
	}{
		{&people.ResetPasswordTemplate.Body, "{APP_URL}/_/#/auth/confirm-password-reset/{TOKEN}", "{APP_URL}/reset-password/{TOKEN}"},
		{&people.VerificationTemplate.Body, "{APP_URL}/_/#/auth/confirm-verification/{TOKEN}", "{APP_URL}/verify/{TOKEN}"},
	} {
		if strings.Contains(*template.body, template.from) {
			*template.body, changed = strings.ReplaceAll(*template.body, template.from, template.to), true
		}
	}
	if !changed {
		return nil
	}
	return app.Save(people)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// activeExpr matches people who are neither suspended nor removed.
func activeExpr() dbx.Expression { return dbx.HashExp{access.StatusField: access.Active} }
