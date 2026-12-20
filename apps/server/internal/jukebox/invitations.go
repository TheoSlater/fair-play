package jukebox

// Invitations: links that let someone join with a role.
//
// A token is 32 random bytes (base64url). Only its sha256 is stored, so the
// link is shown once, when it is made. An invitation has a role, an optional
// email it is for, an expiry, and a number of uses (1, a limit, or any number
// when the instance allows reusable links). It can be revoked at any time.
//
// Redemption counts a use inside the transaction that creates or upgrades the
// person, so the limit holds however many people use the link at once
// (PocketBase runs write transactions one at a time). Google sign-in reserves
// a use before PocketBase creates the record and gives it back if that fails.

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/mail"
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/mailer"
)

// Invitation states.
const (
	InvitationValid   = "valid"
	InvitationExpired = "expired"
	InvitationRevoked = "revoked"
	InvitationUsed    = "used"
	InvitationInvalid = "invalid"
)

// invitationLife bounds an invitation's expiry.
const (
	defaultInvitationHours = 7 * 24
	maxInvitationHours     = 90 * 24
	maxInvitationUses      = 10000
)

func newInvitationToken() (string, string) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	return token, hashToken(token)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// invitationState is where an invitation stands now.
func (s *Server) invitationState(inv *core.Record) string {
	switch {
	case inv == nil:
		return InvitationInvalid
	case inv.GetFloat("revokedAt") > 0:
		return InvitationRevoked
	case inv.GetFloat("expiresAt") <= s.Wall():
		return InvitationExpired
	case inv.GetInt("maxUses") > 0 && inv.GetInt("uses") >= inv.GetInt("maxUses"):
		return InvitationUsed
	}
	return InvitationValid
}

var invitationRefusals = map[string]*refusal{
	InvitationExpired: {"invitation_expired", "This invitation has expired."},
	InvitationRevoked: {"invitation_revoked", "This invitation was withdrawn."},
	InvitationUsed:    {"invitation_used", "This invitation has already been used."},
	InvitationInvalid: {"invitation_invalid", "This invitation link isn't valid."},
}

func findInvitation(app core.App, token string) (*core.Record, error) {
	if token == "" || len(token) > 100 {
		return nil, sql.ErrNoRows
	}
	return app.FindFirstRecordByFilter(Invitations, "tokenHash = {:hash}", dbx.Params{"hash": hashToken(token)})
}

// redeemInvitation counts a use of a valid invitation, inside tx. email is
// the address the person will have ("" for a guest), checked against the
// invitation's.
func (s *Server) redeemInvitation(tx core.App, token, email string) (*core.Record, error) {
	inv, err := findInvitation(tx, token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, invitationRefusals[InvitationInvalid]
	} else if err != nil {
		return nil, err
	}
	if state := s.invitationState(inv); state != InvitationValid {
		return nil, invitationRefusals[state]
	}
	if want := inv.GetString("email"); want != "" && !strings.EqualFold(want, email) {
		return nil, refuseInviteEmail
	}
	inv.Set("uses", inv.GetInt("uses")+1)
	if err := tx.Save(inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// reserveInvitation redeems in a transaction of its own (Google sign-in).
func (s *Server) reserveInvitation(token, email string) (*core.Record, error) {
	var inv *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		var err error
		inv, err = s.redeemInvitation(tx, token, email)
		return err
	})
	return inv, err
}

// releaseInvitation gives back a reserved use whose sign-in failed.
func (s *Server) releaseInvitation(id string) {
	err := s.App.RunInTransaction(func(tx core.App) error {
		inv, err := tx.FindRecordById(Invitations, id)
		if err != nil {
			return err
		}
		inv.Set("uses", max(0, inv.GetInt("uses")-1))
		return tx.Save(inv)
	})
	if err != nil {
		s.App.Logger().Error("release invitation", "error", err)
	}
}

// applyInvitation gives person the invitation's role (never lowering what
// they have) and records the use. The use itself was counted by redeem.
func (s *Server) applyInvitation(tx core.App, person *core.Record, inv *core.Record, method string) error {
	roles := s.Roles()
	invited := access.Role(inv.GetString("role"))
	current := access.RoleOf(person)
	if access.Valid(invited) && !roles.Grants(current).Covers(roles.Grants(invited)) {
		person.Set(access.RoleField, string(invited))
	}
	if person.GetString(fieldInvitation) == "" {
		person.Set(fieldInvitation, inv.Id)
		person.Set(fieldInvitedBy, inv.GetString("createdBy"))
	}
	if err := tx.Save(person); err != nil {
		return err
	}
	uses, err := tx.FindCollectionByNameOrId(InvitationUses)
	if err != nil {
		return err
	}
	use := core.NewRecord(uses)
	use.Set("invitation", inv.Id)
	use.Set("person", person.Id)
	use.Set("method", method)
	use.Set("at", s.Wall())
	return tx.Save(use)
}

