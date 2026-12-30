import type { Page } from '@playwright/test';
import { paleOnPaper } from './support/drawn.ts';
import { desk, expectNoSidewaysScroll, narrow, phone, pushedSideways, stickOut, tablet, twiceTheLetters } from './support/expect.ts';
import { expect, test } from './support/hosted.ts';
import { keptMail } from './support/mailserver.ts';
import { button, fills, heading } from './support/parts.ts';
import { acceptsTheTerms, chosen, linkTo } from './support/people.ts';
import { sold } from './support/stripe.ts';

// The website of the hosted service (T61 of phase 6: LCH-AC1, LCH-R1), as somebody goes through it who is not signed in.
// How each page looks at every width, in light and dark, by axe and with the keyboard is in every-service-page.spec.ts;
// what it says, links to and weighs in hosted_website_test.go. The words and the sizes are those of web.home,
// web.selfhost and web.pricing in planning/design/batch-6. What the plans are is in hosted_prices_test.go.

const home = "Your website's forms, taken care of";
const own = 'Hosted, or on your own server';
const prices = 'Free to start, free to host yourself';
const everyPage = [['/', home], ['/self-hosting', own], ['/pricing', prices]] as const;

test.use({ sells: sold }); // so that the page of the prices has some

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
  for (const [path, heading] of everyPage) {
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
  for (const [path, heading] of everyPage) {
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
  for (const [path, heading] of everyPage) {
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
  for (const [path, heading] of everyPage) {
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
  for (const [path, heading] of everyPage) {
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
  for (const [path, heading] of everyPage) {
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
      for (const [path, heading] of everyPage) {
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

/** The cards of the plans, and the one of one's own server after them, each where it stands and where its button ends. */
const cards = (page: Page) =>
  page.getByRole('main').evaluate((main) => {
    const plans = [...main.querySelectorAll<HTMLElement>('[data-plan]')];
    const own = plans.at(-1)?.nextElementSibling;
    return [...plans, ...(own ? [own] : [])].map((card) => {
      const [box, link] = [card.getBoundingClientRect(), [...card.querySelectorAll('a')].at(-1)?.getBoundingClientRect()];
      const [left, right, top] = [box.left, box.right, box.top].map(Math.round) as [number, number, number];
      return { says: card.querySelector('h2')?.textContent?.trim(), left, right, top, high: Math.round(box.height), button: Math.round(link?.bottom ?? 0), buttonHigh: Math.round(link?.height ?? 0) };
    });
  });

test('LCH-AC1: at 1440 px the plans and your own server stand side by side as drawn, with their buttons on one line', async ({ page }) => {
  await page.setViewportSize(desk);
  await page.goto('/pricing');
  await isAt(page, prices);
  const all = await cards(page);
  expect(all.map((card) => card.says)).toEqual(['Start', 'Middle', 'Large', 'Your own server']);
  // Drawn: four of 264 px from 168 to 1272, 16 px from each other.
  const near = (is: number, drawn: number) => Math.abs(is - drawn) <= 2;
  expect(all.filter((card, n) => !near(card.left, 168 + n * 280) || !near(card.right, 432 + n * 280)), 'a card that stands elsewhere').toEqual([]);
  for (const what of ['top', 'high', 'button'] as const) expect(new Set(all.map((card) => card[what])).size, `${what} of the cards: ${all.map((card) => card[what])}`).toBe(1);
  // The questions are right of their heading.
  const asks = (await page.getByRole('heading', { level: 2, name: 'Questions people ask' }).boundingBox())!;
  const first = (await page.getByText('What if I get more messages than my plan has?').boundingBox())!;
  expect(first.x, 'the first question is beside the heading').toBeGreaterThan(asks.x + asks.width);
  expect(Math.abs(first.y - asks.y), 'and begins with it').toBeLessThan(60);
});

test('LCH-AC1: on a phone the plans stand one under the other, each as wide as the page, with a button for a finger', async ({ page }) => {
  for (const size of [phone, narrow]) {
    await page.setViewportSize(size);
    await page.goto('/pricing');
    await isAt(page, prices);
    const all = await cards(page);
    expect(all.map((card) => card.says)).toEqual(['Start', 'Middle', 'Large', 'Your own server']);
    expect(all.filter((card) => card.left > 24 || card.right < size.width - 24), `${size.width} px: a card that is not as wide as the page`).toEqual([]);
    expect(all.slice(1).filter((card, n) => card.top < all[n]!.top + all[n]!.high), `${size.width} px: a card beside the one before it`).toEqual([]);
    expect(all.filter((card) => card.buttonHigh < 44), `${size.width} px: a button too low for a finger`).toEqual([]);
  }
});

test.describe('without a script, on a phone, with an email', () => {
  test.use({ javaScriptEnabled: false, viewport: phone });
  const mailTest = test.extend<{ mail: Awaited<ReturnType<typeof keptMail>> }>({
    mail: async ({}, use) => {
      const mail = await keptMail();
      await use(mail);
      await mail.stop();
    },
    hostedOptions: async ({ mail }, use) => use({ mail }),
  });
  mailTest('LCH-R2: from the prices, "Choose this" goes by signing up, the email and a name to paying for that plan, and buys nothing', async ({ page, hosted, mail, stripe }) => {
    const newOne = 'new@example.com';
    await page.goto('/');
    await page.getByRole('banner').getByRole('link', { name: 'Prices', exact: true }).click();
    await isAt(page, prices);
    await page.locator('[data-plan]').filter({ has: page.getByRole('heading', { name: 'Middle', exact: true }) }).getByRole('link', { name: 'Choose this' }).click();
    await heading(page, 'Create your account');
    await fills(page, { Email: newOne, Password: chosen });
    await acceptsTheTerms(page);
    await button(page, 'Create account').click();
    await heading(page, 'Check your email');
    await page.goto(await linkTo(mail, hosted, newOne));
    await button(page, 'Confirm').click();
    await page.goto('/admin');
    await fills(page, { Name: 'New one' });
    await button(page, 'Create organization').click();
    await expect(page).toHaveURL((url) => url.pathname.endsWith(`/admin/plan/choose/${stripe.product('Middle')}`));
    await expect(button(page, 'Go on to payment')).toBeVisible();
    expect((await stripe.asked()).filter((one) => /POST .*(checkout|subscriptions)/.test(one))).toEqual([]);
  });
});

/** The row that the plans fill, from edge to edge, by the drawing: 28 px from the window, and at most 1104 px in the middle. */
const across = (width: number) => ({ from: Math.max(28, (width - 1104) / 2), to: Math.min(width - 28, (width + 1104) / 2) });

test('LCH-AC1: on a tablet the plans and your own server stand two by two', async ({ page }) => {
  await page.setViewportSize(tablet);
  await page.goto('/pricing');
  await isAt(page, prices);
  const all = await cards(page);
  expect(all.length).toBe(4);
  const [a, b, c, d] = all as [(typeof all)[0], (typeof all)[0], (typeof all)[0], (typeof all)[0]];
  expect([a.top === b.top, c.top === d.top, c.top >= a.top + a.high, a.left === c.left, b.left === d.left, b.left >= a.right], JSON.stringify(all)).toEqual([true, true, true, true, true, true]);
});

for (const [many, sells] of [['one plan', { Start: sold.Start }], ['two plans', { Start: sold.Start, Middle: sold.Middle }]] as const) {
  test.describe(`with ${many}`, () => {
    test.use({ sells });
    test('LCH-AC1: the cards fill the row, all as wide', async ({ page }) => {
      for (const width of [1024, desk.width]) {
        await page.setViewportSize({ width, height: 900 });
        await page.goto('/pricing');
        await isAt(page, prices);
        const all = await cards(page);
        const where = `${width} px: ${JSON.stringify(all.map((card) => [card.left, card.right, card.top]))}`;
        expect(all.length, where).toBe(Object.keys(sells).length + 1);
        expect(new Set(all.map((card) => card.top)).size, where).toBe(1);
        expect(Math.abs(all[0]!.left - across(width).from), where).toBeLessThanOrEqual(2);
        expect(Math.abs(all.at(-1)!.right - across(width).to), where).toBeLessThanOrEqual(2);
        const wide = all.map((card) => card.right - card.left);
        expect(Math.max(...wide) - Math.min(...wide), where).toBeLessThanOrEqual(2);
      }
    });
  });
}

for (const colorScheme of ['light', 'dark'] as const) {
  test(`LCH-AC1: ${colorScheme}, a price and what a plan has are as large and as dark as drawn`, async ({ page }) => {
    await page.emulateMedia({ colorScheme });
    for (const size of [desk, phone]) {
      await page.setViewportSize(size);
      await page.goto('/pricing');
      await isAt(page, prices);
      const { ink, sums, lines } = await page.getByRole('main').evaluate((main) => {
        const probe = main.appendChild(document.createElement('i'));
        probe.style.color = 'var(--ink)';
        const ink = getComputedStyle(probe).color;
        probe.remove();
        const each = (what: string) => [...main.querySelectorAll(what)].map((el) => getComputedStyle(el));
        return {
          ink,
          sums: each('.price').map((s) => `${s.fontSize} ${s.fontWeight} ${s.letterSpacing} ${s.color}`),
          lines: each('.plan-has li').map((s) => s.fontSize),
        };
      });
      expect(sums, `${size.width} px`).toEqual(Array(4).fill(`30px 600 -1.2px ${ink}`));
      expect([...new Set(lines)], `${size.width} px`).toEqual(['14.5px']);
    }
  });
}
