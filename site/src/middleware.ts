// SPDX-License-Identifier: Apache-2.0

import { defineMiddleware } from 'astro:middleware';

// Temporary bridge until the Starlight settings move with T-173. Only match
// the theme's own labels. Commands, generated IDs and old URLs must survive.
export const onRequest = defineMiddleware(async ({ url }, next) => {
  const response = await next();
  if (!/^\/docs(?:\/|$)/.test(url.pathname) || !response.headers.get('content-type')?.includes('text/html')) {
    return response;
  }

  const html = (await response.text())
    .replace(' | Waggle</title>', ' | Throcken</title>')
    .replace('property="og:site_name" content="Waggle"', 'property="og:site_name" content="Throcken"')
    .replaceAll('alt="Waggle [W] mark"', 'alt=""')
    .replaceAll('>Waggle</span>', '>Throcken</span>')
    .replaceAll('>Why Waggle</span>', '>Why Throcken</span>')
    .replaceAll('>The hive</span>', '>Project roles</span>')
    .replaceAll('>Nectar</span>', '>Reputation</span>');
  const headers = new Headers(response.headers);
  headers.delete('content-length');
  return new Response(html, { status: response.status, headers });
});
