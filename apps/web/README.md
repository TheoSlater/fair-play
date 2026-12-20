# Fair Play web app

React 19, strict TypeScript, Vite, Tailwind CSS 4, shadcn/ui on Base UI, Vaul drawers, Motion and TanStack Query. It builds to static files in `dist/`, which the [Go server](../server/cmd/fairplay) serves. Nothing here runs in production except those files.

```sh
npm ci
npm run dev        # http://localhost:5173, proxies /api to make dev-server from the repo root on :8790
npm run check      # typecheck + lint + tests + production build
npm run build      # dist/ only
```

`/design-system` (development only) shows the components under representative and extreme artwork palettes, with live contrast ratios.

## Structure

```
src/
  components/
    ui/          shadcn components: Fair Play's owned design-system layer
    motion/      StateTransition (CSP-safe state swaps)
    player/      AmbientBackground, AlbumArtwork, NowPlaying, PlaybackProgress, PlaybackControls, VolumeControl
    queue/       QueuePanel, QueueItem, TrackThumb
    discovery/   MusicSearch, SourceFilters, SearchResults, CollectionRow, TrackRow
    playlists/   PlaylistImporter
    shell/       TopBar, TabBar, JoinDialog
    brand/       ServiceIcon
  hooks/         use-server (queries, mutations), use-volume, use-artwork, use-request-tracks, use-media-query
  lib/
    api/         types, runtime parsers, fetch client, identity storage, reachability
    palette/     artwork sampling and OKLab clustering (ported from the old palette.js)
    theme/       colour maths, theme generation, application, controller
    stage.ts     what the stage says, as a pure function of server state
    filter.ts    search filtering
  providers/     IdentityProvider (the joined person and the "add your name first" flow)
  showcase/      the development-only design-system page
```

## shadcn preset `b4VkwO8yw6`

Initialised with the official CLI, `npx shadcn@latest init --preset b4VkwO8yw6 --template vite --base base`. The preset doesn't name a primitive library, so Base UI was chosen explicitly with `--base base`. `--no-pointer` keeps the default arrow cursor on buttons, as the design guide requires.

Decoded (`npx shadcn@latest preset decode b4VkwO8yw6`):

| Setting | Value |
| --- | --- |
| style | `maia` (installed as `base-maia`) |
| baseColor / theme / chartColor | `neutral` |
| iconLibrary | `phosphor` |
| font | `instrument-sans` (body) |
| fontHeading | `merriweather`, replaced by request with Fair Play's original Iowan Old Style stack (see below) |
| radius | `large` (`--radius: 0.875rem`) |
| menuAccent / menuColor | `subtle` / `default-translucent` |

Installed components: button, badge, checkbox, dialog, dropdown-menu, input, popover, scroll-area, separator, sheet, skeleton, slider, sonner, spinner, toggle, toggle-group, tooltip.

