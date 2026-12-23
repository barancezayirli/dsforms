import type { Locator, Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { inFront, tooPale } from './support/drawn.ts';
import { brokenWords, crowdedHeads, cutNames, expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, headApart, narrow, phone, pushedSideways, stickOut, tablet, wide } from './support/expect.ts';
import { everywhere, type Full } from './support/full.ts';
import { byKeyboard } from './support/keyboard.ts';
import { menuButton } from './support/menu.ts';
import { open, openState } from './support/open.ts';
import { everything, pages, type At, type State } from './support/pages.ts';
import { themeOf } from './support/read.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// Every page in every state, at every width, in light and dark (T16). Each is opened once and looked at in all of these
// ways, so that a new page or state in support/pages.ts is held to all of it. What a page says and does is elsewhere.

/** The look the owner chose, 2026-12-21 (planning/design/formward.css): the page, its words and its main button. */
const chosen = {
  light: { page: 'rgb(242, 244, 244)', words: 'rgb(16, 42, 59)', button: 'rgb(18, 55, 79)' },
  dark: { page: 'rgb(11, 23, 31)', words: 'rgb(232, 241, 246)', button: 'rgb(140, 205, 246)' },
};

/** The same of the open page. A page without a main button that can be pressed is given the one it should have. */
const drawn = (page: Page, button: string) =>
  page.evaluate((button) => {
    const main = [...document.querySelectorAll('.btn-primary')].find((b) => b.checkVisibility() && !b.matches(':disabled, :hover'));
    const body = getComputedStyle(document.body);
    return { page: body.backgroundColor, words: body.color, button: main ? getComputedStyle(main).backgroundColor : button };
  }, button);

/** What of a part of the page can be pressed or filled in, and stands outside the window or is cut off by a box around it. */
const offTheSide = (page: Page, part: string) =>
  page.locator(part).first().evaluate((el) =>
    [...el.querySelectorAll<HTMLElement>('a[href], button, select, textarea, input, label:has(input)')]
      .filter((c) => c.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && !c.closest('.code'))
      .flatMap((c) => {
        const box = c.getBoundingClientRect();
        let [from, to] = [0, document.documentElement.clientWidth];
        for (let p = c.parentElement; p; p = p.parentElement) {
          if (getComputedStyle(p).overflowX === 'visible') continue;
          const cut = p.getBoundingClientRect();
          [from, to] = [Math.max(from, cut.left), Math.min(to, cut.right)];
        }
        return box.left < from - 1 || box.right > to + 1 ? [`"${(c.getAttribute('aria-label') || c.textContent || c.getAttribute('name') || '').trim().slice(0, 60)}" from ${Math.round(box.left)} to ${Math.round(box.right)}, seen from ${Math.round(from)} to ${Math.round(to)}`] : [];
      }));

/** Lists that are still a table on a phone. */
const tables = (page: Page, part: string) =>
  page.locator(part).first().evaluate((el) =>
    [...el.querySelectorAll('table')].filter((t) => t.checkVisibility() && (t.tHead?.checkVisibility() || [...t.tBodies[0]!.rows].some((r) => getComputedStyle(r).display === 'table-row'))).map((t) => t.className));

/** Looks at an open state in every way, and says all that is wrong with it, each with the width and the look. */
async function look(at: At, state: State): Promise<string[]> {
  const { page } = at;
  const wrong: string[] = [];
  let opened = false;
  for (const { width } of [wide, tablet, phone, narrow]) {
    if (state.widths && !state.widths.includes(width)) continue;
    // High, so that all that is looked at stands in the window at once.
    await page.setViewportSize({ width, height: 1600 });
    if (!opened || state.again) await openState(at, state);
    opened = true;
    const part = state.frame ? 'body' : await inFront(page);
    const note = (what: string, found: string[]) => wrong.push(...found.map((one) => `${width} px, ${what}: ${one}`));
    const holds = async (what: string, check: Promise<void>) => check.catch((e: Error) => note(what, [e.message]));

    await holds('GRD-AC31, wider than the window', expectNoSidewaysScroll(page));
    note('GRD-R12, the buttons of the head are apart', await headApart(page));
    note('GRD-AC31, cut or scrolled by itself', await pushedSideways(page.locator(part)));
    if (width <= phone.width) {
      note('GRD-AC31, words out of their place', await stickOut(page.locator(part)));
      note('GRD-AC32, a word broken inside', await brokenWords(page.locator(part)));
      note('GRD-AC32, still a table', await tables(page, part));
      note('GRD-AC32, out of sight', await offTheSide(page, part));
    }
    if (width === phone.width) await holds('GRD-AC32, too small for a finger', expectFitForAFinger(page.locator(part), { more: ['select'], atLeast: 0 }));
    if (width !== wide.width && width !== phone.width) continue;
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      const [now, want] = [await drawn(page, chosen[colorScheme].button), chosen[colorScheme]];
      if (JSON.stringify(now) !== JSON.stringify(want)) note(`${colorScheme}, GRD-D1, not the chosen look`, [JSON.stringify(now)]);
      if (part === 'main') note(`${colorScheme}, GRD-D1`, [await themeOf(page)].filter((theme) => theme !== colorScheme));
      note(`${colorScheme}, GRD-AC33, too pale`, await tooPale(page, part));
    }
    await holds('GRD-R12, not accessible', expectAccessible(page, { contrast: false }));
  }
  // Last, since it moves the focus. In a low window, so that the page has to follow it, down and up.
  for (const size of [{ ...wide, height: 600 }, phone]) {
    if (state.widths && !state.widths.includes(size.width)) continue;
    await page.setViewportSize(size);
    if (state.again) await openState(at, state);
    wrong.push(...(await byKeyboard(page, state.frame ? 'body' : await inFront(page))).map((one) => `${size.width} px, GRD-R12, with the keyboard: ${one}`));
  }
  return wrong;
}

