# House style: visual style guide

The house style for diagrams, dashboards and system graphics. Dark technical-blueprint aesthetic:
near-black slate canvas, JetBrains Mono throughout, a fixed five-color coding system, and terse
lowercase labeling.

When someone asks for an HTML/SVG graphic without specifying a look, this is the default.

---

## 1. Typography

- **Family:** `JetBrains Mono`, monospace. One font for everything: headings, body, SVG labels.
  Loaded from Google Fonts: `family=JetBrains+Mono:wght@400;500;600;700`.
- **Weights:** 400 (body/muted), 600 (card titles), 700 (headings, section labels, colored callouts).
- **Letter-spacing:** headings use `-0.025em` (slightly tight). Everything else default.
- **Voice:** lowercase, terse, technical. Section labels are SHORT CAPS. Prefer fragments over
  sentences ("files are truth", "missing means unknown").

### Type scale
| Role | Size | Weight | Color |
|---|---|---|---|
| h1 (page title) | 1.35rem | 700 | white |
| subtitle | 0.85rem | 400 | `#94a3b8` |
| card h3 | 0.875rem | 600 | white |
| card list | 0.75rem | 400 | `#94a3b8` |
| footer | 0.75rem | 400 | `#475569` |
| SVG title | 18px | 700 | `#e2e8f0` |
| SVG section label | 13px | 700 | `#67e8f9` (cyan) |
| SVG box title | 13px | 700 | `#ffffff` |
| SVG body text | 11px | 400 | `#cbd5e1` |
| SVG muted | 10px | 400 | `#94a3b8` |
| SVG tiny (legend) | 9px | 400 | `#94a3b8` |

---

## 2. Color

### Canvas & surfaces
| Token | Value | Use |
|---|---|---|
| `--bg` | `#020617` | page background (slate-950) |
| `--surface` | `rgba(15, 23, 42, 0.5)` | cards, diagram container |
| `--surface-solid` | `rgba(15, 23, 42, 0.65)` | neutral SVG panels |
| `--border` | `#1e293b` | card / container borders (slate-800) |
| `--border-muted` | `#334155` | neutral SVG panel borders (slate-700) |
| `--arrow` | `#64748b` | arrowheads / connectors (slate-500) |
| `--grid` | `#1e293b` | 40px SVG grid lines, `stroke-width 0.5` |

### Text
| Token | Value |
|---|---|
| text primary | `#ffffff` |
| text bright | `#e2e8f0` |
| text body | `#cbd5e1` |
| text muted | `#94a3b8` |
| text faint | `#475569` |

### The five-color coding system
Every category gets a stroke color + a matching translucent fill. This is the core of the identity:
reuse these roles consistently, don't invent new hues.

| Role | Stroke | Fill | Meaning in source |
|---|---|---|---|
| **amber** | `#fbbf24` | `rgba(120, 53, 15, 0.3)` | source of truth / primary data |
| **cyan** | `#22d3ee` | `rgba(8, 51, 68, 0.4)` | agent / retrieval / flow |
| **violet** | `#a78bfa` | `rgba(76, 29, 149, 0.4)` | memory / state model |
| **rose** | `#fb7185` | `rgba(136, 19, 55, 0.4)` | privacy / limits / non-negotiables |
| **emerald** | `#34d399` | `rgba(6, 78, 59, 0.4)` | build order / progress / success |

Lighter fill variants (`0.14`–`0.25` alpha) are used for large panels so text stays readable.
Colored SVG text uses the stroke color at 11px/700. Section labels use lighter cyan `#67e8f9`.

Accent dot colors (for card headers / legends): cyan `#22d3ee`, emerald `#34d399`,
violet `#a78bfa`, amber `#fbbf24`, rose `#fb7185`.

---

## 3. Shape, spacing, motion

- **Radius:** diagram container `1rem`; cards `0.75rem`; SVG boxes `6px` (`rx="6"`).
- **Borders:** `1px` on HTML surfaces; `1.5px` on SVG boxes; `1px` on legend swatches.
- **Page padding:** `2rem`. Container `max-width: 1400px`, centered.
- **Grid gaps:** `1rem` between cards; `1.5rem` between major sections.
- **SVG grid background:** 40×40 pattern, thin slate lines (the "blueprint paper").
- **Pulse dot:** 12px cyan dot, `pulse 2s infinite` (opacity 1 → 0.45 → 1). Live/status signal.
- **Cards:** `auto-fit, minmax(280px, 1fr)` responsive grid.
- **SVG canvas:** wide (`min-width: 1100px`), `overflow-x: auto`, so diagrams scroll on narrow screens.

---

## 4. Layout conventions

- **Header:** pulse dot + ALL-CAPS h1, then a lowercase subtitle of `·`-separated defaults.
- **Diagram:** one large SVG on grid paper. Top row = flow (YOU → AGENT → SYSTEM → OUTPUT) with
  cyan arrows. Below: labeled color-coded panels grouped by section, each with a cyan section label.
- **Sequences:** vertical stacks of same-color boxes joined by arrows (the CAPTURE / RETRIEVE columns).
- **Cards row:** 2–4 summary cards under the diagram (colored dot + title + terse bullet list).
- **Legend:** row of tiny colored swatches mapping each color role to its meaning.
- **Footer:** centered, faint, `·`-separated provenance line with a creation date.
- **Separator:** use ` · ` (space-middot-space) everywhere for inline lists.

---

## 5. Do / don't

**Do:** monospace everything · keep it dark · use the five color roles by meaning · label in lowercase
fragments · show provenance (paths, dates) · give every box a stroke+fill from the same role.

**Don't:** introduce new accent hues · use light backgrounds · mix in sans-serif · use sentence case
for section labels · leave boxes with fill but no matching stroke · use drop shadows or gradients
(flat translucent fills only).
