# Wave 3: hardening and privacy (§15, §16, §17)

Branch `determined-murdock-a498f2`, on top of `generalisation-integration` at `112c411`. Not merged, pushed or deployed. The route → policy table is [routes.md](routes.md), regenerated on this branch.

## §15 Live updates

### What each viewer is sent

Every field of the live state now belongs to the permission of the REST route that serves the same data (`liveFields` in `internal/jukebox/live_access.go`):

| Field | Needs |
|---|---|
| `queue`, `player`, `connection` | `queue.read` |
| `settings` | nothing (the public settings, as `/api/instance`) |
| `services`, `libraryTracks`, `libraryCollections`, `libraryPeople`, `libraryRecovery`, `votes`, `votesRecovery` | `library.read` |
| `vibeCards` | `library.read`, while `features.vibes` is on |

- A stream sends only the fields its viewer may see. A hidden field is never sent, not even as a delta (`live.WithView`).
- A field missing from `liveFields` is never sent to anyone. `TestLiveFieldsAreMapped` parses the package and fails when code publishes a field that has no entry.
- On every access change (`accessChanged`: settings, roles, suspension, revoked sessions), each stream re-checks its viewer. It ends when the viewer may no longer read the stream, or when the set of fields they may see has changed. The browser then reconnects and gets a snapshot that matches.
- The developer console's live summary (`/api/dev/stats` `live`) uses the same view.
- The console's own stream (`/api/dev/events`) now also ends when its access goes.

### Stream tickets

`EventSource` can't send an `Authorization` header, so a signed-in browser used to stream as nobody, and with `access.publicRead` off it had no live stream at all. Now:

1. The browser sends `POST /api/events/ticket` with its session, and gets `{ticket, expiresIn: 60}`.
2. It opens `GET /api/events?ticket=…`.

Tickets:
- are 32 random bytes, held in memory only as a SHA-256 hash;
- are single-use and last 60 seconds;
- are bound to the person and their token key, so revoking sessions voids outstanding tickets;
- work only on `/api/events`;
- are capped at 4096 outstanding.

A spent, expired or made-up ticket gets 401 `ticket_invalid`. The session token never appears in a URL. Logged URLs are redacted anyway (see Logs).

Without a session, the browser opens the stream as before and sees what not-joined people may read.

Web (`apps/web/src/hooks/use-live-state.ts`):
- The hook fetches a ticket when it holds a session.
- On an error it closes a ticketed stream and reconnects with a new ticket, backing off from 0.5 s to 15 s, rather than letting the browser retry a spent URL.

## §16 Route review

Every route in routes.md was reviewed for:
- its permission;
- origin and browser identity;
- input bounds;
- SSRF;
- error leakage;
- what it reveals about people.

Auth is a bearer token with no cookies, and every state-changing route is a JSON POST through `s.post`, which checks `Origin`, requires `application/json` and bounds the body at 800 KB. Cross-site requests therefore can't act as a signed-in person. No unauthenticated control route was added.

### Fixed

