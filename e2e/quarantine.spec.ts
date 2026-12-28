import type { Page, Route } from '@playwright/test';
import { expectNoSidewaysScroll, phone, pushedSideways, tablet, wide } from './support/expect.ts';
import { newForm, write } from './support/made.ts';
import { afterOneMore, open } from './support/open.ts';
import { pageOf, pages } from './support/pages.ts';
import { bar, heldPanel, main, rows, senders } from './support/parts.ts';
import { focused, tabTo } from './support/read.ts';
import { signIn, signsIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The quarantine and the filter rules (T11): what only a browser shows. What they say and do is in
// quarantine_page_test.go, quarantine_actions_test.go and rules_page_test.go, that nothing of a page is gone in
// look.spec.ts, and the questions before a delete in question.spec.ts.

const link = (page: Page, name: string) => rows(page).getByRole('link', { name, exact: true });
const wrote = (name: string) => `Look at this, from ${name}`;

/** Signs in and opens the quarantine with a held message of each of these people: the form, and them as the list has them. */
async function quarantine(page: Page, people: string[]): Promise<{ form: string; names: string[] }> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, people.map((name, i) => ({ name, email: `person${i}@example.com`, message: `${wrote(name)} <a href="http://example.com/${i}">offer</a>` })));
  await page.goto('/admin/quarantine');
  const names = await senders(page);
  if (people.length <= 25) expect(names.toSorted(), 'all are held').toEqual(people.toSorted());
  else expect(names, 'the first page is full').toHaveLength(25);
  return { form, names };
}

const everyone = Array.from({ length: 25 }, (_, i) => `Person ${String(i).padStart(2, '0')}`);

/** The open message begins in sight: its first line is not covered by anything, and neither is who wrote it. */
async function beginsInSight(page: Page, name: string, when = name): Promise<void> {
  await expect(heldPanel(page).getByText(wrote(name)), when).toBeVisible();
  const lines = () => heldPanel(page).evaluate((el) => {
    const seen = (at: Element | Range) => {
      const box = at.getBoundingClientRect();
      const hits = [box.top + 1, box.bottom - 1].map((y) => document.elementFromPoint(box.left + Math.min(box.width / 2, 20), y));
      return hits.every((hit) => hit && el.contains(hit)) ? 'in sight' : `${Math.round(box.top)} to ${Math.round(box.bottom)}, behind ${hits.map((hit) => hit?.className || hit?.tagName || 'the edge of the window')}`;
    };
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    while (walk.nextNode() && !(walk.currentNode.textContent!.trim() && walk.currentNode.parentElement!.checkVisibility())) { /* the next */ }
    const first = document.createRange();
    first.selectNodeContents(walk.currentNode);
    return { first: seen(first), who: seen(el.querySelector('.person-name')!) };
  });
  await expect.poll(lines, when).toEqual({ first: 'in sight', who: 'in sight' });
}

const heldMessage = (name: string) => `Held message from ${name}`;

/** The panel has the focus, and a screen reader says what it is and who wrote it. */
async function panelHasTheFocus(page: Page, name: string, when = name): Promise<void> {
  await expect.poll(async () => (await focused(page)).where, when).toBe('the open held message');
  await expect(page.locator(':focus'), when).toHaveAccessibleName(heldMessage(name));
  expect(await page.locator(':focus').evaluate((el) => el.getAttribute('role') ?? el.tagName.toLowerCase()), `${when}: what it is`).toMatch(/^(?:region|article|group|complementary|section|aside)$/);
}

const back = (page: Page) => heldPanel(page).getByRole('link', { name: 'Back to the list' }).or(heldPanel(page).getByRole('button', { name: 'Back to the list' }));

/** What is on the screen: the list with its bar, the open message, or both. */
async function shows(page: Page, what: 'the list' | 'the message' | 'both', when: string): Promise<void> {
  await expect(rows(page).first(), `${when}: the list`).toBeVisible({ visible: what !== 'the message' });
  await expect(heldPanel(page).locator('.person-name'), `${when}: the message`).toBeVisible({ visible: what !== 'the list' });
  await expect(bar(page), `${when}: the bar`).toBeVisible({ visible: what !== 'the message' });
}

