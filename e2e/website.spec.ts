import type { Page } from '@playwright/test';
import { paleOnPaper } from './support/drawn.ts';
import { desk, expectNoSidewaysScroll, narrow, phone, pushedSideways, stickOut, tablet, twiceTheLetters } from './support/expect.ts';
import { expect, test } from './support/hosted.ts';

// The website of the hosted service (T61 of phase 6: LCH-AC1, LCH-R1), as somebody goes through it who is not signed in.
// How each page looks at every width, in light and dark, by axe and with the keyboard is in every-service-page.spec.ts;
// what it says, links to and weighs in hosted_website_test.go. The words and the sizes are those of web.home and
// web.selfhost in planning/design/batch-6.

const home = "Your website's forms, taken care of";
const own = 'Hosted, or on your own server';
const bothPages = [['/', home], ['/self-hosting', own]] as const;
/** The links of the header by where each stands: line by line, and from left to right. */
async function linesOfTheHeader(page: Page) {
  const links = await page.getByRole('banner').getByRole('link').evaluateAll((all) => all.map((a) => { const box = a.getBoundingClientRect(); return { says: a.textContent!.trim(), middle: box.top + box.height / 2, left: box.left, right: box.right }; }));
  const lines: (typeof links)[] = [];
  for (const link of links.sort((a, b) => a.middle - b.middle)) {
    const line = lines.at(-1);
    if (line && link.middle - line[0]!.middle < 16) line.push(link);
    else lines.push([link]);
  }
  return lines.map((line) => line.sort((a, b) => a.left - b.left));
}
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
  test(`LCH-AC1: at ${size.width} px the keyboard alone goes through the header as it is seen, and Enter on "Start free" opens signing up`, async ({ page }) => {
    await page.setViewportSize(size);
    await page.goto('/');
    const seen = (await linesOfTheHeader(page)).flat().map((link) => link.says);
    expect(seen).toContain('Start free');
    // Nothing comes before the header, and each of its links once.
    for (const says of seen) {
      await page.keyboard.press('Tab');
      expect(await page.evaluate(() => document.activeElement?.textContent?.trim())).toBe(says);
    }
    await page.goto('/');
    for (const _ of seen.slice(0, seen.indexOf('Start free') + 1)) await page.keyboard.press('Tab');
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL('/signup');
  });
}

test('LCH-R1: looking at the website asks no other site for anything and leaves nothing in the browser', async ({ page, hosted }) => {
  const elsewhere: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).origin !== new URL(hosted.url).origin) elsewhere.push(request.url());
  });
  for (const [path, heading] of bothPages) {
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
  for (const [path, heading] of bothPages) {
    await page.goto(path);
    await isAt(page, heading);
    const header = page.getByRole('banner');
    const [brand, button] = [await header.getByRole('link', { name: 'Formward', exact: true }).boundingBox(), await header.getByRole('link', { name: 'Start free', exact: true }).boundingBox()];
    expect(Math.abs(brand!.x - 168), `${path}: the name begins at ${brand!.x}, and is drawn at 168`).toBeLessThanOrEqual(2);
    expect(Math.abs(button!.x + button!.width - 1272), `${path}: the button ends at ${button!.x + button!.width}, and is drawn to 1272`).toBeLessThanOrEqual(2);
  }
});

const ofTheHeader = ['How it works', 'Prices', 'Host it yourself'];
const waysIn = ['Sign in', 'Start free'];

test('LCH-AC1: from 861 px the header is one line, whose links stand at the right, beside the two ways in', async ({ page }) => {
  for (const [path, heading] of bothPages) {
    for (const width of [desk.width, 1024, 861]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(path);
      await isAt(page, heading);
      const [line, ...more] = await linesOfTheHeader(page);
      const where = `${path} at ${width} px`;
      expect([line!.map((link) => link.says), more.length], where).toEqual([['Formward', ...ofTheHeader, ...waysIn], 0]);
      // As far from each other as the links are drawn; what is left of the line is after the name.
      const apart = line!.slice(2).map((link, i) => Math.round(link.left - line![i + 1]!.right));
      expect(apart.every((far) => far >= 12 && far <= 40), `${where}: the links stand ${apart} px from each other`).toBe(true);
      expect(line![1]!.left - line![0]!.right, `${where}: the room after the name`).toBeGreaterThan(Math.max(...apart));
    }
  }
});

