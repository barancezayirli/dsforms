import type { Page } from '@playwright/test';
import type { PageEntry } from './pages.ts';
import type { Seeded } from './seed.ts';
import { signIn } from './signin.ts';
import { expect, type Allows } from './test.ts';

/** Opens a page of the list, signed in when it needs that, and fails unless it is that page with its own data. */
export async function open(page: Page, allowStatus: Allows['allowStatus'], entry: PageEntry, d?: Seeded): Promise<void> {
  if (entry.status >= 400) allowStatus(entry.status);
  if (entry.signedIn) await signIn(page);
  const path = typeof entry.path === 'string' ? entry.path : entry.path(d!);
  const answer = await page.goto(path);
  expect(answer?.status(), `status of ${path}`).toBe(entry.status);
  // Not sent on to the sign-in page, which would answer 200 too.
  expect(new URL(page.url()).pathname).toBe(path.split('?')[0]);
  if (entry.shows) {
    const words = entry.shows(d!);
    expect(words, 'what seed made has a name').not.toBe('');
    expect(await page.content(), `${path} shows what seed made`).toContain(words);
  }
}

/** Returns when an answer that was under way before this has been given, and shown if the page shows it. */
export async function afterOneMore(page: Page, path: string): Promise<void> {
  await page.request.get(path); // As long as another answer takes, and more.
  await page.evaluate(() => new Promise((next) => requestAnimationFrame(() => requestAnimationFrame(next))));
}
