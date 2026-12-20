package jukebox

// People management: listing and finding people, their roles and sign-in
// methods, suspending and reactivating them, ending their sessions, and
// removing them. Everything a person owns hangs off their record id, so a
// rename changes nothing else; removal anonymises the record instead of
// deleting it, so listening history, likes and play attribution still add up.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/search"
)

// RemovedName is the display name a removed person keeps in history.
const RemovedName = "Former member"

// Person kinds.
const (
	KindGuest   = "guest"   // known only by a browser session
	KindAccount = "account" // signs in with Google or a password
)

// personView is a person as people managers see them.
func (s *Server) personView(app core.App, person *core.Record) M {
	identities := []M{}
	if person.GetBool(fieldPasswordSet) {
		identities = append(identities, M{"provider": MethodPassword, "email": person.Email()})
	}
	if auths, err := app.FindAllExternalAuthsByRecord(person); err == nil {
		for _, a := range auths {
			identities = append(identities, M{"provider": a.Provider(), "email": person.Email()})
		}
	}
	kind := KindAccount
	if person.GetBool("guest") {
		kind = KindGuest
	}
	return M{"id": person.Id, "name": person.GetString("name"), "fullName": person.GetString("fullName"),
		"email": person.Email(), "avatar": s.avatar(person), "guest": person.GetBool("guest"), "kind": kind,
		"role": string(access.RoleOf(person)), "status": statusName(person), "statusAt": person.GetFloat(fieldStatusAt),
		"verified": person.Verified(), "identities": identities, "invitedBy": person.GetString(fieldInvitedBy),
		"created": person.GetDateTime("created").String()}
}

func statusName(person *core.Record) string {
	if status := person.GetString(access.StatusField); status != "" {
		return status
	}
	return "active"
}

// listPeople finds people. Query: q (name, full name or email), role
// (admin, member, guest), status (active, suspended, removed, all; default
// everyone not removed), kind (guest, account), page, perPage.
func (s *Server) listPeople(e *core.RequestEvent) (any, error) {
	query := e.Request.URL.Query()
	clauses, params := []string{}, dbx.Params{}
	if q := strings.TrimSpace(query.Get("q")); q != "" {
		if len([]rune(q)) > 80 {
			return nil, userErr("Search with at most 80 characters.")
		}
		params["q"] = q
		clauses = append(clauses, "(name ~ {:q} || fullName ~ {:q} || email ~ {:q})")
	}
	switch query.Get("role") {
	case "":
	case string(access.Administrator):
		clauses = append(clauses, "role = 'admin'")
	case string(access.Member):
		clauses = append(clauses, "(role = 'member' || (role = '' && guest = false))")
	case string(access.Guest):
		clauses = append(clauses, "(role = 'guest' || (role = '' && guest = true))")
	default:
		return nil, userErr("Choose a role: admin, member or guest.")
	}
	switch query.Get("status") {
	case "":
		clauses = append(clauses, "status != 'removed'")
	case "all":
	case "active":
		clauses = append(clauses, "status = ''")
	case access.Suspended, access.Removed:
		params["status"] = query.Get("status")
		clauses = append(clauses, "status = {:status}")
	default:
		return nil, userErr("Choose a status: active, suspended, removed or all.")
	}
	switch query.Get("kind") {
	case "":
	case KindGuest:
		clauses = append(clauses, "guest = true")
	case KindAccount:
		clauses = append(clauses, "guest = false")
	default:
		return nil, userErr("Choose a kind: guest or account.")
	}
	page, perPage := atoiOr(query.Get("page"), 1), atoiOr(query.Get("perPage"), 50)
	if page < 1 || perPage < 1 || perPage > 200 {
		return nil, userErr("Pages start at 1 and hold at most 200 people.")
	}
	filter := "id != ''"
	if len(clauses) > 0 {
		filter = strings.Join(clauses, " && ")
	}
	records, err := s.App.FindRecordsByFilter(People, filter, "name,id", perPage, (page-1)*perPage, params)
	if err != nil {
		return nil, err
	}
	collection, err := s.App.FindCachedCollectionByNameOrId(People)
	if err != nil {
		return nil, err
	}
	// Plain fields only, so the filter needs no joins to count.
	expr, err := search.FilterData(filter).BuildExpr(core.NewRecordFieldResolver(s.App, collection, nil, true), params)
	if err != nil {
		return nil, err
	}
	total, err := s.App.CountRecords(collection, expr)
	if err != nil {
		return nil, err
	}
	items := make([]M, 0, len(records))
	for _, person := range records {
		items = append(items, s.personView(s.App, person))
	}
	return M{"items": items, "page": page, "perPage": perPage, "total": total}, nil
}

