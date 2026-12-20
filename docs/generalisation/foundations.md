# Wave 1: foundations

Branch `generalisation/foundations`. Not merged, pushed or deployed.

This wave lays the ground for the other generalisation sessions. It adds typed instance settings, a permission registry that every route goes through, a versioned migration framework, and private-free defaults. The audit of organisation-specific assumptions is in [audit.md](audit.md). The route → policy table is in [routes.md](routes.md), which a test regenerates.

## Configuration layers

| Layer | Where it lives | Who changes it | Examples |
|---|---|---|---|
| Deployment config | Env vars read once in `jukebox.LoadConfig` | Whoever runs the process | `VOLUMIO_URL`, `JUKEBOX_DATA`, `JUKEBOX_PUBLIC_ORIGIN`, `MERGE_CONFLICT_ORIGIN`, `GOOGLE_WORKSPACE_DOMAIN` |
| Instance settings | `app_settings` collection through `settings.Store` | Admins (`POST /api/admin/settings`, `fairplay instance import`), or locked by env | `instance.name`, `terms.room`, `access.guests`, `features.vibes` |
| Secrets | Env today. `settings.Definition{Secret: true}` is ready: write-only, never in `Public()`, `Describe()` shows only `set` | Admins or the deployment | Provider tokens (providers session) |
| Per-user preferences | Browser-local (`apps/web/src/lib/settings.ts`), plus the music-account owner's settings on `source_access` | The person | Theme, motion, account schedule |
| Runtime state | `runtime` collection, the queue and history collections | The server | Current vibe, queue order, session day |
| Capabilities | Derived at runtime, never stored as settings | Nobody | Volumio services found, Google configured, Merge Conflict on |

Precedence for an instance setting: **env `FAIRPLAY_<KEY>` > stored value > default**. A key's env name is its dotted key in upper snake case, for example `access.publicRead` → `FAIRPLAY_ACCESS_PUBLIC_READ` and `terms.room` → `FAIRPLAY_TERMS_ROOM`. An env value is validated like any other value. A bad one stops startup. An env-set key is `locked`, and writing it returns 409 `setting_locked`. A stored value that newer rules reject falls back to the default and is reported. Reset stores null, which means "use the default".

`Restart: true` keys (only `instance.timezone` so far) keep their boot value until the next start. `Describe()` then marks them `pendingRestart`. Every write bumps a global revision. Live clients get `{revision, values}` in the `settings` field of the state stream and ignore a revision older than the one they have.

## Instance settings (`settings.Instance()`)

| Key | Kind | Default | Notes |
|---|---|---|---|
| `instance.name` | string ≤60 | `Fair Play` | Document title |
| `instance.description` | text ≤280 | `""` | |
| `terms.room` | string | `room` | Lowercase noun. Drives “{room} likes”, “{Room} favourites”, “{Room} Mix” and the Track Record copy |
| `instance.timezone` | IANA zone, restart | `""` (server zone) | Session day, stats, Track Record, account schedules |
| `instance.locale` | BCP 47 | `en` | Track Record dates |
| `access.guests` | bool | true | Off: no new guest joins (403 `guests_off`). The web offers only Google sign-in |
| `access.publicRead` | bool | true | Off: anonymous callers lose `queue.read` and `library.read`. Live SSE also needs a person, so clients poll (see risks) |
| `features.vibes` | bool | true | Off: vibe routes 404, the running vibe is cleared, the picker is hidden |
| `features.record` | bool | true | Off: Track Record routes 404 |

None of these has admin UI yet. That belongs to the admin/identity sessions, which can build on `GET/POST /api/admin/settings` and the `Entry` shape.

## Permissions

`access.Registry` lists every permission. Default roles nest: anonymous ⊂ guest ⊂ member ⊂ admin. See the matrix in [routes.md](routes.md). `people.role` holds `admin`, `member` or `guest`. When it is empty, the role is `guest` for guest records and `member` otherwise. That way existing people keep exactly what they had, and no migration has to guess at anyone's role.

