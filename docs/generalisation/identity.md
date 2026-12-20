# Wave 2: identity

Branch `generalisation-identity-cae0ae`. Not merged, pushed or deployed. Builds on wave 1 ([foundations.md](foundations.md)); the route → policy table is [routes.md](routes.md).

## What landed

| Area | Where | Summary |
|---|---|---|
| Roles | `internal/access/roles.go` | Admin, Member, Guest. Member and Guest permissions are admin-configurable (`roles.member`, `roles.guest`); protected permissions never leave Admin. `AssignAs` blocks self-changes, escalation and inactive actors/targets. The last active admin can't be demoted, suspended or removed. |
| People | `internal/jukebox/people.go` | List/search/filter, assign role, suspend/reactivate, revoke sessions, remove (anonymise), password-reset link. Owned records reference the person by id, so history survives every change. |
| Invitations | `internal/jukebox/invitations.go` | Role, optional email, expiry, use limit (0 = reusable, only with `auth.reusableInvitations`). 32 random bytes, SHA-256 stored, link shown once. Revocable. Redemption is transactional; 20 concurrent redemptions of a 3-use invitation give exactly 3 (`TestConcurrentInvitationRedemption`). Optional email via PocketBase SMTP. |
| Sign-in policy | `internal/jukebox/identity_policy.go`, `identity.go` | Guest, local email/password (PocketBase native), Google (any account or restricted to Workspace domains), invitation-only or closed registration, allowed domains, email verification, default role, session lifetime. Rate limits on every sign-in path. |
| Setup | `internal/jukebox/setup.go` | Typed, resumable steps (`admin`, `instance`, `time`, `sign-in`). First admin needs the bootstrap code. Locked once complete. `RegisterSetupStep` for other waves. |
| Web | `apps/web/src/components/auth/`, `hooks/use-auth.ts`, `lib/api/auth.ts` | Sign-in dialog with the enabled methods, `/invite/:token`, `/reset-password/:token`, `/verify/:token`, `/setup` (replaces the player until complete). Typed clients and query hooks for the wave-3 admin UI (`admin.*`, `usePeople`, `useRoles`, `useInvitations`, `usePeopleActions`, `useInvitationActions`, `useRolePermissions`). |
| Migration | `internal/jukebox/identity_schema.go` | Migration **3** `identity`: people `status`, `statusAt`, `passwordSet`, `invitedBy`, `invitation`; collections `invitations`, `invitation_uses`. An instance that already has people is marked set up. Tested on synthetic legacy data (`TestMigrationsKeepEveryLegacyRecord`). |

## Settings added

All admin scope. `settings` gained two kinds: `int` (`Min`/`Max`) and `list` (strings, trimmed, deduplicated; env value is comma-separated).

| Key | Kind | Default | Notes |
|---|---|---|---|
| `auth.password` | bool | false | Email and password accounts |
| `auth.google` | bool | true | Only offered when the Google client is configured |
| `auth.googleWorkspace` | list | — | Restrict Google to these Workspace domains. Locked by `GOOGLE_WORKSPACE_DOMAIN` |
| `auth.allowedDomains` | list | — | Email domains that may register without an invitation |
| `auth.registration` | enum | `open` | `open`, `invitation`, `closed` |
| `auth.defaultRole` | enum | `member` | `member` or `guest` for new accounts |
| `auth.emailVerification` | bool | false | Needs SMTP |
| `auth.sessionHours` | int 1–8760 | 8760 | PocketBase auth token duration |
| `auth.reusableInvitations` | bool | false | Allows invitations without a use limit |
| `roles.member`, `roles.guest` | list | built in | Permission names; protected and unknown names are refused |
| `setup.completed`, `setup.steps` | bool, list | | Written by the setup endpoints |

## Decisions

- **No custom roles.** Three fixed roles with configurable Member/Guest grants keep the permission model and the last-admin rule simple. Protected: `settings.read`, `settings.manage`, `people.manage`, `roles.assign`, `invitations.manage`, `providers.manage`.
- **Invitations bypass `auth.allowedDomains`** (the admin chose the person) but not Workspace restriction (Google itself enforces `hd`). An invitation with an email only works for that email. Invitations only raise a role, never lower it.
- **Suspension** refreshes the token key (all sessions end), deletes the person's waiting requests and switches off music accounts they own for today. Live streams close on the next access change.
- **Removal** anonymises (`Former member`), unlinks external auths, scrambles the password and releases account ownership. Requests, likes and history keep the record id. Confirmation is the person's current name.
- **Legacy browser tokens** are exchange-only: `/api/me` swaps an old device token for a session once, then the web forgets it. `/api/join` no longer writes `legacy_devices`, `s.Actor` no longer reads a body token. New browsers never generate one.
- **`s.Person(e, body)`** keeps its signature for existing and in-flight callers (the Vibe Engine routes) but ignores the body: it returns the authenticated, active person or `errJoinFirst`. Permission names (`VibeSet`, `LibraryRead`, `DiagnosticsRead`, `ProvidersManage`, …) are unchanged.
- **Own rate limiter** (fixed window, keyed by `e.RealIP()` and, for passwords, the account). PocketBase's limiter would put every client behind a proxy in one bucket unless `TrustedProxy` is set. Behind a proxy, set PocketBase's trusted proxy headers so `RealIP` is the client.
- **Several public origins.** `JUKEBOX_PUBLIC_ORIGIN` takes a comma-separated list; links and OAuth redirects use the origin matching the request's host. PocketBase's `Meta.AppURL` is set to the first so email links work.
- **Sign-in lockout guard.** A policy change that leaves no viable sign-in method (for anyone) is refused with 409 `sign_in_lockout`. Email verification and reset need SMTP; without it they are refused (409 `email_off`) and the UI shows them as unavailable.
- **SSE re-authorisation.** Every access change (role, status, grants, policy) wakes `/api/events` streams; each re-checks its person and grants and closes if no longer allowed.

## For other sessions

- **Migration ID 3** is taken by `identity`. A session that also appended ID 3 must renumber when merging; migrations run in ID order and record their ID.
- Providers: `RegisterSetupStep(SetupStep{...})` adds a setup step (settings-only steps need no code beyond the definitions). `s.Inactive(id)` reports suspended or removed people; `accountOn` already uses it. `ProvidersManage` is protected.
- Wave 3 admin UI: every endpoint it needs is under `/api/admin/people`, `/api/admin/roles`, `/api/admin/invitations`, and `/api/admin/settings` for `auth.*`/`roles.*`. The admin screens are in `apps/web/src/components/admin/` (see `admin-ui.md`).

## Risks and open questions

- Rate limits are in-memory and per process; restarts reset them.
- `auth.sessionHours` applies to tokens issued after the change. Existing tokens keep their expiry; revoke sessions to cut them short.
- Without SMTP there is no self-service password reset; admins use the password-reset link (`/api/admin/people/password-link`).
- Google sign-in of a removed person's Google account creates a new person (the old link was deleted on removal). Intended, but worth a look in wave 3.
- OIDC providers beyond Google are not implemented; `Method` constants and `viableMethods` are where they plug in.
