import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page } from '@playwright/test';
import { pixels, tooPale } from './support/drawn.ts';
import { expect, navigations, notAsked, ofOrganizations, passphrase, test as ofTheService, type Holds, type Hosted } from './support/hosted.ts';
import { expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, narrow, phone, pushedSideways, stickOut, tablet, wide } from './support/expect.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { menuButton } from './support/menu.ts';
import { withoutMarks } from './support/naming.ts';
import { button, field, heading, main, rowOf, rows, says, switcher } from './support/parts.ts';
import { acceptsTheTerms, chosen, invites, linkTo, saysYes, sentAsItIs } from './support/people.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { focused, tabInto } from './support/read.ts';
import { tooOften } from './support/service-pages.ts';
import { signsIn } from './support/signin.ts';

// The organizations of the hosted service and their people in a browser (ORG-R5, ORG-R6): what each state says as
// it is drawn (org.create, org.switch, org.settings, org.members, org.invite, org.accept, org.leave), and the ways through
// them without a script and with the keyboard alone. How each looks is every-service-page.spec.ts, what it does
// hosted_*_test.go.

const [ada, ben, mia, jon, ivy] = ['ada@example.com', 'ben@example.com', 'mia@example.com', 'jon@example.com', 'ivy@example.com'];
const long = 'Konstantinopoulou-Fitzgerald Architects and Partners';
const nameIt = 'Name your organization';

const team: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }], forms: [{ id: 'acme-form', name: 'Acme quotes', messages: ['First of Acme'] }] },
    { name: 'Boxworks', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'admin' }] },
  ],
  alone: [jon],
};

const test = ofTheService.extend<{ mail: KeptMail; as(email: string): Promise<Page> }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  holds: team,
  hostedOptions: async ({ mail }, use) => use({ mail }),
  as: async ({ browserOf, javaScriptEnabled }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled })).newPage()),
});

const inMenu = (page: Page, name: string | RegExp) => switcher(page).getByRole('link', { name });
/** While the list is open it lies over some of the menu, which is no place to press until it is closed. */
const underTheList = { except: 'nav[data-live="menu"]' };

test('ORG-AC8, ORG-AC35: the first organization, each state of it as it is drawn', async ({ as }) => {
  test.slow(); // it is all of it, one state after another
  const page = await as(jon);
  await page.goto('/admin');
  await heading(page, nameIt);
  await expect(main(page)).toContainText('Your company, your client or just your name. You can change it later.');
  await expect(page.getByRole('navigation'), 'there is nothing to go to yet').toHaveCount(0);

  await sentAsItIs(page);
  await button(page, 'Create organization').click();
  await says(page, 'Type a name to go on.');
  await expect(field(page, 'Name')).toBeFocused();
  await field(page, 'Name').fill('evil.example');
  await button(page, 'Create organization').click();
  await says(page, "A name can't be a web address. Leave the dot out.");
  await expect(field(page, 'Name')).toHaveValue('evil.example');

  await field(page, 'Name').fill('Harbour');
  await button(page, 'Create organization').click();
  await expect(page).toHaveURL(/\/o\/[^/]+\/admin$/);
  await expect(switcher(page).locator('summary')).toContainText('Harbour');

  // A second free one: the reason stands in place of the form.
  await switcher(page).locator('summary').click();
  await inMenu(page, 'New organization').click();
  await says(page, 'You have a free organization already.');
  await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', /^mailto:hello@forms\.example/);
  await expect(main(page).getByRole('textbox')).toHaveCount(0);
});

