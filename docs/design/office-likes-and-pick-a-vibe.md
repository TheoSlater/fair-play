# Office Likes and Pick a Vibe

This is a proposed design. Office Likes gives each person a way to save a track they heard in the office. Pick a Vibe turns that shared pool into music for gaps in the request queue.

## Office Likes

Put a heart beside the track details on the [Now Playing stage](../../apps/web/src/components/player/NowPlaying.tsx). Show the office count with it, for example **♥ 4**. The pressed state means the signed-in person likes the track. Tapping it again removes their like. Give the button a screen-reader label such as “Like Gull Choir” and expose its pressed state.

Use the existing work Google sign-in for voting. Guests can still request tracks, see the counts and browse what the office likes. If a guest taps the heart, explain why sign-in is needed. After sign-in, return them to the track they chose and let them confirm the like, even if a different track is playing by then. Two browsers signed in as the same person see the same vote. Changing a display name changes the label next to a person, while their votes stay with their person ID.

### Browse Office Likes

Open **Office Likes** from a heart button beside Profile and Settings. Keep its accessible name on small screens, where the button can use just the icon. Reuse the [panel shell](../../apps/web/src/components/shell/PanelDialog.tsx) so the library opens over the player, scrolls independently and returns focus to its button when closed.

Show every track with at least one like in an artwork-led list. Each row shows the cover, title, artist, office count and the signed-in person's heart state. Use **Recently liked** as the default and offer **Most liked** for people who want to see the favourites first. Let people filter by track or artist. Keep the list in place when live counts update while someone is browsing. Apply changes to the sort order when they reopen the panel or change the sort.

Anyone can open the panel and see counts. Show the track’s genres as tags. Save genres from player metadata when available, and let signed-in teammates add or correct them. Manual edits take precedence over later metadata. Keep the voter list private. Use the existing **Request** action to send a track to the fair queue. An empty pool points people back to the heart on Now Playing. An empty search lets them clear the filter and see the full pool again.

### Data and freshness

Store one PocketBase vote per `(person_id, track_key)` with a unique constraint. Keep the total derived from votes. A save sends the desired state, so retrying a request or tapping from two browsers cannot create a duplicate. Use the stable PocketBase person ID from the authenticated request.

Key tracks by provider and playable track ID. Normalize known aliases, such as Spotify's `spop` service key, and keep different recordings separate until there is a reliable cross-provider match. Store a validated playable track reference and a metadata snapshot when a track receives its first vote. Tie the heart to the displayed track key so updates during a song change cannot save the next song accidentally. A placeholder or a track the server cannot identify reliably does not offer voting.

Publish aggregate count changes through the existing [live event stream](../../apps/server/internal/live/live.go). Fetch the current person's pressed state through an authenticated endpoint. Keep votes across daily playback sessions. A source that is temporarily unavailable keeps its likes and stays visible in the library, with **Request** disabled until it can play again.

## Pick a Vibe

1. **Open the picker.** When the player is idle, put **Pick a Vibe** next to the existing playback actions. During playback, keep the same action available from the player. Opening it has no effect on the speakers.
2. **Choose a direction.** Show a small group of genre cards, with **Office Mix** as the broad option. Start with House, Psychedelic Rock, Soul, Jazz, Jazz House and DnB when the pool supports them. Cards can drift gently before selection. Keep their hit targets steady and use the same controls in a static layout for reduced motion. Show each choice's playable track count.
3. **Preview the pool.** Selecting a card reveals a few example tracks and the available count. People can choose a different vibe or close the picker. The examples explain the choice without promising a fixed playlist.
4. **Confirm playback.** Use **Start [vibe]** when the speakers and queue are idle, **Play when the queue clears** when requests are waiting, or **Play after this track** when a Fair Play track is already playing and no requests are waiting. Show the chosen vibe on the player with a **Clear vibe** action that lets the current track finish. If playback has changed while the picker was open, update the action before accepting it. While another device controls the speakers, the picker can preview the pool and explains why playback is unavailable.

Use a curated mapping from liked tracks to one or more genres for the first release. **Office Mix** can use every playable liked track, including untagged ones. Show genre options when there are enough playable tracks for variety. Use three tracks as a starting point for testing and tune that number with the office. If the library has no playable likes, explain why and let people return to search or the queue.

### Playback rules

The [Go playback engine](../../apps/server/internal/jukebox/engine.go) owns the active vibe selection. Vibe tracks fill gaps after playable requests. They do not enter the request queue, use anyone's turn or interrupt a track already playing. Check for a waiting request again immediately before starting a vibe track so a request submitted during selection gets the next turn.

While a vibe is active, choose from liked, eligible tracks and avoid recently played tracks and back-to-back artists where the pool allows it. Use likes to favour tracks without always picking the most popular one. If no suitable track is left, wait and explain why. Stops, direct playback takeover and the next office session clear the selection. A confirmed vibe takes over from provider radio at a track boundary using the engine's existing radio handover controls. Fair Play leaves playback from another device in control.

## Delivery

Ship and test the heart and Office Likes panel first so the office can build a real pool. Prototype the picker in the web app's existing showcase with sample tracks to tune motion, labels and the small-screen layout. Connect it to the engine after the playback rules are covered. The first release uses the office's own likes and curated tags.

Before release, check that voting from two devices counts once, renames preserve likes, an unlike updates other open clients, and a track change does not redirect a pending vote. For vibes, check the empty pool, reduced motion, a source going offline, a request arriving at a track boundary, and an external player taking over.
