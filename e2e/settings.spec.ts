import type { Page } from '@playwright/test';
import { expectFitForAFinger, expectNoSidewaysScroll, fitsAndCanBeRead, phone, pushedSideways, wide } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { focused, scrolling } from './support/read.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// Waitlists, users, tokens, backups and letting an app in (T13): what only a browser shows. What the pages say is in
// waitlist_*_test.go, users_page_test.go, tokens_page_test.go and backups_page_test.go, and that nothing of a page is
// gone in look.spec.ts.

const main = (page: Page) => page.getByRole('main');
const password = 'a new long password';

const items: Record<string, string> = {
  'waitlists, none': 'GRD-AC27', 'new waitlist': 'GRD-AC27', waitlists: 'GRD-AC27', waitlist: 'GRD-AC27', 'waitlist, no signups': 'GRD-AC27',
  'waitlist settings': 'GRD-AC27', 'new email to a waitlist': 'GRD-AC27', 'email to a waitlist': 'GRD-AC27',
  'tokens, none': 'GRD-AC28', 'new user': 'GRD-AC28', 'new token': 'GRD-AC28', account: 'GRD-AC28', backups: 'GRD-AC28', users: 'GRD-AC28', tokens: 'GRD-AC28',
  consent: 'GRD-AC28', 'consent, app not registered': 'GRD-AC28',
};

for (const data of ['empty', 'seeded'] as const) {
  test.describe(data, () => {
    if (data === 'empty') test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
    for (const entry of pages.filter((p) => p.data === data && p.name in items)) {
      test(`${items[entry.name]}: ${entry.name}: it fits, can be read in both themes, and on a phone every link and button is 44 px`, async ({ page, allowStatus, seeded }) => {
        await open(page, allowStatus, entry, seeded);
        await fitsAndCanBeRead(page);
        await page.setViewportSize(phone);
        await expectFitForAFinger(main(page), { atLeast: entry.status === 200 ? 1 : 0 });
        expect(await pushedSideways(main(page)), 'cut, or scrolled by itself').toEqual([]);
      });
    }
  });
}

