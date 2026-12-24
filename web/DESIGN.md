# Tansu Web UI Design System

## 1. Product Architecture & Character

`tansu` is a self-hosted media capture, archival, and verification workstation embedded in a single Go binary (`tansu serve`). Its interface is a **matte native-desktop workstation** modeled after utilitarian desktop tools (dense tables, crisp 1px hairlines, docked detail panes, collapsible inspector, keyboard command palette)—never a marketing site, SaaS dashboard, or decorative terminal.

Core principles:

- **Locked `100vh` split-pane workstation:** Fixed `208px` left navigation sidebar, `42px` top toolbar, full-height scrollable central workspace, collapsible `320px` right inspector, and `26px` persistent bottom status bar.
- **Flat, matte, utilitarian surfaces:** Depth comes from subtle stepped luminance and `1px` hairlines—never floating cards, gradients, blur, or ambient animation.
- **Strictly real backend state:** Every table column, badge count, action button, status readout, and inspector field must bind to real `/v1/*` REST or SSE responses. Zero mock data, zero fabricated metrics, zero placeholder actions.

---

## 2. Color Tokens

### Matte Graphite (Default: `:root` / `[data-theme="graphite"]`)

| Token | Value | Role |
|---|---|---|
| `--bg-chrome` | `#111113` | Sidebar, bottom status bar, recessed inputs, docked log pane, internal trees |
| `--bg-canvas` | `#161618` | Main workspace canvas, right inspector canvas |
| `--bg-elevated` | `#1f1f22` | Top toolbar, sticky table headers, secondary buttons, hover rows, overlays |
| `--bg-selected` | `#242c36` | Active sidebar item, selected table/list row |
| `--hairline` | `#2a2a2e` | All `1px` structural borders and dividers |
| `--input-border` | `#2e2e33` | Text inputs, selects, textareas |
| `--btn-border` | `#35353a` | Secondary and destructive button outlines |
| `--text-1` | `#e5e5e7` | Primary foreground text |
| `--text-2` | `#9d9da3` | Secondary text, labels, table headers, status bar text |
| `--text-3` | `#7e7e86` | Muted group labels, counts, subtle placeholders |
| `--accent` | `#3b72ab` | Single accent: primary CTA, focus border, active tab underline, running state |
| `--accent-hover` | `#457fbd` | Primary button hover |
| `--ok` | `#4a9e6c` | Semantic only: completed, verified, connected, reachable, active |
| `--warn` | `#c28e3a` | Semantic only: paused, queued, partial, degraded, cookie consent needed |
| `--err` | `#c75450` | Semantic only: failed, cancelled/error, expired, destructive actions |

### Light Desktop Mirror (`[data-theme="light"]`)

| Token | Value |
|---|---|
| `--bg-chrome` | `#f2f2f0` |
| `--bg-canvas` | `#ffffff` |
| `--bg-elevated` | `#e9e9e7` |
| `--bg-selected` | `#dce6f2` |
| `--hairline` | `#d6d6d3` |
| `--input-border` | `#c8c8c4` |
| `--btn-border` | `#c4c4c0` |
| `--text-1` | `#1c1c1e` |
| `--text-2` | `#5c5c63` |
| `--text-3` | `#7a7a82` |
| `--accent` | `#2f659c` |
| `--accent-hover` | `#265482` |
| `--ok` | `#2e7d4f` |
| `--warn` | `#9c6b1c` |
| `--err` | `#b33b37` |

Rules:
- Single accent color (`--accent`). Do not introduce per-platform rainbow themes or secondary decorative accent hues.
- Semantic colors (`--ok`, `--warn`, `--err`) are reserved strictly for operational states and destructive actions.

---

## 3. Typography

- **UI Font:** Self-hosted `Public Sans` (weights `400`, `500`, `600`, bundled via `@fontsource-variable/public-sans` into `web/dist/assets/*.woff2`; zero external font CDN calls).
  - Stack: `"Public Sans Variable", "Public Sans", system-ui, -apple-system, sans-serif`
  - Explicitly applied to `body, button, input, select, textarea`.
  - Base scale: `13px` body/controls (`line-height: 1.4`, `letter-spacing: 0`), `16px` (`font-weight: 600`) toolbar view title (`<h1>`), `14px` (`font-weight: 600`) section/inspector headers, `12px` labels, table headers, tabs, status bar, and compact buttons.