// invitationView is an invitation as administrators see it (never the token).
func (s *Server) invitationView(inv *core.Record) M {
	return M{"id": inv.Id, "role": inv.GetString("role"), "email": inv.GetString("email"), "note": inv.GetString("note"),
		"expiresAt": inv.GetFloat("expiresAt"), "maxUses": inv.GetInt("maxUses"), "uses": inv.GetInt("uses"),
		"revokedAt": inv.GetFloat("revokedAt"), "createdBy": inv.GetString("createdBy"), "createdAt": inv.GetFloat("createdAt"),
		"sentAt": inv.GetFloat("sentAt"), "state": s.invitationState(inv)}
}

// listInvitations lists invitations, newest first (invitations.manage).
func (s *Server) listInvitations(e *core.RequestEvent) (any, error) {
	query := e.Request.URL.Query()
	filter, params := "id != ''", dbx.Params{}
	if state := query.Get("state"); state != "" {
		now := s.Wall()
		params["now"] = now
		switch state {
		case InvitationValid:
			filter += " && revokedAt = 0 && expiresAt > {:now} && (maxUses = 0 || uses < maxUses)"
		case InvitationRevoked:
			filter += " && revokedAt > 0"
		case InvitationExpired:
			filter += " && revokedAt = 0 && expiresAt <= {:now}"
		case InvitationUsed:
			filter += " && revokedAt = 0 && expiresAt > {:now} && maxUses > 0 && uses >= maxUses"
		default:
			return nil, userErr("Choose a state: valid, used, expired or revoked.")
		}
	}
	records, err := s.App.FindRecordsByFilter(Invitations, filter, "-createdAt", 500, 0, params)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(records))
	for _, inv := range records {
		items = append(items, s.invitationView(inv))
	}
	return M{"items": items, "reusable": s.Settings.Bool(settings.AuthReusableInvitations), "emailDelivery": s.emailDelivery()}, nil
}

// createInvitation makes an invitation and returns its link, once.
// Body: role, email?, note?, expiresInHours?, maxUses? (0 = reusable), send?
func (s *Server) createInvitation(e *core.RequestEvent, body M) (any, error) {
	actor := s.Actor(e)
	role := access.Role(Str(body, "role"))
	if role == "" {
		role = access.Member
	}
	if !access.Valid(role) {
		return nil, userErr("%s", access.ErrRole.Error())
	}
	roles := s.Roles()
	if !actor.Grants.Covers(roles.Grants(role)) {
		return nil, &PlayerError{Msg: access.ErrEscalation.Error(), Status: http.StatusForbidden, Code: "escalation"}
	}
	email := strings.ToLower(strings.TrimSpace(Str(body, "email")))
	if email != "" {
		if address, err := mail.ParseAddress(email); err != nil || address.Address != email || len(email) > 254 {
			return nil, userErr("Enter a valid email address.")
		}
	}
	hours := defaultInvitationHours
	if raw, ok := body["expiresInHours"]; ok && raw != nil {
		n, ok := raw.(float64)
		if !ok || n != math.Trunc(n) || n < 1 || n > maxInvitationHours {
			return nil, userErr("An invitation lasts 1 to %d hours.", maxInvitationHours)
		}
		hours = int(n)
	}
	uses := 1
	if raw, ok := body["maxUses"]; ok && raw != nil {
		n, ok := raw.(float64)
		if !ok || n != math.Trunc(n) || n < 0 || n > maxInvitationUses {
			return nil, userErr("Choose 1 to %d uses, or 0 for a reusable link.", maxInvitationUses)
		}
		uses = int(n)
	}
	if uses == 0 && !s.Settings.Bool(settings.AuthReusableInvitations) {
		return nil, &PlayerError{Msg: "Reusable invitations are switched off.", Status: http.StatusConflict, Code: "reusable_off"}
	}
	if email != "" && uses != 1 {
		return nil, userErr("An invitation for one email address has one use.")
	}
	send := Bool(body, "send")
	if send && (email == "" || !s.emailDelivery()) {
		return nil, &PlayerError{Msg: "Sending needs an email address and email delivery set up.", Status: http.StatusConflict, Code: "email_off"}
	}
	collection, err := s.App.FindCollectionByNameOrId(Invitations)
	if err != nil {
		return nil, err
	}
	token, hash := newInvitationToken()
	now := s.Wall()
	inv := core.NewRecord(collection)
	inv.Set("tokenHash", hash)
	inv.Set("role", string(role))
	inv.Set("email", email)
	inv.Set("note", Clean(body["note"], 80))
	inv.Set("expiresAt", now+float64(hours*3600))
	inv.Set("maxUses", uses)
	inv.Set("uses", 0)
	inv.Set("createdBy", actor.Person.Id)
	inv.Set("createdAt", now)
	if err := s.App.Save(inv); err != nil {
		return nil, err
	}
	link := s.origin(e) + "/invite/" + token
	sent := false
	if send {
		if err := s.sendInvitation(email, link); err != nil {
			s.App.Logger().Error("invitation email", "error", err)
		} else {
			sent = true
			inv.Set("sentAt", s.Wall())
			if err := s.App.Save(inv); err != nil {
				return nil, err
			}
		}
	}
	return M{"invitation": s.invitationView(inv), "token": token, "link": link, "sent": sent}, nil
}

