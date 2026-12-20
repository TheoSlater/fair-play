# Fair Play

A shared jukebox for Volumio. People search the music sources the player offers, add requests under their own name and take fair turns on the speakers.

- One search across the player's sources, with playlist and share-link import.
- A fair queue: first-time requesters go first, then turns interleave between people, each keeping their own order.
- Live now playing, artwork-reactive colours, likes, vibes and listening statistics.
- Accounts with roles and permissions, invitations, email and password or Google sign-in, and guests.
- An admin area for every setting, music service and person.

Fair Play is a single Go executable with PocketBase embedded. PocketBase keeps everything in one SQLite database under the data directory. The same executable serves the React app.

```
Browser -> Fair Play (Go + PocketBase) -> Volumio (HTTP and Socket.IO)
```

## Run it

### Docker

```sh
docker compose up -d
```

This builds the image and serves Fair Play on port 8787, with data in the `fairplay-data` volume. Set `VOLUMIO_URL` in [`compose.yaml`](compose.yaml), or set the player address during setup.

### From source

Use the Go version in `go.work` and Node.js 24.

```sh
make setup
make build
JUKEBOX_DATA=./pb_data bin/fairplay
```

Fair Play listens on `127.0.0.1:8787`. Set `JUKEBOX_HOST=0.0.0.0` to accept connections from other machines.

### First run

A new install has no administrator and connects to no player. The server prints a one-time setup code in its log. Open Fair Play in a browser, enter the code and create the administrator account, then work through setup: name, time and language, sign-in, player and music services.

`fairplay smoke --app <url>` checks that an install answers, reports its setup state and serves the web app. The container's health check runs it.

## Configuration

Most configuration lives in the admin area. Every setting can also be enforced from the environment as `FAIRPLAY_<KEY>`, such as `FAIRPLAY_INSTANCE_NAME`. An enforced setting is shown locked.

These are read only from the environment:

| Variable | Default | Purpose |
| --- | --- | --- |
| `JUKEBOX_HOST` | `127.0.0.1` | Bind address |
| `JUKEBOX_PORT` | `8787` | Port |
| `JUKEBOX_DATA` | `data/pb_data` | PocketBase data directory |
| `JUKEBOX_STATIC` | `apps/web/dist` | The built web app |
| `JUKEBOX_PUBLIC_ORIGIN` | Unset | Browser origins accepted behind an HTTPS proxy, comma-separated |
| `JUKEBOX_TRUSTED_PROXIES` | Unset | Proxy addresses whose forwarded headers are trusted |
| `JUKEBOX_READ_ONLY` | Unset | `1` follows a player without sending it commands |
| `JUKEBOX_DISABLED_SERVICES` | Unset | Sources to take out entirely (`tidal`, `ytmusic`, `soundcloud`, `spotify`) |
| `JUKEBOX_ART_HOSTS` | Unset | Extra HTTPS image hosts the artwork proxy may fetch |
| `VOLUMIO_URL` | Unset | Player address; locks the setting |
| `VOLUMIO_SOCKET_URL` | `VOLUMIO_URL` | Player live address |
| `TZ` | Host zone | Fallback time zone |

Google sign-in needs `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`, with `GOOGLE_WORKSPACE_DOMAIN` to limit it to one Workspace. Genre and audio-feature services (ListenBrainz, Discogs, Last.fm, TIDAL) take their credentials from the admin area or the variables named there.

## Data

Retention, exports and backups are in the admin area's Data section and in [hardening.md](docs/generalisation/hardening.md). Back up the data directory with SQLite's backup facility, or stop Fair Play before copying it.

## Develop

```sh
make setup
make dev-server
```

In another terminal, run `make dev-web` and open `http://localhost:5173/`. The dev server mocks Volumio, Spotify and Google and keeps its data under `data/mock/`. Switch the mock player's fixture with `curl 'http://127.0.0.1:8791/__scenario?name=dark'`.

```sh
make test
make check
```

Tests use temporary databases and mocked players and fetches.

| Path | Contents |
| --- | --- |
| [`apps/server`](apps/server) | Go executable, schema, playback engine and integrations |
| [`apps/web`](apps/web) | React app ([architecture](apps/web/README.md)) |
| [`docs`](docs) | [API notes](docs/api.md), [design notes](docs/generalisation), [Vibe Engine](docs/vibe-engine.md) |

## Licence

Fair Play is free software under the [GNU Affero General Public License v3.0](LICENSE). If you run a modified version for others over a network, you must offer them its source.
