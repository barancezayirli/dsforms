import { DatabaseSync } from 'node:sqlite';
import { join } from 'node:path';
import { test as base, type Browser, type BrowserContext, type Page, type Request } from '@playwright/test';
import { fill, type Full } from './full.ts';
import { startApp, type App, type StartOptions } from './app.ts';
import { silentMail } from './mailserver.ts';
import { seed, type Seeded } from './seed.ts';

export { expect } from '@playwright/test';

export interface Apps {
  /**
   * The built program, one per worker, for the tests that only read. One that adds to it fails: it uses `ownApp`.
   * It is filled by `seed` before the first of them, so that none finds more or less in it than another.
   * It alone has a mail server, which never answers, so the email that `seed` sends is on its way in every test.
   */
  app: App;
  /** Another one, a new install. */
  emptyApp: App;
  /** What `seed` made in `app`, once per worker. */
  seeded: Seeded;
  /** One that `fill` has filled, and what is in it. It has no mail server. */
  full: { app: App; d: Full };
}

export interface Own {
  /** A new install for this test alone, which may change it. `test.use(inOwnApp)` opens the pages there. */
  ownApp: App;
  /** Settings of `ownApp`, for `test.use`. */
  ownEnv: StartOptions['env'];
  /** Starts one more of those, with other settings if need be. */
  startOwn(env?: StartOptions['env']): Promise<App>;
}

export interface Allows {
  /**
   * Says that a page this test opens answers with this status, 400 or more. Without it such an answer fails the test,
   * also after a click or a form post. It covers the page's own answer, and that of a piece of a page which app.js asks
   * for (X-Fragment), of a page a script's request is led to, of a page in a frame on it or of what a script sends, never a file on it, and this test alone.
   */
  allowStatus(status: number): void;
  /**
   * Says that something else goes wrong in this test and is meant to: a request without an answer, or a line in the
   * console, as the browser says it.
   */
  allowTrouble(says: RegExp): void;
}

function built(): string {
  const binary = process.env.E2E_BINARY;
  if (!binary) throw new Error('no built program: playwright.config.ts builds it before the run (support/build.ts)');
  return binary;
}

async function run(use: (app: App) => Promise<void>, mail?: StartOptions['mail']): Promise<void> {
  const app = await startApp({ binary: built(), mail });
  await use(app);
  await app.stop();
}

/** What is in each table: how many rows, and all that is written in them. */
type Contents = Record<string, { rows: number; all: string }>;

/**
 * What an app holds, which signing in and reading must not change. So sessions are left out, and the search index's own
 * tables. Of the emails on their way only the number counts: the program itself writes down how each one goes.
 */
function contents(app: App): Contents {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { readOnly: true });
  try {
    const tables = db.prepare("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'sessions' AND name NOT LIKE '%_fts%'").all();
    return Object.fromEntries(tables.map(({ name }) => {
      const all = db.prepare(`SELECT * FROM "${name}"`).all();
      return [name, { rows: all.length, all: name === 'deliveries' ? '' : JSON.stringify(all) }];
    }));
  } finally {
    db.close();
  }
}

/**
 * Keeps every message of an app that tests share as new or as read as it was made. Opening one is reading, which any of
 * them may do, and it would be read for the next test: the program marks it, and the mark is dropped.
 */
function keepUnread(app: App): void {
  const db = new DatabaseSync(join(app.folder, 'app.db'), { timeout: 5_000 });
  try {
    db.exec('CREATE TRIGGER shared_by_tests BEFORE UPDATE OF read ON submissions BEGIN SELECT RAISE(IGNORE); END');
  } finally {
    db.close();
  }
}

/** The apps that a worker's tests share, each with what it should hold. */
type Shared = Map<App, Contents>;

async function share(app: App, shared: Shared, use: (app: App) => Promise<void>): Promise<void> {
  shared.set(app, contents(app));
  await use(app);
  shared.delete(app);
}

