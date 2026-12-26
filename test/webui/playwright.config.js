import { defineConfig } from '@playwright/test';

export default defineConfig({
  fullyParallel: true,
  workers: process.env.CI ? 2 : 4,
  retries: process.env.CI ? 1 : 0,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: { browserName: 'chromium', trace: 'on-first-retry' },
  projects: [
    { name: 'scripts-on', grepInvert: /@noscript/ },
    { name: 'scripts-off', grep: /@noscript/, use: { javaScriptEnabled: false } },
  ],
});