- **Tabular Numerals:** `font-variant-numeric: tabular-nums` is mandatory on all numeric table columns, byte counts, progress percentages, durations, timestamps, counts, and bottom status bar readouts.
- **Monospace Font:** System monospace stack only:
  - Stack: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace`
  - Allowed **strictly** for file/relative paths, URLs/URIs, SHA-256 hashes, job/session/entry IDs, ffmpeg/CLI commands, cookie domains/names, and stdout/stderr/SSE logs.
  - **Never** use monospace for UI labels, headings, buttons, tabs, status labels, or sidebar nav items.

---

## 4. Layout & Geometry

### Shell Dimensions
- Viewport container: `height: 100vh; width: 100vw; overflow: hidden;` (`display: flex; flex-direction: column`).
- Left sidebar: fixed `208px` width, `1px` right hairline, `42px` brand header, 3 normal-case nav groups (`Workspace`, `Sources`, `Configure`) across 8 tabbed workspaces (`Capture`, `Activity`, `Subscriptions`, `Library`, `Torrent`, `Soulseek`, `Encode`, `Settings`), `28px` nav item height.
- Top toolbar: fixed `42px` height, `1px` bottom hairline, `--bg-elevated`, holds the single visible `<h1>` view title, workspace sub-tabs or contextual controls, `Command Palette (Ctrl+K)`, and `Inspector` toggle (shown only when the active view has a contextual selection inspector).
- Right inspector: collapsible and drag-resizable (`260px`–`480px`, default `320px`, persisted) `1px` left hairline, `--bg-canvas`, strictly for inspecting a selected item.
- Docked bottom detail pane (`PeDock` in Capture, Activity, Subscriptions, Torrent, Soulseek, Encode, System): drag-resizable (`120px` to `78%` height, default `240px`, persisted, double-click to reset) with collapse/maximize controls, `1px` top hairline, `--bg-chrome`, and `32px` `--bg-elevated` tab bar. Streaming log panes (`PeLogViewer`) follow the latest line by default, auto-pause on manual scroll-up with a jump-to-latest button, and support line wrap, severity filter, text search, and copy.
- Bottom status bar: fixed `26px` height, `1px` top hairline, `--bg-chrome`, `12px` tabular readouts.
- Narrow viewports (`< 960px`): right inspector defaults closed and overlays when opened; sidebar collapses into a toggleable drawer so horizontal overflow stays `0px`.

### Radii, Heights & Tables
- **Border radius:**
  - `0px`: panes, tables, table rows, sidebar nav items, tabs, progress tracks/fills, divider grids.
  - `4px`: buttons, inputs, selects, textareas, `.pe-mono-box`, inline status banners.
  - `6px`: overlays only (Command Palette, popovers, modal dialogs).
- **Control heights:**
  - Toolbar & compact actions/inputs: `28px` (`font-size: 12px` for compact buttons).
  - Form primary/secondary buttons & inputs: `32px`.
- **Tables:**
  - Sticky `28px` header (`--bg-elevated`, `12px`, `font-weight: 500`, `1px` bottom hairline).
  - Row density toggle: `Compact` (`28px` row height) and `Comfortable` (`38px` row height), persisted client-side.
  - Hover row: `--bg-elevated`; Selected row: `--bg-selected`.
  - Progress bars inside table cells: flat `3px` height track (`--hairline`), solid fill (`--accent` / `--ok` / `--warn` / `--err`), `0px` radius, paired with right-aligned tabular percentage/counts.

---

## 5. Banned Patterns (Anti-Slop Rules)

The following patterns are **strictly prohibited** across all stylesheets, templates, and components:

1. **No nested bordered cards:** Do not wrap tables, forms, or lists inside rounded card containers (`PvPanel`-style boxes). Use full-bleed hairline-divided panes.
2. **No in-flow drop shadows:** `box-shadow` is allowed **only** on floating overlays (`PeCommandPalette`, `PeDialog`, popovers).
3. **No pill buttons or pill badges:** No `border-radius: 999px` or chip-style rounded status badges. Render status as clean semantic-colored text (`--ok`, `--warn`, `--err`, `--accent`, `--text-2`) and counts as plain tabular numbers.
4. **No pulsing dots or ambient spinners:** Status indicators are static `6×6px` squares (`border-radius: 0`). Never pulse, blink, or bounce indicators.
5. **No gradients:** No `linear-gradient`, `radial-gradient`, or `conic-gradient` anywhere (including progress bars and buttons).
6. **No backdrop blur:** Never use `backdrop-filter`.
7. **No wide-tracked ALL-CAPS eyebrows:** Never use `text-transform: uppercase` with wide `letter-spacing`. Use normal sentence-case muted labels (`12px`, `font-weight: 500`, `--text-3`).
8. **No middle-dot (`·`) metadata strings:** Separate metadata into table columns, key-value grids (`.pe-kv-grid`), or cleanly spaced flex items—never `"foo · bar · baz"`.
9. **No hero KPI rows:** Do not build giant summary stat cards above operational tables.
10. **No banned fonts:** Never reference `Inter`, `Geist`, `Space Grotesk`, `Newsreader`, `Fraunces`, `Instrument Serif`, `JetBrains Mono`, or `Commit Mono`.
11. **No mock data or reference imports:** Never import from `_reference/`, never hardcode fixture rows, and never fabricate unsupported backend metrics.

---

## 6. Accessibility & Verification

- Single visible `<h1>` per view (in the `42px` top toolbar).
- Full keyboard navigation: visible `1px` `--accent` focus border / `2px` `:focus-visible` outline, `Ctrl+K` / `Cmd+K` Command Palette with Arrow/Enter/Escape, accessible modal dialogs via `reka-ui`.
- Respect `prefers-reduced-motion: reduce`.
- Every view handles `loading`, `empty`, `error` (with Retry), and live/partial states honestly.
- Verification gate: `npm run typecheck`, `npm run lint`, `npm test`, `make web-build`, `make build`, `make test`, and live browser inspection on `http://localhost:8791` confirming zero console/network errors across all 8 workspaces and their sub-tabs.
