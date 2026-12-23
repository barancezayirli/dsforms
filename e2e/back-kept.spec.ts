import { backAndReload } from './support/back.ts';
import { test } from './support/test.ts';

// Playwright turns this off in its browser, and people's have it on. The small browser it uses by default never keeps a page.
test.use({ channel: 'chromium', launchOptions: { ignoreDefaultArgs: ['--disable-back-forward-cache'] } });

backAndReload(true);