- Every route registers through `Server.handle(router, method, path, policy, h)`. It panics without a policy and calls `Server.Authorize` before the handler. `TestEveryRouteHasAPolicy` keeps `routes.md` in step (`go test ./internal/jukebox -run TestEveryRouteHasAPolicy -update-docs`).
- `Authorize`, in order:
  1. Feature off → 404 `feature_off`.
  2. Public → allowed.
  3. Granted → allowed.
  4. A legacy-specific denial: `likes_sign_in`, `library_sign_in` or `developer_sign_in`.
  5. Anonymous → the existing “join first” 400, or 401 `join_required`.
  6. Otherwise → 403 `forbidden`.
- `Server.Actor(e)` gives `{Person, Role, Grants}` and is cached per request.
- Data-layer guards (`access.BindGuards`, inside the saving transaction, so the PocketBase admin API is covered too):
  - Unknown roles are refused.
  - No record is *created* as admin.
  - Demoting or deleting the last admin is refused.
- `access.Assign(app, actor, target, role)` is the escalation-safe path for people UI. The actor needs `roles.assign` and must cover both the old role and the new one. `Grant`/`Revoke` are for the CLI and bootstrap.
- First admin: when there is none, startup prints a one-time code to the log. A joined person redeems it with `POST /api/admin/claim {code}`. The code lives only in memory and is compared in constant time. It stops working after one use or once an admin exists; wrong guesses are rate-limited per address (see [hardening.md](hardening.md)). The alternative is `fairplay admin grant <person id>`. Nothing grants admin by name or email.

## Migrations

`migrate.Run(app, jukebox.Migrations, Options{Backup})` runs every pending migration in order, each in its own transaction, recording it in `fairplay_migrations`.

- A `Destructive` migration first takes a PocketBase backup named `pre-migration-<id>-<time>.zip` in `pb_data/backups`.
- Startup is refused when the database has migrations this build doesn't know (a newer database) or the list has gaps or duplicates.
- `EnsureSchema` still owns additive collection setup. Migrations cover steps that must run once, in order.

Current migrations: 1 `app settings` (collection), 2 `people roles` (`people.role` field). Both are additive. `jukebox.Prepare(app, google)` is the single startup path: schema, migrations, a settings check, then guards. The server and every CLI command use it.

`TestMigrationsKeepEveryLegacyRecord` seeds synthetic legacy data in every collection, `_externalAuths` included. It checks that every row survives `Prepare` unchanged, and that running it again changes nothing.

## CLI

```
fairplay people                      # id, role, name
fairplay admin list | grant <id> | revoke <id>
fairplay instance export             # stored (not env, not secret) settings + admin ids as JSON
fairplay instance import <file.json> # validates everything first, then applies
```

Settings changed by the CLI reach a running server only after a restart. The command says so.

## Moving the office deployment

The office's values are no longer defaults, so after this branch ships the office must set them privately. Nothing is lost: users, Google links, requests, library, collections, likes, genres, edits, matches, history, vibes, music accounts and preferences are untouched (the migrations are additive, and the test above shows it).

1. Keep the deployment env private as it is today (`VOLUMIO_URL`, `GOOGLE_WORKSPACE_DOMAIN`, Google client, `JUKEBOX_PUBLIC_ORIGIN`). Add `MERGE_CONFLICT_ORIGIN`, which no longer has a default.
2. Write a private instance file (see [instance.example.json](instance.example.json)) with `terms.room: "office"`, `instance.timezone: "Europe/London"`, `instance.locale: "en-GB"`, and the office admin ids from `fairplay people`. Run `fairplay instance import` and restart. Or set the same values as `FAIRPLAY_*` env in the service unit.
3. Music-account owners already sit on `source_access` by id. `source-owners.json` is only read for owners not yet linked and can be left alone.

Until step 2 runs, the office will show “room likes”, “Room Mix” and `en` dates. The vibe stored as “Office Mix” stops matching and is cleared. The day boundary uses the unit's `TZ=Europe/London`, so it stays correct.

## API for later sessions

