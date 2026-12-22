import type { Page } from '@playwright/test';
import { naming } from './naming.ts';
import { signIn } from './signin.ts';
import { expect, inOwnApp, test } from './test.ts';

// What "Back" and a reload show of a new token and after signing out (GRD-AC28). A browser may keep whole pages for
// "Back", scripts running, and the one of the tests keeps none unless it is told to. So these run in both:
// back.spec.ts and back-kept.spec.ts.

const aToken = /fwd_[\w-]{16,}/;
const main = (page: Page) => page.getByRole('main');

/** Asks the page something, and again when it was just moving on to another one: a page may load itself anew on "Back". */
async function ask<T>(question: () => Promise<T>): Promise<T> {
  let answer: { is: T } | undefined;
  await expect(async () => {
    answer = { is: await question() };
  }).toPass();
  return answer!.is;
}

/** Everything the page has in it, seen or not. */
const all = (page: Page) =>
  ask(() => page.evaluate(() => document.documentElement.outerHTML + [...document.querySelectorAll('input, textarea')].map((el) => (el as HTMLInputElement).value).join('\n')));

/** Makes a token on the page for it or in the side panel, and waits until it is shown. */
async function makeToken(page: Page, from: 'the page' | 'the side panel', name: string): Promise<void> {
  if (from === 'the page') await page.goto('/admin/tokens/new');
  else {
    await page.goto('/admin/tokens');
    await page.getByRole('link', { name: 'New token' }).first().click();
    await expect(page.getByRole('dialog', { name: 'New token' })).toBeVisible();
  }
  await page.getByLabel('Name', { exact: true }).fill(name);
  await page.getByRole('button', { name: 'Make the token' }).click();
  await expect(page.getByText('Token made. Copy it now, it is shown only once.')).toBeVisible();
  await expect(main(page).getByText(aToken)).toBeVisible();
}

/** The page of the tokens is there as it is now: the token is listed once, is not shown, and it says what to do. */
async function expectOver(page: Page, name: string): Promise<void> {
  await expect(main(page).getByRole('heading', { name: 'API tokens' }), 'the page is there, and no question to send the form again').toBeVisible();
  await expect(main(page).getByText(/can(?:'t|not) be shown/i), 'it says that the token is not shown any more').toBeVisible();
  expect(await all(page), 'the token is not in the page').not.toMatch(aToken);
  await expect(main(page).getByRole('button', { name: naming('Revoke ', name) }), 'and it was made once').toHaveCount(1);
}

const signOut = async (page: Page) => {
  await page.getByRole('button', { name: /sign out|log out/i }).click();
  await page.waitForURL('**/admin/login**');
};

/** A page that the browser kept is not loaded again, so nothing says that it is: ask the page itself. */
async function travel(page: Page, to: 'goBack' | 'goForward'): Promise<void> {
  await page[to]({ waitUntil: 'commit' });
  await expect.poll(() => ask(() => page.evaluate(() => document.readyState)), 'the page is there').toBe('complete');
}

/** Writes down of every page whether the browser had kept it whole. */
const watchKept = (page: Page) =>
  page.addInitScript(() => addEventListener('pageshow', (e) => ((window as unknown as { kept: boolean }).kept = e.persisted)));
const wasKept = (page: Page) => page.evaluate(() => (window as unknown as { kept: boolean }).kept);

export function backAndReload(keeps: boolean): void {
  test.describe(keeps ? 'in a browser that keeps pages for "Back"' : 'in a browser that keeps no page', () => {
    test.use(inOwnApp);

    test(`the browser ${keeps ? 'keeps' : 'does not keep'} a page that may be kept`, async ({ page }) => {
      await watchKept(page);
      await page.goto('/success');
      await page.goto('/admin/login');
      await travel(page, 'goBack');
      expect(await wasKept(page)).toBe(keeps);
    });

    for (const from of ['the page', 'the side panel'] as const) {
      test(`GRD-AC28: a token made on ${from} is not there after a reload, or after leaving and "Back"`, async ({ page }) => {
        await signIn(page);
        await makeToken(page, from, 'Script');
        await page.reload();
        await expectOver(page, 'Script');

        await makeToken(page, from, 'Second');
        await page.getByRole('link', { name: 'Forms' }).first().click();
        await expect(main(page).getByRole('heading', { name: 'Forms' })).toBeVisible();
        await travel(page, 'goBack');
        await expectOver(page, 'Second');
        await travel(page, 'goForward');
        await expect(main(page).getByRole('heading', { name: 'Forms' })).toBeVisible();
        await travel(page, 'goBack');
        await expectOver(page, 'Second');
      });

      test(`GRD-AC28: signed out, "Back" shows neither the token made on ${from} nor any page of before`, async ({ page }) => {
        await signIn(page);
        await page.goto('/admin/users');
        await makeToken(page, from, 'Script');
        await signOut(page);
        for (let i = 0; i < 4; i++) {
          await travel(page, 'goBack');
          const has = await all(page);
          expect(has, `${i + 1} times back, on ${page.url()}: a token`).not.toMatch(aToken);
          expect(has, `${i + 1} times back, on ${page.url()}: a private page`).not.toMatch(/Revoke \u2068?Script|Remove |action="\/admin\/logout"/);
        }
      });
    }
  });
}
