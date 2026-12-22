import type { Locator, Page } from '@playwright/test';
import { expectFitForAFinger, expectNoSidewaysScroll, fitsAndCanBeRead, phone, pushedSideways, wide } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { focused, scrolling } from './support/read.ts';
import { letIn } from './support/letin.ts';
import { naming, withoutMarks } from './support/naming.ts';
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

/** With a file there it is the one thing to do on the page, and says what it does with it. */
async function expectReadyToRestore(button: Locator): Promise<void> {
  await expect(button).toHaveText('Restore this copy');
  await expect(button).toBeEnabled();
  await expect(button).toHaveClass(/(^|\s)btn-primary(\s|$)/);
  await expect(button).not.toHaveClass(/btn-danger/);
}

test('GRD-AC28: a file dropped beside the field is not opened by the browser, and one dropped on it is picked', async ({ page }) => {
  await signIn(page);
  await page.goto('/admin/backups');
  const drop = (on: Locator, name: string) =>
    on.evaluate((el, name) => {
      const dataTransfer = new DataTransfer();
      dataTransfer.items.add(new File(['x'], name));
      // A browser opens the file when nobody says otherwise, in either of the two.
      return ['dragover', 'drop'].filter((type) => el.dispatchEvent(new DragEvent(type, { dataTransfer, bubbles: true, cancelable: true })));
    }, name);
  const restore = main(page).getByRole('button', { name: /^Restore/ });
  for (const place of ['html', 'body', 'aside', 'main', 'main h1', 'main .card', 'main form .card-title']) {
    expect(await drop(page.locator(place).first(), 'beside.db'), `left to the browser on ${place}`).toEqual([]);
    await expect(restore, `nothing is picked by a drop on ${place}`).toBeDisabled();
  }
  expect(await drop(page.locator('[data-dropzone]'), 'my-copy.db'), 'left to the browser on the field').toEqual([]);
  await expect(page.getByText('my-copy.db')).toBeVisible();
  await expectReadyToRestore(restore);
});

