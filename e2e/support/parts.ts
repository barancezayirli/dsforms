// The parts of the app's own pages that the tests ask for by where they stand, by their labels and their words.
import type { Download, Locator, Page } from '@playwright/test';
import { withoutMarks } from './naming.ts';
import { expect } from './test.ts';

/** The page without its menu. */
export const main = (page: Page) => page.getByRole('main');

/** The entries of its list. */
export const rows = (page: Page) => main(page).locator('tbody tr');

/** The entry that says this, such as somebody's email. */
export const rowOf = (page: Page, words: string) => rows(page).filter({ hasText: words });

/** The menu of the organizations: what opens it, and what is in it. Only the hosted service has one. */
export const switcher = (page: Page): Locator => page.locator('details').filter({ has: page.locator('a[href$="/admin/organizations/new"]') });

/** What stands over a list: how many are picked, and what to do with them. */
export const bar = (page: Page) => main(page).locator('.bar');

/** Who wrote each message of the list, from top to bottom. */
export const senders = (page: Page) => rows(page).locator('.person-name').allInnerTexts();

/** What the page says over what it shows: that something was done, was refused, or waits. */
export const notices = (page: Page) => main(page).locator('.notice');

/** The panel with the message that is open: the drawer beside the inbox. */
export const drawer = (page: Page) => page.locator('#drawer-root');

/** The panel with the held message that is open, beside the quarantine. */
export const heldPanel = (page: Page) => page.locator('#held-panel');

export const button = (page: Page, name: string | RegExp) => main(page).getByRole('button', { name, exact: typeof name === 'string' });
export const field = (page: Page, name: string) => main(page).getByLabel(name, { exact: true });

/** Presses a link that downloads a file, and gives its name and what is in it. */
export async function fileOf(link: Locator): Promise<{ name: string; content: Buffer }> {
  const [file] = await Promise.all([link.page().waitForEvent('download'), link.click()]);
  return { name: file.suggestedFilename(), content: await contentOf(file) };
}

/** All that is in a file that was downloaded. */
export async function contentOf(file: Download): Promise<Buffer> {
  const parts: Buffer[] = [];
  for await (const part of await file.createReadStream()) parts.push(part as Buffer);
  return Buffer.concat(parts);
}

/** Types into fields by their labels, one after another. */
export async function fills(page: Page, values: Record<string, string>) {
  for (const [name, value] of Object.entries(values)) await field(page, name).fill(value);
}

/** Waits for a heading of the page, which is there once. */
export const heading = (page: Page, name: string | RegExp) =>
  expect(main(page).getByRole('heading', { name, exact: typeof name === 'string' }).filter({ visible: true })).toBeVisible();

/** Waits for words on the page, however a name in them is set apart. A pattern is held against each part of the page alone. */
export const says = (page: Page, words: string | RegExp) =>
  typeof words === 'string'
    ? expect.poll(async () => withoutMarks(await main(page).innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words)
    : expect(main(page).getByText(words).filter({ visible: true }).first(), `it says "${words}"`).toBeVisible();

/** What stands beside a word in a list of facts: "Every month", "Card". */
export const beside = (page: Page, word: string) => main(page).locator('.field-key', { hasText: new RegExp(`^\\s*${word}\\s*$`) }).locator('xpath=following-sibling::*[1]').innerText();

/** Goes on by the keyboard alone until what says this, or whose label does, has the focus. A picture alone has a label of its own. */
export async function tabsTo(page: Page, name: string | RegExp) {
  for (let n = 0; n < 60; n++) {
    await page.keyboard.press('Tab');
    const words = await page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? (document.activeElement as HTMLInputElement | null)?.labels?.[0]?.textContent ?? document.activeElement?.textContent ?? '');
    if (typeof name === 'string' ? words.trim() === name : name.test(words.trim())) return;
  }
  throw new Error(`Tab never comes to ${name}`);
}

/** Fails where the page has to be scrolled sideways. */
export const fitsAcross = async (page: Page) =>
  expect(await page.evaluate(() => document.documentElement.scrollWidth), 'nothing is scrolled sideways').toBeLessThanOrEqual(page.viewportSize()!.width);

/** What the whole page says, the box over it too, however its lines are broken. */
export const pageSays = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await page.locator('body').innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);

/** The names of the fields that a form accepts, on the page where they are chosen. */
export const fieldNames = (page: Page) => main(page).getByRole('textbox', { name: 'Field', exact: true });

/** Fails unless these fields come to stand there, in this order. It waits, also while another page is loading. */
export async function standInOrder(page: Page, names: string[]): Promise<void> {
  await expect(fieldNames(page)).toHaveCount(names.length);
  for (const [i, name] of names.entries()) await expect(fieldNames(page).nth(i), `field ${i + 1} of ${names.join(', ')}`).toHaveValue(name);
}

/** The steps in the list of what happens after a submit, from top to bottom. The spam check, which stands first, is none. */
export const steps = (page: Page) => main(page).locator('li.step:not(.start)');
