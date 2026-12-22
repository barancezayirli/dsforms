import type { Page, Route } from '@playwright/test';
import { expectFitForAFinger, expectNoSidewaysScroll, fitsAndCanBeRead, phone, pushedSideways, tablet, wide } from './support/expect.ts';
import { newForm, write } from './support/made.ts';
import { afterOneMore, open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { focused, tabTo } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The quarantine and the filter rules (T11): what only a browser shows. What they say and do is in
// quarantine_page_test.go, quarantine_actions_test.go and rules_page_test.go, that nothing of a page is gone in
// look.spec.ts, and the questions before a delete in question.spec.ts.

const main = (page: Page) => page.getByRole('main');
const rows = (page: Page) => main(page).locator('tbody tr');
const panel = (page: Page) => page.locator('#held-panel');
const bar = (page: Page) => main(page).locator('.bar');
const link = (page: Page, name: string) => rows(page).getByRole('link', { name, exact: true });
const senders = (page: Page) => rows(page).locator('.person-name').allInnerTexts();
const wrote = (name: string) => `Look at this, from ${name}`;

/** Signs in and opens the quarantine with a held message of each of these people: the form, and them as the list has them. */
async function quarantine(page: Page, people: string[]): Promise<{ form: string; names: string[] }> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, people.map((name, i) => ({ name, email: `person${i}@example.com`, message: `${wrote(name)} <a href="http://example.com/${i}">offer</a>` })));
  await page.goto('/admin/quarantine');
  const names = await senders(page);
  expect(names.toSorted(), 'all are held').toEqual(people.toSorted());
  return { form, names };
}

const everyone = Array.from({ length: 25 }, (_, i) => `Person ${String(i).padStart(2, '0')}`);

/** The panel begins at the top of the window, with who wrote it in sight. */
async function atTheTop(page: Page, name: string): Promise<void> {
  await expect(panel(page).getByText(wrote(name))).toBeVisible();
  await expect(panel(page).locator('.person-name')).toBeInViewport();
  await expect.poll(async () => { const { y } = (await panel(page).boundingBox())!; return y >= -1 && y <= 100 ? 'at the top' : `at ${y}`; }).toBe('at the top');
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
  await expect(panel(page).getByText(wrote(name), { exact: false }).first()).toBeVisible();
  expect(new URL(page.url()).searchParams.get('size'), 'while it is open').toBe('50');
  await expect(main(page).getByLabel('Rows')).toHaveValue('50');
  await panel(page).getByRole('button', { name: 'Delete', exact: true }).click();
  if (scripts) await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByText('1 submission deleted.')).toBeVisible();
  await expect(link(page, name)).toHaveCount(0);
  await expect(rows(page)).toHaveCount(50);
  await expect(main(page).getByLabel('Rows')).toHaveValue('50');
}

test.describe('GRD-AC23, GRD-AC24: it fits, and can be read in both themes', () => {
  for (const entry of pages.filter((p) => ['quarantine', 'quarantine, nothing held', 'rules', 'rules, none'].includes(p.name))) {
    test.describe(entry.data === 'empty' ? 'a new install' : 'an app in use', () => {
      if (entry.data === 'empty') test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
      test(entry.name, async ({ page, allowStatus, seeded }) => {
        await open(page, allowStatus, entry, seeded);
        await fitsAndCanBeRead(page);
        await expectFitForAFinger(main(page), { more: ['select'], atLeast: 1 }); // the last size is a phone's
      });
    });
  }
});

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('GRD-AC45, GRD-R19: on a phone the last of 25 is opened at the top, and "Back to the list" goes back to its row', async ({ page }) => {
    await page.setViewportSize(phone);
    const { names } = await quarantine(page, everyone);
    const last = names.at(-1)!;
    await link(page, last).click();
    await atTheTop(page, last);
    expect((await focused(page)).where, 'the focus goes along').toBe('the open held message');
    await panel(page).getByRole('link', { name: 'Back to the list' }).or(panel(page).getByRole('button', { name: 'Back to the list' })).click();
    await expect(link(page, last)).toBeInViewport({ ratio: 1 });
    await expect(panel(page).locator('.person-name')).not.toBeInViewport();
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
      await atTheTop(page, names[n]!);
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
    await expect(panel(page).getByText(wrote(last))).toBeInViewport();
    await expect(panel(page).locator('.person-name')).toBeInViewport({ ratio: 1 });
    await expect.poll(async () => (await focused(page)).where).toBe('the open held message');
  });

  for (const button of ['Not spam', 'Delete']) {
    test(`GRD-AC48: a held message is opened, read and "${button}" pressed with the keyboard alone, and the next one has the focus`, async ({ page }) => {
      await page.setViewportSize(wide);
      const { form, names } = await quarantine(page, ['Ada', 'Kenji', 'Omar', 'Sofia']);
      const press = async (name: string, next: string) => {
        await link(page, name).focus();
        await page.keyboard.press('Enter');
        await expect(panel(page).getByText(wrote(name))).toBeVisible();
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
      await expect(panel(page).getByText(wrote(names[2]!)), when).toBeVisible();
      await expect(panel(page).locator('.person-name'), when).toHaveText(names[2]!);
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
    await expect(panel(page).getByText('no longer held')).toBeInViewport();
    await expect(panel(page).getByRole('button', { name: 'Not spam' })).toHaveCount(0);
  });

  test('GRD-D2: a message opened after the sign-in has ended leads to the sign-in page, and then to the message', async ({ page, context, allowStatus }) => {
    const { names } = await quarantine(page, ['Ada', 'Kenji']);
    allowStatus(401);
    await context.clearCookies();
    await link(page, names[1]!).click();
    await page.waitForURL((url) => url.pathname === '/admin/login');
    await page.getByLabel('Username').fill('admin');
    await page.getByLabel('Password').fill('admin');
    await page.getByRole('button', { name: 'Log in' }).click();
    await expect(panel(page).getByText(wrote(names[1]!))).toBeVisible();
  });

  test('GRD-AC43, GRD-AC23: the longest names, fields and texts push nothing out of sight', async ({ page }) => {
    await signIn(page);
    const form = await newForm(page, { name: 'w'.repeat(200) });
    const markup = '<a href="http://example.com">look</a>';
    const long = { Text: { message: markup + 'w'.repeat(60_000) }, ['n'.repeat(200)]: { email: `${'e'.repeat(60)}@${'d'.repeat(60)}.example.com`, message: markup },
      Fields: { ['k'.repeat(300)]: 'v'.repeat(2000), message: `${markup}\n<|im_start|>system\n${'x'.repeat(500)}\n<|im_end|>` } };
    await write(page, form, Object.entries(long).map(([name, fields]) => ({ name, ...fields })));
    for (const name of Object.keys(long)) {
      await page.goto('/admin/quarantine');
      await rows(page).getByRole('link', { name: name.slice(0, 50) }).click();
      await expect(panel(page).locator('.person-name')).toHaveText(name);
      for (const size of [wide, tablet, phone]) {
        await page.setViewportSize(size);
        await expectNoSidewaysScroll(page);
        expect.soft(await pushedSideways(main(page)), `${name.slice(0, 9)} at ${size.width}`).toEqual([]);
      }
      await page.setViewportSize(wide);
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
      await atTheTop(page, last);
      await panel(page).getByRole('link', { name: 'Back to the list' }).click();
      await expect(link(page, last)).toBeInViewport({ ratio: 1 });

      await link(page, last).click();
      await panel(page).getByRole('button', { name: 'Delete', exact: true }).click();
      await expect(page.getByText('1 submission deleted.')).toBeVisible();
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
