import { defineConfig } from '@playwright/test';
import main from './playwright.config.ts';

// Takes the pictures of the app that the website shows, from the running program (support/website.pictures.ts). It is no
// test, so `make e2e` never picks it up by itself.
export default defineConfig(main, { testMatch: 'support/website.pictures.ts' });
