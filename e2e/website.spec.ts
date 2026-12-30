import type { Page } from '@playwright/test';
import { desk, narrow, phone } from './support/expect.ts';
import { expect, test } from './support/hosted.ts';

// The website of the hosted service (T61 of phase 6: LCH-AC1, LCH-R1), as somebody goes through it who is not signed in.
// How each page looks at every width, in light and dark, by axe and with the keyboard is in every-service-page.spec.ts;
// what it says, links to and weighs in hosted_website_test.go. The words and the sizes are those of web.home and
// web.selfhost in planning/design/batch-6.

const home = "Your website's forms, taken care of";
const own = 'Hosted, or on your own server';
const isAt = (page: Page, heading: string) => expect(page.getByRole('heading', { level: 1, name: heading, exact: true })).toBeVisible();

test.describe('without a script, on a phone', () => {
  test.use({ javaScriptEnabled: false, viewport: phone });
  test('LCH-AC1: the links lead from the home page to the other page, back and to signing up', async ({ page }) => {
    await page.goto('/');
    await isAt(page, home);
    await page.getByRole('banner').getByRole('link', { name: 'Host it yourself', exact: true }).click();
    await isAt(page, own);
    await page.getByRole('banner').getByRole('link', { name: 'How it works', exact: true }).click();
    await isAt(page, home);
    await page.getByRole('main').getByRole('link', { name: 'Start free', exact: true }).first().click();
    await expect(page).toHaveURL('/signup');
  });
});

for (const size of [desk, phone]) {
  test(`LCH-AC1: at ${size.width} px the keyboard alone comes to "Start free" in a few steps, and Enter opens signing up`, async ({ page }) => {
    await page.setViewportSize(size);
    await page.goto('/');
    const steps: string[] = [];
    // The brand, four links and the button: those of the header, and nothing before them.
    while (steps.at(-1) !== 'Start free' && steps.length < 7) {
      await page.keyboard.press('Tab');
      steps.push(await page.evaluate(() => document.activeElement?.textContent?.trim() ?? ''));
    }
    expect(steps.filter((one) => !['Formward', 'How it works', 'Prices', 'Host it yourself', 'Sign in', 'Start free'].includes(one)), 'before it').toEqual([]);
    expect(steps.at(-1)).toBe('Start free');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL('/signup');
  });
}

test('LCH-R1: looking at the website asks no other site for anything and leaves nothing in the browser', async ({ page, hosted }) => {
  const elsewhere: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).origin !== new URL(hosted.url).origin) elsewhere.push(request.url());
  });
  for (const [path, heading] of [['/', home], ['/self-hosting', own]] as const) {
    await page.goto(path);
    await isAt(page, heading);
    await toTheEnd(page);
    expect(await page.evaluate(() => [localStorage.length, sessionStorage.length]), `kept by ${path}`).toEqual([0, 0]);
  }
  expect(elsewhere).toEqual([]);
  expect(await page.context().cookies()).toEqual([]);
});

/** Scrolls to the last thing of a page, past every picture, so that those that wait are loaded. */
async function toTheEnd(page: Page) {
  for (const picture of await page.getByRole('main').getByRole('img').all()) await picture.scrollIntoViewIfNeeded();
  await page.getByRole('contentinfo').scrollIntoViewIfNeeded();
}

/** Each picture of the app: the file that is shown, whether it is there, and how wide it stands. */
const pictures = (page: Page) =>
  page.locator('main picture img').evaluateAll((all) => (all as HTMLImageElement[]).map((img) => ({ file: new URL(img.currentSrc || 'none:').pathname, done: img.complete && img.naturalWidth > 0, wide: img.getBoundingClientRect().width })));

test('LCH-AC1: the pictures are those of the look and the width, and all of them come', async ({ page }) => {
  const files: Record<string, string[]> = {};
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const size of [desk, phone, narrow]) {
      await page.emulateMedia({ colorScheme });
      await page.setViewportSize(size);
      await page.goto('/');
      await isAt(page, home);
      await toTheEnd(page);
      const where = `${colorScheme}, ${size.width} px`;
      await expect.poll(async () => (await pictures(page)).map((one) => one.done), { message: where, timeout: 10_000 }).toEqual([true, true, true]);
      const now = await pictures(page);
      expect(now.every((one) => one.wide > 200 && one.wide <= size.width), `${where}: as wide as ${now.map((one) => Math.round(one.wide))}`).toBe(true);
      files[where] = now.map((one) => one.file);
    }
  }
  for (const size of [desk, phone, narrow]) {
    const [light, dark] = [files[`light, ${size.width} px`]!, files[`dark, ${size.width} px`]!];
    expect(light.filter((file) => dark.includes(file)), `the same in light and dark at ${size.width} px`).toEqual([]);
  }
  for (const look of ['light', 'dark']) expect(files[`${look}, 390 px`]![0], `${look}: a phone shows the app on a phone`).not.toBe(files[`${look}, 1440 px`]![0]);
});

test('LCH-AC1: at 1440 px the header is as wide as it is drawn, 1104 px in the middle', async ({ page }) => {
  await page.setViewportSize(desk);
  for (const [path, heading] of [['/', home], ['/self-hosting', own]] as const) {
    await page.goto(path);
    await isAt(page, heading);
    const header = page.getByRole('banner');
    const [brand, button] = [await header.getByRole('link', { name: 'Formward', exact: true }).boundingBox(), await header.getByRole('link', { name: 'Start free', exact: true }).boundingBox()];
    expect(Math.abs(brand!.x - 168), `${path}: the name begins at ${brand!.x}, and is drawn at 168`).toBeLessThanOrEqual(2);
    expect(Math.abs(button!.x + button!.width - 1272), `${path}: the button ends at ${button!.x + button!.width}, and is drawn to 1272`).toBeLessThanOrEqual(2);
  }
});

test('LCH-AC1: the header has its links once, in the order they are drawn in: the button last at 1440 px, and beside the name on a phone', async ({ page }) => {
  for (const [size, drawn] of [
    [desk, ['Formward', 'How it works', 'Prices', 'Host it yourself', 'Sign in', 'Start free']],
    [phone, ['Formward', 'Sign in', 'Start free', 'How it works', 'Prices', 'Host it yourself']],
  ] as const) {
    await page.setViewportSize(size);
    await page.goto('/');
    // By where each stands: row by row, and from left to right.
    const links = await page.getByRole('banner').getByRole('link').evaluateAll((all) => all.map((a) => { const box = a.getBoundingClientRect(); return { says: a.textContent!.trim(), middle: box.top + box.height / 2, left: box.left }; }));
    const rows: (typeof links)[] = [];
    for (const link of links.sort((a, b) => a.middle - b.middle)) {
      const row = rows.at(-1);
      if (row && link.middle - row[0]!.middle < 16) row.push(link);
      else rows.push([link]);
    }
    expect(rows.flatMap((row) => row.sort((a, b) => a.left - b.left)).map((link) => link.says), `at ${size.width} px`).toEqual(drawn);
  }
});

test('LCH-R1: signed in, the address of the website leads to the app, and back to the website once signed out', async ({ browserOf, holds, hosted }) => {
  const [organization] = holds.organizations;
  const context = await browserOf(organization!.members[0]!.email);
  const page = await context.newPage();
  await page.goto('/');
  await expect(page).toHaveURL(hosted.at(organization!.name));
  await context.clearCookies();
  await page.goto('/');
  await isAt(page, home);
});
