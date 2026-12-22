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

/** One thing that went wrong. `answer` is set when it is a page's own answer, which a test may allow. */
interface Wrong {
  says: string;
  answer?: number;
}

interface Watching {
  /** Fails on what went wrong since the last call, leaving out the page's own answers with an allowed status. */
  check(allowed: ReadonlySet<number>): void;
  stop(): void;
}

/** Everything wrong with any page of any context made from now on, until `stop`. */
function watch(browser: Browser): Watching {
  const wrong: Wrong[] = [];
  const note = (says: string, answer?: number) => wrong.push({ says, answer });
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
    context.on('weberror', (e) => note(`${where(e.page())}: script error: ${e.error().message}`));
    context.on('console', (m) => {
      // Chromium's own line about a file, or about an error page: the two listeners below decide on those.
      if (m.type() !== 'error' || m.text().startsWith('Failed to load resource:')) return;
      note(`${where(m.page())}: console error: ${m.text()}`);
    });
    context.on('response', (res) => {
      const request = res.request();
      if (res.status() < 400) return;
      if (isPageItself(request)) note(`${request.url()}: the page itself answered ${res.status()}`, res.status());
      else note(`${where(pageOf(request))}: ${request.url()} failed to load: status ${res.status()}`);
    });
    context.on('requestfailed', (request) => {
      const why = request.failure()?.errorText;
      if (why === 'net::ERR_ABORTED') return; // Dropped by moving on.
      note(`${where(pageOf(request))}: ${request.url()} failed to load: ${why}`);
    });
  };
  browser.on('context', onContext);
  return {
    check(allowed) {
      const found = wrong.splice(0).filter((w) => w.answer === undefined || !allowed.has(w.answer));
      if (found.length) throw new Error(`the page went wrong:\n${found.map((w) => w.says).join('\n')}`);
    },
    stop: () => void browser.off('context', onContext),
  };
}

/**
 * What every spec imports instead of Playwright's own `test`. Every page is watched, without the test asking, also one
 * a `beforeAll` or a worker fixture made: a script error, an error in the console or a file that fails to load fails
 * a test, and the failure names the page and the error or file. So does a page's own answer of 400 or more, unless the
 * test names its status with `allowStatus`. Left out: a request dropped by moving on.
 *
 * What went wrong before a test counts against that test, the first to end after it.
 *
 * `page.goto('/admin')` goes to `app`.
 */
export const test = base.extend<{ watched: void; allowed: Set<number> } & Allows, Apps & { watching: Watching }>({
  app: [async ({}, use) => run(use), { scope: 'worker' }],
  emptyApp: [async ({}, use) => run(use), { scope: 'worker' }],
  seeded: [async ({ app }, use) => use(await seed(app)), { scope: 'worker' }],
  baseURL: async ({ app }, use) => use(app.url),
  allowed: async ({}, use) => use(new Set<number>()),
  allowStatus: async ({ allowed }, use) => use((status) => void allowed.add(status)),
  watching: [async ({ browser }, use) => {
    const watching = watch(browser);
    await use(watching);
    watching.stop();
    watching.check(new Set()); // What came after the last test: an `afterAll`, a fixture closing.
  }, { scope: 'worker', auto: true }],
  watched: [async ({ watching, allowed }, use) => {
    await use();
    watching.check(allowed);
  }, { auto: true }],
});
