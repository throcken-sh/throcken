// SPDX-License-Identifier: Apache-2.0

import { defineConfig, devices } from '@playwright/test';

// The analytics gate (T-164). `npm run test:analytics` builds dist-e2e/ with a
// test key and the loopback flag, then this serves it on 127.0.0.1.
export default defineConfig({
  testDir: 'e2e',
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: 'list',
  use: {
    baseURL: 'http://127.0.0.1:4329',
    ...devices['Desktop Chrome'],
  },
  webServer: {
    command: 'node e2e/serve.mjs',
    url: 'http://127.0.0.1:4329/',
    reuseExistingServer: false,
  },
});