test.describe('on a phone', () => {
  test.use({ viewport: phone });

  test("GRD-AC27: a waitlist's example code is scrolled with the keyboard", async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/waitlists/${seeded.waitlist.id}/edit`);
    const box = await scrolling(main(page).getByText(/<form method="POST"/).last());
    if (!box) return; // It wraps, so all of it can be read.
    expect(await box.evaluate((el) => (el as HTMLElement).tabIndex), 'Tab reaches it in every browser').toBe(0);
    await box.focus();
    await page.keyboard.press('ArrowRight');
    await expect.poll(() => box.evaluate((el) => el.scrollLeft), 'the right arrow moves it').toBeGreaterThan(0);
  });
});

for (const [name, path, fill, button, first, says] of [
  ['a new waitlist', '/admin/waitlists/new', { Name: '   ', 'Page after joining': 'shop.example/joined' }, 'Create waitlist', 'Name', ['Type a name.', 'Redirect must be a full http(s) URL']],
  ['a new user', '/admin/users/new', { 'User name': 'admin', Password: 'short', 'The same password again': 'short' }, 'Add user', 'User name', ['There is already a user with this name.', 'Too short.']],
  ['a new password', '/admin/account', { 'Current password': 'wrong', 'New password': 'short', 'The same password again': 'other' }, 'Save password', 'Current password', ['This is not your current password.', 'Too short.', 'Passwords do not match.']],
] as const) {
  test(`GRD-AC27, GRD-AC28: ${name} with mistakes: all are said at once, and the first has the focus`, async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    await page.goto(path);
    for (const [label, value] of Object.entries(fill)) await main(page).getByLabel(label, { exact: true }).fill(value);
    await main(page).getByRole('button', { name: button }).click();
    for (const one of says) await expect(page.getByText(one)).toBeVisible();
    await expect(main(page).getByLabel(first, { exact: true }), 'the first mistake').toBeFocused();
    expect((await focused(page)).shown, 'and it can be seen that it has it').toBe(true);
    await fitsAndCanBeRead(page);
  });
}

test('GRD-AC28: how strong a password is has room of its own, also beside the ring of the field', async ({ page }) => {
  await signIn(page);
  for (const [path, label] of [['/admin/users/new', 'Password'], ['/admin/account', 'New password']] as const) {
    await page.goto(path);
    const field = main(page).getByLabel(label, { exact: true });
    await field.fill('some words that are long');
    await expect(field).toBeFocused();
    for (const size of [wide, phone]) {
      await page.setViewportSize(size);
      const gaps = await field.evaluate((el) => {
        const s = getComputedStyle(el);
        const ring = s.outlineStyle === 'none' ? 0 : parseFloat(s.outlineWidth) + parseFloat(s.outlineOffset);
        const shadow = Math.max(0, ...[...s.boxShadow.matchAll(/0px 0px 0px ([\d.]+)px/g)].map((m) => Number(m[1])));
        const edge = el.getBoundingClientRect();
        const bars = [...document.querySelectorAll<HTMLElement>('main .field-strength')].filter((b) => b.checkVisibility());
        return bars.map((b) => {
          const box = b.getBoundingClientRect();
          return { wide: box.width, high: box.height, from: box.top >= edge.bottom ? box.top - edge.bottom - Math.max(ring, shadow) : edge.top - box.bottom - Math.max(ring, shadow) };
        });
      });
      expect(gaps.length, `${path}: bars that can be seen`).toBeGreaterThan(0);
      for (const gap of gaps) {
        expect.soft(gap.from, `${path} at ${size.width}: px between the ring and the bar`).toBeGreaterThanOrEqual(2);
        expect.soft(Math.min(gap.wide, gap.high), `${path} at ${size.width}: it is drawn`).toBeGreaterThanOrEqual(2);
      }
    }
  }
});

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('GRD-AC28: a user name of 60 letters wraps on the account page, and the page is no wider', async ({ page }) => {
    const long = 'm'.repeat(60);
    await signIn(page);
    await page.request.post('/admin/users/new', { form: { username: long, password, confirm_password: password } });
    await page.context().clearCookies();
    await signIn(page, { username: long, password });
    for (const path of ['/admin/account', '/admin/users']) {
      await page.goto(path);
      for (const width of [390, 320]) {
        await page.setViewportSize({ width, height: 844 });
        await expectNoSidewaysScroll(page);
        expect(await pushedSideways(main(page)), `${path} at ${width}: cut`).toEqual([]);
      }
    }
    await page.goto('/admin/account');
    const lines = await main(page).getByText(long).first().evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      return new Set([...range.getClientRects()].map((r) => Math.round(r.top))).size;
    });
    expect(lines, 'the name takes more than one line, and is whole').toBeGreaterThan(1);
  });

  test('GRD-AC28: a restore is asked about first, with the messages that will be gone, and only a yes sends the file', async ({ page, ownApp }) => {
    await seed(ownApp);
    await signIn(page);
    const copy = await (await page.request.get('/admin/backups/export')).body();
    await page.goto('/admin/backups');
    const restore = main(page).getByRole('button', { name: /^Restore/ });
    await main(page).locator('input[type=file]').setInputFiles({ name: 'my-copy.db', mimeType: 'application/octet-stream', buffer: copy });
    await expect(page.getByText('my-copy.db'), 'which file was picked').toBeVisible();
    let sent = 0;
    page.on('request', (r) => (sent += r.method() === 'POST' ? 1 : 0));
    const question = page.getByRole('dialog');
    await restore.click();
    await expect(question.getByRole('heading')).toHaveText('Replace everything?');
    await expect(question).toContainText('Messages that came in before the restore began are replaced too.');
    await question.getByRole('button', { name: 'Cancel' }).click();
    await expect(question).toBeHidden();
    expect(sent, 'sent after a no').toBe(0);
    await restore.click();
    await question.getByRole('button').first().click();
    await page.waitForURL('**/admin/login**');
    expect(sent, 'sent after a yes').toBe(1);
  });
});

test.describe('without JavaScript, on a phone, in an app of its own', () => {
  test.use({ ...inOwnApp, javaScriptEnabled: false, viewport: phone });

  test('GRD-R13, GRD-AC27: a waitlist is made, changed, written to and deleted, and a person is removed', async ({ page }) => {
    await signIn(page);
    await page.goto('/admin/waitlists');
    await main(page).getByRole('link', { name: 'Create a waitlist' }).click();
    await main(page).getByLabel('Name').fill('Launch');
    await main(page).getByRole('button', { name: 'Create waitlist' }).click();
    const id = /\/waitlists\/([^/]+)\/edit$/.exec(page.url())![1];
    await main(page).getByLabel('Name').fill('Launch in May');
    await main(page).getByRole('button', { name: 'Save changes' }).click();
    await expect(page.getByText('Saved.', { exact: true })).toBeVisible();
    for (const email of ['ann@example.com', 'bob@example.com']) await page.request.post(`/w/${id}`, { form: { email }, maxRedirects: 0 });
    await page.getByRole('link', { name: 'Signups' }).first().click();
    await main(page).getByRole('button', { name: 'Remove ann@example.com' }).click();
    await expect(main(page).getByText('ann@example.com')).toHaveCount(0);
    await expect(main(page).getByRole('row').filter({ hasText: 'bob@example.com' })).toContainText('#1');
    await page.getByRole('link', { name: 'Write to everyone' }).first().click();
    await main(page).getByLabel('Subject').fill('News');
    await main(page).getByLabel('Text').fill('We open soon.');
    await main(page).getByRole('button', { name: 'Send to 1 person' }).click();
    await expect(main(page).getByText('We open soon.')).toBeVisible();
    await page.goto(`/admin/waitlists/${id}/edit`);
    await main(page).getByRole('button', { name: 'Delete waitlist' }).click();
    await expect(main(page).getByText('No waitlists yet')).toBeVisible();
  });

  test('GRD-R13, GRD-AC28: a user is added and removed, a token made and revoked, and the password changed', async ({ page }) => {
    await signIn(page);
    await page.goto('/admin/users');
    await page.getByRole('link', { name: 'Add user' }).first().click();
    await main(page).getByLabel('User name').fill('omar');
    await main(page).getByLabel('Password', { exact: true }).fill(password);
    await main(page).getByLabel('The same password again').fill(password);
    await main(page).getByRole('button', { name: 'Add user' }).click();
    await main(page).getByRole('button', { name: 'Remove omar' }).click();
    await expect(main(page).getByText('omar', { exact: true })).toHaveCount(0);

    await page.goto('/admin/tokens');
    await page.getByRole('link', { name: 'New token' }).first().click();
    await main(page).getByLabel('Name').fill('Script');
    await main(page).getByRole('button', { name: 'Make the token' }).click();
    await expect(page.getByText('Token made. Copy it now, it is shown only once.')).toBeVisible();
    await expectNoSidewaysScroll(page);
    await page.goto('/admin/tokens');
    await main(page).getByRole('button', { name: 'Revoke Script' }).click();
    await expect(main(page).getByRole('button', { name: 'Revoke Script' })).toHaveCount(0);

    await page.goto('/admin/account');
    await main(page).getByLabel('Current password').fill('admin');
    await main(page).getByLabel('New password').fill(password);
    await main(page).getByLabel('The same password again').fill(password);
    await main(page).getByRole('button', { name: 'Save password' }).click();
    await expect(page.getByText(/Password (updated|changed)\./)).toBeVisible();
  });

  test('GRD-R13: a backup is restored', async ({ page }) => {
    await signIn(page);
    await page.request.post('/admin/waitlists/new', { form: { name: 'In the copy' }, maxRedirects: 0 });
    const copy = await (await page.request.get('/admin/backups/export')).body();
    await page.request.post('/admin/waitlists/new', { form: { name: 'Made after it' }, maxRedirects: 0 });
    await page.goto('/admin/backups');
    const file = main(page).locator('input[type=file]');
    await expect(file, 'the field for the file').toBeVisible();
    await file.setInputFiles({ name: 'copy.db', mimeType: 'application/octet-stream', buffer: copy });
    await main(page).getByRole('button', { name: /^Restore/ }).click();
    await page.waitForURL('**/admin/login**');
    await signIn(page);
    await page.goto('/admin/waitlists');
    await expect(main(page).getByText('In the copy')).toBeVisible();
    await expect(main(page).getByText('Made after it')).toHaveCount(0);
  });
});
