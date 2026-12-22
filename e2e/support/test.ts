import { test as base, type Browser, type BrowserContext, type Page, type Request } from '@playwright/test';
import { startApp, type App } from './app.ts';
import { seed, type Seeded } from './seed.ts';

export { expect } from '@playwright/test';

export interface Apps {
  /** The built program, one per worker, with whatever this worker's tests put in it. */
  app: App;
  /** Another one that no test writes to: a new install. */
  emptyApp: App;
  /** What `seed` made in `app`, once per worker. */
  seeded: Seeded;
}

export interface Allows {
  /**
   * Says that a page this test opens answers with this status, 400 or more. Without it such an answer fails the test,
   * also after a click or a form post. It covers the page's own answer alone, never a file on it, and this test alone.
   */
  allowStatus(status: number): void;
}

async function run(use: (app: App) => Promise<void>): Promise<void> {
  const binary = process.env.E2E_BINARY;
  if (!binary) throw new Error('no built program: playwright.config.ts builds it before the run (support/build.ts)');
  const app = await startApp({ binary });
  await use(app);
  await app.stop();
}

/** Everything wrong with any page of any context, until `stop`. */
function watch(browser: Browser): { wrong: string[]; stop(): void } {
  const wrong: string[] = [];
  const where = (page: Page | null | undefined) => page?.url() || 'a page';
  const pageOf = (request: Request) => {
    try {
      return request.frame().page();
    } catch {
      return null; // A request with no page: a new window's first one, or a worker's.
    }
  };
  /** The page's own document, not one in a frame. */
  const isPageItself = (request: Request) => {
    if (!request.isNavigationRequest()) return false;
    try {
      return request.frame().parentFrame() === null;
    } catch {
      return true;
    }
  };

  const onContext = (context: BrowserContext) => {
    context.on('weberror', (e) => wrong.push(`${where(e.page())}: script error: ${e.error().message}`));
    context.on('console', (m) => {
      // Chromium's own line about a file, or about an error page: the two listeners below decide on those.
      if (m.type() !== 'error' || m.text().startsWith('Failed to load resource:')) return;
      wrong.push(`${where(m.page())}: console error: ${m.text()}`);
    });
    context.on('response', (res) => {
      const request = res.request();
      if (res.status() < 400 || isPageItself(request)) return;
      wrong.push(`${where(pageOf(request))}: ${request.url()} failed to load: status ${res.status()}`);
    });
    context.on('requestfailed', (request) => {
      const why = request.failure()?.errorText;
      if (why === 'net::ERR_ABORTED') return; // Dropped by moving on.
      wrong.push(`${where(pageOf(request))}: ${request.url()} failed to load: ${why}`);
    });
  };
  browser.on('context', onContext);
  return { wrong, stop: () => void browser.off('context', onContext) };
}

/**
 * What every spec imports instead of Playwright's own `test`. Any page a test opens is watched, without the test
 * asking: a script error, an error in the console or a file that fails to load fails that test, and the failure
 * names the page and the error or file. Left out: a request dropped by moving on, and an error page's own
 * answer when the test names its status with `allowStatus`.
 *
 * `page.goto('/admin')` goes to `app`.
 */
export const test = base.extend<{ watched: void } & Allows, Apps>({
  app: [async ({}, use) => run(use), { scope: 'worker' }],
  emptyApp: [async ({}, use) => run(use), { scope: 'worker' }],
  seeded: [async ({ app }, use) => use(await seed(app)), { scope: 'worker' }],
  baseURL: async ({ app }, use) => use(app.url),
  allowStatus: async ({}, use) => use(() => { throw new Error('todo: allowStatus'); }),
  watched: [async ({ browser }, use) => {
    const seen = watch(browser);
    await use();
    seen.stop();
    if (seen.wrong.length) throw new Error(`the page went wrong:\n${seen.wrong.join('\n')}`);
  }, { auto: true }],
});