test('LCH-AC1: up to 860 px the name and the two ways in share the first line, and the links stand under them', async ({ page }) => {
  for (const [path, heading] of bothPages) {
    for (const width of [860, tablet.width, 640, phone.width]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(path);
      await isAt(page, heading);
      expect((await linesOfTheHeader(page)).map((line) => line.map((link) => link.says)), `${path} at ${width} px`).toEqual([['Formward', ...waysIn], ofTheHeader]);
    }
    await page.setViewportSize(narrow);
    const lines = (await linesOfTheHeader(page)).map((line) => line.map((link) => link.says));
    expect(lines.length, `${path} at ${narrow.width} px: ${JSON.stringify(lines)}`).toBeLessThanOrEqual(3);
    expect(lines.flat(), `${path} at ${narrow.width} px`).toEqual(['Formward', ...waysIn, ...ofTheHeader]);
  }
});

test('LCH-AC1: who has a page read to them comes to the links of the header by a name', async ({ page }) => {
  for (const [path, heading] of bothPages) {
    for (const size of [desk, phone]) {
      await page.setViewportSize(size);
      await page.goto(path);
      await isAt(page, heading);
      const named = page.getByRole('banner').getByRole('navigation', { name: /\p{L}/u });
      await expect(named, `${path} at ${size.width} px`).toHaveCount(1);
      for (const link of ofTheHeader) await expect(named.getByRole('link', { name: link, exact: true }), `${path} at ${size.width} px`).toBeVisible();
    }
  }
});

test('LCH-AC1: with letters twice as large nothing runs out of the page or its box at 320 px', async ({ page }) => {
  await page.setViewportSize(narrow);
  for (const [path, heading] of bothPages) {
    await page.goto(path);
    await isAt(page, heading);
    const title = page.getByRole('heading', { level: 1 });
    const size = () => title.evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
    const before = await size();
    await twiceTheLetters(page);
    expect(await size(), path).toBe(before * 2);
    await expectNoSidewaysScroll(page);
    expect(await pushedSideways(page.locator('body')), path).toEqual([]);
    expect(await stickOut(page.locator('body')), path).toEqual([]);
  }
});

for (const colorScheme of ['light', 'dark'] as const) {
  test(`LCH-AC1: printed from a computer that is ${colorScheme}, every word is dark enough on white paper`, async ({ page }) => {
    await page.emulateMedia({ media: 'print', colorScheme, reducedMotion: 'reduce' });
    for (const width of [desk.width, 794, phone.width]) { // the second is a page of A4
      await page.setViewportSize({ width, height: 1123 });
      for (const [path, heading] of bothPages) {
        await page.goto(path);
        await isAt(page, heading);
        const { looked, pale } = await paleOnPaper(page);
        expect(looked, `${path} at ${width} px`).toBeGreaterThan(20);
        expect(pale, `${path} at ${width} px`).toEqual([]);
      }
    }
  });
}

test('LCH-AC1: a phone shows the steps as they are on a phone, so that their words are as large as there', async ({ page }) => {
  const steps = page.getByRole('main').getByRole('img', { name: 'The steps that run after a submit' });
  const shown = async () => {
    await steps.scrollIntoViewIfNeeded();
    await expect.poll(() => steps.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth > 0), 'the picture is there').toBe(true);
    return steps.evaluate((el: HTMLImageElement) => {
      // The source that the browser took, which says how wide the app was when it was taken.
      const from = [...el.parentElement!.querySelectorAll('source')].find((one) => new URL(one.srcset.trim().split(/\s/)[0]!, location.href).href === el.currentSrc) ?? el;
      const box = el.getBoundingClientRect();
      return { file: new URL(el.currentSrc).pathname, taken: Number(from.getAttribute('width')), high: Number(from.getAttribute('height')), natural: el.naturalWidth / el.naturalHeight, wide: box.width };
    });
  };
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    await page.setViewportSize(desk);
    await page.goto('/');
    const onADesk = await shown();
    await page.setViewportSize(phone);
    await page.goto('/');
    const onAPhone = await shown();
    expect(onAPhone.file, colorScheme).not.toBe(onADesk.file);
    expect(onAPhone.taken, `${colorScheme}: taken at the width of a phone`).toBeGreaterThan(300);
    expect(onAPhone.taken, `${colorScheme}: taken at the width of a phone`).toBeLessThanOrEqual(phone.width);
    expect(onAPhone.wide / onAPhone.taken, `${colorScheme}: how large its letters are beside those of the app`).toBeGreaterThanOrEqual(0.9);
    // What the page says of its size is so, or its words are drawn wide or the page moves as it comes.
    expect(Math.abs(onAPhone.taken / onAPhone.high - onAPhone.natural), `${colorScheme}: ${JSON.stringify(onAPhone)}`).toBeLessThan(0.02);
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
