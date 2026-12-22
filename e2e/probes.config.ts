import { defineConfig } from '@playwright/test';
import main from './playwright.config.ts';

// The same setup over the small tests in support/probes/, some of which must fail. The specs run them as a command
// and read what it says; `make e2e` never picks them up by itself.
export default defineConfig(main, { testMatch: 'support/probes/*.probe.ts' });