func (s *Server) sendInvitation(email, link string) error {
	meta := s.App.Settings().Meta
	name := s.Settings.String(settings.InstanceName)
	message := &mailer.Message{
		From:    mail.Address{Name: meta.SenderName, Address: meta.SenderAddress},
		To:      []mail.Address{{Address: email}},
		Subject: fmt.Sprintf("You're invited to %s", name),
		HTML: fmt.Sprintf(`<p>You're invited to %s.</p><p><a href="%s">Join</a></p>`,
			html.EscapeString(name), html.EscapeString(link)),
		Text: fmt.Sprintf("You're invited to %s.\n\nJoin: %s\n", name, link),
	}
	return s.App.NewMailClient().Send(message)
}

// revokeInvitation withdraws an invitation. Body: id.
func (s *Server) revokeInvitation(e *core.RequestEvent, body M) (any, error) {
	inv, err := s.App.FindRecordById(Invitations, Str(body, "id"))
	if err != nil {
		return nil, &PlayerError{Msg: "No such invitation.", Status: http.StatusNotFound, Code: "not_found"}
	}
	if inv.GetFloat("revokedAt") == 0 {
		inv.Set("revokedAt", s.Wall())
		inv.Set("revokedBy", s.Actor(e).Person.Id)
		if err := s.App.Save(inv); err != nil {
			return nil, err
		}
	}
	return s.invitationView(inv), nil
}

// previewInvitation tells the holder of a link what it is for. The email is
// masked; the holder may not be its owner.
func (s *Server) previewInvitation(e *core.RequestEvent) (any, error) {
	if err := s.limited(e, limitInvite); err != nil {
		return nil, err
	}
	inv, err := findInvitation(s.App, e.Request.PathValue("token"))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	state := s.invitationState(inv)
	out := M{"state": state}
	if state == InvitationValid {
		out["role"] = inv.GetString("role")
		out["expiresAt"] = inv.GetFloat("expiresAt")
		out["email"] = maskEmail(inv.GetString("email"))
		out["instance"] = s.Settings.String(settings.InstanceName)
		methods, _ := s.authMethods(e)
		out["methods"] = methods
	}
	return out, nil
}

func maskEmail(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at < 1 {
		return ""
	}
	return email[:1] + strings.Repeat("•", min(at-1, 6)) + email[at:]
}

// acceptInvitation applies an invitation to the signed-in person.
func (s *Server) acceptInvitation(e *core.RequestEvent, body M) (any, error) {
	actor := s.Actor(e).Person
	if actor == nil {
		return nil, errJoinFirst
	}
	if err := s.limited(e, limitInvite); err != nil {
		return nil, err
	}
	s.identityMu.Lock()
	defer s.identityMu.Unlock()
	var person *core.Record
	err := s.App.RunInTransaction(func(tx core.App) error {
		fresh, err := tx.FindRecordById(People, actor.Id)
		if err != nil {
			return err
		}
		inv, err := s.redeemInvitation(tx, Str(body, "token"), fresh.Email())
		if err != nil {
			return err
		}
		person = fresh
		return s.applyInvitation(tx, person, inv, "accept")
	})
	if r, ok := asRefusal(err); ok {
		return nil, refusalError(r, http.StatusForbidden)
	}
	if err != nil {
		return nil, err
	}
	return s.WithToken(person)
}