| # | Finding | Fix | Test |
|---|---|---|---|
| 1 | Guests held `diagnostics.read`, so any guest saw everyone's search terms and requests by name. They also saw the server's data path, and could take every console slot. | `diagnostics.read` is now a member default, not a guest one (`roles.guest` can add it back). The data path is shown only to holders of `settings.read`. The console's live summary is filtered by the viewer's view. | `TestDeveloperToolsNeedSomeoneWhoJoined` |
| 2 | With `queue.batch` at 0 (the default), one request could add any number of tracks. Each one is validated, and each catalogue track also needs a lookup. | Hard ceiling `maxBatch` = 1000, the size of a fully resolved playlist (`playlists.MaxTracks`). | `TestBatchesAreBoundedWithoutABatchSetting` |
| 3 | `/api/library/import` with a `uri` skipped `/api/browse`'s checks: no prefix allowlist, no length cap, and the switched-off check used the service the caller claimed. | Both routes use one `folderService` check, and the service is derived from the uri itself. | `TestImportedFoldersAreCheckedLikeBrowsing` |
| 4 | A failed playlist sync stored `err.Error()` and showed it to every `library.read` holder: anonymous viewers when public listening is on, and diagnostics. | `publicMessage` stores only Fair Play's own fixed messages, or a generic one. Raw errors stay in the logs. | `TestPublicMessagesNeverCarryInternalErrors` |
| 5 | `/api/art` is public and uncached fetches had no limit. Any query string was passed to Volumio's `/albumart`. The CDN host was checked before the fetch but not at connect time, which left a DNS-rebinding window. | Cache misses are limited to 600 a minute per address (`limitArt`). Only Volumio's own albumart parameters pass (`web`, `path`, `icon`, `cacheid`, `metadata`, `size`). External hosts are fetched through a `netguard` client, which checks the dialled IP. | `TestAlbumArtPassesOnlyVolumioParameters`, `TestArtFetchesAreRateLimitedPerAddress` |
| 6 | `/api/vibe-studio/preview` ranks the whole library and is open to anyone with `library.read`. | 60 a minute per address (`limitPreview`). | (limiter shared with sign-in) |
| 7 | `/api/admin/accounts/owner` accepted suspended and removed people. | Only active people. | `TestAccountsGoOnlyToActivePeople` |
| 8 | 20 wrong guesses retired the setup code, so anyone could block setup until a restart. | Guesses no longer retire it. The code is 192 bits, and both claim routes already limit each address (10 per 10 minutes). | `access.TestBootstrap` |
| 9 | The rate limiter's memory grew with every address and was swept only of windows older than a day. | Windows older than the longest rule (an hour) are dropped hourly, and at once when there are 100,000 of them. | |
| 10 | `playback.control` said "your own requests", but it starts and pauses the whole jukebox. | Now reads "Start and pause the music, and skip your own requests". | routes.md |
| 11 | The log viewer read a PocketBase superuser token out of local storage, and logged URLs could carry tokens. | See Logs below. | `TestAdminLogsArePermissionedBoundedAndRedacted` |