func atoiOr(text string, fallback int) int {
	if text == "" {
		return fallback
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return -1
	}
	return n
}

// managed loads the person an action is about and checks the actor may act
// on them: not themselves, and not someone with access the actor lacks.
func (s *Server) managed(e *core.RequestEvent, tx core.App, id string) (*core.Record, error) {
	actor := s.Actor(e)
	if id == actor.Person.Id {
		return nil, &PlayerError{Msg: "You can't do that to yourself.", Status: http.StatusConflict, Code: "self"}
	}
	target, err := tx.FindRecordById(People, id)
	if err != nil {
		return nil, &PlayerError{Msg: "No such person.", Status: http.StatusNotFound, Code: "not_found"}
	}
	if !actor.Grants.Covers(s.Roles().Grants(access.RoleOf(target))) {
		return nil, &PlayerError{Msg: access.ErrEscalation.Error(), Status: http.StatusForbidden, Code: "escalation"}
	}
	return target, nil
}

// roleError maps the access package's refusals to replies.
func roleError(err error) error {
	switch {
	case errors.Is(err, access.ErrLastAdmin):
		return &PlayerError{Msg: err.Error(), Status: http.StatusConflict, Code: "last_admin"}
	case errors.Is(err, access.ErrEscalation), errors.Is(err, access.ErrNotAllowed):
		return &PlayerError{Msg: err.Error(), Status: http.StatusForbidden, Code: "escalation"}
	case errors.Is(err, access.ErrSelf):
		return &PlayerError{Msg: err.Error(), Status: http.StatusConflict, Code: "self"}
	case errors.Is(err, access.ErrInactive):
		return &PlayerError{Msg: err.Error(), Status: http.StatusConflict, Code: "inactive"}
	case errors.Is(err, access.ErrRole):
		return userErr("%s", err.Error())
	}
	return err
}

// assignRole gives a person a role. Body: id, role.
func (s *Server) assignRole(e *core.RequestEvent, body M) (any, error) {
	id := Str(body, "id")
	err := access.AssignAs(s.App, s.Actor(e).Person.Id, id, access.Role(Str(body, "role")), s.Roles())
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return nil, &PlayerError{Msg: "No such person.", Status: http.StatusNotFound, Code: "not_found"}
		}
		return nil, roleError(err)
	}
	return s.personByID(id)
}

func (s *Server) personByID(id string) (any, error) {
	person, err := s.App.FindRecordById(People, id)
	if err != nil {
		return nil, err
	}
	return s.personView(s.App, person), nil
}

// setStatus suspends or reactivates a person. Body: id.
func (s *Server) setStatus(status string) func(*core.RequestEvent, M) (any, error) {
	return func(e *core.RequestEvent, body M) (any, error) {
		id := Str(body, "id")
		s.mu.Lock()
		err := s.App.RunInTransaction(func(tx core.App) error {
			target, err := s.managed(e, tx, id)
			if err != nil {
				return err
			}
			current := target.GetString(access.StatusField)
			if current == access.Removed {
				return &PlayerError{Msg: "This person was removed.", Status: http.StatusConflict, Code: "removed"}
			}
			if current == status {
				return nil
			}
			target.Set(access.StatusField, status)
			target.Set(fieldStatusAt, s.Wall())
			if status == access.Suspended {
				target.RefreshTokenKey() // every session ends
			}
			if err := tx.Save(target); err != nil {
				return err
			}
			if status == access.Suspended {
				return s.standDown(tx, id, s.Actor(e).Person.Id)
			}
			return nil
		})
		s.mu.Unlock()
		if err != nil {
			return nil, roleError(err)
		}
		s.afterPeopleChange()
		return s.personByID(id)
	}
}

// standDown stops what a person had going: their waiting requests leave the
// queue and the music accounts they own switch off for today.
func (s *Server) standDown(tx core.App, id, by string) error {
	if _, err := tx.DB().Delete(Requests, dbx.And(dbx.HashExp{"person": id}, dbx.In("played", 0, -1))).Execute(); err != nil {
		return err
	}
	_, err := tx.DB().Update(SourceAccess, dbx.Params{"enabled": false, "session": s.SessionKey(),
		"changedBy": by, "changedAt": s.Wall()}, dbx.HashExp{"owner": id}).Execute()
	return err
}

// revokeSessions signs a person out of every browser. Body: id.
func (s *Server) revokeSessions(e *core.RequestEvent, body M) (any, error) {
	id := Str(body, "id")
	err := s.App.RunInTransaction(func(tx core.App) error {
		target, err := s.managed(e, tx, id)
		if err != nil {
			return err
		}
		target.RefreshTokenKey()
		return tx.Save(target)
	})
	if err != nil {
		return nil, err
	}
	return s.personByID(id)
}

