# Provenance Web Design System

## Product character

Provenance is a serious media extraction, collection, and archival instrument. It should feel like a precision workstation with an expressive visual identity—not a generic SaaS template, social-media clone, cyberpunk game HUD, or terminal cosplay.

Design attributes:

- Dark-first, precise, layered, and technically credible.
- Artistic through composition, typography, restrained texture, and extractor-specific color.
- Dense where useful, but never cramped.
- Media-first: URLs, previews, formats, progress, manifests, and files are the visual material.
- Calm by default; color appears when the detected extractor gives it meaning.

## Core metaphor

The interface is a **capture bench**:

1. A source enters through the capture field.
2. Provenance identifies the extractor.
3. The interface adopts that extractor's accent spectrum.
4. Metadata and available operations are revealed progressively.
5. A job moves through visible stages: resolve, collect, process, package, complete.
6. The output becomes a verifiable artifact with source, time, hash, and manifest.

The interface may reference darkroom contact sheets, archival labels, signal traces, and technical instruments. Do not imitate a command line unless displaying real logs or commands.

## Visual direction

### Base surfaces

Use near-black graphite rather than pure black. Depth comes from subtle surface shifts and quiet borders, not heavy shadows or glassmorphism.

```css
:root {
  --pv-bg: oklch(0.135 0.012 255);
  --pv-bg-elevated: oklch(0.165 0.014 255);
  --pv-surface-1: oklch(0.185 0.015 255);
  --pv-surface-2: oklch(0.215 0.017 255);
  --pv-surface-3: oklch(0.245 0.019 255);

  --pv-border-subtle: oklch(0.75 0.015 255 / 0.11);
  --pv-border-strong: oklch(0.82 0.018 255 / 0.20);

  --pv-text: oklch(0.94 0.008 255);
  --pv-text-muted: oklch(0.72 0.014 255);
  --pv-text-faint: oklch(0.56 0.014 255);

  --pv-success: oklch(0.76 0.16 155);
  --pv-warning: oklch(0.78 0.16 80);
  --pv-danger: oklch(0.67 0.20 25);

  --pv-radius-sm: 0.375rem;
  --pv-radius-md: 0.625rem;
  --pv-radius-lg: 0.875rem;
  --pv-radius-xl: 1.125rem;
}
```

Pure `#000` may be used only for media letterboxing. White should not be used as a large surface.

### Extractor colors

Extractor color is semantic. It identifies the current source and may affect the capture focus ring, selected action, progress trace, small highlights, and relevant metadata. It must never recolor the entire application shell.

| Extractor | Primary | Secondary | Use |
|---|---|---|---|
| Neutral/unknown | `oklch(0.75 0.13 210)` | `oklch(0.72 0.10 250)` | Initial capture state and generic sites |
| Instagram | `oklch(0.70 0.22 340)` | `oklch(0.76 0.18 55)` | Profile, reel, carousel, highlight |
| X | `oklch(0.88 0.02 240)` | `oklch(0.70 0.12 220)` | Posts, profiles, broadcasts, searches |
| Reddit | `oklch(0.71 0.21 37)` | `oklch(0.76 0.14 58)` | Posts, users, subreddits |
| TikTok | `oklch(0.78 0.13 195)` | `oklch(0.65 0.24 15)` | Videos, slideshows, profiles |
| YouTube | `oklch(0.66 0.24 25)` | `oklch(0.82 0.10 65)` | Videos, channels, playlists |
| Generic yt-dlp | `oklch(0.74 0.15 145)` | `oklch(0.72 0.13 185)` | Other supported extractors |
| Archive/vault | `oklch(0.75 0.13 285)` | `oklch(0.76 0.10 320)` | Recorded and verified artifacts |

Implement them as semantic variables:

```css
[data-extractor='instagram'] {
  --pv-accent: oklch(0.70 0.22 340);
  --pv-accent-2: oklch(0.76 0.18 55);
  --pv-accent-soft: color-mix(in oklch, var(--pv-accent) 13%, transparent);
  --pv-accent-border: color-mix(in oklch, var(--pv-accent) 35%, transparent);
}
```

Rules:

- At most one extractor theme is active in a working view.
- Brand gradients may appear only as a thin spectral trace, progress fill, preview wash, or small identity moment.
- Buttons are solid or subtly tinted; never use loud full-width gradients.
- Never sacrifice text or focus contrast for brand accuracy.
- Platform logos remain recognizable but do not become decorative wallpaper.

### Typography

Use:

- **Public Sans** for interface and body copy.
- **Newsreader** for headings and record/asset titles.
- **Commit Mono** (JetBrains Mono fallback) for hashes, IDs, signatures, and timestamps only.
- Optional **Zodiak** only for a few large editorial words on public landing pages; never in forms, dashboards, or dense application views.

Type rules:

- Application page titles: 24–36 px maximum.
- Body: 16 px default.
- Controls: 14–16 px.
- Metadata: 12–14 px, never below 12 px.
- Use `font-variant-numeric: tabular-nums` for progress, durations, sizes, and counts.
- Uppercase labels are rare, 12 px minimum, with moderate tracking.
- Monospace communicates data—not “hacker aesthetics.”

### Spacing and density

Use a 4 px scale. Application views are compact; public marketing pages have more breathing room.

- 4–8 px: icon and inline metadata spacing.
- 12–16 px: control internals.
- 20–32 px: panel internals.
- 40–64 px: application sections.
- 72–112 px: public landing-page sections.

Do not apply the same vertical padding to every section. Rhythm must vary with information density.

### Borders and elevation

- Prefer 1 px alpha-blended borders and surface changes.
- Use shadows only for overlays, menus, dialogs, and elements that physically lift.
- Avoid thick colored side borders.
- Cards use `--pv-radius-md` or `--pv-radius-lg`; controls use `--pv-radius-sm` or `--pv-radius-md`.
- Never make every element a rounded floating card.

## Signature elements

### Capture field

The URL field is the product's visual anchor.

- It must be obvious within one second.
- Desktop: one integrated field with platform detector and primary action.
- Mobile: field and action may stack, but remain a single visual unit.
- Empty state uses the neutral theme.
- While typing or resolving, display a restrained moving scan line or spectral trace.
- After detection, the extractor badge, focus ring, and action adopt the extractor theme.
- Pasted URL remains readable and selectable in monospace.
- Validation feedback appears inline, never only as a toast.

### Extractor rail

A slim horizontal rail below or beside the capture field shows supported major platforms. It is not a row of large marketing cards.

- Natural-size brand marks or short wordmarks.
- Active extractor gains color and a subtle underline/trace.
- Inactive items remain muted.
- On mobile it scrolls horizontally with a clear selected state.

### Resolve preview

The resolved source preview should resemble an archival contact sheet:

- Real thumbnail or designed fallback.
- Source identity and canonical URL.
- Detected content type.
- Estimated or known item count.
- Available media classes and formats.
- Bulk options progressively disclosed.
- Primary action remains singular and obvious.

### Job timeline

Represent progress as a horizontal or vertical processing path:

`Resolve → Collect → Process → Package → Complete`

- Completed stages are clear but quiet.
- Active stage carries the extractor accent.
- Errors attach to the relevant stage.
- Display concrete counts and bytes, not an endless spinner.
- Reduced-motion users receive static state changes.

### Artifact cards

Artifacts are not generic file cards. Show the information relevant to provenance:

- Preview or type glyph.
- Filename and media type.
- Dimensions, duration, codec, or file size where applicable.
- Source reference.
- Hash/verification state when recorded.
- Clear download action.
- Overflow menu for secondary actions.

### Archive visual language

Recorded artifacts may use archive violet sparingly. Verification uses success green. Hashes and manifests use monospace. Avoid fake seals, blockchain imagery, or faux legal-document ornament.

