import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: '.',
  testMatch: '*.spec.ts',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0, // A test that passes on a second try is a bug, not a pass.
  reporter: 'list',
  use: { browserName: 'chromium' },
});