/** One thing that went wrong. `answer` is set when it is a page's own answer, which a test may allow. */
interface Wrong {
  says: string;
  answer?: number;
}

/** What a test itself sent, whose answer is not one of something done: the test looks at such an answer, or fails. */
function unseenIn(context: BrowserContext, unseen: Set<string>): void {
  const { request } = context;
  const post = request.post.bind(request);
  request.post = async (url, options) => {
    const answer = await post(url, options);
    const { pathname } = new URL(answer.url());
    // Where it leads, also where that was followed.
    const to = answer.headers()['location'] ?? (answer.url() === new URL(url, answer.url()).href ? '' : answer.url());
    // Whatever takes a form leads on. A page in answer to one is the form again.
    const again = answer.status() === 200 && pathname === new URL(url, answer.url()).pathname && !!answer.headers()['content-type']?.startsWith('text/html');
    if (answer.status() < 400 && !again && !/\/admin\/login(\?|$)/.test(to)) return answer;
    const says = `${answer.url()}: the test sent this, was answered ${answer.status()}${to && ` to ${to}`}, and did not look`;
    unseen.add(says);
    return new Proxy(answer, {
      get(of, name) {
        if (name !== 'then') unseen.delete(says); // which "await" asks for
        const value: unknown = Reflect.get(of, name);
        return typeof value === 'function' ? value.bind(of) : value;
      },
    });
  };
}

interface Watching {
  /** Fails on what went wrong since the last call, leaving out the page's own answers with an allowed status. */
  check(allowed: ReadonlySet<number>, meant?: readonly RegExp[]): void;
  stop(): void;
}

/** Everything wrong with any page of any context made from now on, until `stop`. */
function watch(browser: Browser): Watching {
  const wrong: Wrong[] = [];
  const unseen = new Set<string>();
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
    unseenIn(context, unseen);
    context.on('weberror', (e) => note(`${where(e.page())}: script error: ${e.error().message}`));
    context.on('console', (m) => {
      // Chromium's own line about a file, or about an error page: the two listeners below decide on those.
      if (m.type() !== 'error' || m.text().startsWith('Failed to load resource:')) return;
      note(`${where(m.page())}: console error: ${m.text()}`);
    });
    const answered = new WeakSet<Request>(); // also with a file, or with nothing, after which the page stays
    context.on('response', (res) => {
      const request = res.request();
      answered.add(request);
      if (res.status() < 400) return;
      if (isPageItself(request) || request.headers()['x-fragment'] || request.redirectedFrom()) note(`${request.url()}: the page itself answered ${res.status()}`, res.status());
      else note(`${where(pageOf(request))}: ${request.url()} failed to load: status ${res.status()}`, request.isNavigationRequest() || request.method() === 'POST' ? res.status() : undefined);
    });
    context.on('requestfailed', (request) => {
      const why = request.failure()?.errorText;
      if (why === 'net::ERR_ABORTED' && !(isPageItself(request) && request.method() === 'POST' && !answered.has(request))) return; // Dropped by moving on.
      note(`${where(pageOf(request))}: ${request.url()} failed to load: ${why}`);
    });
  };
  browser.on('context', onContext);
  return {
    check(allowed, meant = []) {
      const found = wrong.splice(0).filter((w) => (w.answer === undefined || !allowed.has(w.answer)) && !meant.some((one) => one.test(w.says)));
      found.push(...[...unseen].map((says) => ({ says })));
      unseen.clear();
      if (found.length) throw new Error(`the page went wrong:\n${found.map((w) => w.says).join('\n')}`);
    },
    stop: () => void browser.off('context', onContext),
  };
}