**Headings:** `--font-heading` is `"Iowan Old Style", Charter, "Sitka Text", ui-serif, Cambria, serif`, the face Fair Play used before. This is a deliberate exception to the preset. Instrument Sans (the preset's body face) is bundled via Fontsource and served from the same origin, so the CSP stays `font-src 'self'`.

### Owning the components

`src/components/ui/` is ours. Change it when the change belongs to every use of a component; keep anything specific to Fair Play's domain out of it. Changes made so far:

- **Button:** `player` variant (round transport controls on the room) and `glass` variant (translucent chrome). Sizes `xl`, `icon-xl` and `icon-2xl`. Press feedback is `scale(0.97)` with a 150 ms transition on specific properties.
- **Toggle:** `filter` variant (one-of-many filters, filled with the room's primary when pressed).
- **Slider:** a thicker pill thumb, with the track masked away around it so the room shows through. Thumb `aria-label` and `getAriaValueText` pass-through.
- **Sheet:** queue and discovery use Vaul, with a dedicated drag handle so list scrolling and queue reordering stay independent. Panels slide fully in on the iOS sheet curve (`cubic-bezier(0.32, 0.72, 0, 1)`, 500 ms in, 250 ms out). Reduced motion removes the travel.
- **Sonner:** always the dark theme, colours from tokens, no `next-themes`.
- **ToggleGroup / Sonner:** typed CSS-variable styles instead of `as React.CSSProperties`.

To add a variant, add it to the component's `cva` variants (as `player` was added to `buttonVariants`) and use only semantic tokens (`bg-primary`, `text-muted-foreground`, `border-border`), so it follows the artwork.

**Updating a shadcn component safely:** `npx shadcn@latest add <name> --overwrite` would discard these changes. Instead, add it into a scratch project (`npx shadcn@latest init --preset b4VkwO8yw6 --template vite --base base`, then `npx shadcn@latest add <name>`), diff the file against ours, and port upstream fixes by hand. Run `npm run check` and look at `/design-system` afterwards.

## The artwork-reactive theme

The whole interface is lit by the current cover:

1. **Sampling** (`lib/palette/extract.ts`, ported unchanged from `palette.js`): the same-origin cover (`/api/art`, so the canvas isn't tainted) is drawn at 40 × 40. Opaque pixels go to OKLab, and a deterministic k-means (K = 6, seeded from the mean and then the farthest points) finds clusters over 1.5% of the image. Results are cached per URL in a bounded LRU, failures included.
2. **Mapping** (`lib/theme/generate.ts`): clusters give three hues.
   - *base* (largest): background, card, popover, secondary, muted, border, input.
   - *lead* (area weighted by chroma): primary, accent, ring, chart-1.
   - *side* (next distinct): the queue rail, through the sidebar tokens.

   Each token takes a lightness from a fixed dark ladder (the hierarchy never changes, only colour) and a chroma capped for its role. Monochrome covers keep chroma ≤ 0.015. With no artwork, the preset's own dark tokens apply.
3. **Contrast:** colours are computed in OKLCH, gamut-mapped by reducing chroma, and checked as sRGB. Every foreground is pushed until it meets WCAG on every surface it sits on: 7:1 for body text, 4.5:1 for muted text, text on primary and destructive, 3:1 for the focus ring. Tests check this for warm, cool, monochrome, near-white, neon, black and transparent covers.
4. **Application** (`lib/theme/apply.ts`, `controller.ts`): tokens are written once per artwork change as inline custom properties on `<html>`. Each is registered with `CSS.registerProperty` as `<color>`, so the browser interpolates every surface and control over `--theme-duration` (1.4 s). That's real interpolation, with no per-frame JavaScript and no React re-renders. The ambient room crossfades its two layers over the same duration and curve, so ground and interface move together. `prefers-reduced-motion` makes both instant.
5. **Loading** (`hooks/use-artwork.ts`): a new cover is loaded and decoded off-screen, and a newer URL always wins over a slow older load. A cover that takes longer than 120 ms shows a skeleton beside the already-updated title, in the *previous* track's colours. The cover and the theme then change in the same step. Missing or failed artwork returns to the resting theme.

## Motion

Motion runs under `<LazyMotion strict>` (`m` components; the feature bundle is a separate chunk) and `<MotionConfig reducedMotion="user">`. Choices follow the animate skill: springs with no bounce for state swaps, strong ease-out curves for entries, shorter exits, `transform` and `opacity` only. Nothing opened from the keyboard animates: search opened with `/` or Cmd/Ctrl+K appears instantly.

- **Cover:** StateTransition between artwork, skeleton and sleeve (scale 0.94, 6 px blur, 0.5 s spring).
- **Play/pause, mute, Start ↔ transport:** StateTransition (scale 0.25, 4 px blur, 0.3 s spring).
- **Queue:** rows keyed by request id with `layout` and AnimatePresence. A poll returning the same queue changes nothing, and only real insertions, removals and reorders move.
- **Top bar:** layout springs as it narrows (search pill → pill without hint → icon; "Up next" drops its label). Radii are inline pixels so layout transforms don't distort them.
- **Discovery:** directional crossfade between Search and Import (8 px, light blur). Results rise in, and collections expand on the snappy drawer curve. The identity dialog uses Base UI. Queue and discovery use Vaul with focus trapping, Escape and focus return to the opening control.

**CSP constraint:** the server sends `style-src 'self'`, so nothing may inject a `<style>` element.
- `AnimatePresence mode="popLayout"` does inject one, so StateTransition stacks its states in one grid cell with `mode="sync"` instead.
- Sonner and Vaul normally inject styles at runtime. Their CSS is bundled instead, and a small Vite plugin (`vite.config.ts`) disables those injections. Radix’s redundant scrollbar-gap stylesheet is also omitted because Fair Play already locks document scrolling. The plugin fails loudly if the expected library code changes.
- Inline `style` *properties* set by React or Motion through the CSSOM are allowed.

## Server state

TanStack Query owns every request, in `hooks/use-server.ts`:

| Key | What | Refresh |
| --- | --- | --- |
| `["player"]` | `/api/player` | every 3 s while the page is visible |
| `["queue"]` | `/api/queue` (queue, playback, sources) | every 4 s, also in the background |
| `["search", term]` | `/api/search` | cached 5 min |
| `["browse", uri]` | `/api/browse` | cached 5 min, fetched when a collection opens |

Mutations: join, add tracks, remove, retry, reorder, playback actions, volume and playlist resolve. Those that return the queue write it straight into `["queue"]`. Structural sharing keeps object identity when a poll is unchanged, so nothing re-renders or re-animates.

- **API boundary:** responses are validated at runtime by `lib/api/parse.ts`, and every error is an `ApiError` (`network` / `timeout` / `http`, with the server's code).
- **Reachability:** only two network failures in a row mark Fair Play unreachable; one blip keeps the last good state on screen.
- **Volume:** the slider moves at once, sends at most every 250 ms, ignores polls for 2.5 s after the last change, and re-reads the player 1.2 s after the last send.
- **Queue reordering:** the handle moves only your tracks among your existing turns. Mouse and touch dragging use Motion with no momentum. Arrow keys offer the same operation. Saves are optimistic, pause queue polling, roll back on failure and reconcile with the server. A changed queue cancels the drag, and the server rejects stale or foreign request IDs.
- **Identity:** the token is `office-radio-token` and the person is `office-radio-person` in localStorage, as before.

## Responsive player

The stage container selects the composition from its own proportions. Tall areas stack a square cover above the metadata, while sufficiently wide areas place them side by side. The cover has its own aspect-ratio boundary and absolutely positioned image layers, so wrapped titles cannot stretch it. Phones use a floating pill navigation bar with space reserved above the bottom safe area. Above laptop widths, the root type scale grows smoothly from 16px to 26px at 4K, so rem-based metadata, controls, queue rows and spacing grow together. The cover and composition limits grow with that scale, while container proportions and available height still determine layout and fit.

## Adding a music source

The server decides which sources exist (`Services` and `JUKEBOX_DISABLED_SERVICES` in the Go config, with playlist links handled by the Go playlist provider). On this side:

- add its name to `SOURCES` in `lib/format.ts`;
- add a mark to `components/brand/service-icon.tsx`;
- add a filter entry to `SOURCE_FILTERS` in `lib/filter.ts`;
- if it has playlist links, add its hosts to `lib/playlist-links.ts` (display only; the server validates).

## Installed versions

react 19.3.1, react-dom 19.3.1, typescript 6.0.3, vite 8.3.8, tailwindcss 4.3.5, @tailwindcss/vite 4.3.5, shadcn 4.23.0, @base-ui/react 1.9.0, motion 14.14.0, @tanstack/react-query 5.107.1, sonner 2.0.8, @phosphor-icons/react 2.1.10, @fontsource-variable/instrument-sans 5.3.0, class-variance-authority 0.7.1, cn 0.5.2, tw-animate-css 1.4.0, vitest 5.1.0, jsdom 31.0.1, @testing-library/react 16.3.3, eslint 10.15.0, typescript-eslint 8.72.2. Built with Node 24.16.0.
