// SPDX-License-Identifier: Apache-2.0

// Privacy-first PostHog for throcken.dev (T-164). The rules are the L19
// analytics standard: cookieless, nothing stored on the device, no IP kept,
// no autocapture, no replay or heatmaps, page views plus the named events in
// EVENTS, sent to /ingest on this host. The privacy page (src/pages/privacy.astro)
// says the same in plain words; change both together.

/**
 * The PostHog project key for throcken.dev. A project key (phc_...) is public
 * by design: it can only send events. Empty means no analytics anywhere.
 * PUBLIC_POSTHOG_KEY overrides it at build time (the Playwright gate uses that).
 */
export const POSTHOG_PROJECT_KEY = 'phc_wK3VQZT5yXJ9VKC6FZpMi8ZjTphGJbrKJjTSLZqSJC3d';

/** The only host that sends events. Previews, localhost and *.cloudfront.net do not. */
export const PRODUCTION_HOST = 'throcken.dev';

/** First-party ingest path. CloudFront forwards it to PostHog US (l19-infra stacks/waggle-site). */
export const API_HOST = '/ingest';

const KEY_RE = /^phc_[A-Za-z0-9_-]{10,}$/;

/** Named events and their allowed properties. Every value is a fixed string. */
export const EVENTS = {
  cta_clicked: { target: ['docs', 'quick_start', 'harness'] },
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

/** URL-bearing properties: kept only with the query string and hash removed. */
const URL_PROPS = new Set(['$current_url', '$pathname', '$prev_pageview_pathname']);

/**
 * Every property any event may carry. Anything else, including any property a
 * later posthog-js adds, is deleted before the event leaves the page.
 */
export const BASE_PROPS = new Set([
  // Identity and transport. Cookieless: distinct_id is the fixed $posthog_cookieless.
  'token',
  'distinct_id',
  '$cookieless_mode',
  '$process_person_profile',
  '$is_identified',
  '$device_id',
  '$session_id',
  '$window_id',
  '$insert_id',
  '$time',
  '$pageview_id',
  '$lib',
  '$lib_version',
  '$lib_custom_api_host',
  '$lib_rate_limit_remaining_tokens',
  '$sdk_dist_channel',
  '$config_defaults',
  // Browser and device type, coarse.
  '$os',
  '$os_version',
  '$browser',
  '$browser_version',
  '$browser_type',
  '$browser_language',
  '$browser_language_prefix',
  '$device_type',
  '$raw_user_agent',
  '$timezone',
  '$timezone_offset',
  '$screen_height',
  '$screen_width',
  '$viewport_height',
  '$viewport_width',
  // The page, cleaned.
  '$current_url',
  '$host',
  '$pathname',
  'title',
]);

/** Extra properties for $pageleave: how long and how far the page was read. */
export const PAGELEAVE_PROPS = new Set([
  '$prev_pageview_id',
  '$prev_pageview_pathname',
  '$prev_pageview_duration',
  '$prev_pageview_last_scroll',
  '$prev_pageview_last_scroll_percentage',
  '$prev_pageview_max_scroll',
  '$prev_pageview_max_scroll_percentage',
  '$prev_pageview_last_content',
  '$prev_pageview_last_content_percentage',
  '$prev_pageview_max_content',
  '$prev_pageview_max_content_percentage',
]);

export function isEventName(name: string): name is EventName {
  return Object.hasOwn(EVENTS, name);
}

interface Captured {
  event: string;
  properties?: Record<string, unknown>;
  $set?: unknown;
  $set_once?: unknown;
}

/**
 * Runs on every event before it leaves the page: drops events outside the
 * allow list, deletes every property not on BASE_PROPS or the event's own
 * list, keeps a named event's property only at one of its fixed values,
 * strips query strings and hashes from URL properties, and drops person
 * properties.
 */
export function scrubEvent<T extends Captured>(event: T | null): T | null {
  if (!event) return null;
  const name = event.event;
  const builtIn = name === '$pageview' || name === '$pageleave';
  if (!builtIn && !isEventName(name)) return null;
  const named = builtIn ? null : (EVENTS[name as EventName] as Record<string, readonly string[]>);
  const props: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(event.properties ?? {})) {
    if (BASE_PROPS.has(k) || (name === '$pageleave' && PAGELEAVE_PROPS.has(k))) {
      props[k] = URL_PROPS.has(k) ? cleanUrl(v) : v;
    } else if (named && Object.hasOwn(named, k) && typeof v === 'string' && named[k].includes(v)) {
      props[k] = v;
    }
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
