import type { Dialog, Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { choose, newForm, type Row } from './support/made.ts';
import { button, field, fieldNames, main, says, standInOrder } from './support/parts.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The fields a form accepts, and its settings in sections (T38 of phase 4): what only a browser shows. What is saved and
// refused is in form_fields_page_test.go and form_sections_test.go, every state of the pages in support/pages.ts, and
// that all of it is done without a script in support/actions.ts.

const three: Row[] = [['name', 'text', true], ['email', 'email', true], ['message', 'long', false]];

/** Goes on with Tab until the focus is on something of this name. */
async function tabTo(page: Page, name: RegExp): Promise<void> {
  const passed: string[] = [];
  for (let n = 0; n < 60; n++) {
    await page.keyboard.press('Tab');
    const at = await page.evaluate(() => {
      const el = document.activeElement as HTMLInputElement;
      return el.getAttribute('aria-label') ?? el.labels?.[0]?.textContent?.trim() ?? el.textContent?.trim() ?? '';
    });
    if (name.test(at)) return;
    passed.push(at);
  }
  throw new Error(`Tab never comes to ${name}, but to ${passed.join(', ')}`);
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
      await tabTo(page, /^Add a field$/);
      await page.keyboard.press('Enter');
      await expect(fieldNames(page), 'a row more').toHaveCount(n + 1);
      await fieldNames(page).last().focus();
      await page.keyboard.type(name);
    }
    await main(page).getByRole('radio', { name: 'Only the fields I choose' }).focus();
    for (const _ of [1, 2]) await tabTo(page, /^Move up/);
    await page.keyboard.press('Enter');
    await standInOrder(page, ['topic', 'size']);
    await main(page).getByRole('radio', { name: 'Only the fields I choose' }).focus();
    await tabTo(page, /^Save changes$/);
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
      const handles = main(page).locator('[data-sorted-handle]').filter({ visible: true });
      await expect(handles).toHaveCount(3);
      await fieldNames(page).nth(1).evaluate((el) => el.scrollIntoView({ block: 'center', behavior: 'instant' })); // the mouse reaches only what is in sight
      const [from, to] = [(await handles.nth(2).boundingBox())!, (await fieldNames(page).nth(0).boundingBox())!];
      await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
      await page.mouse.down();
      await page.mouse.move(from.x + from.width / 2, (from.y + to.y) / 2, { steps: 5 });
      await page.mouse.move(from.x + from.width / 2, to.y + 2, { steps: 5 });
      await page.mouse.up();
      await standInOrder(page, ['message', 'name', 'email']);
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await standInOrder(page, ['message', 'name', 'email']);
      await expect(main(page).getByRole('combobox', { name: 'Kind' }).nth(0), 'the kind came along').toHaveValue('long');
      await expect(main(page).getByRole('checkbox', { name: 'Required' }).nth(0)).not.toBeChecked();
    });
  }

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
      ['after', () => field(page, 'Redirect after submit').fill('https://shop.example/thanks'), 'Connect'],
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
