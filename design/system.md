# Nexara design system

Recorded from the project's existing sources. Values are transcribed, not invented:
`contracts/web/src/styles.css` (the React app) — `contracts/ui/mockup.src.html` shares the same token values.

## Direction

Chosen on 2 January 2027: **A — Console d'instruments** (`design/nexara-ui/01-console-instruments.html`, [DL-51](../docs/DECISIONS.md)). Dense monitoring layout: the freshness chip and the numeric hero carry the promise; the map is a compact supporting panel (38vh on mobile) and the list works without it. Evidence: `evidencias/2027-01-02/t2-direction/` (A, B and C at 360, 390, 430, 500 and 768 px in FR and AR; audit 0 horizontal overflow, 0 elements outside the viewport, 0 header overlaps).

## Colors

| Token | Value | Usage |
| --- | --- | --- |
| `--ink` | `#16211f` | Primary text |
| `--mut` | `#5a6966` | Secondary text, labels, meta |
| `--line` | `#d5dcda` | Borders and separators |
| `--bg` | `#eef2f0` | Page background |
| `--card` | `#ffffff` | Surface (cards, header) |
| `--ok` | `#1f6b4a` | Fresh data (`up_to_date`) |
| `--late` | `#8a5a00` | Delayed data |
| `--bad` | `#b3261e` | Out of range, errors |
| `--gone` | `#56616b` | No data / never / expired values |
| `--act` | `#0b5563` | Accent: actions, focus, current tab |

Source: `contracts/web/src/styles.css` `:root`.

## Typography

| Token | Value | Usage |
| --- | --- | --- |
| `body` | `15px/1.45 Inter,"IBM Plex Sans Arabic",system-ui,sans-serif` | Base |
| `h1` | `18px` | Header title |
| `card title` | `19px` | Asset card title |
| `value` | `18px`, weight 700, `font-variant-numeric: tabular-nums` | Temperature figures |
| `meta` | `13px` | Labels, plates, history rows |

Source: `contracts/web/src/styles.css`.

Fonts (self-hosted, `font-display: swap`, one `unicode-range` per subset, OFL 1.1):

| Font | File | Subset | Weight | Transfer |
| --- | --- | --- | --- | --- |
| Inter | `inter-latin-variable.woff2` | `latin` | 100–900 variable | 48.4 KB |
| IBM Plex Sans Arabic | `ibm-plex-sans-arabic-arabic-400.woff2` | `arabic` | 400 | 42.8 KB |
| IBM Plex Sans Arabic | `ibm-plex-sans-arabic-arabic-600.woff2` | `arabic` | 600 | 45.7 KB |

Files live in `contracts/web/src/fonts/` with their licence texts; the three artboards reference the same files. FR/EN loads about 48 KB of fonts, AR about 137 KB. Map labels keep the local Noto stack in `MAP_FONT_STACK` (`map.ts`).

Arabic bold audit (T2): Plex 600 resolves the 650–750 weights used by titles and tabs; it carries 9–13% less ink than Plex 700 (`43.2 KB`) and stays semibold, so 700 is not shipped.

## Spacing

| Token | Value | Usage |
| --- | --- | --- |
| `pad-header` | `8px` block / `12px` inline | Header |
| `pad-main` | `16px` | Page container (`max-inline-size: 900px`) |
| `pad-card` | `12–16px` | Cards |
| `gap-list` | `10px` | Between cards and sensors |
| `nav-underline` | `3px` | Current tab indicator |
| `border` | `1px` | All separators |

Source: `contracts/web/src/styles.css`.

## Radius

| Token | Value | Usage |
| --- | --- | --- |
| `r-control` | `6px` | Inputs, buttons |
| `r-card` | `8px` | Cards, panels |

Source: `contracts/web/src/styles.css`.

## Shadows

None found in the sources. The current UI relies on borders only.

## Motion

None found in the sources: no transitions or animations are declared.
If motion is introduced later, honor `prefers-reduced-motion`.

## Component rules

| Rule | Value | Source |
| --- | --- | --- |
| Button minimum height | `40px` | `styles.css` `button`, enforced by `contracts/ui/capture.mjs` |
| Focus ring | `outline: 3px solid var(--act)`, offset `2px` | `styles.css` `:focus-visible` |
| Logical properties only | `inline-*` / `block-*`; `.pin` position is the one geographic exception | `styles.css` line 1, `mockup.src.html` comment |
| Number isolation | every variable, time and figure inside `<bdi>` via `iso()`; UI copy only through `messages.json` (FR/AR/EN) | `AGENTS.md` hard limit 8, `mockup.src.html` |
| Freshness states | color + text label (`fresh.*`), never color alone | `messages.json`, `styles.css` |
| Tabular figures | `font-variant-numeric: tabular-nums` on every numeric value | `styles.css` `.value` |