/** The app each state is for, as `baseURL` gives it, and what is in that app. */
const apps: Record<State['data'], { is: string; use: Parameters<typeof test.use>[0] }> = {
  empty: { is: 'a new install', use: { baseURL: async ({ emptyApp }, use) => use(emptyApp.url) } },
  seeded: { is: 'an app in use', use: {} },
  full: { is: 'a busy app', use: { baseURL: async ({ full }, use) => use(full.app.url) } },
  own: { is: 'an app of its own', use: inOwnApp },
  new: { is: 'a new app of its own', use: inOwnApp },
};

for (const [data, { is, use }] of Object.entries(apps)) {
  for (const state of everything.filter((s) => s.data === data)) {
    test.describe(`T2-AC3, GRD-AC31, GRD-AC32, GRD-AC33, GRD-D1: ${is}`, () => {
      test.use({ ...use, ownEnv: state.env });
      const looks = (app: App | undefined, d: unknown, page: Page, allowStatus: At['allowStatus']) => look({ page, app: app!, d: d as Full, allowStatus }, state);
      // Each asks only for the app it needs, since asking starts it.
      if (data === 'full') test(state.name, async ({ page, full, allowStatus }) => expect(await looks(full.app, full.d, page, allowStatus)).toEqual([]));
      else if (data === 'own') test(state.name, async ({ page, ownApp, allowStatus }) => expect(await looks(ownApp, await seed(ownApp), page, allowStatus)).toEqual([]));
      else if (data === 'new') test(state.name, async ({ page, ownApp, allowStatus }) => expect(await looks(ownApp, {}, page, allowStatus)).toEqual([]));
      else if (data === 'seeded') test(state.name, async ({ page, app, seeded, allowStatus }) => expect(await looks(app, seeded, page, allowStatus)).toEqual([]));
      else test(state.name, async ({ page, allowStatus }) => expect(await looks(undefined, {}, page, allowStatus)).toEqual([]));
    });
  }
}

