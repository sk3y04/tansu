# Tansu Web UI Design System

## 1. Product Architecture & Character

`tansu` is a self-hosted media capture, archival, and verification workstation embedded in a single Go binary (`tansu serve`). Its interface is a **matte native-desktop workstation** modeled after utilitarian desktop tools (crisp 1px hairlines, comfortable readable tables, docked detail panes, collapsible inspector, keyboard command palette)—never a marketing site, SaaS dashboard, or decorative terminal.

Core principles:

- **Locked `100vh` split-pane workstation:** Fixed `236px` left navigation sidebar (with anchored footer preferences), `52px` top toolbar, full-height scrollable central workspace, collapsible `360px` right inspector, and `32px` persistent bottom status bar.
- **Flat, matte, high-contrast surfaces:** Depth comes from clear stepped slate luminance and crisp `1px` hairlines—never floating cards, gradients, blur, or ambient animation.
- **Strictly real backend state:** Every table column, badge count, action button, status readout, and inspector field must bind to real `/api/v1/*` REST or SSE responses. Zero mock data, zero fabricated metrics, zero placeholder actions.

---

## 2. Color Tokens

### Matte Graphite (Default: `:root` / `[data-theme="graphite"]`)

| Token | Value | Role |
|---|---|---|
| `--bg-chrome` | `#101216` | Sidebar, bottom status bar, recessed inputs, docked log pane, internal trees |
| `--bg-canvas` | `#16191f` | Main workspace canvas |
| `--bg-surface` | `#1c2028` | Composer bars, view subbars, right inspector canvas, table row hover |
| `--bg-elevated` | `#232833` | Top toolbar, sticky table headers, secondary buttons, overlays |
| `--bg-hover` | `#2a303d` | Secondary/ghost control hover |
| `--bg-selected` | `#1f324a` | Active sidebar item, selected table/list row |
| `--hairline` | `#2a303c` | All `1px` structural borders and dividers |
| `--input-border` | `#384050` | Text inputs, selects, textareas |
| `--btn-border` | `#434c5e` | Secondary and segmented button outlines |
| `--text-1` | `#f1f3f7` | Primary foreground text |
| `--text-2` | `#b8bfcc` | Secondary text, labels, table headers, status bar text |
| `--text-3` | `#8c95a6` | Muted group labels, counts, subtle placeholders (WCAG AA+) |
| `--accent` | `#3d7ec9` | Single accent: primary CTA, focus border, active tab underline, running state |
| `--accent-hover` | `#4c8dd8` | Primary button hover |
| `--accent-text` | `#72aef0` | High-contrast accent text and active icons on dark surfaces |
| `--ok` | `#4cc38a` | Semantic only: completed, verified, connected, reachable, active |
| `--warn` | `#e0a645` | Semantic only: paused, queued, partial, degraded, cookie consent needed |
| `--err` | `#e56b67` | Semantic only: failed, cancelled/error, expired, destructive actions |

### Light Desktop Mirror (`[data-theme="light"]`)

| Token | Value |
|---|---|
| `--bg-chrome` | `#eff1f5` |
| `--bg-canvas` | `#ffffff` |
| `--bg-surface` | `#f7f8fa` |
| `--bg-elevated` | `#eceef3` |
| `--bg-hover` | `#e2e6ee` |
| `--bg-selected` | `#dbeafe` |
| `--hairline` | `#d8dde6` |
| `--input-border` | `#c4ccd8` |
| `--btn-border` | `#b8c1d0` |
| `--text-1` | `#161920` |
| `--text-2` | `#485060` |
| `--text-3` | `#667082` |
| `--accent` | `#2563ab` |
| `--accent-hover` | `#1d5291` |
| `--accent-text` | `#1f599e` |
| `--ok` | `#1f7a4c` |
| `--warn` | `#a06610` |
| `--err` | `#c23632` |

Rules:
- Single accent color (`--accent` / `--accent-text`). Do not introduce per-platform rainbow themes or secondary decorative accent hues.
- Semantic colors (`--ok`, `--warn`, `--err`) are reserved strictly for operational states and destructive actions.

