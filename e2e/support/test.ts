import { test as base } from '@playwright/test';
import type { App } from './app.ts';
import type { Seeded } from './seed.ts';

export { expect } from '@playwright/test';

export interface Apps {
  /** The built program, one per worker, with whatever this worker's tests put in it. */
  app: App;
  /** Another one that no test writes to: a new install. */
  emptyApp: App;
  /** What `seed` made in `app`, once per worker. */
  seeded: Seeded;
}

/**
 * What every spec imports instead of Playwright's own `test`. Any page a test opens is watched, without the test
 * asking: a script error, an error in the console or a file that fails to load fails that test, and the failure
 * names the page and the error or file. Left out: the page's own answer when it is an error page, and a request
 * dropped by moving on.
 *
 * `page.goto('/admin')` goes to `app`.
 */
export const test = base.extend<object, Apps>({
  app: [async ({}, _use) => { throw new Error('todo: app'); }, { scope: 'worker' }],
  emptyApp: [async ({}, _use) => { throw new Error('todo: emptyApp'); }, { scope: 'worker' }],
  seeded: [async ({}, _use) => { throw new Error('todo: seeded'); }, { scope: 'worker' }],
  baseURL: async ({ app }, use) => use(app.url),
});
