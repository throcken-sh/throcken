# Site brand assets

Curated Waggle and Walt assets for the public site, served from `/brand/`.

**Source:** Waggle identity kit (Walt) — the approved product identity package with the `[W]` mark and Walt, the Waggle bee.

This is a lean subset of the full kit: logo SVGs and key PNG marks, lockup SVGs, Walt mascot vectors and selected rasters, plus design tokens. Fonts, application mockups, and export archives are not included here; see the identity kit for the complete set.

`PROVENANCE.md` in this folder is copied from the kit and records mark geometry, mascot style lock, palette, and legal boundary.

## Throcken (T-169)

`throcken/` holds the Throcken assets the landing pages use. `throcken-mark.svg` is the mountain-and-moon line mark, drawn in `currentColor` so one file serves every color scheme; the header inlines the same drawing from `src/components/ThrockenMark.astro`. `throcken-favicon.svg`, `throcken-favicon-32.png` and `throcken-apple-touch-icon.png` (180 px, square for iOS) are the mark in sage (`#badac3`) on midnight (`#091728`), rendered from the SVG with headless Chromium. `moonlit-landscape.svg` is the hero landscape (moon, ridges and firs) from the approved item 261 draft. The `[W]` mark and Walt files above still serve the docs until T-170.
