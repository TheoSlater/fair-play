# Vibe Engine and Vibe Studio

The Vibe Engine chooses what a vibe plays next. Vibe Studio is where people build a vibe from genres, moods, feel (energy, positivity, danceability, acoustic), tempo, key mixing, a shape over time and how much it discovers. Genre-card vibes from the picker work as before. A vibe made in the studio carries its configuration, and the engine makes every pick for it.

## Layout

| Part | Where | What it does |
|---|---|---|
| Engine | `apps/server/internal/vibe` | Music theory, tempo, progression curves, scoring and sequencing. Pure Go with no I/O, deterministic for a given seed. |
| TIDAL client | `apps/server/internal/providers/tidal` | Client-credentials token, batched `/tracks` lookups by ID or ISRC, search, similar tracks, cool-down after 429/5xx. |
| Recording profiles | `apps/server/internal/jukebox/profiles.go` | `recording_profiles` collection and the worker that fills it. |
| ReccoBeats client | `apps/server/internal/providers/reccobeats` | Audio features by Spotify ID (40 a request) or ISRC (10 a request), paced, paused on 429. |
| Audio features | `apps/server/internal/jukebox/audio_features.go` | `audio_features` collection and the worker that fills it. |
| Studio | `apps/server/internal/jukebox/vibe_studio.go` | Builds candidates, discovery cache, studio routes, saved vibes, diagnostics. |
| UI | `apps/web/src/components/vibes/VibeStudio.tsx`, `studio.ts` | The studio panel, opened from Studio in the vibe picker. |
| Diagnostics | `apps/web/src/components/dev/VibeEngine.tsx` | Developer → Vibe Engine. |

## Configuration (`vibe.Config`, version 1)

Configurations are serialisable JSON. Saved vibes and the running vibe store them as they are, and `Normalise()` validates and clamps every field.

| Field | Meaning |
|---|---|
| `genres` | A filter. When genres are selected, a track must match at least one by its own genre or a parent genre. Untagged tracks require Any. |
| `moods` | A soft preference, matched against tone tags. |
| `tempo` | Target BPM and tolerance in percent. `halfTime` also accepts half and double time. |
| `harmonic` | 0 to 1, the weight of key compatibility. |
| `key` | Starting key, e.g. `8A`, `Am` or `D dorian`. |
| `progression` | `steady`, `build`, `windDown` or `waves`, with `minutes` for build and wind down. |
| `discovery` | 0 plays only the library, 1 plays only discovered tracks, and values between set the mix. |
| `variety` | How far apart the same artist and album are kept. |
| `feel` | Optional targets, each 0 to 1: `energy`, `mood` (valence: sombre to upbeat), `danceability`, `acoustic`. Unset targets aren't scored. |
| `words` | How the vibe was described in the studio, up to 240 characters. The engine ignores it; the studio reads it back into the fields above when a saved vibe is loaded. |

### Describing a vibe in words

Vibe Studio starts from a description such as "groovy, fairly chilled, jazzy, with a bit of movement". `studio-intent.ts` reads it in the browser against a small vocabulary and the library's own genres and tags:

- Each word pulls one or more feel targets toward a value. For example, "chilled" pulls energy to 0.22 and "groovy" pulls danceability to 0.8. Several words on one target are averaged.
- The words just before a term change how strongly it applies. "Fairly" halves its pull, "very" strengthens it and "not too" reverses it, but only within the same clause.
- Shape words set the progression: "a bit of movement" is waves, "winding down" is wind down. Mix words set discovery, variety and key mixing.
- Library genres are matched by name ("deep house") and from adjectives ("jazzy" matches jazz, "soulful" matches soul). Tags in the library match as moods. "122 bpm" and "in A minor" set tempo and key.

The chips under the description use the same vocabulary, and pressing one edits the text. Fine tune shows the resulting settings. A setting changed there takes precedence over the words until the words change that same setting again.

## How a pick is made

1. **Candidates.** The candidates are every playable library track (`vibePool`) with its genres, likes and profile (tempo, key, tone tags, popularity, match confidence). Mood tags come from TIDAL tone tags plus a fixed list of feel words in crowd tags, such as `mellow` and `groovy`. Nothing is inferred from genre. Discovery adds candidate tracks from enabled sources.
2. **Ranking (`vibe.Rank`).**
   - *Rejected outright:* tracks already played in the session, genre mismatches or missing tags when genres are selected, and tracks on the wrong side of the discovery setting.
   - *Scored parts:* genre, mood, each feel target, energy against the progression curve, tempo against the target and the progression curve, tempo and energy flow from the last track, harmony (Camelot distance, with modes kept as modes), likes and popularity.
   - *Missing metadata:* a part with no data is marked unknown. It takes a prior near the pool's median, weighted by match confidence, so a track is neither rewarded nor punished for having no data.
   - *Penalties:* repeated artist or album within the variety windows, an artist skipped this session, and discovery balance. Together they can scale a score down to no less than 0.3×, so a clash never beats a good fit only because of repetition.
   - *Lookahead:* 15% of the score is the best next transition from that track.
