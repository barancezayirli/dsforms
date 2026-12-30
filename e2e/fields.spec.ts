import type { Dialog, Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { choose, newForm, type Row } from './support/made.ts';
import { button, field, fieldNames, main, says, standInOrder, tabsTo } from './support/parts.ts';
import { hears } from './support/said.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The fields a form accepts, and its settings in sections (T38 of phase 4): what only a browser shows. What is saved and
// refused is in form_fields_page_test.go and form_sections_test.go, every state of the pages in support/pages.ts, and
// that all of it is done without a script in support/actions.ts.

const notTheirs = 'Name it "email" if it is the address to reply to. Otherwise that is the first field of the kind Email.';
const three: Row[] = [['name', 'text', true], ['email', 'email', true], ['message', 'long', false]];

/** Takes the last row by its handle and lays it down over the first. */
async function moveLastUp(page: Page): Promise<void> {
  const handles = main(page).locator('[data-sorted-handle]').filter({ visible: true });
  await fieldNames(page).nth(1).evaluate((el) => el.scrollIntoView({ block: 'center', behavior: 'instant' })); // the mouse reaches only what is in sight
  const [from, to] = [(await handles.last().boundingBox())!, (await fieldNames(page).first().boundingBox())!];
  await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
  await page.mouse.down();
  await page.mouse.move(from.x + from.width / 2, (from.y + to.y) / 2, { steps: 5 });
  await page.mouse.move(from.x + from.width / 2, to.y + 2, { steps: 5 });
  await page.mouse.up();
}

for (const javaScriptEnabled of [true, false]) {
  test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled });

    test('ACT-AC23, form.fields.any: the rows are shown only while the fields are chosen, and are there again when they are chosen again', async ({ page, ownApp }) => {
      const d = await seed(ownApp);
      await signIn(page);
      await choose(page, d.form.id, three);
      await page.goto(`/admin/forms/${d.form.id}/fields`);
      await expect(fieldNames(page).filter({ visible: true })).toHaveCount(3);
      await main(page).getByText('Accept any field', { exact: true }).click();
      await expect(fieldNames(page).filter({ visible: true })).toHaveCount(0);
      await expect(button(page, 'Add a field')).toBeHidden();
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(main(page).getByRole('radio', { name: 'Accept any field' })).toBeChecked();
      await expect(fieldNames(page).filter({ visible: true })).toHaveCount(0);
      await main(page).getByText('Only the fields I choose', { exact: true }).click();
      await expect(fieldNames(page).filter({ visible: true })).toHaveCount(3);
      await standInOrder(page, ['name', 'email', 'message']);
    });

    test('Q3 of the check of phase 5, TAG-AC17: that an address is not theirs is said only while the fields are chosen', async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await choose(page, id, [['work', 'email', true], ['home', 'email', false]]);
      await page.goto(`/admin/forms/${id}/fields`);
      const words = main(page).getByText(notTheirs);
      await expect(words.filter({ visible: true })).toHaveCount(1);
      await main(page).getByText('Accept any field', { exact: true }).click();
      await expect(words.filter({ visible: true })).toHaveCount(0);
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(words.filter({ visible: true })).toHaveCount(0);
      await main(page).getByText('Only the fields I choose', { exact: true }).click();
      await expect(words.filter({ visible: true }), 'at once, also without a script').toHaveCount(1);
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await expect(words.filter({ visible: true })).toHaveCount(1);
    });
  });
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('ACT-AC23: fields are chosen, added, moved and saved with the keyboard alone', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await page.goto(`/admin/forms/${id}/fields`);
    await main(page).getByRole('radio', { name: 'Accept any field' }).focus();
    await page.keyboard.press('ArrowDown');
    await expect(main(page).getByRole('radio', { name: 'Only the fields I choose' })).toBeChecked();
    for (const [n, name] of ['size', 'topic'].entries()) {
      await tabsTo(page, /^Add a field$/);
      await page.keyboard.press('Enter');
      await expect(fieldNames(page), 'a row more').toHaveCount(n + 1);
      await fieldNames(page).last().focus();
      await page.keyboard.type(name);
    }
    await main(page).getByRole('radio', { name: 'Only the fields I choose' }).focus();
    for (const _ of [1, 2]) await tabsTo(page, /^Move up/);
    await page.keyboard.press('Enter');
    await standInOrder(page, ['topic', 'size']);
    await main(page).getByRole('radio', { name: 'Only the fields I choose' }).focus();
    await tabsTo(page, /^Save changes$/);
    await page.keyboard.press('Enter');
    await says(page, 'Saved.');
    await standInOrder(page, ['topic', 'size']);
  });

  for (const size of [wide, phone]) {
    test(`ACT-AC23, form.fields.list: a row is taken by its handle to another place, at ${size.width}`, async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await choose(page, id, three);
      await page.setViewportSize(size);
      await page.goto(`/admin/forms/${id}/fields`);
      await expect(main(page).locator('[data-sorted-handle]').filter({ visible: true })).toHaveCount(3);
      await moveLastUp(page);
      await standInOrder(page, ['message', 'name', 'email']);
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await standInOrder(page, ['message', 'name', 'email']);
      await expect(main(page).getByRole('combobox', { name: 'Kind' }).nth(0), 'the kind came along').toHaveValue('long');
      await expect(main(page).getByRole('checkbox', { name: 'Required' }).nth(0)).not.toBeChecked();
    });
  }

  test('TAG-AC17, ACT-AC23: while the fields are chosen, one that holds an address and is not that of whoever writes says so at once', async ({ page }) => {
    const kind = (n: number) => main(page).getByRole('combobox', { name: 'Kind' }).nth(n);
    const line = (n: number) => main(page).locator('.line').filter({ has: page.getByRole('textbox', { name: 'Field', exact: true }) }).nth(n);
    /** at is the row where it is said, from 0, or null. */
    const said = async (when: string, at: number | null) => {
      await expect(main(page).locator('.line').getByText(notTheirs).filter({ visible: true }), when).toHaveCount(at === null ? 0 : 1);
      if (at !== null) await expect(line(at).getByText(notTheirs), `${when}, at its field`).toBeVisible();
    };
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await choose(page, id, [['work', 'email', true], ['home', 'text', false], ['message', 'long', false]]);
    await page.goto(`/admin/forms/${id}/fields`);
    await said('the only address', null);
    await kind(1).selectOption({ label: 'Email' });
    await said('a second address', 1);
    await kind(0).selectOption({ label: 'Text' });
    await said('the first is a text', null);
    await kind(0).selectOption({ label: 'Email' });
    await said('an address again', 1);
    await main(page).getByRole('button', { name: 'Move up home' }).click();
    await standInOrder(page, ['home', 'work', 'message']);
    await said('moved up, it is the other one', 1);
    await fieldNames(page).nth(1).fill('eMail');
    await said('named as the address, in any letters', null);
    await fieldNames(page).nth(1).fill('e-mail');
    await said('named nearly so', 1);
    await button(page, 'Add a field').click();
    await expect(fieldNames(page)).toHaveCount(4);
    await said('with a row more', 1);
    await main(page).getByRole('button', { name: /^Remove/ }).last().click();
    await expect(fieldNames(page)).toHaveCount(3);
    await main(page).getByText('Accept any field', { exact: true }).click();
    await said('where any field is accepted', null);
    await button(page, 'Save changes').click();
    await says(page, 'Saved.');
    await said('where any field is accepted, saved', null);
    await main(page).getByText('Only the fields I choose', { exact: true }).click();
    await said('chosen again', 1);
    await button(page, 'Save changes').click();
    await says(page, 'Saved.');
    await said('once it is saved', 1);
  });

  test('TAG-AC17, ACT-AC23: taken by its handle to another place, a row is judged by where it stands now', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await choose(page, id, [['work', 'email', true], ['message', 'long', false], ['home', 'email', false]]);
    await page.setViewportSize(wide);
    await page.goto(`/admin/forms/${id}/fields`);
    const rows = main(page).locator('.line').filter({ has: page.getByRole('textbox', { name: 'Field', exact: true }) });
    await expect(rows.nth(2).getByText(notTheirs)).toBeVisible();
    await expect(main(page).locator('[data-sorted-handle]').filter({ visible: true })).toHaveCount(3);
    await moveLastUp(page);
    await standInOrder(page, ['home', 'work', 'message']);
    await expect(rows.getByText(notTheirs).filter({ visible: true })).toHaveCount(1);
    await expect(rows.nth(1).getByText(notTheirs), 'at the one that was the first').toBeVisible();
  });

  test('TAG-AC17, ACT-AC23: that an address is not that of whoever writes is told politely, once each time it comes to show, and not on load', async ({ page }) => {
    const heard = await hears(page);
    const told = async () => (await heard()).filter(({ words }) => words.includes('Name it "email"'));
    const once = { how: 'politely', words: notTheirs };
    const kind = (n: number) => main(page).getByRole('combobox', { name: 'Kind' }).nth(n);
    const shown = async (n: number) => {
      await expect(main(page).locator('.line').getByText(notTheirs).filter({ visible: true })).toHaveCount(n);
      if (!n) await expect(page.getByRole('status').filter({ hasText: notTheirs }), 'nor is it left where it was told').toHaveCount(0);
    };
    // Letter by letter, as somebody types.
    const types = async (n: number, name: string) => {
      await fieldNames(page).nth(n).fill('');
      await fieldNames(page).nth(n).pressSequentially(name);
    };
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await choose(page, id, [['work', 'email', true], ['home', 'email', false], ['message', 'long', false]]);
    await page.goto(`/admin/forms/${id}/fields`);
    await shown(1);
    await types(1, 'home address');
    await types(2, 'what they want');
    expect(await told(), 'it stood there as the page came').toEqual([]);

    await kind(1).selectOption({ label: 'Text' });
    await shown(0);
    await kind(1).selectOption({ label: 'Email' });
    await expect.poll(told, 'once it is an address').toEqual([once]);
    await types(1, 'reply address');
    await types(2, 'what they need');
    await shown(1);
    await fieldNames(page).nth(0).fill('email');
    await shown(0);
    await fieldNames(page).nth(0).press('End');
    await fieldNames(page).nth(0).pressSequentially('s of theirs'); // it shows from the first of these letters on
    await shown(1);
    // Were one of the letters before told late, it would stand here as well.
    await expect.poll(told, 'once more as it comes back').toEqual([once, once]);

    await fieldNames(page).nth(0).fill('email');
    await kind(2).selectOption({ label: 'Email' });
    await shown(0);
    await fieldNames(page).nth(0).pressSequentially('s');
    await shown(2);
    await expect.poll(told, 'once for two that come together').toEqual([once, once, once]);
  });

  test('ACT-AC52: what was typed in a section is asked about before it is lost, and not once it is saved', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    const asked: string[] = [];
    let stay = true;
    page.on('dialog', (dialog: Dialog) => {
      asked.push(dialog.type());
      return stay ? dialog.dismiss() : dialog.accept();
    });
    const section = (name: string) => main(page).getByRole('link', { name, exact: true });
    for (const [path, type, other] of [
      ['edit', () => field(page, 'Name').fill('Another name'), 'Spam'],
      ['fields', () => field(page, 'Name of the trap field').fill('website'), 'Basics'],
      ['spam', () => main(page).getByText('Strict · 4', { exact: true }).first().click(), 'Fields'],
    ] as const) {
      const here = `/admin/forms/${id}/${path}`;
      const at = () => new URL(page.url()).pathname;
      await page.goto(here);
      await section(other).click();
      await expect.poll(at, `${path}: nothing typed, and it leads on`).not.toBe(here);
      expect(asked, `${path}: nothing was typed`).toEqual([]);

      await page.goto(here);
      await type();
      stay = true;
      await section(other).click({ noWaitAfter: true });
      await expect.poll(() => asked, `${path}: asked before it is lost`).toEqual(['beforeunload']);
      expect(at(), 'and it stays').toBe(here);

      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      expect(asked, `${path}: saving asks nothing`).toHaveLength(1);
      await section(other).click();
      await expect.poll(at, `${path}: saved, and it leads on`).not.toBe(here);
      expect(asked, `${path}: saved, so nothing is lost`).toHaveLength(1);

      await page.goto(here);
      await type();
      if (path === 'spam') await main(page).getByText('Lenient · 9', { exact: true }).first().click();
      else await main(page).getByRole('textbox').last().fill('zz-other');
      stay = false;
      await section(other).click();
      await expect.poll(at, `${path}: whoever wants to go goes`).not.toBe(here);
      expect(asked).toHaveLength(2);
      asked.length = 0;
    }
  });

  test('ACT-AC52: after a save that led nowhere, what is typed next is asked about again', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await choose(page, id, three);
    const asked: string[] = [];
    page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
    // An answer without a page leaves the old one where it is, as a stopped one does.
    await page.route('**/admin/forms/**', (route) => (route.request().method() === 'POST' ? route.fulfill({ status: 204 }) : route.fallback()));
    for (const [what, path, before, after] of [
      ['an input', 'edit', () => field(page, 'Name').fill('Other'), () => field(page, 'Name').fill('Other words')],
      ['another choice', 'spam', () => main(page).getByText('Strict · 4', { exact: true }).first().click(), () => main(page).getByText('Lenient · 9', { exact: true }).first().click()],
      ['a moved row', 'fields', () => field(page, 'Name of the trap field').fill('website'), () => moveLastUp(page)],
    ] as const) {
      const here = `/admin/forms/${id}/${path}`;
      await page.goto(here);
      await before();
      await Promise.all([page.waitForResponse((answer) => answer.request().method() === 'POST' && answer.status() === 204), button(page, 'Save changes').click({ noWaitAfter: true })]);
      expect(asked, `${what}: the save itself asks nothing`).toEqual([]);
      await after();
      await main(page).getByRole('link', { name: 'Connect', exact: true }).click({ noWaitAfter: true });
      await expect.poll(() => asked.length || new URL(page.url()).pathname, `${what} after a save that led nowhere: asked before it is lost`).toBe(1);
      expect(new URL(page.url()).pathname, 'and it stays').toBe(here);
      asked.length = 0;
      await page.evaluate(() => document.querySelectorAll('form').forEach((form) => form.removeAttribute('data-unsaved'))); // so that the test can go on
    }
  });

  test('ACT-AC52: after a send that led nowhere, what is still typed is asked about, with nothing changed since', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    const asked: string[] = [];
    page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
    await page.route('**/admin/forms/**', (route) => (route.request().method() === 'POST' ? route.fulfill({ status: 204 }) : route.fallback()));
    const save = () => button(page, 'Save changes').click({ noWaitAfter: true });
    for (const [what, path, type, send] of [
      ['the basics', 'edit', () => field(page, 'Name').fill('Other'), save],
      ['the fields', 'fields', () => field(page, 'Name of the trap field').fill('website'), save],
      ['the score', 'spam', () => main(page).getByText('Strict · 4', { exact: true }).first().click(), save],
      ['the form is deleted', 'edit', () => field(page, 'Name').fill('Other'), async () => {
        await button(page, 'Delete form').click();
        await page.getByRole('dialog').getByRole('button', { name: /^Delete/ }).click({ noWaitAfter: true });
      }],
    ] as const) {
      const here = `/admin/forms/${id}/${path}`;
      await page.goto(here);
      await type();
      await Promise.all([page.waitForResponse((answer) => answer.request().method() === 'POST' && answer.status() === 204), send()]);
      expect(asked, `${what}: sending asks nothing`).toEqual([]);
      await main(page).getByRole('link', { name: 'Connect', exact: true }).click({ noWaitAfter: true });
      await expect.poll(() => asked.length || new URL(page.url()).pathname, `${what}: asked before it is lost`).toBe(1);
      expect(new URL(page.url()).pathname, 'and it stays').toBe(here);
      asked.length = 0;
      await page.evaluate(() => document.querySelectorAll('form').forEach((form) => form.removeAttribute('data-unsaved'))); // so that the test can go on
    }
  });

  test('ACT-R12: exporting the messages once the session has ended leads to the sign-in page, and to no file', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await page.goto(`/admin/forms/${id}/edit`);
    const files: string[] = [];
    const notes = (of: Page) => of.on('download', (file) => { files.push(file.suggestedFilename()); });
    notes(page);
    page.context().on('page', notes); // it may open in a window of its own
    await page.context().clearCookies();
    await main(page).getByRole('link', { name: 'Export messages' }).click({ noWaitAfter: true });
    const opened = () => page.context().pages().find((one) => new URL(one.url()).pathname === '/admin/login');
    await expect.poll(() => files[0] ?? (opened() ? 'the sign-in page' : 'nothing yet'), 'where the export leads').toBe('the sign-in page');
    await expect(opened()!.getByRole('button', { name: 'Sign in', exact: true })).toBeVisible();
    expect(files).toEqual([]);
  });

  test('ACT-AC52: exporting the messages loses nothing that was typed, so it asks nothing', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    const asked: string[] = [];
    page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
    const here = `/admin/forms/${id}/edit`;
    await page.goto(here);
    await field(page, 'Name').fill('Other');
    let files = 0;
    page.on('download', () => { files++; });
    await main(page).getByRole('link', { name: 'Export messages' }).click({ noWaitAfter: true });
    await expect.poll(() => (asked.length ? 'it asked' : files), 'the file, and no question').toBe(1);
    expect(asked).toEqual([]);
    await expect(field(page, 'Name')).toHaveValue('Other');
    // It is typed still, so leaving is asked about.
    await main(page).getByRole('link', { name: 'Spam', exact: true }).click({ noWaitAfter: true });
    await expect.poll(() => asked, 'asked before it is lost').toEqual(['beforeunload']);
    expect(new URL(page.url()).pathname, 'and it stays').toBe(here);
  });

  test('ACT-AC25: a visitor who left out a field reads which, on a page that holds long names', async ({ page, ownApp, browser, allowStatus }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    const long = 'w'.repeat(200);
    await choose(page, id, [['your_name', 'text', true], [long, 'email', true], ['size', 'number', false]]);
    allowStatus(422);
    const visitor = await (await browser.newContext({ baseURL: ownApp.url, viewport: phone })).newPage();
    await visitor.goto('/success');
    await visitor.evaluate((action) => {
      document.body.innerHTML = `<form method="post" action="${action}"><label>Size <input name="size"></label><button>Send</button></form>`;
    }, `/f/${id}`);
    await visitor.getByLabel('Size').fill('many');
    await visitor.getByRole('button', { name: 'Send' }).click();
    await says(visitor, 'Your message was not sent.');
    await expect(visitor.locator('body')).toContainText(/Your name\W{1,4}This is needed\./);
    await expect(visitor.locator('body')).toContainText('This is not a number.');
    await expect(visitor.locator('body')).not.toContainText('many');
    await expectNoSidewaysScroll(visitor);
    await visitor.setViewportSize(wide);
    await expectNoSidewaysScroll(visitor);
    await visitor.context().close();
  });
});