---

## 3. Typography

- **UI Font:** Self-hosted `Public Sans` (weights `400`, `500`, `600`, bundled via `@fontsource-variable/public-sans` into `web/dist/assets/*.woff2`; zero external font CDN calls).
  - Stack: `"Public Sans Variable", "Public Sans", system-ui, -apple-system, sans-serif`
  - Explicitly applied to `body, button, input, select, textarea`.
  - Comfortable 100% desktop scale: `14px` body/controls (`line-height: 1.5`, `letter-spacing: 0.005em`), `17px` (`font-weight: 600`) toolbar view title (`<h1>`), `15px` (`font-weight: 600`) section/inspector headers, `13px` labels, table headers, tabs, and compact controls, `12px` minimum floor for metadata/counts/kbd.
- **Tabular Numerals:** `font-variant-numeric: tabular-nums` is mandatory on all numeric table columns, byte counts, progress percentages, durations, timestamps, counts, and bottom status bar readouts.
- **Monospace Font:** System monospace stack only:
  - Stack: `ui-monospace, SFMono-Regular, Menlo, Consolas, monospace` (`13px`)
  - Allowed **strictly** for file/relative paths, URLs/URIs, SHA-256 hashes, job/session/entry IDs, ffmpeg/CLI commands, cookie domains/names, and stdout/stderr/SSE logs.
  - **Never** use monospace for UI labels, headings, buttons, tabs, status labels, or sidebar nav items.

---

## 4. Layout & Geometry

### Shell Dimensions
- Viewport container: `height: 100vh; width: 100vw; overflow: hidden;` (`display: flex; flex-direction: column`).
- Left sidebar: fixed `236px` width, `1px` right hairline, `52px` brand header, 3 normal-case nav groups (`Workspace`, `Sources`, `Configure`) across 8 tabbed workspaces (`Capture`, `Activity`, `Subscriptions`, `Library`, `Torrent`, `Soulseek`, `Encode`, `Settings`), `36px` nav item height, anchored bottom preferences footer (`Rows`, `Theme`).
- Top toolbar: fixed `52px` height, `1px` bottom hairline, `--bg-elevated`, holds the single visible `<h1>` view title, workspace sub-tabs or contextual controls, `Command Palette (Ctrl+K)`, and `Inspector` toggle (shown only when the active view has a contextual selection inspector).
- Right inspector: collapsible and drag-resizable (`300px`–`520px`, default `360px`, persisted) `1px` left hairline, `--bg-surface`, strictly for inspecting a selected item.
- Docked bottom detail pane (`PeDock` in Capture, Activity, Subscriptions, Torrent, Soulseek, Encode, System): drag-resizable (`140px` to `78%` height, default `280px`–`320px`, persisted, double-click to reset) with collapse/maximize controls, `1px` top hairline, `--bg-chrome`, and `38px` `--bg-elevated` tab bar (`39px` collapsed). Collapses cleanly when empty in Torrent, Soulseek, and Encode and auto-expands on selection/activity.
- Bottom status bar: fixed `32px` height, `1px` top hairline, `--bg-chrome`, `12.5px` tabular readouts.
- Narrow viewports (`< 960px`): right inspector defaults closed and overlays when opened; sidebar collapses into a toggleable drawer so horizontal overflow stays `0px`.
- Multi-column wide layouts: `Settings` (`General` & `Integrations`) and `System` use balanced 2-column grids on viewports `>= 1180px` (`1120px` for System) to utilize desktop space cleanly without bottom clipping or dead margins.
- Empty states (`PeEmpty`) center vertically and horizontally in their pane with clear focal actions.

### Radii, Heights & Tables
- **Border radius:**
  - `0px`: panes, tables, table rows, sidebar nav items, tabs, progress tracks/fills, divider grids.
  - `3px`: rectangular matte status tags (`.pe-tag`), tabular count badges (`.pe-count-tag`, `.pe-tab-count`), keyboard keycaps (`.pe-kbd`), active segmented options.
  - `4px`: buttons, inputs, selects, textareas, `.pe-mono-box`, inline status banners.
  - `6px`: overlays only (Command Palette, popovers, modal dialogs), unlock panel, empty-state icon frame.