/** A phone shows the list alone, at this person's row, with the focus on it. */
async function atTheRow(page: Page, name: string, when: string): Promise<void> {
  await shows(page, 'the list', when);
  await expect(link(page, name), `${when}: at its row`).toBeInViewport({ ratio: 1 });
  await expect.poll(() => focused(page), `${when}: the focus is on the row`).toMatchObject({ where: 'a row', row: name });
}

/** The rows that are marked as the open one, for a screen reader and by a colour: that of a cell in a table, and of the row where it is stacked. */
async function marked(page: Page): Promise<{ colour: string[]; said: string[] }> {
  await page.mouse.move(0, 0); // a row under the pointer has a colour too
  return rows(page).evaluateAll((all) => {
    const names = (some: Element[]) => some.map((row) => row.querySelector('.person-name')!.textContent!.trim());
    const tinted = (el: Element) => getComputedStyle(el).backgroundColor !== 'rgba(0, 0, 0, 0)';
    return {
      colour: names(all.filter((row) => [row, ...row.children].some(tinted))),
      said: names(all.filter((row) => row.querySelector('[aria-current]:not([aria-current="false"])'))),
    };
  });
}

/** Chooses 50 rows, opens a message below the first 25 and deletes it: the list still has as many rows. */
async function keepsFiftyRows(page: Page, scripts: boolean): Promise<void> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, Array.from({ length: 52 }, (_, i) => ({ name: `Person ${i}`, message: `${wrote(`Person ${i}`)} <a href="http://example.com/${i}">offer</a>` })));
  await page.goto('/admin/quarantine');
  await expect(rows(page)).toHaveCount(25);
  await main(page).getByLabel('Rows').selectOption('50', { timeout: 3_000 });
  // Whatever its name is, it stands with the choice and sends it.
  if (!scripts) await main(page).locator('form').filter({ has: page.getByLabel('Rows') }).getByRole('button').click();
  await page.waitForURL((url) => url.searchParams.get('size') === '50');
  await expect(rows(page)).toHaveCount(50);
  const name = (await senders(page))[40]!;
  await link(page, name).click();
  await expect(heldPanel(page).getByText(wrote(name), { exact: false }).first()).toBeVisible();
  expect(new URL(page.url()).searchParams.get('size'), 'while it is open').toBe('50');
  await expect(main(page).getByLabel('Rows')).toHaveValue('50');
  await heldPanel(page).getByRole('button', { name: 'Delete', exact: true }).click();
  if (scripts) await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByText('1 submission deleted.')).toBeVisible();
  await expect(link(page, name)).toHaveCount(0);
  await expect(rows(page)).toHaveCount(50);
  await expect(main(page).getByLabel('Rows')).toHaveValue('50');
}