3. **Choice (`vibe.Next`).** A seeded softmax over the top five. The same seed and history always give the same pick. Different sessions get different seeds.
4. **Session state.** The state lives in the running vibe's `engine` field: seed, step, base tempo and energy, and the last 60 plays with skips marked. It is never global, so a restart resumes the same session.

Progression curves are bounded. Build and wind down ease over `minutes` (default 60) and then hold, and waves repeat every 24 minutes. Target tempo is the base ±12% and target energy the base ±0.25, so an open-ended session can't run away. The energy base is the vibe's energy target, or else the first track's energy.

## Audio features (ReccoBeats)

ReccoBeats (`api.reccobeats.com`) gives Spotify-style audio features for free, with no key: tempo, key and mode, energy, danceability, valence, acousticness, liveness, instrumentalness, speechiness and loudness. Its terms allow personal and commercial use; it publishes no rate limits and may block an IP without notice, so the worker spaces requests a second apart and pauses for as long as a 429's `Retry-After` asks.

Each library track is looked up by, in order:

1. its own Spotify ID (`match = uri`, confidence 1);
2. an ISRC another source recorded for it, which today means TIDAL (`isrc`, 0.95). An ISRC returns every release of the recording; the first stands for it, since their analyses agree to within rounding;
3. its matched Spotify version (`link`, 0.9).

A track with none of these (most YouTube Music tracks) is marked `none` with no match and checked again daily, or at once when TIDAL records an ISRC for it. Readings are kept 180 days; recordings ReccoBeats doesn't know wait 14 days. Measured tempo and key take precedence over TIDAL's, which TIDAL withholds anyway.

On 2026-12-16, ReccoBeats knew 76% of a sample of the office library's Spotify tracks and 80% of its TIDAL tracks by ISRC.

Set `RECCOBEATS_ENABLED=0` to turn the lookup off. `RECCOBEATS_API_URL` overrides the endpoint for tests.

## Evaluation

`go test ./internal/vibe` includes a whole-session comparison against shuffle over 8 synthetic libraries:

| | Engine | Shuffle |
|---|---|---|
| Mean tempo step | 1.7% | 37.9% |
| Transitions with harmonic score ≥ 0.85 | 95% | 25% |
| Artist repeats within 5 tracks | 0 | 0.6 |

`BenchmarkNext` takes about 3 ms per pick on 3,000 candidates. Picks run off the request path, when the queue is empty.

## Discovery in Studio

- Discovery uses TIDAL similar tracks, seeded by what the vibe would open with or has played. ReccoBeats reads them by ISRC for tempo, key and feel, since TIDAL withholds those from our tier. With `TIDAL_ENRICH_SCOPE` set to `linked` or `all`, they also work with TIDAL playback off: seeds come from any source through the TIDAL recording a library track's profile matched, and each suggestion is matched to the same recording on Spotify or YouTube Music (the library's cross-source matcher, through Volumio search, up to eight per round) and plays from there. Suggestions with no match are skipped and retried after six hours. With the default scope they play only from TIDAL. Spotify discovery requires Discogs. Studio looks up singles whose first Discogs style or broad genre matches the selection, prioritising releases with a single tag. It checks up to eight artist and title pairs on Spotify per batch. With no selection, Studio uses the two most common library genres.
- Discoveries need a known duration of at least two minutes. Studio skips titles and albums marked as intros, interludes, audio logs or continuous mixes. When Volumio omits the duration, Studio checks the Spotify track ID with ReccoBeats. Tracks with measured tempo and audio features get priority. Narrow genres or missing metadata can leave fewer matches. These filters leave personal requests and library picks alone.
- Preview, start and background searches share an in-memory cache of up to 20 Spotify batches, each with up to 20 songs for six hours. Playback uses cached candidates and rechecks source availability.
- While **New only** is active and fewer than eight tracks qualify, the server looks for more Spotify tracks across the selected genres, rotating through decades and then individual years. The plugin ignores page offsets. The worker waits at least 15 seconds between searches, one minute after a search error and five minutes after four batches with no new matches. It skips paused sessions and discards late replies when the vibe changes or Spotify is switched off.
- If the pool runs dry, the jukebox waits for another match. New results wake the normal queue so listeners’ requests still take priority. Mixed settings keep their existing library fallback.
- Discoveries exclude the active library and office play history across sessions. Fair Play compares provider IDs and normalised lead artist and title, so it may group different editions or miss unusually credited versions. Release year has no bearing on discovery.

## TIDAL: licensing (needs a decision)

TIDAL's developer terms (as reviewed) allow non-commercial use only. Without TIDAL's written approval, they prohibit:

- building databases of TIDAL content (only temporary caching is allowed, and it must be deleted when access ends);
- "integrating TIDAL content with content or streams from another service";
- analysing TIDAL content, and AI use.

They also require attribution: the TIDAL logo and a link wherever its data shows, with metadata shown unaltered.

What this build does to stay inside those terms by default:

