<!-- SPDX-License-Identifier: Apache-2.0 -->
# Throcken artwork

The mascot is a small gray fox-raccoon with a dark eye mask, gold eyes and a ringed tail. The site uses two pictures of it: a flat head mark and a full scene.

- `throcken/throcken-face.svg` is the brand mark: the mascot's head, traced from the concept 2 flat head mark into layered shapes. The landing-page header, the docs header (`src/assets/brand/mark/w-mark-dark.svg` and `w-mark-light.svg`) and the icons all use it. Its colors come from the site palette: slate `#57779c` from the landscape, sage `#badac3`, ink `#f6f7ed` and surface `#102338` from the tokens. The eyes are gold `#f2c14e`, the one color added for the mascot.
- `throcken/throcken-favicon.svg` (also `/favicon.svg` and the two `logo/w-mark-favicon-*.svg` files) is the same head with a solid gold eye and a small pupil, because the ringed eye turns olive at 16 and 32 px. `throcken/throcken-favicon-32.png` is rendered from it. `throcken/throcken-apple-touch-icon.png` (also `/apple-touch-icon.png`) is the full head on a midnight `#091728` square at 180 px.
- `src/assets/brand/scene/rose-wide.webp` (1672 by 941) and `rose-phone.webp` (1170 by 1400) are two crops of one picture: the mascot on a rock ledge beside a red rose, with the moon over a mountain lake. `src/components/RoseScene.astro` shows it in the home page hero, and the build turns each crop into AVIF and WebP at three widths.
- `throcken/moonlit-landscape.svg` supplies the landscape on the error page.
- `throcken/throcken-mark.svg` is the earlier mountain and moon line mark. Nothing on the site uses it now.

The two mascot pictures were generated as images for this project; their prompts are kept with the design round notes outside the repository. Earlier asset URLs remain available for existing bookmarks and cached pages.
