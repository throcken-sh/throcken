// SPDX-License-Identifier: Apache-2.0

// Browser half of the site analytics (T-164). Loads posthog-js after the page
// has loaded, only when shouldInit says yes, and wires the named events in
// EVENTS to elements marked data-track="<event>:<value>".

import { EVENTS, posthogOptions, resolveKey, scrubEvent, shouldInit, type EventName } from './config';

const loopback = import.meta.env.PUBLIC_ANALYTICS_LOOPBACK === '1';

async function start(): Promise<void> {
  const key = resolveKey(import.meta.env.PUBLIC_POSTHOG_KEY);
  if (!key) return;
  const nav = navigator as Navigator & { globalPrivacyControl?: boolean };
  if (
    !shouldInit({
      hostname: location.hostname,
      globalPrivacyControl: nav.globalPrivacyControl,
      doNotTrack: nav.doNotTrack,
      loopback,
    })
  )
    return;
  const posthog = (await import('posthog-js')).default;
  posthog.init(key, {
    ...posthogOptions(loopback),
    before_send: (event) => scrubEvent(event),
  });

  document.addEventListener('click', (e) => {
    const el = (e.target as Element | null)?.closest?.('[data-track]');
    const spec = el?.getAttribute('data-track');
    if (!spec) return;
    const [name, value] = spec.split(':');
    if (!(name in EVENTS)) return;
    const allowed = EVENTS[name as EventName];
    const [prop] = Object.keys(allowed) as (keyof typeof allowed)[];
    if (!(allowed[prop] as readonly string[]).includes(value)) return;
    // The click navigates away, so send now by beacon rather than wait for the batch.
    posthog.capture(name, { [prop]: value }, { send_instantly: true, transport: 'sendBeacon' });
  });
}

function boot(): void {
  start().catch(() => {
    // A blocked or failed load means no analytics this visit.
  });
}

if (document.readyState === 'complete') boot();
else addEventListener('load', boot, { once: true });
