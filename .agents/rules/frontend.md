# Frontend Rules — Provenance Engine Web UI

All changes under `provenance-engine/web/` MUST conform to `provenance-engine/web/DESIGN.md` and the strict rules below.

## 1. Visual Tokens & Palette
- Default theme is **Matte Graphite** (`[data-theme="graphite"]`):
  - Surfaces: `--bg-chrome: #111113`, `--bg-canvas: #161618`, `--bg-elevated: #1f1f22`, `--bg-selected: #242c36`.
  - Borders: `--hairline: #2a2a2e`, `--input-border: #2e2e33`, `--btn-border: #35353a`.
  - Text: `--text-1: #e5e5e7`, `--text-2: #9d9da3`, `--text-3: #7e7e86`.
  - Single accent: `--accent: #3b72ab` (`--accent-hover: #457fbd`).
  - Semantic states only: `--ok: #4a9e6c`, `--warn: #c28e3a`, `--err: #c75450`.
- Support the **Light Desktop** mirror (`[data-theme="light"]`) using CSS variables only—never hardcode dark hex values inside component styles.

## 2. Typography
- Use self-hosted `Public Sans` (`@fontsource-variable/public-sans`, weights 400/500/600) bundled by Vite into `web/dist/assets/`. Never load Google Fonts or any external CDN font.
- Explicitly apply `--pe-font-ui` to `body, button, input, select, textarea` (`13px`, `line-height: 1.4`, `letter-spacing: 0`).
- Apply `font-variant-numeric: tabular-nums` (`.pe-tabular`) to every numeric column, count, byte size, duration, timestamp, percentage, and bottom status bar readout.
- Apply system monospace (`.pe-mono`: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`) **strictly** to paths, URLs/URIs, SHA-256 hashes, IDs, ffmpeg/CLI commands, cookie domains/names, and stdout/stderr/SSE logs. Never use monospace on labels, buttons, tabs, headings, or nav items.

## 3. Desktop Shell Geometry
- Locked `100vh` split-pane window: `208px` sidebar, `42px` top toolbar, collapsible `320px` right inspector, `26px` bottom status bar, `240px` docked bottom detail panes where applicable.
- Border radii: `0px` on panes/tables/tabs/nav/progress bars, `4px` on buttons/inputs/mono-boxes/banners, `6px` on floating overlays (command palette, popovers, dialogs).
- Button heights: `28px` for toolbar/compact controls, `32px` for form actions.
- Table rows: `28px` (Compact) or `38px` (Comfortable); sticky `28px` header.

## 4. Strict Anti-Slop Bans
Never introduce any of the following:
- Nested bordered cards wrapping tables or sections.
- In-flow `box-shadow` (shadows allowed ONLY on floating overlays).
- Pill buttons or pill/rounded status badges (`border-radius: 999px` or chip boxes).
- Pulsing dots or ambient spinning indicators (use static `6×6px` square status dots).
- CSS gradients (`linear-gradient`, `radial-gradient`, etc.) or `backdrop-filter` blur.
- Wide-tracked ALL-CAPS eyebrows (`text-transform: uppercase` + wide `letter-spacing`).
- Middle-dot (`·`) joined metadata strings.
- Hero KPI stat rows.
- Banned AI fonts: `Inter`, `Geist`, `Space Grotesk`, `Newsreader`, `Fraunces`, `Instrument Serif`, `JetBrains Mono`, `Commit Mono`.

## 5. Backend Integrity & Architecture
- Wire every view strictly to real `/api/v1/*` endpoints in `web/src/api/schema.d.ts` and `web/webapi/`. Never invent endpoints, never ship mock data/fixtures, and never import anything from `_reference/`.
- Never persist the bearer token to `localStorage` or `sessionStorage`; it lives in JS tab memory only (`src/api/client.ts`).
- Consume SSE endpoints via `fetch()` + `ReadableStream` with the `Authorization` header (`eventStream()`), never `EventSource`.
- Keep Vue 3 + TypeScript + scoped CSS (no Tailwind, no Pinia, no vue-router).
- Before declaring UI work done, run `npm run typecheck`, `npm run lint`, `npm test`, `make web-build`, and verify in a real browser against `http://localhost:8791` with zero console or network errors.
