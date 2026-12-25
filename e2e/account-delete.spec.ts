import type { Page } from '@playwright/test';
import { expect, passphrase, test as ofTheService, type Holds } from './support/hosted.ts';
import { look } from './support/look.ts';
import { withoutMarks } from './support/naming.ts';

// Somebody deletes their account, in a browser (T30 of phase 3, PAY-AC38): what each state says as it is drawn in
// planning/design/batch-2 and batch-4 (account.delete), how it looks in every width, in light and in dark, and the way
// from the page of the account to its end, without a script too. Whether the question stands over the page or is one of
// its own is the build's. Once it is built its states stand on the list of support/service-pages.ts, and
// 'account.delete' leaves `notHere` of every-service-page.spec.ts.

const [ada, mia, ben, jon] = ['ada@example.com', 'mia@example.com', 'ben@example.com', 'jon@example.com'];
const long = 'Donaudampf'.repeat(6);
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }], forms: [], waitlists: [] },
    { name: long, members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }], forms: [], waitlists: [] },
  ],
  alone: [jon],
};
const test = ofTheService.extend<{ as(email: string): Promise<Page> }>({
  holds,
  as: async ({ browserOf, javaScriptEnabled }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled })).newPage()),
});

const mine = 'Delete my account';
const card = (page: Page) => page.getByRole('link', { name: mine, exact: true });
const password = (page: Page) => page.getByLabel('Your password', { exact: true });
const answers = (page: Page) => page.locator('form').filter({ has: password(page) }).getByRole('button', { name: mine, exact: true });
const says = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await page.locator('body').innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? 'with a script' : 'without a script', () => {
    test.use({ javaScriptEnabled });

    test('PAY-AC38, account.delete.confirm: from the page of the account to its end', async ({ as, hosted }) => {
      const page = await as(mia);
      const tab = await page.context().newPage();
      await tab.goto(hosted.at('Acme', '/admin/forms'));
      await page.goto(hosted.at('Acme', '/admin/account'));
      await says(page, 'You leave every organization you are in.');
      await card(page).click();
      await says(page, 'Delete your account?');
      await says(page, "and your access tokens stop working. This can't be undone.");
      await says(page, long);
      await expect(password(page)).toHaveAttribute('type', 'password');
      await password(page).fill('a passphrase that is wrong');
      await answers(page).click();
      await says(page, 'This is not your current password.');
      await expect(password(page)).toHaveValue('');
      await password(page).fill(passphrase);
      await answers(page).click();
      await says(page, 'Your account is deleted');
      await page.reload();
      await says(page, 'Your account is deleted');
      await tab.reload();
      await expect(tab).toHaveURL(/\/admin\/login/);
    });

    test('PAY-AC38, account.delete.confirm: closed again, nothing is done', async ({ as, hosted }) => {
      const page = await as(mia);
      await page.goto(hosted.at('Acme', '/admin/account'));
      await card(page).click();
      await says(page, 'Delete your account?');
      await page.getByRole('link', { name: 'Cancel', exact: true }).or(page.getByRole('button', { name: 'Cancel', exact: true })).click();
      await expect(password(page)).toBeHidden();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/account')}$`));
      await expect(card(page)).toBeVisible();
    });

    test('PAY-AC38, account.delete.owner: the only owner is led to the people', async ({ as, hosted }) => {
      const page = await as(ada);
      await page.goto(hosted.at('Acme', '/admin/account'));
      await card(page).click();
      await says(page, 'Acme needs an owner first');
      await says(page, 'You are its only owner.');
      await expect(password(page)).toHaveCount(0);
      await page.getByRole('link', { name: 'Open members', exact: true }).click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/members')}$`));
    });

    test('PAY-AC38, PAY-AC36, account.delete.owner: or to deleting the organization, by a button of the same name as there', async ({ as, hosted }) => {
      const page = await as(ada);
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(hosted.at('Acme', '/admin/account'));
      await card(page).click();
      await says(page, 'Acme needs an owner first');
      const buttons = ['Open members', 'Delete organization', 'Close'].map((name) => page.getByRole('link', { name, exact: true }));
      for (const one of buttons) await expect(one).toBeVisible();
      const places = await Promise.all(buttons.map(async (one) => (await one.boundingBox())!));
      expect(places.map((p) => Math.round(p.y)), 'the three stand on one line').toEqual(Array(3).fill(Math.round(places[0]!.y)));
      expect(places.map((p) => p.x), 'in this order').toEqual(places.map((p) => p.x).sort((a, b) => a - b));
      await buttons[1]!.click();
      await says(page, 'Delete Acme?');
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/organization/delete')}$`));
    });

    test('PAY-AC38: whoever is in no organization finds it beside naming one', async ({ as }) => {
      const page = await as(jon);
      await page.goto('/admin');
      await says(page, 'Name your organization');
      await card(page).click();
      await says(page, 'Delete your account?');
      await expect(page.getByText('You leave')).toHaveCount(0);
      await password(page).fill(passphrase);
      await answers(page).click();
      await says(page, 'Your account is deleted');
      await page.goBack(); // to the question, which nobody is asked any more
      await expect(page).toHaveURL(/\/admin\/login/);
    });
  });
}

test('PAY-AC38, account.delete: both states and the page after it, in every width and look', async ({ as, hosted }) => {
  test.slow(); // each state is looked at in every way
  for (const [who, name, state, words] of [[mia, 'Acme', 'confirm', 'Delete your account?'], [ben, long, 'only owner, a long name', 'needs an owner first']] as const) {
    const page = await as(who);
    const open = async () => {
      await page.goto(hosted.at(name, '/admin/account/delete'));
      await says(page, words);
    };
    await open();
    expect(await look(page, {}, open), state).toEqual([]);
  }
  const page = await as(mia);
  await page.goto(hosted.at('Acme', '/admin/account/delete'));
  await password(page).fill(passphrase);
  await answers(page).click();
  await says(page, 'Your account is deleted');
  expect(await look(page, {}, async () => { await page.goto('/account/deleted'); }), 'deleted').toEqual([]);
});
