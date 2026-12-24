# Frontend Rules — Tansu Web UI

All changes under `web/` MUST conform to `web/DESIGN.md` and the strict rules below.

## 1. Visual Tokens & Palette
- Default theme is **Matte Graphite** (`[data-theme="graphite"]`):
  - Surfaces: `--bg-chrome: #101216`, `--bg-canvas: #16191f`, `--bg-surface: #1c2028`, `--bg-elevated: #232833`, `--bg-hover: #2a303d`, `--bg-selected: #1f324a`.
  - Borders: `--hairline: #2a303c`, `--input-border: #384050`, `--btn-border: #434c5e`, `--border-strong: #57637a`.
  - Text: `--text-1: #f1f3f7`, `--text-2: #b8bfcc`, `--text-3: #8c95a6`.
  - Single accent: `--accent: #3d7ec9` (`--accent-hover: #4c8dd8`, `--accent-text: #72aef0`).
  - Semantic states only: `--ok: #4cc38a`, `--warn: #e0a645`, `--err: #e56b67`.
- Support the **Light Desktop** mirror (`[data-theme="light"]`) using CSS variables only—never hardcode dark hex values inside component styles.

## 2. Typography
- Use self-hosted `Public Sans` (`@fontsource-variable/public-sans`, weights 400/500/600) bundled by Vite into `web/dist/assets/`. Never load Google Fonts or any external CDN font.
- Explicitly apply `--pe-font-ui` to `body, button, input, select, textarea` (`14px`, `line-height: 1.5`, `letter-spacing: 0.005em`).
- Keep micro-metadata at `12px` minimum floor and labels/tabs/headers at `12.5px–13.5px` for comfortable 100% reading.
- Apply `font-variant-numeric: tabular-nums` (`.pe-tabular`) to every numeric column, count, byte size, duration, timestamp, percentage, and bottom status bar readout.
- Apply system monospace (`.pe-mono`: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`, `13px`) **strictly** to paths, URLs/URIs, SHA-256 hashes, IDs, ffmpeg/CLI commands, cookie domains/names, and stdout/stderr/SSE logs. Never use monospace on labels, buttons, tabs, headings, or nav items.

## 3. Desktop Shell Geometry
- Locked `100vh` split-pane window: `236px` sidebar (with anchored footer utilities), `52px` top toolbar, collapsible `360px` right inspector (`300px–520px`), `32px` bottom status bar, `38px` docked bottom detail pane headers (`39px` collapsed).
- Border radii: `0px` on panes/tables/tabs/nav/progress bars, `4px` on buttons/inputs/mono-boxes/banners, `6px` on floating overlays (command palette, popovers, dialogs).
- Control heights: `28px` for inline table actions, `32px` for toolbar/compact controls, `38px` for form actions/inputs.
- Table rows: `44px` (Comfortable, default) or `34px` (Compact); sticky `38px` header.

## 4. Strict Anti-Slop Bans
Never introduce any of the following:
- Nested bordered cards wrapping tables or sections.
- In-flow `box-shadow` (shadows allowed ONLY on floating overlays).
- Pill buttons or pill/rounded status badges (`border-radius: 999px` or chip boxes).
- Pulsing dots or ambient spinning indicators (use static `7×7px` square status dots).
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
- Before declaring UI work done, run `npm run typecheck`, `npm run lint`, `npm test`, `make web-build`, `make check`, and verify in a real browser with zero console or network errors.