Verified and left as they were:
- the art host allowlist, ports, https upgrade and redirect re-checks;
- `/api/admin/providers/test` (no redirects, no proxy, 64 KB, fixed messages);
- `netguard`;
- `/api/playlists/resolve` (fixed hosts, one at a time);
- search and browse bounds;
- `replyError`: unknown errors become a generic 500, and Volumio detail is only logged;
- `/api/player` (allowlisted fields);
- secret settings (write-only);
- emails: shown only to yourself, `people.manage` and invitation admins, and masked in invitation previews;
- queue changes limited to your own requests in the current session;
- vibe ownership;
- every people-admin change through `managed()`;
- `/api/record` and `/api/me/stats` (caller's own id).

### Open (policy decisions, not changed)

- **Guests and music accounts.** `accounts.own` is a guest default, so a guest can claim an unowned personal account and make it owner-only. `roles.guest` can remove it. Decide whether the default should change.
- **Fair Play playlists.**
  - Anyone with `library.edit` can add to, remove from and sync someone else's playlist. Renaming, detaching and deleting check the owner.
  - The comment in `library.go` says syncing stays with the owner.
  - Decide which is intended before changing either.
- **Genres.** A genre edit can create up to 12 new global genres. They are inserted before the rest of the request is validated, and outside its transaction, and there is no cap on the total.
- **Email enumeration.** `/api/auth/register` answers `email_taken`. It is rate-limited (10 an hour per address). A uniform answer would need email delivery to tell the owner instead.
- **PocketBase settings race.** Changing `retention.logs` saves PocketBase's settings, which its logger reads without a lock. Its own admin UI's settings save does the same. The field is a single int, so the race is benign, but `go test -race` reports it if requests are being logged at that moment. `TestLogRetentionFollowsTheSetting` therefore runs without traffic.
- **Per-person queue size.** With `queue.perPerson` at 0 there is no limit on waiting requests per person, only per call. The setting is the control.

## §17 Retention, export and backup

### Retention

New admin settings (`internal/settings/data.go`):

| Key | Kind | Default | Deletes |
|---|---|---|---|
| `retention.plays` | days, 0–3650 | 0 (keep) | `plays` that started before the cutoff and have ended, and `play_events` before it. Stats and Track Record only cover what is kept. |
| `retention.requests` | days, 0–3650 | 0 (keep) | `requests` created before the cutoff, outside the running queue session. Also `turns` of sessions with no requests left. |
| `retention.likes` | days, 0–3650 | 0 (keep) | `track_likes` older than the cutoff. Live browsers hear of it through the existing record hooks. |
| `retention.logs` | days, 1–365 | 5 | Sets PocketBase's own log retention (`Logs.MaxDays`). 0 is refused, because to PocketBase it means "don't log". |

- A worker applies retention at start and then hourly (`runRetention`; not on read-only instances).
- `POST /api/admin/data/retention` (`data.manage`) applies it at once and returns what it deleted.
- Deletion goes through PocketBase's record API, in batches of 500, each batch in a transaction.
- Every default keeps what instances kept before.

Removal still anonymises: the person becomes `Former member` and their history is kept under their id. Retention then removes old history for everyone alike, removed people included. Removal itself already deletes the person's waiting requests.

### Data export

- `GET /api/me/export`: everything Fair Play holds that names the caller, as an attachment. Any signed-in person can use it.
- `GET /api/admin/people/export?id=`: anyone's, with the new protected permission `data.manage`. Removed people's exports show `Former member` and what history kept. Each admin export is logged with who asked.
- The document (version 1) holds:
  - the profile;
  - the names of the sign-in providers (not their account ids);
  - every row naming the person in `requests`, `turns`, `track_likes`, `plays` (as requester, vibe chooser or skipper), `play_events`, `saved_vibes`, `library_tracks`, `library_collections`, `genres`, `source_access`, `invitations` (without the token hash) and `invitation_uses`.
- Not included: legacy device tokens, and PocketBase request logs (which carry the person id only, and age out under `retention.logs`).

### Backup and restore

Everything Fair Play stores is in the PocketBase data directory, `JUKEBOX_DATA` (default `<data>/pb_data`):
- `data.db`: people, settings, queue, library and history;
- `auxiliary.db`: logs;
- `storage/`;
- `backups/`.

Outside it, and backed up with the deployment rather than here:
- the deployment environment;
- `FAIRPLAY_*` locked settings;
- secrets in env;
- certificates;
- the Spotify daemon's config.

Backup, while running:
- Use PocketBase's backups: the admin UI at `/_/` → Settings → Backups, or `POST /api/backups` as a PocketBase superuser.
- Each backup is a zip in `pb_data/backups`. The same screen schedules automatic backups (cron, keep N) and can send them to S3-compatible storage.
- This is the supported way to back up a running instance. Copying `data.db` while the server writes to it can give a torn copy.
- Destructive migrations also take a `pre-migration-<id>-<time>.zip` there by themselves (foundations).

Backup, stopped:
1. Stop the service.
2. Copy the whole `pb_data` directory.
3. Start it again.

Restore:
1. Stop the service.
2. Move the current `pb_data` aside.
3. Unzip the backup into a fresh `pb_data`, or copy the saved directory back.
4. Start the service.

PocketBase can also restore a backup from the same Backups screen, which restarts the app. Startup refuses a database that has migrations this build doesn't know, so restore onto the same or a newer build. A newer build runs any pending migrations on start.

Privacy:
- Backups hold everything an export would, for everyone, and retention does not reach into them.
- Keep them only as long as the retention you configured, store them encrypted or access-controlled, and remember that an erased person may still be in older backups.
- After a restore, run `POST /api/admin/data/retention`. That way a restored backup doesn't bring back history that retention had already removed (removals made after the backup was taken are not replayed).

## Logs

`PocketBaseLogs` is replaced:
- **Server:** `GET /api/admin/logs?page=&level=&q=` needs the new protected permission `logs.read`.
  - It reads PocketBase's logs through its own query.
  - 25 per page, pages 1–400.
  - Level is one of `debug`, `info`, `warn` or `error`.
  - The search term is at most 200 characters.
  - In logged URLs, the values of `ticket`, `token`, `code`, `state`, `key`, `password` and `secret` are replaced with `redacted`.
- **Web:** `ServerLogs` (`components/shell/ServerLogs.tsx`) uses the person's own session and renders nothing without `logs.read`. The superuser-token read from local storage and the "Open PocketBase" link are gone.

## Identity loose ends

- **Rate limits stay in memory, per process.**
  - Fair Play is one process over one SQLite database, so there is no second process to share counters with.
  - Only a restart resets them, and a remote caller can't cause one.
  - Persisting them would put a write on every sign-in attempt for no gain.
  - The limiter's memory is now bounded (finding 9).
  - Behind a proxy, PocketBase's trusted-proxy settings must be set so `RealIP` is the client, as identity.md says.
- **A removed person's Google account signing in creates a new person.** This is intended, and was confirmed:
  - Removal is erasure: the link to the Google account is deleted, and keeping a hash of it to recognise them would keep the personal data removal promises to drop.
  - To keep someone out, suspend them: suspension keeps the link and refuses sign-in (`refuseSuspended`).
  - With registration `open`, a removed person can come back as a new person with no history; `invitation` or `closed` registration prevents that.

## Permissions added

Both are protected (administrators only, never in `roles.member` / `roles.guest`):
- `logs.read`: "Read the server logs".
- `data.manage`: "Export people's data".

`diagnostics.read` moved from the guest defaults to the member defaults.

## For the admin/setup UI session (wave 3, `apps/web`)

- Done in the admin UI (`admin-ui.md`): the Data section, **Export data** per person and **Download my data**. Originally: controls for the `retention.*` settings. They come through `GET/POST /api/admin/settings` like any other setting.
- Useful actions to add:
  - "Apply retention now": `POST /api/admin/data/retention`.
  - "Export this person": `GET /api/admin/people/export?id=`.
  - "Download my data": `GET /api/me/export`, which needs the `Authorization` header, so fetch it and save the blob.
- `ServerLogs` replaced `PocketBaseLogs` in `components/shell/`, which touched `DeveloperPanel.tsx` and `settings.test.tsx`.
- `use-live-state.ts` now fetches stream tickets.
- The role editor lists the two new permissions from `/api/admin/roles` automatically.

## Checks

- **Server:** `go vet ./...`, `go test ./...`, and `go test -race ./internal/jukebox ./internal/live`.
  - Under `-race`, background track matching could outlive a test's app and crash (`sources.go`). `Start`'s stop function now waits for all the background work it cancels, the new retention worker included.
  - The known race in `TestStudioGenreFilterWithDiscovery` is fixed: the test swaps the TIDAL client before background work starts (`liveHarnessWith`).
- **Web:** `tsc -b`, `eslint .`, `vitest run` and `vite build`.
- **New tests:**
  - `live_access_test.go`: filtering, view changes, anonymous streams, public listening off, ticket reuse, expiry, revoked sessions, and tickets refused off the stream;
  - `live.TestBroadcast_view_never_sends_hidden_fields`;
  - `logs_test.go`;
  - `retention_test.go`: retention, the route, log days and export, including removed people;
  - `hardening_test.go`;
  - the web ticket test in `use-live-state.test.tsx`;
  - `ServerLogs` in `settings.test.tsx`.