/**
 * What every spec imports instead of Playwright's own `test`. Every page is watched, without the test asking, also one
 * a `beforeAll` or a worker fixture made: a script error, an error in the console or a file that fails to load fails
 * a test, and the failure names the page and the error or file. So does a page's own answer of 400 or more, unless the
 * test names its status with `allowStatus`. Left out: a request dropped by moving on, but for a form: whoever sends one
 * waits for what comes of it, or it may never have been taken. The same holds for what a test sends without a page
 * (`page.request.post`): an answer that is none of something done fails the test, unless it looks at it.
 *
 * What went wrong before a test counts against that test, the first to end after it.
 *
 * A test that changes what is in an app that others share fails too, whichever way it did. Opening a message is no change
 * there: it stays new.
 *
 * `page.goto('/admin')` goes to `app`.
 */
export const test = base.extend<{ watched: void; unchanged: void; allowed: Set<number>; meant: RegExp[] } & Allows & Own, Apps & { watching: Watching; shared: Shared; appAndSeed: { app: App; d: Seeded } }>({
  shared: [async ({}, use) => use(new Map()), { scope: 'worker' }],
  appAndSeed: [async ({ shared }, use) => {
    const mail = await silentMail();
    try {
      await run(async (app) => {
        const d = await seed(app);
        keepUnread(app);
        await share(app, shared, () => use({ app, d }));
      }, mail);
    } finally {
      await mail.stop();
    }
  }, { scope: 'worker' }],
  app: [async ({ appAndSeed }, use) => use(appAndSeed.app), { scope: 'worker' }],
  emptyApp: [async ({ shared }, use) => run((app) => share(app, shared, use)), { scope: 'worker' }],
  seeded: [async ({ appAndSeed }, use) => use(appAndSeed.d), { scope: 'worker' }],
  full: [async ({ shared, playwright }, use) => run(async (app) => {
    const request = await playwright.request.newContext({ baseURL: app.url });
    await request.post('/admin/login', { form: { username: 'admin', password: 'admin' }, maxRedirects: 0 });
    const d = await fill(app, { request });
    await request.dispose();
    keepUnread(app);
    await share(app, shared, () => use({ app, d }));
  }), { scope: 'worker', timeout: 150_000 }], // So the first test that asks for it keeps its own time.
  startOwn: async ({}, use) => {
    const started: App[] = [];
    await use(async (env) => {
      const app = await startApp({ binary: built(), env });
      started.push(app);
      return app;
    });
    await Promise.all(started.map((app) => app.stop()));
  },
  ownEnv: [undefined, { option: true }],
  ownApp: async ({ startOwn, ownEnv }, use) => use(await startOwn(ownEnv)),
  baseURL: async ({ app }, use) => use(app.url),
  allowed: async ({}, use) => use(new Set<number>()),
  allowStatus: async ({ allowed }, use) => use((status) => void allowed.add(status)),
  meant: async ({}, use) => use([]),
  allowTrouble: async ({ meant }, use) => use((says) => void meant.push(says)),
  watching: [async ({ browser }, use) => {
    const watching = watch(browser);
    await use(watching);
    watching.stop();
    watching.check(new Set()); // What came after the last test: an `afterAll`, a fixture closing.
  }, { scope: 'worker', auto: true }],
  unchanged: [async ({ shared }, use) => {
    await use();
    const changed: string[] = [];
    for (const [app, had] of shared) {
      const has = contents(app);
      shared.set(app, has); // The next test is not blamed for it.
      for (const [table, now] of Object.entries(has)) {
        if (now.rows !== had[table]?.rows) changed.push(`${table}: ${had[table]?.rows} rows, now ${now.rows}`);
        else if (now.all !== had[table].all) changed.push(`${table}: other contents`);
      }
    }
    if (changed.length) throw new Error(`this test changed the app that other tests share, so it needs ownApp:\n${changed.join('\n')}`);
  }, { auto: true }],
  watched: [async ({ watching, allowed, meant }, use) => {
    await use();
    watching.check(allowed, meant);
  }, { auto: true }],
});

/** For `test.use`, in tests that change what is in the app. */
export const inOwnApp = { baseURL: async ({ ownApp }: Own, use: (url: string) => Promise<void>) => use(ownApp.url) };
