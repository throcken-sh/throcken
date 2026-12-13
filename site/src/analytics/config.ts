// SPDX-License-Identifier: Apache-2.0

// Privacy-first PostHog for getwaggle.dev (T-164). The rules are the L19
// analytics standard: cookieless, nothing stored on the device, no IP kept,
// no autocapture, no replay or heatmaps, page views plus the named events in
// EVENTS, sent to /ingest on this host. The privacy page (src/pages/privacy.astro)
// says the same in plain words; change both together.

/**
 * The PostHog project key for getwaggle.dev. A project key (phc_...) is public
 * by design: it can only send events. Empty means no analytics anywhere.
 * PUBLIC_POSTHOG_KEY overrides it at build time (the Playwright gate uses that).
 */
export const POSTHOG_PROJECT_KEY = '';

/** The only host that sends events. Previews, localhost and *.cloudfront.net do not. */
export const PRODUCTION_HOST = 'getwaggle.dev';

/** First-party ingest path. CloudFront forwards it to PostHog US (l19-infra stacks/waggle-site). */
export const API_HOST = '/ingest';

const KEY_RE = /^phc_[A-Za-z0-9_-]{10,}$/;

/** Named events and their allowed properties. Every value is a fixed string. */
export const EVENTS = {
  cta_clicked: { target: ['docs', 'quick_start', 'hive'] },
} as const;

export type EventName = keyof typeof EVENTS;

export function resolveKey(override: string | undefined): string | null {
  const key = (override || POSTHOG_PROJECT_KEY).trim();
  return KEY_RE.test(key) ? key : null;
}

export interface Signals {
  hostname: string;
  globalPrivacyControl?: boolean;
  doNotTrack?: string | null;
  /** Test builds only: lets localhost send to a stubbed /ingest. */
  loopback: boolean;
}

/** Whether this page load may start analytics at all. */
export function shouldInit(s: Signals): boolean {
  if (s.globalPrivacyControl === true) return false;
  if (s.doNotTrack === '1' || s.doNotTrack === 'yes') return false;
  if (s.hostname === PRODUCTION_HOST) return true;
  return s.loopback && (s.hostname === 'localhost' || s.hostname === '127.0.0.1');
}

/** Drops the query string and hash from a URL, keeping origin and path. */
export function cleanUrl(value: unknown): unknown {
  if (typeof value !== 'string' || value === '') return value;
  try {
    const u = new URL(value);
    return u.origin + u.pathname;
  } catch {
    return value.split(/[?#]/)[0];
  }
}

const URL_PROPS = ['$current_url', '$referrer', '$prev_pageview_pathname', '$pathname', '$initial_referrer'];

interface Captured {
  event: string;
  properties?: Record<string, unknown>;
  $set?: unknown;
  $set_once?: unknown;
}

/**
 * Runs on every event before it leaves the page: drops events outside the
 * allow list, drops any property not on the event's list, strips query
 * strings and hashes, and drops person properties.
 */
export function scrubEvent<T extends Captured>(event: T | null): T | null {
  if (!event) return null;
  const name = event.event;
  const builtIn = name === '$pageview' || name === '$pageleave';
  if (!builtIn && !(name in EVENTS)) return null;
  const props = { ...(event.properties ?? {}) };
  if (!builtIn) {
    const allowed = EVENTS[name as EventName] as Record<string, readonly string[]>;
    for (const [k, v] of Object.entries(props)) {
      if (k.startsWith('$') || k === 'token' || k === 'distinct_id') continue;
      if (!(k in allowed) || !allowed[k].includes(v as string)) delete props[k];
    }
  }
  for (const k of URL_PROPS) if (k in props) props[k] = cleanUrl(props[k]);
  for (const k of Object.keys(props)) {
    if (k.startsWith('$set')) delete props[k];
  }
  const out = { ...event, properties: props };
  delete out.$set;
  delete out.$set_once;
  return out;
}

/** posthog-js options. Each line maps to a rule in the privacy page. */
export function posthogOptions(loopback: boolean) {
  return {
    api_host: API_HOST,
    ui_host: 'https://us.posthog.com',
    // Nothing on the device: no cookie, localStorage or sessionStorage.
    persistence: 'memory',
    // A daily ID made on PostHog's servers from a salted hash ("Cookieless server hash mode").
    cookieless_mode: 'always',
    person_profiles: 'identified_only',
    autocapture: false,
    capture_pageview: 'history_change',
    capture_pageleave: true,
    rageclick: false,
    capture_dead_clicks: false,
    capture_heatmaps: false,
    enable_heatmaps: false,
    capture_performance: false,
    capture_exceptions: false,
    disable_session_recording: true,
    disable_surveys: true,
    advanced_disable_flags: true,
    // No extra scripts from PostHog's asset host.
    disable_external_dependency_loading: true,
    respect_dnt: true,
    save_referrer: false,
    // The gate's browser reports navigator.webdriver, which posthog-js treats as a bot.
    ...(loopback ? { opt_out_useragent_filter: true } : {}),
  } as const;
}