const main = (page: Page) => page.getByRole('main');
/** Where something is, whole. */
const boxOf = async (what: Locator) => (await what.boundingBox())!;

/** How wide the main column is. */
const column = (page: Page) => page.locator('.main').evaluate((el) => el.getBoundingClientRect().width);

/** Chooses the menu by hand, so that it keeps its width at every width of the window; says that width. */
async function chooseMenu(page: Page, menu: 'narrow' | 'wide'): Promise<number> {
  const beside = async () => page.viewportSize()!.width - (await column(page));
  let isNarrow = (await beside()) < 150;
  do {
    await menuButton(page).click();
    isNarrow = !isNarrow;
    await expect.poll(async () => (await beside()) < 150, { message: 'the menu is narrow' }).toBe(isNarrow);
  } while (isNarrow !== (menu === 'narrow'));
  return beside();
}

/** Each list, a row of it, and what of the row stands under what. */
const lists: Record<string, [path: (d: Full) => string, row: string, ...parts: string[]]> = {
  'an inbox': [(d) => `/admin/forms/${d.busy.id}?size=100`, '.list-inbox tbody tr', '.person-name', '.person-email', '.cell-preview', '.cell-signals'],
  'the quarantine': [() => '/admin/quarantine?size=100', '.list-held tbody tr', '.person-name', '.person-email', '.cell-signals', '.cell-form'],
  'the forms': [() => '/admin/forms', '.card-form', '.card-name', '.card-name + .muted', '.card-nums', '.card-actions'],
  'the forms on Overview': [() => '/admin', '.row-lists tbody tr', 'td:first-child', '[data-label="Received"]', '[data-label="Held"]', '[data-label="Unread"]', '[data-label="Read rate"]'],
  'the newest messages': [() => '/admin', '.recent-row', '.recent-top', '.recent-line'],
  'the block rules': [() => '/admin/rules', '.list tbody tr', '.rule-value', 'td .tag', '[data-label="Blocked"]', '[data-label="Added"]'],
  'the allowed addresses': [() => '/admin/rules', '.rule-allowed', '.rule-value', '.rule-value + .dim'],
  'the signups': [(d) => `/admin/waitlists/${d.crowd.id}`, '.list tbody tr', '.person-name', '.person-email', '[data-label="Position"]', '[data-label="Joined"]'],
  'the waitlists': [() => '/admin/waitlists', '.card-form', '.card-name', '.card-name + .muted', '.card-nums', '.card-actions'],
  'the users': [() => '/admin/users', '.list tbody tr', '.person-name', '.person-email', '[data-label="Added"]'],
  'the access tokens': [() => '/admin/tokens', '.card:has(h2:text-is("Tokens")) tbody tr', '.person-name', '[data-label="May"]', '[data-label="Forms"]', '[data-label="Last used"]', '[data-label="Until"]'],
  'the connected apps': [() => '/admin/tokens', '.card:has(h2:text-is("Connected apps")) tbody tr', '.person-name', '.list-under', '[data-label="May"]', '[data-label="Forms"]', '[data-label="Connected"]', '[data-label="Last used"]'],
  'the emails sent before': [(d) => `/admin/waitlists/${d.crowd.id}/broadcast`, '.recent-row', '.person-name', '.step-how'],
  'the people an email did not reach': [(d) => `/admin/waitlists/${d.crowd.id}/broadcasts/${d.sent.failed}`, '.list tbody tr', 'td:first-child', '[data-label="Why"]'],
  'what a search found': [() => `/admin/search?q=${everywhere}`, '.recent-row', '.recent-top', '.recent-line'],
};

