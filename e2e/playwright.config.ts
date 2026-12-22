import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: '.',
  testMatch: '*.spec.ts',
  fullyParallel: true,
  workers: 4,
  globalSetup: './support/build.ts', // The program, built once for this run.
  forbidOnly: true, // A spec that runs alone leaves the rest unrun, on any computer.
  retries: 0, // A test that passes on a second try is a bug, not a pass.
  reporter: 'list',
  use: { browserName: 'chromium' },
});