// revokeMySessions signs the caller out of every other browser and returns
// a fresh session for this one.
func (s *Server) revokeMySessions(e *core.RequestEvent, _ M) (any, error) {
	actor := s.Actor(e).Person
	if actor == nil {
		return nil, errJoinFirst
	}
	person, err := s.App.FindRecordById(People, actor.Id)
	if err != nil {
		return nil, err
	}
	person.RefreshTokenKey()
	if err := s.App.Save(person); err != nil {
		return nil, err
	}
	return s.WithToken(person)
}

// removePerson anonymises a person. Body: id, confirm (their current
// display name). Their plays, likes and past requests keep their id, now
// shown as RemovedName; their sign-ins, email, waiting requests and music
// account ownership go.
func (s *Server) removePerson(e *core.RequestEvent, body M) (any, error) {
	id := Str(body, "id")
	s.mu.Lock()
	err := s.App.RunInTransaction(func(tx core.App) error {
		target, err := s.managed(e, tx, id)
		if err != nil {
			return err
		}
		if target.GetString(access.StatusField) == access.Removed {
			return nil
		}
		if confirm := Str(body, "confirm"); confirm == "" || confirm != target.GetString("name") {
			return &PlayerError{Msg: "Type their name to confirm.", Status: http.StatusBadRequest, Code: "confirm"}
		}
		auths, err := tx.FindAllExternalAuthsByRecord(target)
		if err != nil {
			return err
		}
		for _, a := range auths {
			if err := tx.Delete(a); err != nil {
				return err
			}
		}
		target.Set("name", RemovedName)
		target.Set("fullName", "")
		target.Set("picture", "")
		target.SetEmail("")
		target.SetVerified(false)
		target.Set(access.RoleField, "")
		target.Set(access.StatusField, access.Removed)
		target.Set(fieldStatusAt, s.Wall())
		target.Set(fieldPasswordSet, false)
		target.SetRandomPassword() // and a new token key: every session ends
		if err := tx.Save(target); err != nil {
			return err
		}
		if _, err := tx.DB().Delete(LegacyDevices, dbx.HashExp{"person": id}).Execute(); err != nil {
			return err
		}
		if err := s.standDown(tx, id, s.Actor(e).Person.Id); err != nil {
			return err
		}
		_, err = tx.DB().Update(SourceAccess, dbx.Params{"owner": ""}, dbx.HashExp{"owner": id}).Execute()
		return err
	})
	s.mu.Unlock()
	if err != nil {
		return nil, roleError(err)
	}
	s.afterPeopleChange()
	return s.personByID(id)
}

// passwordResetLink makes a password reset link an administrator can pass
// on, for instances without email delivery. Body: id.
func (s *Server) passwordResetLink(e *core.RequestEvent, body M) (any, error) {
	var token string
	err := s.App.RunInTransaction(func(tx core.App) error {
		target, err := s.managed(e, tx, Str(body, "id"))
		if err != nil {
			return err
		}
		if target.GetString(access.StatusField) != access.Active || target.GetBool("guest") || target.Email() == "" {
			return &PlayerError{Msg: "Only active accounts with an email address have a password.", Status: http.StatusConflict, Code: "no_password"}
		}
		token, err = target.NewPasswordResetToken()
		return err
	})
	if err != nil {
		return nil, err
	}
	return M{"link": s.origin(e) + "/reset-password/" + token}, nil
}

// afterPeopleChange publishes what a suspension or removal changed.
func (s *Server) afterPeopleChange() {
	if err := s.loadInactive(); err != nil {
		s.App.Logger().Error("inactive people", "error", err)
	}
	s.accessChanged()
	s.queueChanged()
	s.accountsChanged()
}

// rolesView is the roles and what each may do (roles.assign).
func (s *Server) rolesView(*core.RequestEvent) (any, error) {
	roles := s.Roles()
	out := []M{}
	for _, role := range access.Assignable {
		entry := M{"role": string(role), "permissions": roles.Grants(role).List(),
			"defaults": access.Defaults(role, roles.PublicRead).List(), "configurable": role != access.Administrator}
		switch role {
		case access.Member:
			entry["custom"], entry["setting"] = roles.Member != nil, "roles.member"
		case access.Guest:
			entry["custom"], entry["setting"] = roles.Guest != nil, "roles.guest"
		}
		out = append(out, entry)
	}
	registry := []M{}
	for _, info := range access.Registry {
		registry = append(registry, M{"permission": info.Permission, "description": info.Description,
			"protected": access.Protected(info.Permission)})
	}
	return M{"roles": out, "permissions": registry}, nil
}