/** What of the entries of a list does not stand under what comes before it, or leaves its entry. */
const notInOrder = (rows: Locator, parts: string[]) =>
  rows.evaluateAll((all, parts) => all.flatMap((entry) => {
    const at = `"${entry.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40)}"`;
    const boxes = parts.map((part) => ({ part, el: entry.querySelector(part) })).filter(({ part, el }) => el || part === '.person-email').filter(({ el }) => !el || el.checkVisibility())
      .map(({ part, el }) => {
        // What is written there: a name has room around it for a finger, over its neighbours.
        const range = document.createRange();
        if (el) range.selectNodeContents(el);
        const [own, words] = [el?.getBoundingClientRect(), range.getBoundingClientRect()];
        return { part, box: own && { left: own.left, right: own.right, top: Math.max(own.top, words.top), bottom: Math.min(own.bottom, words.bottom) } };
      }).filter((p) => p.box);
    const missing = parts.length - boxes.length > 1 ? [`${at}: only ${boxes.map((b) => b.part)}`] : [];
    const under = boxes.slice(1).flatMap(({ part, box }, i) => (box!.top >= boxes[i]!.box!.bottom - 1 ? [] : [`${at}: ${part} at ${Math.round(box!.top)} is not under ${boxes[i]!.part}, which ends at ${Math.round(boxes[i]!.box!.bottom)}`]));
    const { left, right } = entry.getBoundingClientRect();
    const beside = boxes.filter(({ box }) => box!.left < left - 1 || box!.right > right + 1).map(({ part }) => `${at}: ${part} leaves the entry`);
    return [...missing, ...under, ...beside, ...(left < 0 || right > innerWidth ? [`${at}: from ${left} to ${right} of ${innerWidth}`] : [])];
  }), parts);

