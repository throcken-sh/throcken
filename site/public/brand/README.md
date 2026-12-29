<!-- SPDX-License-Identifier: Apache-2.0 -->
# Throcken artwork

The mascot is a long-bodied animal with dark navy and cream stripes, small round ears, gold-ringed eyes and a tail that curls like a corkscrew. The site uses two pictures of it: a bold head badge and a full scene.

- `throcken/throcken-face.svg` is the head badge (a thick navy outline, a slate and cream face with sage stripes, gold-ringed eyes). The landing-page header, the docs header (`src/assets/brand/mark/w-mark-dark.svg` and `w-mark-light.svg`) and the icons all use it.
- `throcken/throcken-favicon.svg` (also `/favicon.svg` and the two `logo/w-mark-favicon-*.svg` files) is the small version of the badge, with larger eye rings and fewer details so it holds up at 16 and 32 px. `throcken/throcken-favicon-32.png` is rendered from it, `/favicon.ico` holds the 16, 32 and 48 px renders, and `throcken/throcken-apple-touch-icon.png` (also `/apple-touch-icon.png`) is the badge at 180 px on an opaque midnight `#091728` square, with a margin around the head, because iOS paints a transparent icon black.
- `src/assets/brand/mark/bridge-wide.webp` (1672 by 941) and `bridge-phone.webp` (1170 by 1400) are two crops of one picture: the mascot walking across a rock beside a red rose, with the moon over a mountain lake and a broken bridge standing in the water. `src/components/RoseScene.astro` shows it on the home and error pages, and the build turns each crop into AVIF and WebP at three widths.
- `throcken/throcken-mark.svg` is the earlier mountain and moon line mark. Nothing on the site uses it now.

The two mascot pictures were generated as images for this project; their prompts are kept with the design round notes outside the repository. Earlier asset URLs remain available for existing bookmarks and cached pages.