for (const [missing, subject, text, says] of [['subject', '   ', 'Today.', 'Type a subject.'], ['text', 'We open', ' \n ', 'Type a text.']] as const) {
  test(`GRD-AC27: an email with only blanks as its ${missing} is not asked about, and the page says what is missing`, async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/waitlists/${seeded.waitlist.id}/broadcast`);
    let asked = 0;
    await page.exposeFunction('askedNow', () => void asked++);
    await page.evaluate(() => {
      const show = HTMLDialogElement.prototype.showModal;
      HTMLDialogElement.prototype.showModal = function () {
        (window as unknown as { askedNow(): void }).askedNow();
        show.call(this);
      };
    });
    await main(page).getByLabel('Subject').fill(subject);
    await main(page).getByLabel('Text').fill(text);
    await main(page).getByRole('button', { name: 'Send to 1 person' }).click();
    await expect(page.getByText(says)).toBeVisible();
    expect(asked, 'questions asked').toBe(0);
  });
}

test('GRD-AC27: blank is the same for the question before an email as for the page that sends it', async ({ page, seeded }) => {
  await signIn(page);
  const path = `/admin/waitlists/${seeded.waitlist.id}/broadcast`;
  await page.goto(path);
  // Whatever is a space, a control character or can't be seen, and some that only look blank.
  const all = Array.from({ length: 0xffff }, (_, i) => String.fromCharCode(i + 1)).filter((c) => /[\p{Z}\p{Cc}\p{Cf}\u2800\u3164\u115f]/u.test(c) || !c.trim());
  const asks = await page.evaluate((all) => {
    let asked = false;
    HTMLDialogElement.prototype.showModal = () => void (asked = true);
    window.addEventListener('submit', (e) => e.preventDefault()); // after the page's own: nothing is sent
    const text = document.querySelector<HTMLTextAreaElement>('main textarea')!;
    const form = text.form!;
    document.querySelector<HTMLInputElement>('main [name=subject]')!.value = 'News';
    const try_ = (typed: string) => {
      asked = false;
      text.value = typed;
      form.requestSubmit(form.querySelector<HTMLButtonElement>('button[type=submit]'));
      return asked;
    };
    return { text: try_('Today.'), chars: all.map(try_) };
  }, all);
  expect(asks.text, 'it asks before a text is sent').toBe(true);
  // No page shows so many people, so nothing is sent; what is missing is said first.
  const says = async (body: string) => (await (await page.request.post(path, { form: { subject: 'News', body, people: '-1' } })).text()).includes('Type a text.');
  expect(await says('Today.')).toBe(false);
  const other: string[] = [];
  for (let i = 0; i < all.length; i += 20) {
    const some = all.slice(i, i + 20);
    (await Promise.all(some.map(says))).forEach((blank, k) => {
      if (blank === asks.chars[i + k]) other.push(`U+${some[k].charCodeAt(0).toString(16).padStart(4, '0')}: ${blank ? 'blank for the program, and it asks' : 'a text for the program, and it does not ask'}`);
    });
  }
  expect(other).toEqual([]);
  for (const c of ['\ufeff', '\u0085', '\u00a0', '\u3000']) expect(asks.chars[all.indexOf(c)], `asked with U+${c.charCodeAt(0).toString(16)} alone`).toBe(false);
});

test('GRD-AC27: signs of direction in a typed subject do not break out of the question', async ({ page, seeded }) => {
  const signs = '\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069';
  const question = page.getByRole('dialog');
  await signIn(page);
  await page.goto(`/admin/waitlists/${seeded.waitlist.id}/broadcast`);
  await main(page).getByLabel('Subject').fill(`We${signs} open\u2069\u202e today`);
  await main(page).getByLabel('Text').fill('Come.');
  await main(page).getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(question).toBeVisible();
  const words = await question.evaluate((el) => [...el.querySelectorAll('h2, p, button')].map((one) => one.textContent).join('\n'));
  expect(words.replace(/\u2068([^\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]*)\u2069/g, '$1'), 'signs beside those around the subject').not.toMatch(/[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/);
  expect(withoutMarks(words), 'and its words are all there').toContain('We open today');
});

test('GRD-AC20: the words that were searched for are not bolder than the sentence they stand in', async ({ page }) => {
  await signIn(page);
  await page.goto('/admin/search?q=zzqxnothing');
  const weight = await main(page).getByText('zzqxnothing').first().evaluate((el) => getComputedStyle(el).fontWeight);
  expect(weight).toBe('400');
});

test('GRD-AC27: what was sent before has its title in bold, and a link to open it', async ({ page, seeded }) => {
  await signIn(page);
  await page.goto(`/admin/waitlists/${seeded.waitlist.id}/broadcast`);
  const weight = await main(page).getByText(seeded.broadcast.subject, { exact: true }).evaluate((el) => Number(getComputedStyle(el).fontWeight));
  expect(weight).toBeGreaterThanOrEqual(600);
  await main(page).getByRole('link', { name: /^Open/ }).click();
  await expect(main(page).getByRole('heading', { name: seeded.broadcast.subject })).toBeVisible();
});

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('GRD-AC27: without a mail server the question says that nobody will get the email', async ({ page, ownApp }) => {
    const d = await seed(ownApp);
    await signIn(page);
    await page.goto(`/admin/waitlists/${d.waitlist.id}/broadcast`);
    await main(page).getByLabel('Subject').fill('We open');
    await main(page).getByLabel('Text').fill('Today.');
    await main(page).getByRole('button', { name: 'Send to 1 person' }).click();
    const question = page.getByRole('dialog');
    await expect(question).toContainText(/not set up on this server/i);
    await expect(question).toContainText(/nobody will get it/i);
  });

  test('GRD-AC27: from page to page of the people the columns stand still', async ({ page }) => {
    await signIn(page);
    const made = await page.request.post('/admin/waitlists/new', { form: { name: 'Launch' }, maxRedirects: 0 });
    const id = /\/waitlists\/([^/]+)\/edit$/.exec(made.headers().location)![1];
    for (let i = 1; i <= 60; i++) {
      // Short ones on the first page, long ones on the next, and none on the last.
      const [name, email] = i <= 25 ? ['Al', `p${i}@a.example`] : i <= 50 ? ['A much longer name than any before', `someone-with-a-long-address-${i}@a-long-host.example.com`] : ['', `p${i}@a.example`];
      await page.request.post(`/w/${id}`, { form: { email, name }, maxRedirects: 0 });
    }
    const seen: number[][] = [];
    for (const at of [1, 2, 3]) {
      await page.goto(`/admin/waitlists/${id}?page=${at}`);
      seen.push(await main(page).locator('.list th').evaluateAll((all) => all.map((th) => Math.round(th.getBoundingClientRect().left))));
    }
    expect(seen[0].length).toBeGreaterThan(2);
    expect(seen, 'where each column starts, on each page').toEqual([seen[0], seen[0], seen[0]]);
  });

  test('GRD-AC27, GRD-AC28: on a phone what can be done with a row is at its top right, and its values on the right', async ({ page, ownApp }) => {
    const d = await seed(ownApp);
    await page.setViewportSize(phone);
    await signIn(page);
    await letIn(page, d);
    const failed = `/admin/waitlists/${d.waitlist.id}/broadcasts/${d.broadcast.id}`;
    // Nothing is set up to send it with, so it fails, soon but not at once.
    await expect.poll(async () => (await (await page.request.get(failed)).text()).replaceAll('<wbr>', ''), 'it was given up').toContain(`${d.waitlist.email}</`);
    for (const [path, lists, button] of [
      [`/admin/waitlists/${d.waitlist.id}`, 1, /^Remove/],
      ['/admin/users', 1, /^Remove/],
      ['/admin/tokens', 2, /^(Revoke|Disconnect)/],
      ['/admin/rules', 1, /^Remove/],
      [failed, 1, null],
    ] as const) {
      await page.goto(path);
      await expect(main(page).locator('.list')).toHaveCount(lists);
      const rows = await main(page).locator('.list tbody tr').evaluateAll((all) =>
        all.map((row) => {
          const box = row.getBoundingClientRect();
          const written = (el: Element) => {
            const range = document.createRange();
            range.selectNodeContents(el);
            return range.getBoundingClientRect();
          };
          const does = row.querySelector('button');
          return {
            first: row.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40),
            does: does?.getAttribute('aria-label') ?? null,
            fromTop: does && does.getBoundingClientRect().top - box.top,
            fromRight: does && box.right - does.getBoundingClientRect().right,
            values: [...row.querySelectorAll('td[data-label]')].map((td) => ({ label: td.getAttribute('data-label'), left: written(td).left - box.left, right: box.right - written(td).right })),
          };
        }));
      expect(rows.length, path).toBeGreaterThan(0);
      if (button) expect(rows.filter((r) => button.test(r.does ?? '')).length, `${path}: rows with a button`).toBeGreaterThan(0);
      for (const row of rows) {
        const at = `${path}: "${row.first}"`;
        if (row.does) {
          expect.soft(row.fromTop, `${at}: px from the top to "${row.does}"`).toBeLessThanOrEqual(16);
          expect.soft(row.fromRight, `${at}: px from the right to "${row.does}"`).toBeLessThanOrEqual(16);
        }
        if (path !== '/admin/rules') expect(row.values.length, at).toBeGreaterThan(0);
        for (const value of row.values) {
          expect.soft(value.left, `${at}: px from the left to the value of "${value.label}", where its label is`).toBeGreaterThan(30);
          // A sentence of several lines ends its lines at a word.
          expect.soft(value.right, `${at}: px from the right to the value of "${value.label}"`).toBeLessThanOrEqual(path === failed ? 60 : 16);
        }
      }
    }
  });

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
    await expectReadyToRestore(restore);
    let sent = 0;
    page.on('request', (r) => (sent += r.method() === 'POST' ? 1 : 0));
    const question = page.getByRole('dialog');
    await restore.click();
    await expect(question.getByRole('heading')).toHaveText('Replace everything?');
    await expect(question).toContainText('Messages that came in before the restore began are replaced too.');
    await expectReadyToRestore(question.getByRole('button').first());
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
    await main(page).getByRole('button', { name: naming('Remove ', 'ann@example.com') }).click();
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
    await main(page).getByRole('button', { name: naming('Remove ', 'omar') }).click();
    await expect(main(page).getByText('omar', { exact: true })).toHaveCount(0);

    await page.goto('/admin/tokens');
    await page.getByRole('link', { name: 'New token' }).first().click();
    await main(page).getByLabel('Name').fill('Script');
    await main(page).getByRole('button', { name: 'Make the token' }).click();
    await expect(page.getByText('Token made. Copy it now, it is shown only once.')).toBeVisible();
    await expectNoSidewaysScroll(page);
    await page.goto('/admin/tokens');
    await main(page).getByRole('button', { name: naming('Revoke ', 'Script') }).click();
    await expect(main(page).getByRole('button', { name: naming('Revoke ', 'Script') })).toHaveCount(0);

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
