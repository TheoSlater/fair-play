# Admin and setup UI (wave 3)

The screens on top of the wave 2 APIs. No server changes.

## Where it lives

| Part | Files | What |
| --- | --- | --- |
| Entry | `components/shell/SettingsPanel.tsx`, `providers/identity.tsx` | An **Admin** button in the Settings header, shown when any section is open to you. Opens the `admin` panel. |
| Shell | `components/admin/AdminDialog.tsx`, `lib/admin.ts` | Full-screen panel with a tab per section. `adminSections(identity)` decides which tabs show; the server still checks every request. |
| Controls | `components/admin/SettingField.tsx` | One control per `settings.Entry` kind. `LiveSetting` saves itself (switches and choices at once, text on Enter or blur). `SettingInput` is controlled, for setup's batch forms. Environment-locked settings are disabled and say so; `pendingRestart` shows **Restart needed**; secrets are write-only with a clear button. |
| Settings client | `lib/api/settings.ts`, `hooks/use-admin-settings.ts` | One `SettingEntry` parser for `/api/admin/settings` (auth and playback now share it). `useChangeSetting` is optimistic and rolls back with a toast. |
| Sections | `components/admin/settings-sections.tsx` (General, Sign-in, Playback, Data), `PeopleSection.tsx`, `RemovePerson.tsx`, `RolesSection.tsx`, `InvitationsSection.tsx`, `ServicesSection.tsx` | See below. |
| Setup | `components/auth/AuthPages.tsx`, `components/admin/ProviderSteps.tsx` | The existing `/setup` page now uses the shared controls and adds the music steps from `/api/admin/setup/providers`. |

## Sections and permissions

| Section | Opens with | Notes |
| --- | --- | --- |
| General | `settings.read` | Name, description, room, time zone, locale, features, public listening. Editing needs `settings.manage`. |
| People | `people.manage` | Search, status filter, role (needs `roles.assign`; not for yourself), password link, sign out everywhere, suspend, reactivate, remove (type the current name). |
| Roles | `roles.assign` | Permission grid for Admin (fixed), Member and Guest. Protected permissions can't be granted. Reset returns a role to its defaults. |
| Invitations | `invitations.manage` | Role, lifetime, optional email (with send when email is set up), reusable when allowed. The link shows once. Revoke open ones. |
| Sign-in | `settings.read` | Methods, accounts, session length. Says when Google isn't configured or email isn't set up. |
| Music services | `providers.manage` | Player (with Test), each streaming service (on, account kind, who can claim, owner), catalogue (with Test), metadata services, library work. **Check again** refreshes the overview. |
| Playback | `settings.read` | Queue reset (time, days for scheduled), turns, limits, duplicates, explicit, skipping, volume cap, radio, default vibe. **Start new queue** needs `queue.manage`. |
| Data | `settings.read` or `data.manage` | The `retention.*` settings and **Apply now** (`POST /api/admin/data/retention`, needs `data.manage`, confirmed first). |

Exports (`lib/api/data.ts`): **Export data** in a person's menu (`data.manage`, removed people included) and **Download my data** in the profile, for guests too. Both fetch with the session header and save a JSON file.

## Guest rights in one place

A guest's effective rights are `roles.guest` minus two playback switches
(`access.guestRequests`, `access.guestPlayback`; `Server.Grants`). Both
mechanisms stay. The Roles section shows the two switches under the grid as
**Guests**, and a guest grant that a switch currently takes away is dimmed and
labelled "off in guest playback". The switches are not repeated in Playback.

## Responsiveness

Every setting, role grant, role change, guest switch and account owner shows its new value on the next paint and reconciles with the server; a refusal restores the old value and toasts the server's message. Actions that aren't reversible (invite, revoke, suspend, remove, password link, provider test) disable their control and show progress while pending.

Checked in the dev mock with a 2 s delay on admin POSTs: the change was immediate, rapid repeat toggles ended in the server's state, and an invalid locale rolled back with the server's message.

## Checks

- `tsc -b`, `eslint .`, `vitest` (37 files, 264 tests, including `components/admin/admin.test.tsx`), `vite build`.
- `go vet`, `go test ./apps/server/...`.
- Dev mock: every section, a fresh instance from claim to **Finish setup**, and the music setup steps.

## Open

- The music setup steps don't block **Finish setup**; the server's completion only checks identity's steps. Registering them with `RegisterSetupStep` would make the player and services required.
- People shows up to 200 at a time; search finds the rest.
- With no clipboard access the password link stays in a toast until it's dismissed.