test('ORG-AC35: another organization, as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(ada);
  await page.goto(hosted.at('Acme', '/admin/organizations/new'));
  await heading(page, 'New organization');
  await expect(main(page)).toContainText('Its forms, people and plan are kept apart from your other ones.');
  await field(page, 'Name').fill('North Studio');
  await button(page, 'Create organization').click();
  await expect(switcher(page).locator('summary')).toContainText('North Studio');
  await expect(page).not.toHaveURL(new RegExp(hosted.at('Acme')));
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(`the menu, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({
      javaScriptEnabled,
      holds: {
        organizations: [
          ...team.organizations,
          { name: long, members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
          { name: 'שלום <b>Harbour</b>!', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
        ],
      },
    });

    test('ORG-AC9, ORG-AC10, org.switch: every organization of a person, with the open one marked', async ({ as, hosted }) => {
      test.slow();
      const page = await as(mia);
      await page.goto(hosted.at('Acme', '/admin/forms'));
      const [menu, opens] = [switcher(page), switcher(page).locator('summary')];
      await expect(opens).toContainText('Acme');
      await expect(inMenu(page, 'Boxworks'), 'closed').toBeHidden();
      await opens.click();
      for (const name of ['Acme', 'Boxworks', long, 'שלום <b>Harbour</b>!']) {
        await expect(menu.getByRole('link').filter({ hasText: name })).toBeVisible();
      }
      await expect(menu.locator('b'), 'a name is words, and never a tag').toHaveCount(0);
      await expect(menu.locator('[aria-current]')).toHaveText(/Acme/);

      if (javaScriptEnabled) {
        for (const colorScheme of ['light', 'dark'] as const) {
          await page.emulateMedia({ colorScheme });
          await expectAccessible(page, underTheList);
        }
        await expectNoSidewaysScroll(page);
        // A name that is cut can be read whole.
        const last = menu.getByRole('link').filter({ hasText: long });
        const cut = await last.evaluate((el) => [el, ...el.querySelectorAll('*')].some((one) => one.scrollWidth > one.clientWidth + 1));
        if (cut) await expect(last.locator('xpath=descendant-or-self::*[@title]').first()).toHaveAttribute('title', long);
        const { width } = (await menu.boundingBox())!;
        expect(width, 'the menu keeps to its place').toBeLessThan(400);
      }
      await inMenu(page, 'Boxworks').click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
      await expect(opens).toContainText('Boxworks');
    });

    test('ORG-AC10, org.switch: the menu is there on a phone', async ({ as, hosted }) => {
      const page = await as(mia);
      await page.setViewportSize(javaScriptEnabled ? narrow : phone);
      await page.goto(hosted.at('Acme', '/admin/forms'));
      if (!(await switcher(page).locator('summary').isVisible())) await menuButton(page).click();
      await switcher(page).locator('summary').click();
      await expect(inMenu(page, 'Boxworks')).toBeInViewport();
      if (javaScriptEnabled) {
        await expectNoSidewaysScroll(page);
        await expectAccessible(page, underTheList);
      }
      await inMenu(page, 'Boxworks').click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
    });
  });
}

test('ORG-AC10, org.switch: the menu by the keyboard alone, and Escape closes it', async ({ as, hosted }) => {
  const page = await as(mia);
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await tabInto(page, switcher(page).locator('summary'));
  await page.keyboard.press('Enter');
  await expect(inMenu(page, 'Boxworks')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(inMenu(page, 'Boxworks')).toBeHidden();
  await expect(switcher(page).locator('summary'), 'the focus is where the menu opens').toBeFocused();
  expect((await focused(page)).shown).toBe(true);
  await page.keyboard.press('Enter');
  await tabInto(page, inMenu(page, 'Boxworks'));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
});

/** The menu of the organizations as it stands on the screen: what opens it, the card with the list, and each entry. */
const drawnMenu = (page: Page) =>
  switcher(page).evaluate((details) => {
    const box = (el: Element) => { const { left, top, right, bottom } = el.getBoundingClientRect(); return { left, top, right, bottom }; };
    const token = (name: string) => {
      const probe = document.body.appendChild(document.createElement('i'));
      probe.style.backgroundColor = `var(${name})`;
      const is = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return is;
    };
    const own = (el: Element) => { const s = getComputedStyle(el); return { background: s.backgroundColor, round: parseFloat(s.borderTopLeftRadius) || 0, shadow: s.boxShadow }; };
    const entries = [...details.querySelectorAll('a')];
    const summary = details.querySelector('summary')!;
    let card: Element = entries[0]!;
    while (!entries.every((a) => card.contains(a))) card = card.parentElement!;
    const face = (el: Element) => el.querySelector('.person-face');
    const under = [...document.querySelectorAll('nav[data-live="menu"] a')].map((a) => a.getBoundingClientRect()).find((r) => r.top < card.getBoundingClientRect().bottom);
    return {
      card: { ...box(card), ...own(card), withWhatOpensIt: card.contains(summary) },
      opens: { ...box(summary), ...own(summary), face: face(summary) && { says: face(summary)!.textContent!.trim(), ...own(face(summary)!) } },
      sidebar: box(details.closest('.sidebar')!),
      covers: !!under && card.contains(document.elementFromPoint(under.left + under.width / 2, Math.min(under.bottom, card.getBoundingClientRect().bottom) - 2)),
      entries: entries.map((a) => ({
        is: a.querySelector('.label')!.textContent!.trim(), starts: face(a)?.checkVisibility() ? face(a)!.textContent!.trim() : '',
        icons: [...a.querySelectorAll('use')].filter((use) => use.closest('svg')!.checkVisibility()).map((use) => use.getAttribute('href')), open: a.hasAttribute('aria-current'), tag: a.querySelector('.tag')?.textContent!.trim() ?? '',
      })),
      ink: [token('--button'), token('--ink')], sheet: token('--sheet'), paper: token('--paper'),
    };
  });

/** Opens the menu of the organizations, on a phone after the drawer it stands in, which has come to its place. */
async function opensTheMenu(page: Page) {
  const opens = switcher(page).locator('summary');
  if (!(await opens.isVisible())) await menuButton(page).click();
  await expect.poll(async () => (await opens.boundingBox())?.x ?? -1, 'the menu is in its place').toBeGreaterThanOrEqual(0);
  await expect.poll(() => page.locator('.sidebar').evaluate((el) => el.getAnimations().length), 'the menu glides still').toBe(0);
  const below = () => page.locator('nav[data-live="menu"] a').evaluateAll((all) => all.map((a) => { const { left, top, width } = a.getBoundingClientRect(); return [left, top, width].map(Math.round).join(' '); }));
  const before = await below();
  await opens.click();
  await expect(inMenu(page, 'New organization')).toBeVisible();
  expect.soft(await below(), 'the menu below it stays where it is').toEqual(before);
}

/**
 * The shadow of the list, seen on a page that is white all over: how dark it gets, and where it goes from one pixel to the
 * next by more than a shadow that fades out does. 4 px around the list itself are left out.
 */
async function shadowOfTheList(page: Page): Promise<{ strongest: number; cuts: string[] }> {
  const { card } = await drawnMenu(page);
  await page.evaluate(() => {
    const list = document.querySelector('details[open] a[href$="/admin/organizations/new"]')!.parentElement!;
    for (const el of document.querySelectorAll<HTMLElement | SVGElement>('body, body *')) {
      const s = getComputedStyle(el);
      const holds = el === list || el.contains(list);
      if (el.localName === 'svg' || el.localName === 'img') el.style.setProperty('visibility', 'hidden', 'important');
      if (s.backgroundColor !== 'rgba(0, 0, 0, 0)' || s.backgroundImage !== 'none') el.style.setProperty('background', '#fff', 'important');
      for (const own of ['color', 'border-color', 'outline-color']) el.style.setProperty(own, 'transparent', 'important');
      if (el !== list && !(holds && s.boxShadow === 'none')) el.style.setProperty('box-shadow', 'none', 'important');
    }
    document.documentElement.style.setProperty('background', '#fff', 'important');
  });
  const { width, height } = page.viewportSize()!;
  const [x, y] = [Math.max(0, Math.floor(card.left) - 90), Math.max(0, Math.floor(card.top) - 90)];
  const box = { x, y, width: Math.min(width, Math.ceil(card.right) + 90) - x, height: Math.min(height, Math.ceil(card.bottom) + 90) - y };
  const [seen] = await pixels(page, [box]);
  const dark = (px: number, py: number) => 255 - seen![(py - y) * box.width + px - x]![1]!;
  const near = (px: number, py: number) => px >= card.left - 5 && px <= card.right + 4 && py >= card.top - 5 && py <= card.bottom + 4;
  let strongest = 0;
  const cuts = new Map<string, number>();
  for (let py = y; py < y + box.height - 1; py++) {
    for (let px = x; px < x + box.width - 1; px++) {
      if (near(px, py)) continue;
      strongest = Math.max(strongest, dark(px, py));
      for (const [is, qx, qy] of [[`at x = ${px + 1}`, px + 1, py], [`at y = ${py + 1}`, px, py + 1]] as const) {
        const step = Math.abs(dark(px, py) - dark(qx, qy));
        if (!near(qx, qy) && step > 2) cuts.set(is, Math.max(cuts.get(is) ?? 0, step));
      }
    }
  }
  return { strongest, cuts: [...cuts].map(([is, step]) => `${is}, by ${step} of 255`) };
}

test.describe('the menu as it is drawn', () => {
  test.use({
    holds: {
      organizations: [
        { name: 'Acme', members: [{ email: ada, role: 'owner' }] },
        { name: 'Boxworks', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'admin' }] },
        { name: 'north studio', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
        { name: long, members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
      ],
    },
  });

  test('ORG-AC10, org.switch.several, org.switch.invite: the list is a card over the menu, with an initial for each', async ({ as, hosted }) => {
    test.slow();
    await invites(await as(ada), hosted, 'Acme', mia);
    const page = await as(mia);
    for (const size of [wide, narrow]) {
      await page.setViewportSize(size);
      await page.goto(hosted.at('Boxworks', '/admin/forms'));
      await opensTheMenu(page);
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        const { card, opens, sidebar, covers, entries, ink, sheet, paper } = await drawnMenu(page);
        const at = `${size.width} px, ${colorScheme}`;
        expect.soft(card, `the card, ${at}`).toMatchObject({ withWhatOpensIt: false, background: sheet });
        expect.soft(card.round, `the card has round corners, ${at}`).toBeGreaterThanOrEqual(8);
        expect.soft(card.shadow, `the card lies over the page, ${at}`).not.toBe('none');
        expect.soft(covers, `the card lies over the menu below, ${at}`).toBe(true);
        expect.soft(card.top, `the card is under the name, ${at}`).toBeGreaterThanOrEqual(opens.bottom - 1);
        for (const [what, box] of [['the card', card], ['the name', opens]] as const) {
          expect.soft(box.left, `${what} is inside the menu, ${at}`).toBeGreaterThanOrEqual(sidebar.left);
          if (size === narrow) expect.soft(box.right, `${what} is inside the drawer, ${at}`).toBeLessThanOrEqual(sidebar.right);
        }
        expect.soft([sheet, paper, 'rgba(0, 0, 0, 0)'], `the name stands in a tint, ${at}`).not.toContain(opens.background);
        expect.soft(opens.round, `the name stands in a pill, ${at}`).toBeGreaterThanOrEqual((opens.bottom - opens.top) / 2);
        expect.soft(opens.face?.says, at).toBe('B');
        expect.soft(ink, `its initial is on ink, ${at}`).toContain(opens.face?.background);
        const [hers, rest] = [entries.slice(0, 3).sort((a, b) => a.is.localeCompare(b.is, 'en')), entries.slice(3)];
        expect.soft([...hers, ...rest], at).toEqual([
          { is: 'Boxworks', starts: 'B', icons: ['#ph-check'], open: true, tag: '' },
          { is: long, starts: 'K', icons: [], open: false, tag: '' },
          { is: 'north studio', starts: 'N', icons: [], open: false, tag: '' },
          { is: 'Acme', starts: 'A', icons: [], open: false, tag: 'invite' },
          { is: 'New organization', starts: '', icons: ['#ph-plus'], open: false, tag: '' },
        ]);
        expect.soft(await tooPale(page, '.sidebar'), `too pale, ${at}`).toEqual([]);
        await expectAccessible(page, { ...underTheList, contrast: false });
      }
      await expectNoSidewaysScroll(page);
      if (size === narrow) await expectFitForAFinger(switcher(page), { atLeast: 6 });
    }
  });

  test('ORG-AC10, org.switch: a click beside the list closes it, and so do Escape, its name and going on by keyboard', async ({ as, hosted }) => {
    const page = await as(mia);
    const [opens, list] = [switcher(page).locator('summary'), inMenu(page, 'New organization')];
    for (const size of [wide, narrow]) {
      await page.setViewportSize(size);
      await page.goto(hosted.at('Boxworks', '/admin/forms'));
      const beside = size === wide ? main(page).getByRole('heading').first() : page.locator('.sidebar'); // its edge
      for (const [how, closes] of [
        ['a click beside it', () => beside.click({ position: { x: 3, y: 3 } })],
        ['Escape', () => page.keyboard.press('Escape')],
        ['its name', () => opens.click()],
        ['Enter on its name', async () => { await opens.focus(); await page.keyboard.press('Enter'); }],
        // What gets the focus next stands under the list.
        ['Tab behind the last of it', async () => { await list.focus(); await page.keyboard.press('Tab'); }],
        ['Shift and Tab before its name', async () => { await opens.focus(); await page.keyboard.press('Shift+Tab'); }],
      ] as const) {
        await opensTheMenu(page);
        await closes();
        await expect.soft(list, `${how}, ${size.width} px`).toBeHidden();
        await expect(opens, `the menu it stands in stays, after ${how}`).toBeInViewport();
        if (await list.isVisible()) await opens.click();
      }
    }
  });

  for (const [name, size, small] of [['the wide menu', wide, false], ['the narrow menu', wide, true], ['the narrow menu of a tablet', tablet, false], ['a phone', phone, false], ['a small phone', narrow, false]] as const) {
    test(`ORG-AC10, org.switch.several: the shadow of the list ends softly, in ${name}`, async ({ as, hosted }) => {
      const page = await as(mia);
      await page.setViewportSize(size);
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await page.goto(hosted.at('Boxworks', '/admin/forms'));
        if (small && colorScheme === 'light') await menuButton(page).click(); // it stays so
        if (small) await expect(page.locator('body')).toHaveClass(/\brail\b/);
        await opensTheMenu(page);
        const { strongest, cuts } = await shadowOfTheList(page);
        expect.soft(strongest, `the list has a shadow, ${colorScheme}`).toBeGreaterThanOrEqual(4);
        expect.soft(cuts, `where it ends at once, ${colorScheme}`).toEqual([]);
      }
    });
  }

  test.describe('without a script', () => {
    test.use({ javaScriptEnabled: false });
    test('ORG-AC10, org.switch: its name opens the list over the menu, and closes it', async ({ as, hosted }) => {
      const page = await as(mia);
      for (const size of [wide, narrow]) {
        await page.setViewportSize(size);
        await page.goto(hosted.at('Boxworks', '/admin/forms'));
        await opensTheMenu(page);
        await switcher(page).locator('summary').click();
        await expect(inMenu(page, 'New organization')).toBeHidden();
      }
    });
  });
});

/** The table of the members as it stands: its people, what each of its columns takes, and the choices of a role. */
const drawnMembers = (page: Page) =>
  main(page).locator('table').evaluate((table) => {
    interface Edges { left: number; right: number; top: number; bottom: number }
    const edges = (el: Element): Edges => { const { left, right, top, bottom } = el.getBoundingClientRect(); return { left, right, top, bottom }; };
    const seen = (el: Element) => el.checkVisibility({ visibilityProperty: true });
    /** The box inside the padding of a cell. */
    const inside = (cell: Element): Edges => {
      const [at, s] = [edges(cell), getComputedStyle(cell)];
      return { ...at, left: at.left + parseFloat(s.paddingLeft), right: at.right - parseFloat(s.paddingRight) };
    };
    /** The lines of what is written in an element, each as far as it is seen. */
    const linesOf = (el: Element) => {
      const lines: (Edges & { says: string })[] = [];
      const [walk, one] = [document.createTreeWalker(el, NodeFilter.SHOW_TEXT), document.createRange()];
      for (let node = walk.nextNode(); node; node = walk.nextNode()) {
        const holder = node.parentElement!;
        if (!seen(holder) || holder.closest('.unseen, select, button')) continue;
        let [from, to] = [-Infinity, Infinity];
        for (let at: Element | null = holder; at && at !== table; at = at.parentElement) if (getComputedStyle(at).overflowX !== 'visible') [from, to] = [Math.max(from, edges(at).left), Math.min(to, edges(at).right)];
        for (let i = 0; i < node.textContent!.length; i++) {
          one.setStart(node, i);
          one.setEnd(node, i + 1);
          const { left, right, top, bottom } = one.getBoundingClientRect();
          if (right - left < 0.5) continue;
          let line = lines.find((l) => (top + bottom) / 2 > l.top && (top + bottom) / 2 < l.bottom);
          if (!line) lines.push((line = { left: Infinity, right: -Infinity, top, bottom, says: '' }));
          line.says += node.textContent![i];
          if (right > from && left < to) [line.left, line.right] = [Math.min(line.left, Math.max(left, from)), Math.max(line.right, Math.min(right, to))];
        }
      }
      return lines.sort((a, b) => a.top - b.top);
    };
    const people = [...table.querySelectorAll('tbody .person')].map((person) => {
      const name = person.querySelector<HTMLElement>('.person-name')!;
      const says = name.textContent!.replace(/[\s\u2068\u2069]/g, '');
      const room = inside(person.closest('td')!);
      const lines = linesOf(name);
      const font = getComputedStyle(name);
      const wide = (words: string) => {
        const probe = document.body.appendChild(document.createElement('span'));
        probe.textContent = words;
        Object.assign(probe.style, { position: 'absolute', whiteSpace: 'nowrap', font: font.font, letterSpacing: font.letterSpacing });
        const is = probe.getBoundingClientRect().width;
        probe.remove();
        return is;
      };
      const tag = person.querySelector('.tag');
      return {
        says, lines: lines.map((l) => l.says.replace(/[\s\u2068\u2069]/g, '')),
        room: room.right - lines[0]!.left, whole: wide(says), halves: [says.slice(0, says.indexOf('@')), says.slice(says.indexOf('@'))].map(wide),
        cut: [name, ...name.querySelectorAll('*')].some((el) => el.scrollWidth > el.clientWidth + 1 && getComputedStyle(el).overflowX !== 'visible'),
        title: [name, ...name.querySelectorAll<HTMLElement>('*')].map((el) => el.title).find(Boolean)?.replace(/[\s\u2068\u2069]/g, '') ?? '',
        over: Math.max(...lines.map((l) => l.right)) - room.right,
        you: tag && { ...edges(tag), wide: edges(tag).right - edges(tag).left, over: edges(tag).right - room.right,
          beside: lines.findIndex((l) => edges(tag).top < l.bottom - 2 && edges(tag).bottom > l.top + 2),
          on: lines.some((l) => edges(tag).top < l.bottom - 2 && edges(tag).bottom > l.top + 2 && edges(tag).left < l.right) },
      };
    });
    const [heads, rows] = [[...table.querySelectorAll('thead th')], [...table.querySelectorAll('tr')]];
    /** From where to where something stands in each column, over all rows. */
    const columns = heads.map((_, n) => {
      const all = rows.flatMap((row) => {
        const cell = row.children[n]!;
        return [...linesOf(cell), ...[...cell.querySelectorAll('select, button, .tag, .person-face')].filter(seen).map(edges)];
      });
      return { from: Math.min(...all.map((r) => r.left)), to: Math.max(...all.map((r) => r.right)) };
    });
    const choices = [...table.querySelectorAll('select')].map((select) => {
      const [choice, form, save] = [edges(select), select.closest('form')!, select.closest('form')!.querySelector('button')!];
      const [cell, first] = [inside(select.closest('td')!), edges(select.closest('tr')!.querySelector('td')!)];
      return {
        choice, save: seen(save) ? edges(save) : null, cell, empty: edges(form).bottom - edges(form).top - (choice.bottom - choice.top),
        off: Math.abs((choice.top + choice.bottom) / 2 - (first.top + first.bottom) / 2),
      };
    });
    return { people, choices, gaps: columns.slice(1).map((c, n) => c.from - columns[n]!.to), columns: heads.map((th) => [edges(th).left, edges(th).right].map(Math.round)) };
  });

test.describe('with emails of every length', () => {
  const wordy = 'konstantinopoulou.fitzgerald.architects.partners@offices.example.com';
  const middling = 'leonora.wyer@example.com';
  test.use({ holds: { organizations: [{ name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'member' }, { email: middling, role: 'member' }, { email: wordy, role: 'admin' }] }] } });

  test('ORG-AC11, org.members.several: an email is read whole where each half of it fits, "you" and "Save" move nothing, and the columns stand apart', async ({ as, hosted }) => {
    test.slow();
    await invites(await as(ada), hosted, 'Acme', `invited.${wordy}`);
    for (const who of [ada, wordy]) {
      if (who === wordy) hosted.becomes(wordy, 'Acme', 'owner');
      const page = await as(who);
      for (const size of [wide, { width: 1100, height: 800 }, narrow]) {
        await page.setViewportSize(size);
        await page.goto(hosted.at('Acme', '/admin/members'));
        const before = await drawnMembers(page);
        for (const saves of [false, true]) {
          if (saves) for (const select of await rows(page).getByRole('combobox').all()) await select.selectOption(await select.inputValue() === 'admin' ? 'member' : 'admin');
          if (saves) await expect(rowOf(page, mia).getByRole('button', { name: /^Save/ })).toBeVisible();
          for (const colorScheme of ['light', 'dark'] as const) {
            await page.emulateMedia({ colorScheme });
            const { people, choices, gaps, columns } = await drawnMembers(page);
            const at = `${who.slice(0, 12)}, ${size.width} px, ${colorScheme}, ${saves ? 'with' : 'without'} "Save"`;
            expect(people.map((one) => one.says).sort(), at).toEqual([ada, mia, middling, wordy].sort());
            for (const one of people) {
              const [local, host] = [one.says.slice(0, one.says.indexOf('@')), one.says.slice(one.says.indexOf('@'))];
              if (one.whole <= one.room - 1) expect.soft(one.lines, `an email that fits in one line, ${at}`).toEqual([one.says]);
              else if (size !== narrow || one.lines.length > 1) expect.soft(one.lines, `an email that does not fit in one line breaks before its "@", ${at}`).toEqual([local, host]);
              if (size !== narrow) expect.soft(one.cut && one.says !== wordy, `${one.says} is cut in ${Math.round(one.room)} px, ${at}`).toBe(false);
              if (one.cut) {
                // "you" may take some of the second line.
                const room = one.room - (one.you && one.lines.length > 1 ? one.you.wide + 12 : 0);
                if (size !== narrow || one.lines.length > 1) expect.soft(Math.max(...one.halves), `${one.says} is cut in ${Math.round(room)} px, ${at}`).toBeGreaterThan(room - 1);
                expect.soft(one.title, `the whole of an email that is cut, ${at}`).toBe(one.says);
              }
              expect.soft(one.over, `px that ${one.says} is over the edge of its column, ${at}`).toBeLessThanOrEqual(0.5);
            }
            expect.soft(people.filter((one) => one.you).map((one) => one.says), `whom "you" stands with, ${at}`).toEqual([who]);
            const { you, whole, room, lines } = people.find((one) => one.you)!;
            expect.soft(you!.on, `"you" lies on the email, ${at}`).toBe(false);
            expect.soft(you!.over, `px that "you" is over the edge of its column, ${at}`).toBeLessThanOrEqual(0.5);
            if (whole + 12 + you!.wide <= room) expect.soft(you!.beside, `"you" fits beside the email, ${at}`).toBe(0);
            if (lines.length > 1 && size !== narrow) expect.soft(you!.beside, `"you" makes no third line, ${at}`).toBeGreaterThanOrEqual(0);

            expect(choices.length, `choices of a role, ${at}`).toBe(3);
            for (const { choice, save, cell, empty, off } of choices) {
              expect.soft(!!save, `there is something to save, ${at}`).toBe(saves);
              if (!saves) {
                expect.soft(empty, `px that wait for "Save" over or under the choice, ${at}`).toBeLessThanOrEqual(2);
                if (size !== narrow) expect.soft(off, `px between the middle of the row and that of the choice, ${at}`).toBeLessThanOrEqual(3);
              } else if (size !== narrow && save) {
                expect.soft(save.top, `"Save" stands under the choice, ${at}`).toBeGreaterThanOrEqual(choice.bottom);
                expect.soft([save.left - cell.left, cell.right - save.right].map((px) => px >= -0.5), `"Save" is inside its column, ${at}`).toEqual([true, true]);
              }
            }
            if (size === narrow) continue; // there each row is a card
            expect.soft(columns, `the columns, ${at}`).toEqual(before.columns);
            expect.soft(choices.map((one) => Math.round(one.choice.left)), `where the choices begin, ${at}`).toEqual(before.choices.map((one) => Math.round(one.choice.left)));
            expect.soft(Math.min(...gaps), `px between two columns, ${at}: ${gaps.map(Math.round).join(', ')}`).toBeGreaterThanOrEqual(12);
          }
          expect.soft(await stickOut(rows(page).first()), `${who}, ${size.width} px`).toEqual([]);
          await expectNoSidewaysScroll(page);
          expect.soft(await pushedSideways(main(page)), `scrolls by itself, ${who}, ${size.width} px`).toEqual([]);
        }
      }
    }
  });
});

test('ORG-AC11, org.accept.in, org.create.first: the two answers stand side by side, and a field apart from the words over it', async ({ as, hosted, mail }) => {
  await invites(await as(ada), hosted, 'Acme', jon);
  const page = await as(jon);
  const place = async (what: Locator) => (await what.boundingBox())!;
  const link = await linkTo(mail, hosted, jon);
  for (const size of [wide, narrow]) {
    await page.setViewportSize(size);
    await page.goto('/admin');
    await heading(page, nameIt);
    const [words, label] = [await place(main(page).getByText('You can change it later.')), await place(main(page).locator('label').filter({ hasText: 'Name' }))];
    const apart = label.y - words.y - words.height;
    expect.soft(apart, `px between the sentence and the label, ${size.width} px`).toBeGreaterThanOrEqual(10);
    expect.soft(apart, `px between the sentence and the label, ${size.width} px`).toBeLessThanOrEqual(28);

    await page.goto(link);
    const [join, no] = [await place(button(page, 'Join')), await place(button(page, 'No, thanks'))];
    expect.soft(no.y, `on one line, ${size.width} px`).toBeCloseTo(join.y, 0);
    expect.soft(no.width, `as wide as the other, ${size.width} px`).toBeCloseTo(join.width, 0);
    const between = no.x - join.x - join.width;
    expect.soft(between, `px between them, ${size.width} px`).toBeGreaterThanOrEqual(8);
    expect.soft(between, `px between them, ${size.width} px`).toBeLessThanOrEqual(16);
    await expectNoSidewaysScroll(page);
  }
});

test('ORG-AC11, org.switch.invite, org.accept.in: an invite waits in the menu of whom it is for', async ({ as, hosted }) => {
  test.slow();
  await invites(await as(ada), hosted, 'Acme', ben);
  const page = await as(ben);
  await page.goto(hosted.at('Boxworks'));
  await switcher(page).locator('summary').click();
  await expect(inMenu(page, /Acme.*invite/i)).toBeVisible();
  await expectAccessible(page, underTheList);
  await inMenu(page, /Acme/).click();
  await expect(main(page).getByRole('heading', { level: 1 })).toContainText('Join');
  await says(page, 'Join Acme?');
  await says(page, `You are signed in as ${ben}.`);
  await button(page, 'Join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
});

test('ORG-AC12, org.settings: the organization for an owner, an admin and a member', async ({ as, hosted }) => {
  test.slow();
  const page = await as(mia);
  for (const [role, words] of [['owner', 'You are an owner.'], ['admin', 'You are an admin.'], ['member', 'You are a member.']] as const) {
    hosted.becomes(mia, 'Acme', role);
    await page.goto(hosted.at('Acme', '/admin/organization'));
    await says(page, words);
    await expect(button(page, 'Save changes')).toHaveCount(role === 'member' ? 0 : 1);
  }
  hosted.becomes(mia, 'Acme', 'admin');
  await page.reload();
  await field(page, 'Name').fill('www.harbour');
  await button(page, 'Save changes').click();
  await says(page, "A name can't be a web address. Leave the dot out.");
  await expect(field(page, 'Name')).toBeFocused();
  await field(page, 'Name').fill('Acme and Daughters');
  await button(page, 'Save changes').click();
  await expect(switcher(page).locator('summary')).toContainText('Acme and Daughters');

  const owner = await as(ada);
  await owner.goto(hosted.at('Acme', '/admin/organization'));
  await says(owner, 'You are the only owner. To leave, make someone else an owner first.');
  await main(owner).getByRole('link', { name: 'Open members' }).click();
  await expect(owner).toHaveURL(new RegExp(hosted.at('Acme', '/admin/members')));
});

test('ORG-AC11, ORG-AC13, org.members: the people, each state of it as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(ada);
  await page.goto(hosted.at('Acme', '/admin/members'));
  await heading(page, 'Members');
  await expect(rows(page)).toHaveCount(2);
  await expect(rowOf(page, ada).getByRole('button', { name: /remove/i }), 'one leaves by the page of the organization').toHaveCount(0);

  await page.goto(hosted.at('Acme', '/admin/members/invite'));
  await expect(main(page)).toContainText('They get an email with a link that works for 7 days.');
  await field(page, 'Email').fill(mia);
  await button(page, 'Send invite').click();
  await says(page, `${mia} is a member already.`);
  await expect(field(page, 'Email')).toHaveValue(mia);
  await expect(field(page, 'Email')).toBeFocused();

  await invites(page, hosted, 'Acme', ivy, 'Admin');
  await says(page, `Invite sent to ${ivy}.`);
  await says(page, 'Admin, invited today');

  // Without a script the choice is sent by its button; with one the button may go.
  const row = rowOf(page, mia);
  await row.getByRole('combobox').selectOption({ label: 'Member' });
  const save = row.getByRole('button', { name: /save|change/i });
  if (await save.isVisible()) await save.click();
  await says(page, `${mia} is now a member.`);

  await rowOf(page, mia).getByRole('button', { name: /remove/i }).click();
  const question = page.getByRole('dialog');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain(`Remove ${mia}?`);
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('They lose access to Acme at once, and their tokens and connected apps for it end. Its forms and messages stay.');
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page);
    await expectAccessible(page);
  }
  await saysYes(page, /^Remove/);
  await says(page, `${mia} was removed.`);
  await expect(rows(page)).toHaveCount(1);

  await button(page, 'Take back').click();
  await says(page, `The invite to ${ivy} was taken back.`);
  await says(page, 'Invite someone to read and mark messages with you.');
  await expect(main(page).getByRole('link', { name: 'Invite someone' }).locator('use')).toHaveAttribute('href', '#ph-user-plus');
});

// As planning/design/batch-2/org.members.several-phone.webp has them.
test.describe('the members on a phone', () => {
  for (const { width } of [narrow, phone]) {
    test(`org.members.several: what each role can do stands at the right of its role, for all three alike, at ${width} px`, async ({ as, hosted }) => {
      const page = await as(ada);
      await page.setViewportSize({ width, height: 900 });
      await page.goto(hosted.at('Acme', '/admin/members'));
      const card = main(page).locator('.card').filter({ has: page.getByRole('heading', { name: 'What each role can do' }) });
      await expect(card.locator('.field-key')).toHaveText(['Owner', 'Admin', 'Member']);
      const at = await card.locator('.field-key').evaluateAll((all) => {
        /** Where the words themselves stand, whatever box they are in. */
        const words = (el: Element) => { const r = document.createRange(); r.selectNodeContents(el); return r.getClientRects(); };
        return all.map((key) => {
          const [role, can] = [words(key)[0]!, words(key.nextElementSibling!)[0]!];
          return { role: Math.round(role.left), can: Math.round(can.left), apart: Math.round(can.left - role.right), lower: Math.round((can.top + can.bottom - role.top - role.bottom) / 2) };
        });
      });
      expect(at.filter((one) => one.apart < 0 || Math.abs(one.lower) > 4), 'not beside its role, on one line with it').toEqual([]);
      expect(new Set(at.map((one) => one.role)).size, 'the roles begin at one line down').toBe(1);
      expect(new Set(at.map((one) => one.can)).size, 'and what they can do at another').toBe(1);
    });

    test(`org.members.several: the choice of a role fills its line beside the word "Role", at ${width} px`, async ({ as, hosted }) => {
      const page = await as(ada);
      await page.setViewportSize({ width, height: 900 });
      await page.goto(hosted.at('Acme', '/admin/members'));
      const choice = rowOf(page, mia).getByRole('combobox');
      await expect(choice).toBeVisible();
      const at = await choice.evaluate((select) => {
        const cell = select.closest('td')!;
        // The word may be written by the style sheet, and a page can't say where that stands: an element with the same style takes its place.
        const written = getComputedStyle(cell, '::before');
        let word: Element | undefined = [...cell.querySelectorAll('*')].find((el) => el.childElementCount === 0 && el.textContent!.trim() === 'Role');
        if (!word) {
          word = document.createElement('span');
          for (const name of written) (word as HTMLElement).style.setProperty(name, written.getPropertyValue(name));
          word.textContent = 'Role';
          const none = document.createElement('style');
          none.textContent = 'td::before { content: none !important }';
          document.head.append(none);
          cell.prepend(word);
        }
        const text = document.createRange();
        text.selectNodeContents(word);
        const [role, box, own] = [text.getBoundingClientRect(), select.getBoundingClientRect(), cell.getBoundingClientRect()];
        const end = own.right - parseFloat(getComputedStyle(cell).paddingRight);
        return { after: Math.round(box.left - role.right), short: Math.round(end - box.right), lower: Math.round((box.top + box.bottom - role.top - role.bottom) / 2) };
      });
      expect.soft(at.after, 'px from the word to the choice, drawn as 15').toBeGreaterThanOrEqual(8);
      expect.soft(at.after, 'px from the word to the choice, drawn as 15').toBeLessThanOrEqual(24);
      expect.soft(Math.abs(at.short), 'px between the choice and the end of its line').toBeLessThanOrEqual(1);
      expect.soft(Math.abs(at.lower), 'px between the middle of the choice and that of the word').toBeLessThanOrEqual(2);
    });
  }
});

test.describe('with every place taken', () => {
  test.use({ holds: { ...team, limits: { users: 2 } } });
  test('ORG-AC35, org.members.limit: the reason stands in place of what would invite', async ({ as, hosted }) => {
    test.slow();
    const page = await as(ada);
    await page.goto(hosted.at('Acme', '/admin/members'));
    await says(page, 'You use 2 of 2 users');
    await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toBeVisible();
    await expect(main(page).getByRole('link', { name: /^Invite/ })).toHaveCount(0);
    await page.goto(hosted.at('Acme', '/admin/members/invite'));
    await says(page, 'You use 2 of 2 users');
    await expect(button(page, 'Send invite')).toHaveCount(0);
  });
});

test.describe('with one place left', () => {
  test.use({ holds: { ...team, limits: { users: 3 } } });
  test('ORG-AC11, org.accept.full: the last place was taken meanwhile, and the link can be opened again', async ({ as, hosted, mail }) => {
    test.slow();
    await invites(await as(ada), hosted, 'Acme', jon);
    const link = await linkTo(mail, hosted, jon);
    const page = await as(jon);
    await page.goto(link);
    await says(page, 'Join Acme?');
    hosted.fills('Acme', ben);
    await button(page, 'Join').click();
    await says(page, 'Acme has no free place');
    await says(page, `All its places for people are taken. Ask ${ada}, who invited you.`);
  });
});

test('ORG-AC11, org.accept.new: somebody new chooses a password and is in, each state as it is drawn', async ({ as, page, hosted, mail }) => {
  test.slow();
  await invites(await as(ada), hosted, 'Acme', ivy);
  const link = await linkTo(mail, hosted, ivy);
  await page.goto(link);
  expect(page.url(), 'the address has no secret in it').not.toContain(link.split('/').at(-1));
  await says(page, 'First, choose a password.');
  await expect(field(page, 'Email')).toHaveValue(ivy);
  await expect(field(page, 'Email')).not.toBeEditable();
  await sentAsItIs(page);
  await field(page, 'Password').fill('short');
  await button(page, 'Create account and join').click();
  for (const wrong of ['Too short. Use at least 12 characters.', 'Accept the terms to go on.']) await says(page, wrong);
  await field(page, 'Password').fill(chosen);
  await acceptsTheTerms(page);
  await button(page, 'Create account and join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
  await page.goto(link);
  await heading(page, 'This invite no longer works');
  await expect(main(page)).toContainText('An invite works once and for 7 days. Ask whoever invited you for a new one.');
});

test('ORG-AC11, org.accept.other: an invite for another account, and who is in it already', async ({ as, hosted, mail }) => {
  test.slow();
  const owner = await as(ada);
  await invites(owner, hosted, 'Acme', jon);
  const link = await linkTo(mail, hosted, jon);
  const page = await as(ben);
  await page.goto(link);
  await heading(page, 'This invite is for someone else');
  await says(page, `It was sent to ${jon}. You are signed in as ${ben}.`);
  await button(page, 'Sign out and use the other account').click();
  await says(page, jon);
  if (!(await button(page, 'Sign in').isVisible())) await main(page).getByRole('link', { name: 'Sign in' }).click();
  await signsIn(page, jon, passphrase);
  await says(page, 'Join Acme?');
  await button(page, 'Join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
});

test('ORG-AC14, org.leave: leaving, each state of it as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(mia);
  await page.goto(hosted.at('Acme', '/admin/organization'));
  await button(page, /^Leave/).click();
  const question = page.getByRole('dialog');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('Leave Acme?');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('You lose access at once, and your tokens and connected apps for it end. Invites you sent that still wait end too. Its forms and messages stay.');
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page);
    await expectAccessible(page);
  }
  await page.keyboard.press('Escape');
  await expect(question).toBeHidden();
  await button(page, /^Leave/).click();
  await saysYes(page, /^Leave/);
  await says(page, 'You left Acme.');
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));

  await page.goto(hosted.at('Boxworks', '/admin/organization'));
  await button(page, /^Leave/).click();
  await saysYes(page, /^Leave/);
  await heading(page, nameIt);
  await says(page, 'You left Boxworks.');
});

test.describe('with names of many kinds', () => {
  const names = ['200 letters'.padEnd(60, 'OW'), 'שלום Harbour!', '<img src=x onerror=alert(1)>'];
  test.use({ holds: { organizations: names.map((name, n) => ({ name, members: [{ email: ada, role: 'owner' as const }, { email: `${'w'.repeat(50)}${n}@example.com`, role: 'admin' as const }] })), alone: [jon] } });
  test('ORG-AC8: a long name, one from right to left and one with HTML in it stand on every page as they were typed', async ({ as, hosted }) => {
    test.slow();
    const page = await as(ada);
    for (const name of names) {
      for (const path of ['/admin', '/admin/organization', '/admin/members', '/admin/members/invite', '/admin/organizations/new']) {
        await page.goto(hosted.at(name, path));
        expect(withoutMarks(await switcher(page).locator('summary').innerText()), path).toContain(name);
        await expect(page.locator('img[src="x"]'), path).toHaveCount(0);
        for (const size of [narrow, wide]) {
          await page.setViewportSize(size);
          await expectNoSidewaysScroll(page);
        }
        await expectAccessible(page);
      }
    }
  });
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });
  test('ORG-AC8, ORG-AC11, ORG-AC13: one is made, somebody is invited, joins, gets a role, and leaves', async ({ as, page, hosted, mail }) => {
    const owner = await as(jon);
    await owner.goto('/admin');
    await field(owner, 'Name').fill('Harbour');
    await button(owner, 'Create organization').click();
    await owner.getByRole('link', { name: 'Members' }).first().click();
    await main(owner).getByRole('link', { name: /^Invite/ }).first().click();
    await field(owner, 'Email').fill(ivy);
    await button(owner, 'Send invite').click();
    await says(owner, `Invite sent to ${ivy}.`);

    await page.goto(await linkTo(mail, hosted, ivy));
    await field(page, 'Password').fill(chosen);
    await acceptsTheTerms(page);
    await button(page, 'Create account and join').click();
    await expect(switcher(page).locator('summary')).toContainText('Harbour');

    await owner.reload();
    await rowOf(owner, ivy).getByRole('combobox').selectOption({ label: 'Admin' });
    await rowOf(owner, ivy).getByRole('button', { name: /save|change/i }).click();
    await says(owner, `${ivy} is now an admin.`);

    await page.getByRole('link', { name: 'Organization', exact: true }).first().click();
    await button(page, /^Leave/).click();
    if (!(await main(page).getByRole('heading', { name: nameIt }).isVisible())) await button(page, /^Leave/).click(); // a page that asks first
    await says(page, 'You left Harbour.');
  });
});

/** Sentences of these pages that no browser comes to, each with why. The Go tests of the pages ask for each. */
const unseen: Record<string, string> = Object.fromEntries(Object.entries({
  'what a page is told when a database fails, or a write comes between its question and its own write': [
    'Your changes were not saved. Try again.',
    'address could not be taken off', 'yet. Change it on each form.',
  ],
  'an invite of days ago, for which the clock would have to be another': ['days ago'],
  'an invite to an address that a member has had since': ['You are in', 'already', 'Go to Home'],
  'said where something is paid, for which Stripe has to answer: TestAPaidPlanIsCancelledFirst': ['Open payment'],
  'no sentence, but the tab of an error page': ['Page not found'],
}).flatMap(([why, all]) => all.map((words) => [words, why])));

// An install shows none of this, so its lists leave it out (pages.spec.ts, no-script.spec.ts): this comes to all of it.
test.describe('the whole way through', () => {
  // Forms that write to one person, so that their notices name the first three and count the rest.
  const writesTo = (email: string, many: number, from: string) =>
    Array.from({ length: many }, (_, i) => ({ id: `${from}-${i + 1}`, name: `${from} ${i + 1}`, tells: [email] }));
  test.use({
    holds: {
      ...team, alone: [jon, ivy], limits: { users: 4 },
      organizations: team.organizations.map((o) => (o.name !== 'Acme' ? o : {
        ...o,
        forms: [{ id: 'acme-form', name: 'Acme quotes', held: ['An offer'], tells: [mia] }, ...writesTo(mia, 3, 'mias'), ...writesTo('eve@example.com', 5, 'eves')],
      })),
    },
  });

  test('GRD-R11, ORG-AC34: every page, every form and every sentence of the organizations is come to', async ({ as, browserOf, page, hosted, mail, allowStatus }) => {
    test.slow();
    allowStatus(429);
    let seen = '';
    const browser = await browserOf(ada);
    const [owner, asked, others] = [await browser.newPage(), navigations(browser), navigations(page.context())];
    /** Waits for some words, and takes in all that the page has. */
    const look = async (on: Page, words: string) => {
      await expect.poll(async () => withoutMarks(await wordsOn(on)), 'what the page has').toContain(words);
      seen += withoutMarks(await wordsOn(on));
    };
    const [members, settings] = [hosted.at('Acme', '/admin/members'), hosted.at('Acme', '/admin/organization')];

    // The name, and all that a name can't be.
    await owner.goto(settings);
    await look(owner, 'You are the only owner.');
    for (const [name, says] of [['', 'Type a name to go on.'], ['x'.repeat(61), 'A name has at most 60 letters.'], ['www.harbour', "A name can't be a web address."], ['Ac\u202eme', 'A name has no line breaks and no hidden signs.']] as const) {
      await owner.goto(settings);
      await field(owner, 'Name').evaluate((el) => el.removeAttribute('maxlength'));
      await sentAsItIs(owner);
      await field(owner, 'Name').fill(name);
      await button(owner, 'Save changes').click();
      await look(owner, says);
    }
    await field(owner, 'Name').fill('Acme Two');
    await button(owner, 'Save changes').click();
    await look(owner, 'Acme Two');

    // Invites: to nobody, with no role, to a member, sent again, taken back.
    await owner.goto(hosted.at('Acme', '/admin/members/invite'));
    await sentAsItIs(owner);
    await main(owner).getByRole('radio').evaluateAll((all) => all.forEach((one) => ((one as HTMLInputElement).checked = false)));
    await button(owner, 'Send invite').click();
    await look(owner, 'Choose a role.');
    await invites(owner, hosted, 'Acme', mia);
    await look(owner, 'is a member already.');
    await invites(owner, hosted, 'Acme', ivy, 'Owner');
    await look(owner, `Invite sent to ${ivy}.`);
    await button(owner, 'Send again').click();
    await look(owner, `Invite sent to ${ivy}.`);

    // What an owner is invited to, in the words of the invite's page.
    await page.goto(await linkTo(mail, hosted, ivy, 2));
    await look(page, 'You can do everything, the plan too.');

    // An admin on a page from before: what is an owner's stays.
    const admin = await as(mia);
    hosted.becomes(mia, 'Acme', 'owner');
    await admin.goto(members);
    hosted.becomes(mia, 'Acme', 'admin');
    await button(admin, 'Take back').click();
    await look(admin, 'Only an owner can do this. Ask');
    await button(owner, 'Take back').click();
    await look(owner, 'was taken back.');

    // And what an admin is.
    await invites(owner, hosted, 'Acme', 'kim@example.com', 'Admin');
    await look(owner, 'Invite sent to kim@example.com.');
    await page.goto(await linkTo(mail, hosted, 'kim@example.com'));
    await look(page, 'You can change its forms, waitlists, people and settings.');
    await button(owner, 'Take back').click();
    await look(owner, 'was taken back.');

    const save = rowOf(owner, mia).getByRole('button', { name: /save|change/i });
    for (const [role, says] of [['Owner', 'is now an owner.'], ['Admin', 'is now an admin.'], ['Member', 'is now a member.']] as const) {
      await rowOf(owner, mia).getByRole('combobox').selectOption({ label: role });
      if (await save.isVisible()) await save.click();
      await look(owner, says);
    }
    await admin.goto(settings);
    await look(admin, 'You are a member.');
    for (const words of ['Your role', 'An owner or an admin can change the settings.', 'You lose access to its messages at once.']) await look(admin, words);

    // One address too often: what was typed stays, beside the reason.
    const tooMany = main(owner).getByText('Too many invites were sent.');
    for (let n = 0; n < 20 && !(await tooMany.isVisible()); n++) {
      await invites(owner, hosted, 'Acme', 'eve@example.com');
      await owner.waitForLoadState();
    }
    await expect(tooMany).toBeVisible();
    await expect(field(owner, 'Email')).toHaveValue('eve@example.com');
    await look(owner, 'Too many invites were sent.');

    // Mia goes, and with her the address that a form writes to.
    await owner.goto(members);
    const before = await browser.newPage();
    await before.goto(members);
    await rowOf(owner, mia).getByRole('button', { name: /remove/i }).click();
    await look(owner, 'Their address is taken off');
    await saysYes(owner, /^Remove/);
    await look(owner, 'Their address was taken off');
    await look(owner, 'and 1 other');
    // The same from a page of before: it is done, and nobody is left to name.
    await rowOf(before, mia).getByRole('button', { name: /remove/i }).click();
    await saysYes(before, /^Remove/);
    await look(before, 'The member was removed.');
    await before.close();

    // Eve is new: she makes an account, and leaves.
    await page.goto(await linkTo(mail, hosted, 'eve@example.com', 3));
    await look(page, 'First, choose a password.');
    await sentAsItIs(page);
    await field(page, 'Password').fill(chosen);
    await button(page, 'Create account and join').click();
    await look(page, 'Accept the terms to go on.');
    await field(page, 'Password').fill(chosen);
    await acceptsTheTerms(page);
    await button(page, 'Create account and join').click();
    await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
    await page.goto(settings);
    await button(page, /^Leave/).click();
    await look(page, 'Invites you sent that still wait end too.');
    await saysYes(page, /^Leave/);
    await heading(page, nameIt);
    await look(page, 'You left Acme Two.');

    // Alone again. An email that nobody takes.
    await owner.goto(members);
    await look(owner, 'Work on this together');
    await invites(owner, hosted, 'Acme', 'nobody@refused.example');
    await expect(async () => {
      await owner.goto(members);
      await expect(main(owner).getByText('could not be sent.')).toBeVisible({ timeout: 500 });
    }).toPass({ timeout: 15_000 });
    await look(owner, 'The email to');
    await button(owner, 'Take back').click();
    await look(owner, 'was taken back.');

    // An invite for somebody who has an account, in the browser of somebody else.
    await invites(owner, hosted, 'Acme', jon);
    await look(owner, `Invite sent to ${jon}.`);
    await page.goto(await linkTo(mail, hosted, jon));
    await look(page, 'This invite is for someone else');
    await button(page, 'Sign out and use the other account').click();
    await look(page, 'to join.');
    if (!(await button(page, 'Sign in').isVisible())) await main(page).getByRole('link', { name: 'Sign in' }).click();
    await field(page, 'Email').fill(jon);
    await field(page, 'Password').fill(passphrase);
    await button(page, 'Sign in').click();
    await look(page, 'You are signed in as');
    // He is in none: where he names his first, the invite stands too, and he reads when the service is not open.
    const invite = page.url();
    await page.goto('/admin');
    await look(page, 'See the invite');
    hosted.isOpen(false);
    await field(page, 'Name').fill('Harbour');
    await button(page, 'Create organization').click();
    await look(page, "Formward isn't open for new accounts yet.");
    hosted.isOpen(true);
    await page.goto(invite);
    for (const email of [ben, ivy, mia]) hosted.fills('Acme', email);
    await button(page, 'Join').click();
    await look(page, 'has no free place');
    await owner.goto(members);
    await look(owner, 'You use 5 of 4 users');
    await removes(owner, hosted, ivy);
    await page.goto(await linkTo(mail, hosted, jon));
    await button(page, 'No, thanks').click();
    await page.waitForURL(/\/admin/);
    await page.goto(await linkTo(mail, hosted, jon));
    await look(page, 'This invite no longer works');

    await owner.goto(hosted.at('Acme', '/admin/organizations/new'));
    await look(owner, 'Its forms, people and plan are kept apart from your other ones.');
    await field(owner, 'Name').fill('Second');
    await button(owner, 'Create organization').click();
    await look(owner, 'Second');
    const second = owner.url();
    await owner.goto(hosted.at('Acme', '/admin/organizations/new'));
    await look(owner, 'You have a free organization already.');

    // Everything as one file: asked for, there, broken off, and being made for one who is no owner any more.
    const [data, folder] = [hosted.at('Acme', '/admin/organization/data'), join(hosted.folder, 'hosted', 'exports')];
    await owner.goto(settings);
    await main(owner).getByRole('link', { name: 'Data', exact: true }).click();
    for (const words of ['Export everything', 'as files a spreadsheet can open.', 'Prepare the export']) await look(owner, words);
    const presses = async (name: string, leadsTo: string) => {
      await button(owner, name).click();
      await expect(async () => {
        await owner.goto(data);
        await expect(main(owner).getByText(leadsTo).first()).toBeVisible({ timeout: 1_000 });
      }).toPass({ timeout: 30_000 });
      await look(owner, leadsTo);
    };
    await presses('Prepare the export', 'Prepare a new one');
    await Promise.all([owner.waitForEvent('download'), main(owner).getByRole('link', { name: 'Download', exact: true }).click()]);
    rmSync(folder, { recursive: true });
    writeFileSync(folder, ''); // no folder can be made where a file stands
    await owner.goto(data);
    await presses('Prepare the export', 'The export stopped halfway.');
    await look(owner, 'Try again');

    hosted.becomes(mia, 'Acme', 'owner');
    hosted.neverEndsItsFile('Acme');
    rmSync(folder);
    await admin.goto(data);
    await button(admin, 'Try again').click();
    await owner.goto(data);
    await look(owner, `Preparing. We email ${mia} when it is ready. You can leave this page.`);
    hosted.becomes(mia, 'Acme', 'admin');
    await owner.goto(data);
    await look(owner, 'Preparing. You can leave this page.');
    await admin.goto(settings);
    await look(admin, 'Only the owner can export everything or delete the organization. The owner is');
    hosted.becomes(ben, 'Acme', 'owner');
    await admin.goto(settings);
    await look(admin, 'Only an owner can export everything or delete the organization. The owners are');
    // Files of her other one, until there were too many: each is counted for her too, so nothing after this needs one.
    await owner.goto(new URL(second).pathname.replace(/\/admin.*/, '/admin/organization/data'));
    await tooOften(owner);
    await look(owner, 'Too many exports were asked for. Try again later.');
    // The question before it is deleted. The way to its end is in organization-delete.spec.ts.
    await owner.goto(data);
    await look(owner, 'Its forms, messages, waitlists and members go with it.');
    await main(owner).getByRole('link', { name: 'Delete organization', exact: true }).click();
    await look(owner, 'Delete everything');

    const paths = (method: string) => [...asked, ...others].filter((a) => a.method === method).map((a) => a.path);
    expect(notAsked(ofOrganizations.pages, paths('GET')), 'pages that nobody opened').toEqual([]);
    expect(notAsked(ofOrganizations.posts, paths('POST')), 'forms that nobody sent').toEqual([]);
    expect(ofOrganizations.templates.length, 'the templates of these pages are on the list in support/hosted.ts').toBeGreaterThan(0);
    const words = [
      ...ofOrganizations.templates.map((file) => [`templates/${file}`, wordsOf(file)] as const),
      ...Object.entries(ofOrganizations.partsOf).map(([file, { says }]) => [`templates/${file}`, says] as const),
      ['internal/hosted', wordsOfTheService(ofOrganizations.sentences)] as const,
    ];
    for (const [file, all] of words) expect.soft(all.filter((words) => !seen.includes(words) && !(words in unseen)), `words of ${file} that were not seen`).toEqual([]);
    const known = words.flatMap(([, all]) => all);
    expect.soft(Object.keys(unseen).filter((words) => !known.includes(words)), 'on the list of what is not seen, and said nowhere').toEqual([]);
    expect.soft(Object.keys(unseen).filter((words) => !/^(already|You are in)$/.test(words) && seen.includes(words)), 'on the list of what is not seen, and seen').toEqual([]);
  });
});

async function removes(page: Page, hosted: Hosted, email: string) {
  await page.goto(hosted.at('Acme', '/admin/members'));
  await rowOf(page, email).getByRole('button', { name: /remove/i }).click();
  await saysYes(page, /^Remove/);
  await says(page, `${email} was removed.`);
}