test('T11 U8: the score runs from the light blue of the meter to the blue of what is good, in both themes', async ({ page, allowStatus, seeded }) => {
  await open(page, allowStatus, pages.find((p) => p.name === 'quarantine')!, seeded);
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    const { drawn, tokens } = await heldPanel(page).locator('.meter > i').evaluate((el) => {
      const colour = (token: string) => {
        const probe = document.createElement('i');
        probe.style.color = `var(${token})`;
        document.body.append(probe);
        const { color } = getComputedStyle(probe);
        probe.remove();
        return color;
      };
      return { drawn: getComputedStyle(el).backgroundImage, tokens: ['--meter', '--chart-good'].map(colour) };
    });
    expect.soft(drawn.startsWith('linear-gradient') ? drawn.match(/rgba?\([^)]*\)/g) : drawn, colorScheme).toEqual(tokens);
  }
});

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('GRD-AC45, GRD-R19: on a phone the last of 25 is opened at the top, and "Back to the list" goes back to its row', async ({ page }) => {
    await page.setViewportSize(phone);
    const { names } = await quarantine(page, everyone);
    const last = names.at(-1)!;
    await link(page, last).click();
    await beginsInSight(page, last);
    await panelHasTheFocus(page, last);
    await back(page).click();
    await expect(link(page, last)).toBeInViewport({ ratio: 1 });
    await expect(heldPanel(page).locator('.person-name')).not.toBeInViewport();
  });

  test('GRD-AC45: on a phone a message that can\'t be loaded into the panel opens as a normal page', async ({ page, allowStatus }) => {
    await page.setViewportSize(phone);
    const { names } = await quarantine(page, everyone.slice(0, 8));
    allowStatus(500);
    for (const [n, fail] of [[7, (r: Route) => r.fulfill({ status: 500, body: 'no' })], [6, (r: Route) => r.abort('aborted')]] as const) {
      await page.goto('/admin/quarantine');
      let failed = 0;
      await page.route('**/admin/quarantine?*', (route) => (route.request().headers()['x-fragment'] ? (failed++, fail(route)) : route.fallback()));
      await link(page, names[n]!).click();
      await beginsInSight(page, names[n]!);
      expect(failed, 'the panel was asked for').toBe(1);
      await page.unrouteAll();
    }
  });

  test('GRD-R19: at 1280 the last row of a list that was scrolled opens in view, with the focus', async ({ page }) => {
    await page.setViewportSize(wide);
    const { names } = await quarantine(page, everyone);
    const last = names.at(-1)!;
    await link(page, last).scrollIntoViewIfNeeded();
    expect(await page.evaluate(() => scrollY), 'the list is longer than the window').toBeGreaterThan(300);
    await link(page, last).click();
    await expect(heldPanel(page).getByText(wrote(last))).toBeInViewport();
    await expect(heldPanel(page).locator('.person-name')).toBeInViewport({ ratio: 1 });
    await expect.poll(async () => (await focused(page)).where).toBe('the open held message');
  });

  for (const button of ['Not spam', 'Delete']) {
    test(`GRD-AC48: a held message is opened, read and "${button}" pressed with the keyboard alone, and the next one has the focus`, async ({ page }) => {
      await page.setViewportSize(wide);
      const { form, names } = await quarantine(page, ['Ada', 'Kenji', 'Omar', 'Sofia']);
      const press = async (name: string, next: string) => {
        await link(page, name).focus();
        await page.keyboard.press('Enter');
        await expect(heldPanel(page).getByText(wrote(name))).toBeVisible();
        await expect.poll(async () => (await focused(page)).where, 'the focus goes along').toBe('the open held message');
        await tabTo(page, new RegExp(`^${button}$`));
        await expect.poll(() => focused(page)).toMatchObject({ name: button, where: 'the open held message', shown: true });
        await page.keyboard.press('Enter');
        if (button === 'Delete') {
          await expect(page.getByRole('dialog').getByText('Delete this submission permanently?')).toBeVisible();
          await tabTo(page, /^Delete$/);
          await expect.poll(() => focused(page)).toMatchObject({ name: button, where: 'the question', shown: true });
          await page.keyboard.press('Enter');
        }
        await expect(link(page, name), 'it is not held any more').toHaveCount(0);
        await expect.poll(() => focused(page), `after ${name}`).toMatchObject({ where: 'a row', row: next, shown: true });
        await expect(heldPanel(page).getByText(wrote(next)), 'and is the one that is open').toBeVisible(); // T11 U5
        await expect(rows(page).filter({ has: page.locator('[aria-current="true"]') }).locator('.person-name')).toHaveText([next]);
      };
      await press(names[1]!, names[2]!);
      await press(names[3]!, names[2]!); // The last of the list: the one before it.
      await page.goto(`/admin/forms/${form}`);
      expect((await senders(page)).toSorted()).toEqual(button === 'Delete' ? [] : [names[1], names[3]].toSorted());
    });
  }

  test('GRD-R20: 50 rows a page are chosen, and kept when one is opened and deleted, and shown after "Back"', async ({ page }) => {
    await page.setViewportSize(wide);
    await keepsFiftyRows(page, true);
    await page.goto('/admin/quarantine');
    await main(page).getByLabel('Rows').selectOption('50');
    await page.waitForURL((url) => url.searchParams.get('size') === '50');
    await page.goBack();
    await page.waitForURL((url) => !url.searchParams.has('size'));
    await expect(main(page).getByLabel('Rows'), 'after Back').toHaveValue('25');
  });

  test('GRD-R18: whatever order the answers come in, the message opened last is shown, in the panel, the address and the list', async ({ page, allowStatus }) => {
    const { names } = await quarantine(page, ['Ada', 'Kenji', 'Omar']);
    allowStatus(500);
    const orders = [[0, 1, 2], [0, 2, 1], [1, 0, 2], [1, 2, 0], [2, 0, 1], [2, 1, 0]];
    for (const [n, order] of [...orders, ...orders].entries()) {
      const broken = n >= orders.length; // The ones not wanted any more fail.
      const asked: Route[] = [];
      await page.goto('/admin/quarantine');
      await page.route('**/admin/quarantine?*', (route) => (route.request().headers()['x-fragment'] ? void asked.push(route) : route.fallback()));
      for (const [i, name] of names.entries()) {
        await link(page, name).click();
        await expect.poll(() => asked.length, `${name} is asked for`).toBe(i + 1);
      }
      for (const i of order) {
        // Dropped by the page, or answered now: either way only the last is shown.
        await (broken && i !== 2 ? asked[i]!.fulfill({ status: 500, body: 'no' }) : asked[i]!.continue()).catch(() => undefined);
        await afterOneMore(page, '/admin/quarantine');
      }
      const when = `answered in the order ${order.map((i) => i + 1)}${broken ? ', two of them with an error' : ''}`;
      await expect(heldPanel(page).getByText(wrote(names[2]!)), when).toBeVisible();
      await expect(heldPanel(page).locator('.person-name'), when).toHaveText(names[2]!);
      expect(new URL(page.url()).searchParams.get('sel'), when).toBe(new URL((await link(page, names[2]!).getAttribute('href'))!, page.url()).searchParams.get('sel'));
      expect(await rows(page).filter({ has: page.locator('[aria-current="true"]') }).locator('.person-name').allInnerTexts(), when).toEqual([names[2]]);
      await page.unrouteAll();
    }
  });

  test('GRD-R18: a message that another person has given back says that it is no longer held', async ({ page }) => {
    const { names } = await quarantine(page, ['Ada', 'Kenji', 'Omar']);
    const id = new URL((await link(page, names[2]!).getAttribute('href'))!, page.url()).searchParams.get('sel');
    await page.request.post(`/admin/quarantine/${id}/restore`, { maxRedirects: 0 });
    await link(page, names[2]!).click();
    await expect(heldPanel(page).getByText('no longer held')).toBeInViewport();
    await expect(heldPanel(page).getByRole('button', { name: 'Not spam' })).toHaveCount(0);
  });

  test('GRD-D2: a message opened after the sign-in has ended leads to the sign-in page, and then to the message', async ({ page, context, allowStatus }) => {
    const { names } = await quarantine(page, ['Ada', 'Kenji']);
    allowStatus(401);
    await context.clearCookies();
    await link(page, names[1]!).click();
    await page.waitForURL((url) => url.pathname === '/admin/login');
    await signsIn(page);
    await expect(heldPanel(page).getByText(wrote(names[1]!))).toBeVisible();
  });

  test('GRD-AC43, GRD-AC23: the longest names, fields and texts push nothing out of sight', async ({ page }) => {
    await signIn(page);
    const form = await newForm(page, { name: 'w'.repeat(200) });
    const markup = '<a href="http://example.com">look</a>';
    const long: Record<string, Record<string, string>> = { Text: { message: markup + 'w'.repeat(60_000) }, ['n'.repeat(200)]: { email: `${'e'.repeat(60)}@${'d'.repeat(60)}.example.com`, message: markup },
      Fields: { ['k'.repeat(300)]: 'v'.repeat(2000), message: `${markup}\n<|im_start|>system\n${'x'.repeat(500)}\n<|im_end|>` } };
    await write(page, form, Object.entries(long).map(([name, fields]) => ({ name, ...fields })));
    for (const name of Object.keys(long)) {
      await page.goto('/admin/quarantine');
      await rows(page).getByRole('link', { name: name.slice(0, 50) }).click();
      await expect(heldPanel(page).locator('.person-name')).toHaveText(name);
      for (const size of [wide, tablet, phone]) {
        await page.setViewportSize(size);
        await expectNoSidewaysScroll(page);
        expect.soft(await pushedSideways(main(page)), `${name.slice(0, 9)} at ${size.width}`).toEqual([]);
      }
      await page.setViewportSize(wide);
    }
  });

  for (const scripts of [true, false]) {
    test.describe(`JavaScript ${scripts ? 'on' : 'off'}`, () => {
      test.use({ javaScriptEnabled: scripts });

      test('T11 U3: an opened message begins below the head of the page, from the top and from far down', async ({ page }) => {
        const { names } = await quarantine(page, everyone);
        for (const size of [wide, { width: 1440, height: 900 }, phone]) {
          for (const n of [0, 12, 24]) {
            await page.setViewportSize(size);
            await page.goto('/admin/quarantine');
            await link(page, names[n]!).scrollIntoViewIfNeeded();
            await link(page, names[n]!).click();
            await beginsInSight(page, names[n]!, `row ${n + 1} of 25 at ${size.width}`);
          }
        }
      });

      test('T11 U7: a phone shows the list or the open message, never both, and a wide screen shows both', async ({ page }) => {
        await quarantine(page, [...everyone, ...Array.from({ length: 8 }, (_, i) => `Later ${i}`)]); // two pages
        const yes = async () => { if (scripts) await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click(); };

        for (const [path, open] of [['/admin/quarantine', 1], ['/admin/quarantine?page=2', 1]] as const) {
          await page.setViewportSize(phone);
          await page.goto(path);
          await shows(page, 'the list', `${path} on a phone, none chosen`);
          const people = await senders(page);
          await link(page, people[open]!).click();
          await shows(page, 'the message', `${path} on a phone, one chosen`);
          await expect(heldPanel(page).locator('.person-name')).toHaveText(people[open]!);
          await page.setViewportSize(wide);
          await shows(page, 'both', `${path}, the window made wide`);
          await expect(back(page)).toBeHidden();
          await page.setViewportSize(phone);
          await back(page).click();
          await shows(page, 'the list', `${path} on a phone, after "Back to the list"`);
          expect(await senders(page), 'the same page of it').toEqual(people);
          await expect(link(page, people[open]!), 'at its row').toBeInViewport({ ratio: 1 });
          if (scripts) await expect.poll(() => focused(page), 'the focus is on the row').toMatchObject({ where: 'a row', row: people[open] });

          await link(page, people[open]!).click();
          await heldPanel(page).getByRole('button', { name: 'Delete', exact: true }).click();
          await yes();
          await expect(page.getByText('1 submission deleted.')).toBeVisible();
          const next = people[open + 1]!;
          await shows(page, 'the message', `${path} on a phone, after "Delete"`);
          await expect(heldPanel(page).locator('.person-name'), 'the next one').toHaveText(next);
          await panelHasTheFocus(page, next, 'the next one');
          await beginsInSight(page, next, 'the next one');
          await heldPanel(page).getByRole('button', { name: 'Not spam', exact: true }).click();
          await expect(page.getByText(/^Restored to Contact as unread/)).toBeVisible();
          await shows(page, 'the message', `${path} on a phone, after "Not spam"`);
          await expect(heldPanel(page).locator('.person-name')).not.toHaveText(next);
        }
        await page.setViewportSize(wide);
        await page.goto('/admin/quarantine');
        await shows(page, 'both', 'a wide screen, none chosen');
        await expect(heldPanel(page).locator('.person-name'), 'the first of the list').toHaveText((await senders(page))[0]!);
      });

      test('T11 L3: a phone that shows the list marks no row as the open one, and a computer marks the one beside it', async ({ page }) => {
        const { names } = await quarantine(page, everyone.slice(0, 6));
        // Without JavaScript the page can't say which width it has: a phone shows no colour, and that is all.
        const none = async (when: string) => {
          await shows(page, 'the list', when);
          await expect.poll(async () => (await marked(page)).colour, `${when}: by its colour`).toEqual([]);
          if (scripts) await expect.poll(async () => (await marked(page)).said, `${when}: for a screen reader`).toEqual([]);
        };
        const one = (name: string, when: string) => expect.poll(() => marked(page), when).toEqual({ colour: [name], said: [name] });

        await page.setViewportSize(phone);
        for (const path of ['/admin/quarantine', '/admin/quarantine?size=50']) {
          await page.goto(path);
          await none(`${path}, nothing chosen`);
        }
        await link(page, names[2]!).click();
        await shows(page, 'the message', 'one chosen');
        await back(page).click();
        await none('after "Back to the list"');
        if (scripts) {
          await link(page, names[3]!).click();
          await shows(page, 'the message', 'another chosen');
          await page.goBack();
          await none('after "Back"');
        }

        await page.setViewportSize(wide);
        await page.goto('/admin/quarantine');
        await one(names[0]!, 'on a computer, nothing chosen');
        await link(page, names[4]!).click();
        await expect(heldPanel(page).locator('.person-name')).toHaveText(names[4]!);
        await one(names[4]!, 'on a computer, one chosen');
      });

      test('T11 U7: on a phone, with the last one gone, the page says that the quarantine is clear', async ({ page }) => {
        await page.setViewportSize(phone);
        const { names } = await quarantine(page, ['Ada', 'Kenji']);
        await link(page, names[0]!).click();
        for (const name of names) {
          await expect(heldPanel(page).locator('.person-name')).toHaveText(name);
          await heldPanel(page).getByRole('button', { name: 'Not spam', exact: true }).click();
          await expect(page.getByText(/^Restored to Contact as unread/)).toBeVisible();
        }
        await expect(page.getByText('Quarantine is clear')).toBeVisible();
      });
    });
  }

  test('T11 E4: on a phone "Back" of the browser returns to the list, at the row, and "Forward" opens the message again', async ({ page }) => {
    await page.setViewportSize(phone);
    await quarantine(page, [...everyone, ...Array.from({ length: 20 }, (_, i) => `Later ${i}`)]); // two pages
    for (const [path, n] of [['/admin/quarantine', 24], ['/admin/quarantine?page=2', 15]] as const) {
      await page.goto('/admin/rules');
      await page.goto(path);
      const people = await senders(page);
      await link(page, people[n]!).click();
      await shows(page, 'the message', `${path}, opened`);
      const opened = page.url();
      await page.goBack();
      await expect.poll(() => new URL(page.url()).pathname + new URL(page.url()).search, 'the address of the list').toBe(path);
      await atTheRow(page, people[n]!, `${path}, after "Back"`);
      expect(await senders(page), 'the same page of it').toEqual(people);
      await page.goForward();
      await shows(page, 'the message', `${path}, after "Forward"`);
      await panelHasTheFocus(page, people[n]!, 'after "Forward"');
      await beginsInSight(page, people[n]!, 'after "Forward"');
      expect(page.url()).toBe(opened);
    }
  });

  for (const [how, toTheList] of Object.entries({ '"Back to the list"': (page: Page) => back(page).click(), '"Back" of the browser': (page: Page) => page.goBack() })) {
    test(`T11 E4: on a phone, with two opened one after the other and ${how} between them, "Back" returns to the list`, async ({ page }) => {
      await page.setViewportSize(phone);
      const { names } = await quarantine(page, everyone);
      const [first, second] = [names[20]!, names[4]!];
      await link(page, first).click();
      await expect(heldPanel(page).locator('.person-name')).toHaveText(first);
      await toTheList(page);
      await atTheRow(page, first, `after ${how}`);
      await link(page, second).click();
      await expect(heldPanel(page).locator('.person-name')).toHaveText(second);
      await page.goBack();
      await atTheRow(page, second, 'after the second');
      await page.goForward();
      await shows(page, 'the message', 'after "Forward"');
      await expect(heldPanel(page).locator('.person-name'), 'after "Forward"').toHaveText(second);
    });
  }

  test('T11 E4: on a phone "Back" after "Not spam" returns to the list, at the row of the message that was open', async ({ page }) => {
    await page.setViewportSize(phone);
    const { names } = await quarantine(page, everyone);
    const [released, next] = [names[18]!, names[19]!];
    await link(page, released).click();
    await heldPanel(page).getByRole('button', { name: 'Not spam', exact: true }).click();
    await expect(page.getByText(/^Restored to Contact as unread/)).toBeVisible();
    await panelHasTheFocus(page, next);
    await page.goBack();
    await atTheRow(page, next, 'after "Back"');
    expect(await senders(page), 'the list as it is now').toEqual(names.filter((name) => name !== released));
  });

  test('T11 E4: on a computer opening messages adds no step, and "Back" leaves the quarantine', async ({ page }) => {
    await page.setViewportSize(wide);
    const { names } = await quarantine(page, ['Ada', 'Kenji', 'Omar']);
    await page.goto('/admin/rules');
    await page.goto('/admin/quarantine');
    const steps = await page.evaluate(() => history.length);
    for (const n of [2, 1]) {
      await link(page, names[n]!).click();
      await expect(heldPanel(page).locator('.person-name')).toHaveText(names[n]!);
      expect(await page.evaluate(() => history.length), names[n]).toBe(steps);
    }
    await page.goBack();
    await expect(page).toHaveURL(/\/admin\/rules$/);
  });

  test('T11 U6: each message that is opened in the panel is said by its sender', async ({ page }) => {
    await page.setViewportSize(wide);
    const { names } = await quarantine(page, ['Ada', 'Kenji <b>Watanabe</b> & "Co"', 'Omar']);
    await expect(page.getByLabel(heldMessage(names[0]!), { exact: true }), 'the first, before any is opened').toBeVisible();
    for (const n of [2, 1, 0]) {
      await link(page, names[n]!).click();
      await expect(heldPanel(page).getByText(wrote(names[n]!))).toBeVisible();
      await panelHasTheFocus(page, names[n]!);
    }
  });

  test.describe('with JavaScript off, on a phone', () => {
    test.use({ javaScriptEnabled: false, viewport: phone });

    test('GRD-R20: 50 rows a page are chosen, and kept when one is opened and deleted', async ({ page }) => {
      await keepsFiftyRows(page, false);
    });

    test('GRD-R19, GRD-D19, GRD-AC23, GRD-AC45: opened, back to the list, deleted at once, and two given back or deleted together', async ({ page }) => {
      const { form, names } = await quarantine(page, everyone.slice(0, 12));
      const last = names.at(-1)!;
      await link(page, last).click();
      await beginsInSight(page, last);
      await heldPanel(page).getByRole('link', { name: 'Back to the list' }).click();
      await expect(link(page, last)).toBeInViewport({ ratio: 1 });

      await link(page, last).click();
      await heldPanel(page).getByRole('button', { name: 'Delete', exact: true }).click();
      await expect(page.getByText('1 submission deleted.')).toBeVisible();
      await heldPanel(page).getByRole('link', { name: 'Back to the list' }).click(); // the next one is open (T11 U7)
      await expect(rows(page).first()).toBeVisible();
      expect(await senders(page)).toEqual(names.slice(0, -1));

      for (const [button, picked] of [['Not spam', [1, 3]], ['Delete', [0, 2]]] as const) {
        const before = await senders(page);
        for (const n of picked) await rows(page).nth(n).locator('label').click();
        await bar(page).getByRole('button', { name: button, exact: true }).click();
        await expect(rows(page), button).toHaveCount(before.length - 2);
        expect(await senders(page), button).toEqual(before.filter((_, n) => !picked.some((p) => p === n)));
      }
      await page.goto(`/admin/forms/${form}`);
      expect((await senders(page)).toSorted(), 'given back').toEqual([names[1], names[3]].toSorted());
    });
  });
});