- **Interactive affordance distinction:**
  - Text inputs use recessed `--bg-chrome` wells with `--input-border` and a `2px` `--accent-ring` focus halo.
  - Dropdown selectors (`PeSelect`), folder pickers, and secondary buttons use raised `--bg-elevated` surfaces with `--btn-border` so clickable controls are unmistakably distinct from text inputs.
  - Disabled buttons use dedicated matte disabled surface/text tokens rather than muddy low-opacity washes.
- **Control heights:**
  - Inline table actions: `28px` (`font-size: 12.5px`).
  - Toolbar & compact actions/inputs: `32px` (`font-size: 13px`).
  - Form primary/secondary buttons & inputs: `38px` (`font-size: 14px`).
- **Tables:**
  - Sticky `38px` header (`--bg-elevated`, `12.5px`, `font-weight: 600`, `--text-2`, `1px` bottom hairline).
  - Row density toggle: `Comfortable` (`44px` row height, default) and `Compact` (`34px` row height), persisted client-side.
  - Hover row: `--bg-surface`; Selected row: `--bg-selected` with `3px` `--accent` left indicator.
  - Progress bars inside table cells: flat `4px` height track (`--hairline`), solid fill (`--accent` / `--ok` / `--warn` / `--err`), `0px` radius, paired with right-aligned tabular percentage/counts.

---

## 5. Banned Patterns (Anti-Slop Rules)

The following patterns are **strictly prohibited** across all stylesheets, templates, and components:

1. **No nested bordered cards:** Do not wrap tables, forms, or lists inside rounded card containers (`PvPanel`-style boxes). Use full-bleed hairline-divided panes.
2. **No in-flow drop shadows:** `box-shadow` is allowed **only** on floating overlays (`PeCommandPalette`, `PeDialog`, popovers).
3. **No pill buttons or pill badges:** No `border-radius: 999px` or chip-style rounded status badges. Render status as clean semantic-colored text (`--ok`, `--warn`, `--err`, `--accent-text`, `--text-2`) and counts as plain tabular numbers.
4. **No pulsing dots or ambient spinners:** Status indicators are static `7×7px` squares (`border-radius: 0`). Never pulse, blink, or bounce indicators.
5. **No gradients:** No `linear-gradient`, `radial-gradient`, or `conic-gradient` anywhere (including progress bars and buttons).
6. **No backdrop blur:** Never use `backdrop-filter`.
7. **No wide-tracked ALL-CAPS eyebrows:** Never use `text-transform: uppercase` with wide `letter-spacing`. Use normal sentence-case muted labels (`12px`, `font-weight: 600`, `--text-3`).
8. **No middle-dot (`·`) metadata strings:** Separate metadata into table columns, key-value grids (`.pe-kv-grid`), or cleanly spaced flex items—never `"foo · bar · baz"`.
9. **No hero KPI rows:** Do not build giant summary stat cards above operational tables.
10. **No banned fonts:** Never reference `Inter`, `Geist`, `Space Grotesk`, `Newsreader`, `Fraunces`, `Instrument Serif`, `JetBrains Mono`, or `Commit Mono`.
11. **No mock data or reference imports:** Never import from `_reference/`, never hardcode fixture rows, and never fabricate unsupported backend metrics.

---

## 6. Accessibility & Verification

- Single visible `<h1>` per view (in the `52px` top toolbar).
- Full keyboard navigation: visible `1px` `--accent` focus border / `2px` `:focus-visible` outline, `Ctrl+K` / `Cmd+K` Command Palette with Arrow/Enter/Escape, accessible modal dialogs via `reka-ui`.
- Respect `prefers-reduced-motion: reduce`.
- Every view handles `loading`, `empty`, `error` (with Retry), and live/partial states honestly.
- Verification gate: `npm run typecheck`, `npm run lint`, `npm test`, `make web-build`, `make build`, `make check`, and live browser inspection confirming zero console/network errors across all 8 workspaces and their sub-tabs.