test.describe('in a busy app, on a phone', () => {
  test.use({ ...apps.full.use, viewport: phone });

  for (const [name, [path, row, ...parts]] of Object.entries(lists)) {
    test(`GRD-AC32: ${name}: each entry reads from top to bottom, and nothing of it is cut off at the side`, async ({ page, full }) => {
      await signIn(page);
      await page.goto(path(full.d));
      const rows = main(page).locator(row);
      expect(await rows.count(), 'entries').toBeGreaterThan(0);
      for (const part of parts) expect(await rows.locator(part).filter({ visible: true }).count(), `${part} is in an entry`).toBeGreaterThan(0);
      expect(await notInOrder(rows, parts)).toEqual([]);
    });

    test(`GRD-AC32, GRD-R12: ${name}: at 390 and 320 a finger has 44 px for each action of an entry, no word is broken inside, and the ring of the focus runs through no words`, async ({ page, full }) => {
      await signIn(page);
      await page.goto(path(full.d));
      const wrong: string[] = [];
      for (const size of [phone, narrow]) {
        await page.setViewportSize(size);
        await expectFitForAFinger(main(page), { more: ['select'], atLeast: 1 }).catch((e: Error) => wrong.push(`${size.width} px, a finger: ${e.message}`));
        for (const [what, found] of [['a word', await brokenWords(main(page))], ['the keyboard', await byKeyboard(page, 'main')]] as const) wrong.push(...found.map((one) => `${size.width} px, ${what}: ${one}`));
      }
      expect(wrong).toEqual([]);
    });
  }

  test('GRD-R11: a message opened over its list fits, and its close, reply and delete buttons are in view, from its top to its end', async ({ page, full: { d } }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${d.busy.id}?size=100`);
    await main(page).locator(`a[href*="${d.letters.long}"]`).click();
    const panel = page.getByRole('dialog', { name: 'Submission' });
    await expect(panel).toBeVisible();
    const { x, width } = await boxOf(panel);
    expect([x, width], 'from side to side').toEqual([0, phone.width]);
    const buttons = [panel.getByRole('link', { name: 'Close reader' }), panel.getByRole('link', { name: 'Reply' }), panel.getByRole('button', { name: 'Delete submission' })];
    const scroll = panel.locator('.drawer-scroll');
    for (const end of [false, true]) {
      if (end) {
        await scroll.evaluate((el) => el.scrollTo({ top: el.scrollHeight, behavior: 'instant' }));
        expect(await scroll.evaluate((el) => el.scrollTop), 'the message is longer than the phone').toBeGreaterThan(100);
      }
      for (const button of buttons) {
        await expect(button, end ? 'at its end' : 'at its top').toBeInViewport({ ratio: 1 });
        await button.click({ trial: true });
      }
    }
    await expectNoSidewaysScroll(page);
  });
});

test('GRD-AC31: at 320 a long address to copy scrolls in its own box, and the page does not', async ({ page, allowStatus, seeded }) => {
  await page.setViewportSize(narrow);
  await open(page, allowStatus, pages.find((p) => p.name === 'form settings')!, seeded);
  const box = page.locator('#endpoint-url');
  await expect(box).toContainText(`/f/${seeded.form.id}`);
  const { shown, whole } = await box.evaluate((el) => ({ shown: el.clientWidth, whole: el.scrollWidth }));
  expect(whole, 'the address is longer than its box').toBeGreaterThan(shown);
  await box.focus();
  await page.keyboard.press('End');
  await box.evaluate((el) => el.scrollTo({ left: el.scrollWidth, behavior: 'instant' }));
  expect(await box.evaluate((el) => el.scrollLeft), 'its end can be read').toBeGreaterThan(0);
  await expectNoSidewaysScroll(page);
});

for (const name of ['sign in', 'consent']) {
  test(`GRD-AC31: ${name}: from 320 to 1280 px wide the name Formward stands beside its mark`, async ({ page, allowStatus, seeded }) => {
    await open(page, allowStatus, pages.find((p) => p.name === name)!, seeded);
    const [mark, word] = [page.locator('.bare-brand .brand-mark'), page.locator('.bare-brand').getByText('Formward', { exact: true })];
    const wrong: string[] = [];
    for (const width of [320, 390, 640, 641, 720, 721, 768, 860, 861, 1000, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      if (!(await word.isVisible())) {
        wrong.push(`${width} px: the name is not there`);
        continue;
      }
      const [a, b] = [await boxOf(mark), await boxOf(word)];
      if (b.x < a.x + a.width || Math.abs(b.y + b.height / 2 - a.y - a.height / 2) > 6) wrong.push(`${width} px: the name is not beside the mark`);
    }
    expect(wrong).toEqual([]);
  });
}

test.describe('GRD-AC31, GRD-AC32: a list beside the menu', () => {
  test.use(apps.full.use);
  /** These two are stacked as on a phone while the main column is narrower than this. */
  const [stacking, room] = [['an inbox', 'the quarantine'], 640];

  for (const [name, [path, row, ...parts]] of Object.entries(lists)) {
    const stacks = stacking.includes(name);
    test(`${name}: from 641 to 960 px, with the narrow and the wide menu, each head has its column, and a short name is whole${stacks ? `; under ${room} px of main column each entry reads from top to bottom, as on a phone` : ''}`, async ({ page, full: { d } }) => {
      await page.emulateMedia({ reducedMotion: 'reduce' });
      await page.setViewportSize(wide);
      await signIn(page);
      await page.goto(path(d));
      const [rows, list] = [main(page).locator(row), row.replace(/ tbody tr$/, '')];
      expect(await rows.count(), 'entries').toBeGreaterThan(0);
      const wrong: string[] = [];
      for (const menu of ['narrow', 'wide'] as const) {
        await page.setViewportSize(wide);
        const menuWidth = await chooseMenu(page, menu);
        const [under, from] = [room - 1 + menuWidth, room + menuWidth];
        // At 640 the window is a phone's, which has no menu beside the list, and the list is stacked there as before.
        for (const width of [...(stacks ? [640, under, from] : []), 641, 700, 800, 861, 960]) {
          await page.setViewportSize({ width, height: 800 });
          const inMain = Math.round(await column(page));
          const say = (all: string[]) => wrong.push(...all.map((one) => `${width} px, main column of ${inMain}: ${one}`));
          say(await crowdedHeads(main(page)));
          say(await cutNames(rows.locator(parts[0]!)));
          if (!stacks) continue;
          const table = (await tables(page, 'main')).length > 0;
          const stacked = width <= 640 || inMain < room;
          if (table === stacked) say([table ? 'the list is a table still' : 'the list is no table']);
          if (table || !stacked) continue;
          say(await notInOrder(rows, parts));
          say(await brokenWords(main(page).locator(list)));
          await expectFitForAFinger(main(page).locator(list), { atLeast: 1 }).catch((e: Error) => say([`a finger: ${e.message}`]));
          // The narrowest and the widest that is stacked: the walk with the keyboard takes the longest.
          if (width === 641 || width === under) say((await byKeyboard(page, list)).map((one) => `the keyboard: ${one}`));
        }
      }
      expect(wrong).toEqual([]);
    });
  }
});

test.describe('GRD-R12: the head of the page and the focus', () => {
  test.use(apps.full.use);
  // The head stays in sight only where the main column has room for one row of it (static/app.css, @container).
  const room = 700;
  /** Pages with the longest name and with the most buttons in the head. */
  const heads: Record<string, (d: Full) => string> = {
    'an inbox': (d) => `/admin/forms/${d.busy.id}?size=100`,
    "a form's settings": (d) => `/admin/forms/${d.busy.id}/edit`,
    'a waitlist': (d) => `/admin/waitlists/${d.crowd.id}`,
  };
  const head = (page: Page) => page.locator('header.header');

  for (const [name, path] of Object.entries(heads)) {
    for (const menu of ['narrow', 'wide'] as const) {
      test(`${name}, with the ${menu} menu: at ${room} px and wider the head is one row that stays, below that it scrolls away, its buttons stay together, and it never covers what has the focus`, async ({ page, full: { d } }) => {
        await page.emulateMedia({ reducedMotion: 'reduce' });
        await page.setViewportSize({ ...wide, height: 500 });
        await signIn(page);
        await page.goto(path(d));
        const menuWidth = await chooseMenu(page, menu);

        const wrong: string[] = [];
        for (const wanted of [448, 560, room - 1, room, 860, 1028]) {
          if (wanted + menuWidth <= 640) continue; // a phone, which has no menu beside the page
          await page.setViewportSize({ width: Math.round(wanted + menuWidth), height: 500 });
          expect(Math.round(await column(page)), 'the main column is as wide as the test wants it').toBe(wanted);
          const say = (what: string) => wrong.push(`main column of ${wanted} px: ${what}`);
          await page.evaluate(() => scrollTo({ top: 0, behavior: 'instant' }));
          const middles = await head(page).evaluate((el) =>
            [...el.querySelectorAll('a, button, input')].filter((c) => c.checkVisibility()).map((c) => c.getBoundingClientRect()).map((r) => (r.top + r.bottom) / 2));
          expect(middles.length, 'buttons in the head').toBeGreaterThan(1);
          for (const one of await headApart(page)) say(`the buttons of the head are apart: ${one}`);
          if (wanted >= room && Math.max(...middles) - Math.min(...middles) > 4) say(`the head has more than one row: ${middles.map(Math.round)}`);

          // Down with Tab, and up again, where what comes into sight comes from under the head.
          for (const one of await byKeyboard(page, 'main')) say(one);
          await page.evaluate(() => scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' }));
          const { top, bottom } = await head(page).evaluate((el) => el.getBoundingClientRect());
          if (wanted >= room ? Math.round(top) !== 0 : bottom > 0) say(`scrolled down, the head stands from ${Math.round(top)} to ${Math.round(bottom)}`);
        }
        expect(wrong).toEqual([]);
      });
    }
  }
});