## Page composition

### Public homepage

Use an asymmetric two-zone hero:

- Left: precise statement of capability and supporting copy.
- Right or overlapping lower plane: functional capture field with a real resolved-state preview.
- A thin extractor spectrum may cross the composition and react to selected platform.
- Do not use a centered giant heading over a gradient orb.

Suggested content rhythm:

1. Navigation.
2. Asymmetric capture hero.
3. Platform capability strip—not three identical feature cards.
4. One large “single item vs complete source” comparison.
5. Real workflow/contact-sheet demonstration.
6. Archive and verification capability.
7. Technical trust: formats, limits, privacy, local engine.
8. Focused final capture field.

### Platform landing pages

Each page shares the system but adopts the relevant extractor accent and content structure. The Instagram page should not be the Reddit page with nouns replaced.

Include:

- Platform-specific capture field and examples.
- Supported source types.
- A strong visual demonstration of the unique bulk capability.
- Limits and authentication requirements.
- Concrete FAQ and troubleshooting.
- Internal links to adjacent tools.

### Application dashboard

- Persistent desktop sidebar or compact top navigation; do not use both heavily.
- One scroll region per view.
- Job list prioritizes status, source, progress, size, and time.
- Filters are compact and may collapse on mobile.
- Empty, loading, partial, failure, expired, and completed states are all designed.

## Motion

Motion expresses extraction and assembly:

- 140–220 ms for control feedback.
- 240–420 ms for panels and state transitions.
- Use transform, opacity, clip-path, and subtle color interpolation.
- The extractor trace may flow while resolving, then settle on completion.
- Thumbnails may reveal in sequence as discovered, but cap staggering to avoid delay.
- Never use constant ambient motion across the page.
- Respect `prefers-reduced-motion` absolutely.

## Accessibility

- WCAG AA contrast minimum.
- Every interactive target at least 44×44 px on touch layouts.
- Full keyboard operation for capture, options, preview, jobs, dialogs, and downloads.
- Visible focus state may use the active extractor color if contrast passes.
- Platform identity must never rely on color alone; always include text or icon.
- One `h1` per page and valid heading order.
- Live job updates use restrained `aria-live` announcements; do not announce every byte.

## Responsive behavior

Validate at 375, 390, 768, 1024, 1440, and 1920 px.

- Capture field stacks cleanly without reducing input text below 16 px.
- Extractor rail becomes horizontally scrollable.
- Contact sheets reduce columns rather than shrinking cards beyond readability.
- Tables use deliberate horizontal scrolling or transform into row cards.
- Critical job action may become a sticky bottom action on mobile.
- Never allow sticky header, bottom action, and cookie banner to consume most of the viewport.

## Forbidden patterns

Do not produce:

- Purple-blue generic AI gradients.
- Glowing balls, blobs, or random neon fog.
- Glassmorphism as the main surface treatment.
- Giant centered hero text for the application.
- Three identical feature cards with icons in colored circles.
- Gradients on every button or heading.
- Fake terminal windows as decorative sections.
- Fake metrics, testimonials, users, download counts, or partner logos.
- Every section inside a rounded card.
- Excessive pills and badges.
- Cyberpunk scan lines across all content.
- Platform colors simultaneously competing in one viewport.
- Icons from multiple visual families.
- Placeholder copy or lorem ipsum in committed UI.

## Definition of done

A UI task is not complete until:

- It reuses approved tokens and primitives.
- All states are implemented: loading, empty, error, partial, success, disabled, and expired when relevant.
- Keyboard and focus behavior are verified.
- Screenshots are captured at 390×844 and 1440×1000.
- Dark mode is checked; public pages also retain a usable light mode unless an ADR explicitly makes the product dark-only.
- No overflow exists at tested widths.
- `pnpm lint`, `pnpm typecheck`, component tests, and relevant Playwright tests pass.
- The result is compared against this document and the reference screenshots.
