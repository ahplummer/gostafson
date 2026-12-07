---
name: infographic
description: Create an infographic, diagram, dashboard, system map or other HTML/SVG graphic in the owner's house style (dark technical blueprint, JetBrains Mono, five-color coding). Use it whenever someone asks for a graphic, diagram, dashboard or visual and doesn't ask for a different look.
---

# Infographic: house style

The default style for diagrams, dashboards, system maps and infographics. When someone asks for a
graphic and names no other look, build it in this style: near-black slate canvas, JetBrains Mono
everywhere, a fixed five-color coding system, terse lowercase labels, and an SVG on blueprint grid
paper.

A ready-to-copy page is beside this file as `template.html`, and the full guide as `style-guide.md`.
Start from the template (in gostafson, read it with `skill_read`). The tokens below are enough if
you can't.

## Output

One self-contained HTML file: inline CSS, inline SVG, no scripts, only the font loaded from Google
Fonts. Save it as `{{output_dir}}/<short-name>.html` (lowercase, hyphens), then reply with the path
and one line on what it shows. Don't paste the HTML into the reply.

## Non-negotiable tokens

**Font:** `JetBrains Mono`, monospace, for everything. Load:
`https://fonts.googleapis.com/css2?family=JetBrains+Mono:wght@400;500;600;700&display=swap`.
Weights: 400 body/muted, 600 card titles, 700 headings, section labels and colored callouts.
Headings use `letter-spacing: -0.025em`.

**Canvas and surfaces:**
- page background `#020617`
- surfaces (cards, diagram container) `rgba(15,23,42,0.5)`; neutral SVG panels `rgba(15,23,42,0.65)`
- borders `#1e293b` (1px HTML, 1.5px SVG boxes); neutral SVG panel border `#334155`
- arrowheads and connectors `#64748b`
- SVG grid: 40×40 pattern, `stroke #1e293b`, `stroke-width 0.5` (the "blueprint paper")

**Text colors:** primary `#ffffff` · bright `#e2e8f0` · body `#cbd5e1` · muted `#94a3b8` ·
faint `#475569`. SVG section labels use lighter cyan `#67e8f9`.

**The five-color coding system.** Every category is a stroke plus a matching translucent fill.
Assign roles by meaning; never invent new hues:
- **amber** stroke `#fbbf24`, fill `rgba(120,53,15,0.3)`: source of truth, primary data
- **cyan** stroke `#22d3ee`, fill `rgba(8,51,68,0.4)`: agent, flow, process (arrows are cyan)
- **violet** stroke `#a78bfa`, fill `rgba(76,29,149,0.4)`: memory, state, models
- **rose** stroke `#fb7185`, fill `rgba(136,19,55,0.4)`: limits, privacy, warnings
- **emerald** stroke `#34d399`, fill `rgba(6,78,59,0.4)`: build order, progress, success

Use `0.14` to `0.25` alpha fills for large text panels so text stays readable. Colored SVG text is
the stroke color at 11px/700.

**Shape and motion:** radius: container `1rem`, cards `0.75rem`, SVG boxes `rx="6"`. Page padding
`2rem`; container `max-width:1400px`, centered. Card grid `auto-fit, minmax(280px,1fr)`, gap `1rem`;
`1.5rem` between sections. Flat translucent fills only: no gradients or drop shadows. A 12px cyan
pulse dot (`pulse 2s infinite`, opacity 1 to 0.45) signals "live" or status.

## Layout pattern

Header: pulse dot, ALL-CAPS h1, and a lowercase `·`-separated subtitle of defaults. Then a
`diagram-container` holding one wide SVG on grid paper (`min-width:1100px`, `overflow-x:auto`). Its
top row is a left-to-right flow (YOU → AGENT → SYSTEM → OUTPUT) joined by cyan arrows; below it,
color-coded panels grouped under cyan section labels. Under the diagram, a row of 2 to 4 summary
cards (colored dot, title, terse bullets). Optional legend row of tiny swatches mapping color to
meaning. A faint centered footer with `·`-separated provenance and a date.

## Voice

Lowercase, terse, technical. Section labels in SHORT CAPS. Fragments over sentences ("files are
truth", "missing means unknown"). The separator is ` · ` (space, middot, space) everywhere. Show
provenance: paths and dates.

## SVG text classes (put in `<style>`)

```
.svg-title   { fill:#e2e8f0; font-size:18px; font-weight:700; }
.svg-section { fill:#67e8f9; font-size:13px; font-weight:700; }
.svg-box-title{fill:#ffffff; font-size:13px; font-weight:700; }
.svg-text    { fill:#cbd5e1; font-size:11px; }
.svg-muted   { fill:#94a3b8; font-size:10px; }
.svg-tiny    { fill:#94a3b8; font-size:9px; }
.svg-amber{fill:#fbbf24;} .svg-cyan{fill:#22d3ee;} .svg-violet{fill:#a78bfa;}
.svg-rose{fill:#fb7185;} .svg-green{fill:#34d399;}  /* colored: 11px/700 */
```

## Do and don't

Do: monospace everything · keep it dark · assign colors by meaning · lowercase fragment labels ·
give every box a stroke and fill from the same role · show paths and dates. Don't: new accent hues ·
light backgrounds · sans-serif · sentence-case section labels · a fill without a matching stroke ·
gradients or shadows.