Server (`apps/server/internal`):
- `settings`:
  - `Definition`, `NewRegistry`, `Instance()`, the key constants.
  - `Open(app, reg, Options{Getenv, Now})` → `*Store`.
  - Store methods: `String`, `Bool`, `Running`, `Secret`, `Set(key, raw, by)`, `Reset(key, by)`, `Public() Snapshot`, `Describe() []Entry`, `Revision`, `Reload`, `Watch(fn)`, `Zone()`.
  - Errors: `ErrUnknown`, `ErrLocked`, `*Invalid`.
  - To add a setting, append a `Definition` to `Instance()` (or a new registry) and read it through the store. Never read it straight from the collection.
- `access`:
  - Types and the registry: `Permission`, `Registry`, `Role`, `Defaults(role, publicRead)`, `RoleOf`, `Set`.
  - Policies: `Need`, `Open`, `.When`, `.Explain`.
  - Role changes: `BindGuards`, `Assign`, `Grant`, `Revoke`, `Admins`.
  - First admin: `NewBootstrap`.
  - Errors: `ErrLastAdmin`, `ErrEscalation`, `ErrNotAllowed`, `ErrRole`.
- `migrate`: `Migration{ID, Name, Destructive, Up}`, `Run`, `Pending`, `List`. Append to `jukebox.Migrations` with the next id. Never edit or reorder a shipped one.
- `jukebox`:
  - Startup and routing: `Prepare`, `New(cfg, app) (*Server, error)`, `Server.handle`, `Authorize`, `Actor`, `RouteTable`.
  - Instance values: `Clock()` (instance-zoned now), `Zone()`, `Room()`, `MixName()`.
  - `Config.Getenv` is injectable for tests.

HTTP:
- `GET /api/instance` → `{revision, values}`. Public.
- `GET /api/admin/settings` → `{revision, settings: Entry[]}`. Needs `settings.read`.
- `POST /api/admin/settings {key, value}` or `{key, reset: true}`. Needs `settings.manage`.
- `POST /api/admin/claim {code}` → the profile with `role: "admin"`.
- `GET /api/me` now includes `role` and `permissions`.
- Vibe cards carry `mix: true` for the room mix.

Web (`apps/web/src`):
- `lib/instance.ts`:
  - `Instance` and `parseInstance`.
  - Terminology: `termsFor(room)` → `{room, Room, likes, mix}`.
  - Current values outside React: `currentInstance()`, `currentTerms()`, `clockOptions()`.
- `hooks/use-instance.ts`:
  - `useInstance()` and `useTerms()`, both on the `INSTANCE_KEY` query.
  - `useInstanceSync()`, mounted once in `App`.
- The live stream writes newer `settings` revisions into the same cache.

## Decisions

- Settings live in a PocketBase collection, one record per key, written with record APIs and no raw SQL. The revision is the highest record revision, so it survives restarts with no extra counter.
- The public route is `/api/instance` because PocketBase owns `/api/settings`.
- An empty role means the legacy default, so roles needed no data migration and existing people's access is unchanged.
- Guests keep everything they could do before (request, control, volume, vibes, own accounts, own stats, Track Record, dev tools). Tightening that is policy for the hardening session, now a one-line change in `access.Defaults`.
- `/api/diagnostics`, `/api/dev/*` now need a joined person (`diagnostics.read`); they were open to anonymous callers before.
- The Merge Conflict source is off unless configured, rather than pointing at a placeholder origin.
- `volumio.local` is the Volumio default because it is Volumio's own hostname.
- Track Record's fixed time shapes (“4:47pm”, LED “08:52”) stay. Only dates and the zone follow instance settings.

## Risks and open items

- **SSE with `access.publicRead` off**: solved by single-use stream tickets (hardening).
- Guests no longer hold `diagnostics.read` by default (hardening).
- `instance.locale` defaults to `en`, so the office's date format changes until it imports `en-GB` (see the steps above).
- Renaming the room renames the mix. A running vibe stored under the old mix name is cleared at the next check.
- The bootstrap code is printed to stdout. Log shipping would copy it, but it works only once and only while no admin exists.
- Settings writes publish only from the process that made them. A CLI import needs a restart.
- Not done here, by design: admin settings UI, people/invitation UI, provider registry, `source-owners.json` removal, localStorage key rename.
