import type { Page } from '@playwright/test';
import { expect, test as ofTheService, type Holds } from './support/hosted.ts';
import { look } from './support/look.ts';
import { withoutMarks } from './support/naming.ts';
import { main } from './support/parts.ts';

// An owner deletes the organization, in a browser (T29 of phase 3, PAY-AC36, PAY-AC37): what each state says as it is
// drawn in planning/design/batch-2 (org.delete), how it looks in every width, in light and in dark, and the way from the
// tab "Data" to its end, without a script too. Whether the question stands over the page or is one of its own is the
// build's. Once it is built its states stand on the list of support/service-pages.ts, that of a paid plan too
// (org.delete.paid), and 'org.delete' leaves `notHere` of every-service-page.spec.ts.

const [ada, mia, jon] = ['ada@example.com', 'mia@example.com', 'jon@example.com'];
const long = 'Donaudampf'.repeat(6);
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }],
      forms: [{ id: 'acme-form', name: 'Acme quotes', messages: ['First of Acme', 'Second of Acme'], held: ['An offer'] }],
      waitlists: [{ id: 'acme-list', name: 'Acme launch', people: ['one@acme.example'] }] },
    { name: long, members: [{ email: jon, role: 'owner' }, { email: ada, role: 'member' }], forms: [], waitlists: [] },
  ],
};
const test = ofTheService.extend<{ as(email: string): Promise<Page> }>({
  holds,
  as: async ({ browserOf, javaScriptEnabled }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled })).newPage()),
});

const data = '/admin/organization/data';
const question = '/admin/organization/delete';
const card = (page: Page) => page.getByRole('link', { name: 'Delete organization', exact: true });
const name = (page: Page, of: string) => page.getByRole('textbox', { name: new RegExp(`^Type .?${of}.? to go on$`) });
const all = (page: Page) => page.getByRole('button', { name: 'Delete everything', exact: true });
const says = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await page.locator('body').innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? 'with a script' : 'without a script', () => {
    test.use({ javaScriptEnabled });

    test('PAY-AC36, PAY-AC37, org.delete.confirm, org.delete.done: from the tab to its end', async ({ as, hosted, allowStatus }) => {
      allowStatus(404); // what it answers once it is gone
      const page = await as(ada);
      const tab = await page.context().newPage();
      await tab.goto(hosted.at('Acme', '/admin/forms'));
      await page.goto(hosted.at('Acme', data));
      await says(page, 'Its forms, messages, waitlists and members go with it.');
      await card(page).click();
      await says(page, 'Delete Acme?');
      for (const line of ["This can't be undone. It deletes:", '1 form and 3 messages', '1 waitlist and 1 person on it', 'Access for 2 members and their agents']) await says(page, line);
      await name(page, 'Acme').fill('Another');
      if (javaScriptEnabled) {
        await expect(all(page), 'with another name typed').toBeDisabled();
      } else {
        await all(page).click();
        await says(page, 'This is not the name of the organization.');
      }
      await name(page, 'Acme').fill('Acme');
      await expect(all(page), 'with its name typed').toBeEnabled();
      await all(page).click();
      await says(page, 'Acme is deleted');
      await says(page, 'Its forms no longer accept messages. Your own account is still here.');
      await page.reload();
      await says(page, 'Acme is deleted');
      await tab.reload();
      await says(tab, 'Page not found');
      const visitor = await page.request.post(`${hosted.url}/f/acme-form`, { form: { message: 'Anybody there?' }, headers: { Accept: 'text/html' }, maxRedirects: 0 });
      expect(visitor.status(), 'its form answers a visitor as one that never was').toBe(404);
      await page.getByRole('link', { name: `Go to ${long}` }).click();
      await expect(page).toHaveURL(new RegExp(hosted.at(long, '/admin')));
    });

    test('PAY-AC36, org.delete.confirm: closed again, nothing is done', async ({ as, hosted }) => {
      const page = await as(ada);
      await page.goto(hosted.at('Acme', data));
      await card(page).click();
      await name(page, 'Acme').fill('Acme');
      await page.getByRole('link', { name: 'Cancel', exact: true }).or(page.getByRole('button', { name: 'Cancel', exact: true })).click();
      await expect(all(page)).toBeHidden();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', data)}$`));
      await expect(card(page)).toBeVisible();
      await page.goto(hosted.at('Acme', '/admin/forms'));
      await expect(main(page)).toContainText('Acme quotes');
    });

    test('PAY-AC36, ORG-AC35: whoever is in no other names a new one', async ({ as, hosted, allowStatus }) => {
      allowStatus(404); // the question, once it is gone
      const page = await as(jon);
      await page.goto(hosted.at(long, question));
      await name(page, long).fill(long);
      await all(page).click();
      await says(page, `${long} is deleted`);
      await page.getByRole('link', { name: 'Go on', exact: true }).click();
      await says(page, 'Name your organization');
      await page.goBack();
      await page.goBack(); // to the question, which nobody is asked any more
      await expect(all(page)).toHaveCount(0);
    });
  });
}

test('PAY-AC36, org.delete: the card, the question, a wrong name and the end, in every width and look', async ({ as, hosted }) => {
  test.slow(); // each state is looked at in every way
  const page = await as(jon);
  const openCard = async () => {
    await page.goto(hosted.at(long, data));
    await expect(card(page)).toBeVisible();
  };
  await openCard();
  expect(await look(page, {}, openCard), 'the card').toEqual([]);

  const open = async () => {
    await page.goto(hosted.at(long, question));
    await expect(all(page)).toBeVisible();
  };
  await open();
  expect(await look(page, {}, open), 'the question').toEqual([]);

  const wrong = async () => {
    await open();
    // As it is sent without a script, which refuses nothing before.
    await page.locator('form').filter({ has: name(page, long) }).evaluate((form: HTMLFormElement) => form.submit());
    await says(page, 'This is not the name of the organization.');
  };
  await wrong();
  expect(await look(page, {}, wrong), 'a wrong name').toEqual([]);

  await open();
  await name(page, long).fill(long);
  await all(page).click();
  await says(page, `${long} is deleted`);
  expect(await look(page, {}, async () => { await page.goto('/organization/deleted'); }), 'the end').toEqual([]);
});
