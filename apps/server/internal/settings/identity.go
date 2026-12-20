package settings

import (
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
)

// Identity settings: how people sign in, who may register, what the
// configurable roles may do, and the setup lifecycle. They are admin-only;
// browsers learn the sign-in methods from GET /api/auth/methods, which the
// server derives from these and from what is configured (Google, SMTP).
const (
	AuthPassword            = "auth.password"
	AuthGoogle              = "auth.google"
	AuthGoogleWorkspace     = "auth.googleWorkspace"
	AuthAllowedDomains      = "auth.allowedDomains"
	AuthRegistration        = "auth.registration"
	AuthDefaultRole         = "auth.defaultRole"
	AuthEmailVerification   = "auth.emailVerification"
	AuthSessionHours        = "auth.sessionHours"
	AuthReusableInvitations = "auth.reusableInvitations"
	RolesMember             = "roles.member"
	RolesGuest              = "roles.guest"
	SetupCompleted          = "setup.completed"
	SetupSteps              = "setup.steps"
)

// Registration policies (auth.registration).
const (
	RegistrationOpen       = "open"       // anyone allowed by the domain rules may create an account
	RegistrationInvitation = "invitation" // new accounts need an invitation
	RegistrationClosed     = "closed"     // nobody new, not even with an invitation
)

// MaxSessionHours is the longest session: a year, as before sessions were configurable.
const MaxSessionHours = 24 * 365

func identityDefinitions() []Definition {
	return []Definition{
		{Key: AuthPassword, Kind: KindBool, Scope: Admin, Label: "Email and password",
			Description: "Accounts with an email address and a password.", Default: false},
		{Key: AuthGoogle, Kind: KindBool, Scope: Admin, Label: "Google",
			Description: "Sign in with Google, when the server has a Google client.", Default: true},
		{Key: AuthGoogleWorkspace, Kind: KindList, Scope: Admin, Label: "Google Workspace domains",
			Description: "Only Google accounts managed by these domains. Empty allows any Google account.", Max: 253, Check: domains},
		{Key: AuthAllowedDomains, Kind: KindList, Scope: Admin, Label: "Email domains",
			Description: "New accounts must use an email at one of these domains. Empty allows any.", Max: 253, Check: domains},
		{Key: AuthRegistration, Kind: KindEnum, Scope: Admin, Label: "New accounts",
			Description: "Who may create an account.", Default: RegistrationOpen,
			Options: []string{RegistrationOpen, RegistrationInvitation, RegistrationClosed}},
		{Key: AuthDefaultRole, Kind: KindEnum, Scope: Admin, Label: "Default role",
			Description: "The role of a new account made without an invitation.", Default: string(access.Member),
			Options: []string{string(access.Member), string(access.Guest)}},
		{Key: AuthEmailVerification, Kind: KindBool, Scope: Admin, Label: "Verify email addresses",
			Description: "Password accounts sign in once their email is verified. Needs email delivery.", Default: false},
		{Key: AuthSessionHours, Kind: KindInt, Scope: Admin, Label: "Session length",
			Description: "Hours before a browser has to sign in again.", Default: MaxSessionHours, Min: 1, Max: MaxSessionHours, Check: sessionHours},
		{Key: AuthReusableInvitations, Kind: KindBool, Scope: Admin, Label: "Reusable invitations",
			Description: "Invitation links that any number of people can use.", Default: false},
		{Key: RolesMember, Kind: KindList, Scope: Admin, Label: "Member permissions", Max: 40,
			Check: rolePermissions},
		{Key: RolesGuest, Kind: KindList, Scope: Admin, Label: "Guest permissions", Max: 40,
			Check: rolePermissions},
		{Key: SetupCompleted, Kind: KindBool, Scope: Admin, Label: "Setup complete", Default: false},
		{Key: SetupSteps, Kind: KindList, Scope: Admin, Label: "Setup steps done", Max: 40},
	}
}

// domains are lowercase DNS names.
func domains(v any) (any, error) {
	list := v.([]string)
	out := make([]string, 0, len(list))
	for _, item := range list {
		name := strings.TrimPrefix(strings.ToLower(item), "@")
		if !validDomain(name) {
			return nil, &Invalid{Msg: "Use domain names such as example.com."}
		}
		out = append(out, name)
	}
	return out, nil
}

func validDomain(name string) bool {
	if len(name) < 3 || len(name) > 253 || !strings.Contains(name, ".") {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func sessionHours(v any) (any, error) {
	if n := v.(int); n < 1 || n > MaxSessionHours {
		return nil, &Invalid{Key: AuthSessionHours, Msg: "Session length must be between 1 and 8760 hours."}
	}
	return v, nil
}

// rolePermissions accepts registered permissions that the role may hold:
// never the ones that manage the instance itself (access.Protected).
func rolePermissions(v any) (any, error) {
	for _, name := range v.([]string) {
		p := access.Permission(name)
		if !access.Known(p) {
			return nil, &Invalid{Msg: "Unknown permission: " + name + "."}
		}
		if access.Protected(p) {
			return nil, &Invalid{Msg: "Only administrators can " + strings.ToLower(access.Describe(p)) + "."}
		}
	}
	return v, nil
}