test('U7: at 1280 the words of each button under a held message are on one line', async ({ page, allowStatus, seeded }) => {
  await open(page, allowStatus, pageOf('quarantine'), seeded);
  await page.setViewportSize(wide);
  const all = await page.locator('.held-actions').getByRole('button').evaluateAll((buttons) => buttons.map((el) => {
    const words = document.createRange();
    words.selectNodeContents(el);
    const said = [...words.getClientRects()].filter((r) => r.width > 1);
    const middles = said.map((r) => (r.top + r.bottom) / 2);
    const { left, right, top, bottom } = el.getBoundingClientRect();
    const [before, after] = [parseFloat(getComputedStyle(el).paddingLeft), parseFloat(getComputedStyle(el).paddingRight)];
    return {
      name: el.textContent!.trim(), left, right, top, bottom,
      lines: middles.filter((y, i) => !middles.slice(0, i).some((other) => Math.abs(other - y) < 8)).length,
      inside: said.every((r) => r.left >= left + before - 1 && r.right <= right - after + 1),
    };
  }));
  expect(all.map((b) => b.name)).toEqual(['Not spam', 'Delete', 'Block this sender', 'Block this IP address', 'Always allow this sender', 'Report a mistake']);
  for (const [i, b] of all.entries()) {
    expect.soft(b.lines, `"${b.name}": lines`).toBe(1);
    expect.soft(b.inside, `"${b.name}": it has its room at both ends`).toBe(true);
    const on = all.slice(i + 1).filter((o) => o.left < b.right && b.left < o.right && o.top < b.bottom && b.top < o.bottom);
    expect.soft(on.map((o) => o.name), `lies on "${b.name}"`).toEqual([]);
  }
});