- TIDAL is **off** unless `TIDAL_CLIENT_ID` and `TIDAL_CLIENT_SECRET` are set.
- `TIDAL_ENRICH_SCOPE` defaults to `tidal`, so only library tracks added from TIDAL get profiles. `linked` (TIDAL versions matched to other services' tracks) and `all` (search by title and artist) are cross-service integration and need TIDAL's approval first.
- Profiles expire after 30 days and are purged by the worker. Developer → Vibe Engine → *Delete TIDAL readings* removes them all at once, for when access ends.
- Discovery uses TIDAL similar tracks only when TIDAL playback is on, and keeps them in memory only. With `linked` or `all`, which need TIDAL's approval like profiles do, suggestions are matched onto other sources when TIDAL is off.
- Vibe Studio shows a "Tempo and key data from TIDAL" link when any TIDAL profile is in use. It is a text link, not the logo; add the logo asset if TIDAL requires it.

Using TIDAL to describe Spotify or YouTube Music tracks, or keeping profiles permanently, needs TIDAL's written approval. Without it, other providers have to supply tempo and key for non-TIDAL tracks. The engine doesn't care where a profile came from: `recording_profiles.source` records it.

## Setting up TIDAL

1. Create an app at the TIDAL developer dashboard (developer.tidal.com) and copy its client ID and client secret.
2. Give the server `TIDAL_CLIENT_ID`, `TIDAL_CLIENT_SECRET` and `TIDAL_COUNTRY` (a two-letter country code) in its environment. Keep them in a file only the service can read, such as a systemd `EnvironmentFile` or a Docker env file, rather than on the command line.
3. The values take effect at the next start. Developer → Vibe Engine then shows TIDAL as On, and coverage rises as the worker reads the library.

`TIDAL_ENRICH_SCOPE` stays unset (meaning `tidal`) unless TIDAL approves wider use.

## TIDAL withholds tempo, key and tone tags from our app

Checked on 2026-12-16 with a client-credentials app:

- The token TIDAL issues for client credentials carries `"at": "THIRD_PARTY"` and an empty scope.
- For every track tried, `bpm`, `key`, `keyScale` and `toneTags` are **missing from the response** — not null, not `UNKNOWN`, not 0. That held for 4 library tracks, for *Blinding Lights*, *Shape of You* and *Bohemian Rhapsody* (popularity 0.81–0.93, which would certainly be analysed), with `countryCode` GB, US or none, single fetch or batch, and with `fields[tracks]` asking for them by name.
- The attributes TIDAL does send are `accessType`, `availability`, `copyright`, `createdAt`, `duration`, `explicit`, `externalLinks`, `isrc`, `mediaTags`, `popularity`, `spotlighted` and `title`.
- TIDAL's API reference says attributes a caller may not read are redacted rather than refused. A field missing from every track, including the most-played recordings on the service, is that redaction; a track TIDAL hasn't analysed would send `null` or `UNKNOWN` instead.

So this is an access-tier restriction, not a bug in our requests or tracks TIDAL hasn't analysed. No change to our requests can fix it. Others report the same: [tidal-sdk-web#811](https://github.com/tidal-music/tidal-sdk-web/issues/811) (tone tags and genres missing for a third-party client-credentials token, no answer from TIDAL).

Developer → Vibe Engine shows the token's tier and, for the last batch, how each field came back ("Withheld" when it was missing from every track). If TIDAL widens our access, those tiles change without a code change, and the profile worker fills tempo and key on its next pass after `Delete TIDAL readings`.

Ways forward:

1. **Ask TIDAL** (developer support) for tempo, key and tone tags at our tier. Ask too whether it would answer differently for a signed-in user (PKCE) token; the [Slidal report](https://github.com/szaaamerik/slidal/issues/16) suggests even signed-in users get analysis for few tracks.
2. **GetSongBPM**: free tempo and key by artist and title, with a required backlink. Good coverage of popular music, weaker on niche tracks.
3. **Analyse the audio ourselves**: Essentia or similar on 30-second previews. Accurate and independent of any provider, but heavy for a small server and needs preview audio we may use.
4. **Spotify audio features**: closed to new apps since November 2024, so not an option.

**Outcome:** ReccoBeats, which covers more fields than any of these and needs no key, now supplies tempo, key and feel; see *Audio features* above. TIDAL still provides ISRCs, popularity and discovery. GetSongBPM remains a possible fallback for tracks ReccoBeats doesn't know.

## Limitations

- **Genres:** TIDAL genres, credits and suggested tracks are INTERNAL-tier only. Genres still come from Discogs, ListenBrainz and Last.fm.
- **ISRC identity:** ISRCs are recorded per profile and shared ISRCs are counted in diagnostics, but library identity is still the existing track key. Merging library entries by ISRC is a separate change.
- **Search matching:** title matching (scope `all`) requires the same core title, the same first artist, the same version words (remix, live, edit…) and durations within max(6 s, 4%). Anything else is left unmatched rather than guessed.
- **Moods:** moods reflect only the tags present. A library with little TIDAL or crowd tagging shows few or none, and the studio hides the section when there are none.
- **Previews** assume 4-minute tracks when they place the progression curve.
