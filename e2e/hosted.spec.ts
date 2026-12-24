import type { BrowserContext, Page } from '@playwright/test';
import { expect, test } from './support/hosted.ts';
import { main, rows, switcher } from './support/parts.ts';

// One person in two organizations, in one browser with a tab for each (design §3, "The way in"). The organization is in
// the address and is remembered nowhere, so what a page does it does in its own.

const mia = 'mia@example.com';
/** Waits until an old link leads to this address: which organization was used last is written a moment after its page. Before
 *  that it leads to either of the two, so it is asked after each page. */
const usedLast = (browser: BrowserContext, address: string) =>
  expect.poll(async () => (await browser.request.get('/admin', { maxRedirects: 0 })).headers().location, 'the organization used last').toBe(address);
const notices = (page: Page) => main(page).locator('.notice').allInnerTexts();

test('ORG-AC10: "Empty quarantine" in one tab leaves the other organization alone', async ({ browserOf, hosted }) => {
  const browser = await browserOf(mia);
  const [acme, box] = [await browser.newPage(), await browser.newPage()];
  await acme.goto(hosted.at('Acme', '/admin/quarantine'));
  await usedLast(browser, hosted.at('Acme'));
  await box.goto(hosted.at('Boxworks', '/admin/quarantine'));
  await usedLast(browser, hosted.at('Boxworks'));
  await expect(rows(acme)).toHaveCount(2);

  await main(acme).getByRole('button', { name: 'Empty quarantine' }).click();
  await acme.getByRole('dialog').getByRole('button', { name: 'Empty quarantine' }).click();
  await expect.poll(() => notices(acme), 'what the first tab says').toContainEqual(expect.stringMatching(/2 submissions deleted/));
  expect(new URL(acme.url()).pathname).toBe(hosted.at('Acme', '/admin/quarantine'));
  await expect(rows(acme)).toHaveCount(0);

  await box.reload();
  await expect(rows(box)).toHaveCount(2);
  expect(await notices(box), 'what the other tab says').toEqual([]);
});

test('ORG-AC10: a form that was opened before the other tab is saved in its own organization', async ({ browserOf, hosted }) => {
  const browser = await browserOf(mia);
  const [acme, box] = [await browser.newPage(), await browser.newPage()];
  await acme.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
  await usedLast(browser, hosted.at('Acme'));
  await box.goto(hosted.at('Boxworks', '/admin/forms/box-form'));
  await usedLast(browser, hosted.at('Boxworks'));

  await main(acme).getByLabel('Name', { exact: true }).fill('Renamed in the first tab');
  await main(acme).getByRole('button', { name: 'Save changes' }).click();
  await expect.poll(() => notices(acme), 'what the first tab says').toContainEqual(expect.stringMatching(/saved/i));

  await acme.goto(hosted.at('Acme', '/admin/forms'));
  await expect(main(acme)).toContainText('Renamed in the first tab');
  await box.goto(hosted.at('Boxworks', '/admin/forms'));
  await expect(main(box)).toContainText('Boxworks quotes');
  await expect(main(box)).not.toContainText('Renamed');
});

test('ORG-AC10: each tab reads the messages of its own, beside the list and through the menu', async ({ browserOf, hosted }) => {
  const browser = await browserOf(mia);
  const tabs = await Promise.all(['Acme', 'Boxworks'].map(async (name) => {
    const page = await browser.newPage();
    await page.goto(hosted.at(name));
    return { page, name, other: name === 'Acme' ? 'Boxworks' : 'Acme' };
  }));
  // By turns, so that each tab goes on after the other was used.
  for (const { page, name } of tabs) {
    await page.getByRole('navigation').getByRole('link', { name: 'Forms' }).click();
    await expect(page).toHaveURL(new RegExp(`${hosted.at(name, '/admin/forms')}$`));
  }
  for (const { page, name } of tabs) {
    await main(page).getByRole('link', { name: `${name} quotes` }).first().click();
    await expect(rows(page)).toHaveCount(2);
  }
  for (const { page, name, other } of tabs) {
    await rows(page).filter({ hasText: `First of ${name}` }).getByRole('link').first().click();
    await expect(page.locator('#drawer-root, main').filter({ hasText: `First of ${name}` }).first()).toBeVisible();
    // The menu of the organizations names the other, and nothing else does.
    expect(await switcher(page).allInnerTexts()).toEqual([expect.stringContaining(name)]);
    await switcher(page).evaluate((menu) => menu.remove());
    await expect(page.locator('body')).not.toContainText(other);
  }
});

test('ORG-AC9: another organization is a page that is not there, and an old link leads to the one used last', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(404);
  const page = await (await browserOf('ada@example.com')).newPage();
  await page.goto('/admin/forms');
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/forms')}$`));
  await page.goto(hosted.at('Boxworks', '/admin/forms'));
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  await expect(page.locator('body')).not.toContainText('Boxworks');
  // Its way back leads to where they belong.
  await page.getByRole('link').first().click();
  await expect(page).toHaveURL(new RegExp(hosted.at('Acme')));
});
