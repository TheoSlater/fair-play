# API notes

## Errors

Every API error is JSON with `error` (a sentence for people) and `code`:

| Status | Code | Meaning |
| --- | --- | --- |
| 400 | `bad_request`, `source_disabled` | The request was invalid or names a switched-off source |
| 400 | `invalid_url`, `not_playlist`, `short_link`, `unsupported_provider` | Playlist import: the pasted link can't be imported (see below) |
| 404 | `playlist_not_found` | Volumio couldn't open that playlist: private, deleted, or the service needs signing in again |
| 429 | `busy` | Two playlists are already loading; try again in a moment |
| 503 | `frontend_missing` | The web app hasn't been built (`npm --prefix apps/web run build`) |
| 409 | `volume_fixed` | Volumio has volume control disabled for this output |
| 500 | `server_error` | A Fair Play bug. The server logs the underlying error |
| 502 | `volumio_unreachable`, `volumio_error`, `volumio_rejected` | Volumio didn't answer, answered with an error, or refused a command. The reason is logged as `Volumio: …` |
| 502 | `provider_unavailable` | The Volumio plugin for that service can't browse playlists on this player (Spotify today) |

Volumio state polls time out after 6 seconds, commands after 10 and searches after 25. After a failed connection, Fair Play answers immediately for 3 seconds instead of waiting out another timeout. The page treats Fair Play as unreachable only after two network failures in a row. It keeps the last good queue on screen when a refresh fails, and says which side is having trouble.

Requests already queued from a source that has since been switched off are marked as failed when their turn comes, and the queue moves on.

## Artwork and volume

`/api/player` adds `albumart` (a same-origin URL or `null`), `volume`, `mute`, `disableVolumeControl` and `uri` to the existing fields.

Artwork is served by `GET /api/art?src=…`, so the HTTPS page never loads mixed content and the browser can sample colours from it. The proxy only fetches Volumio's own `/albumart?…` path, or HTTPS images from the CDNs Volumio's plugins use (Tidal, SoundCloud, YouTube/Google, Spotify), upgrading `http:` to `https:`. It refuses other hosts, credentials in URLs, odd ports, hosts that resolve to private addresses, redirects that leave those rules, non-image responses (SVG included) and files over 4 MB. Responses are cached in a 24 MB in-memory LRU and in the browser for a day. Volumio's `sourceicon` service logos are treated as "no artwork". Any artwork failure is a quiet 404; the page then shows the track's title as a typographic sleeve.

`POST /api/volume` takes the browser identity like the other controls, and one of:

```json
{"action": "set", "volume": 40}
{"action": "mute"}
{"action": "unmute"}
```

Volume must be a whole number from 0 to 100; strings, booleans, fractions and other actions are rejected with 400. When Volumio reports `disableVolumeControl`, the endpoint returns 409 and sends nothing. It uses Volumio's REST form `/api/v1/commands/?cmd=volume&volume=<0-100|mute|unmute>`. Volumio answers "Success" even when a mixer ignores the change, so the response is re-read from `getState` and the page reconciles with the next poll.

## Playlist import

`POST /api/playlists/resolve` takes `{"url": "<share link>", "token": "<browser identity>"}` and returns a preview; it never changes the queue. Adding tracks goes through the existing `POST /api/requests`, so fair turns, per-person order and all-or-nothing batch validation stay in place. There is no per-person track limit.

Paste a share link into the search field to preview a track or collection. Full links support TIDAL tracks, albums, playlists and mixes, YouTube Music tracks, albums and playlists, Spotify tracks, albums and playlists, public SoundCloud tracks and sets, and published Merge Conflict recordings. Collection previews depend on the installed Volumio plugin and enabled sources. A YouTube Music watch link with a playlist parameter previews the track. A playlist link previews the collection.

Fair Play validates the link before constructing a Volumio URI. It reads metadata from fixed provider endpoints and does not follow arbitrary pasted URLs or redirects. For short URLs that require a redirect, open the link and copy the full address. Direct YouTube video links on youtu.be work. If public metadata is unavailable, a track preview can display its provider ID.

Collection previews retain their 12-page and 1,000-track fetch bounds. The HTTP request size bound still applies to any one batch.

Provider link parsers and Volumio URI mappings live in the [Go playlist package](apps/server/internal/providers/playlists).
