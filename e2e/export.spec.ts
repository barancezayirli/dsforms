import { readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Page } from '@playwright/test';
import { expect, test as ofTheService, type Holds } from './support/hosted.ts';
import { look } from './support/look.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { button, main, says } from './support/parts.ts';
import { linkTo } from './support/people.ts';

// Everything of an organization as one file, in a browser (T28 of phase 3, PAY-AC33, PAY-AC35): what each state says as
// it is drawn in planning/design/batch-2 (org.export), how it looks in every width, in light and in dark, and the way from
// the button to the file, without a script too. "Being made" is over at once here, so
// a row in the database says it. Once the page is built its states stand on the list of support/service-pages.ts, and
// 'org.export' leaves `notHere` of every-service-page.spec.ts.

const [ada, mia, ben] = ['ada@example.com', 'mia@example.com', 'ben@example.com'];
const holds: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }, { email: ben, role: 'member' }],
      forms: [{ id: 'acme-form', name: 'Acme quotes', messages: ['First of Acme', 'Second of Acme'], held: ['An offer'] }],
      waitlists: [{ id: 'acme-list', name: 'Acme launch', people: ['one@acme.example'] }] },
  ],
};
const test = ofTheService.extend<{ mail: KeptMail; as(email: string): Promise<Page> }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  holds,
  hostedOptions: async ({ mail }, use) => use({ mail }),
  as: async ({ browserOf, javaScriptEnabled }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled })).newPage()),
});

const data = '/admin/organization/data';
const what = 'Every form, message, waitlist and rule, as files a spreadsheet can open.';
const theFile = /acme-\d{4}-\d{2}-\d{2}\.zip/;
/** Opens the page again until it is as it should be: it can be left while the file is made. */
const comes = (page: Page, is: () => Promise<unknown>) => expect(async () => {
  await page.reload();
  await is();
}).toPass({ timeout: 30_000 });
const download = (page: Page) => main(page).getByRole('link', { name: 'Download', exact: true });
const shows = (page: Page) => expect(download(page)).toBeVisible({ timeout: 1_000 });

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? 'with a script' : 'without a script', () => {
    test.use({ javaScriptEnabled });
    test('PAY-AC33, PAY-AC35, org.export: from the tab to the file and its email', async ({ as, hosted, mail }) => {
      const page = await as(ada);
      await page.goto(hosted.at('Acme', '/admin/organization'));
      await main(page).getByRole('link', { name: 'Data', exact: true }).click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', data)}$`));
      await says(page, 'You are the owner.');
      await says(page, what);
      await button(page, 'Prepare the export').click();
      await comes(page, () => shows(page));
      await says(page, theFile);
      await says(page, /\d (B|KB), until [A-Z][a-z]+ \d{1,2}/);
      const [file] = await Promise.all([page.waitForEvent('download'), download(page).click()]);
      expect(file.suggestedFilename()).toMatch(theFile);
      expect(readFileSync((await file.path())!).subarray(0, 2).toString(), 'it is a zip').toBe('PK');

      const { subject, text } = await mail.letter(ada);
      expect(subject).toBe('Your export is ready');
      expect(text).toMatch(/works until [A-Z][a-z]+ \d{1,2}\./);
      await page.goto(await linkTo(mail, hosted, ada));
      await shows(page);
    });
  });
}

test('PAY-AC33, org.export: ready to ask, failed, there and being made, in every width and look', async ({ as, hosted }) => {
  test.slow(); // each state is looked at in every way
  const page = await as(ada);
  const open = () => page.goto(hosted.at('Acme', data));
  await open();
  await says(page, what);
  expect(await look(page, {}, open), 'ready to ask').toEqual([]);

  // No folder can be made where a file stands.
  const folder = join(hosted.folder, 'hosted', 'exports');
  writeFileSync(folder, '');
  await open();
  await button(page, 'Prepare the export').click();
  await comes(page, () => expect(button(page, 'Try again')).toBeVisible({ timeout: 1_000 }));
  await says(page, 'The export stopped halfway. Nothing is lost. Try again, and write to us if it fails twice.');
  expect(await look(page, {}, open), 'failed').toEqual([]);

  rmSync(folder);
  await open();
  await button(page, 'Try again').click();
  await comes(page, () => shows(page));
  await says(page, theFile);
  expect(readdirSync(folder)).toHaveLength(1);
  expect(await look(page, {}, open), 'there').toEqual([]);

  const db = new DatabaseSync(join(hosted.folder, 'hosted', 'service.db'), { timeout: 5_000 });
  db.exec('DELETE FROM exports');
  db.prepare("INSERT INTO exports (id, organization_id, user_id, asked_at, state) SELECT 'by-hand', ?, id, datetime('now'), 'making' FROM users WHERE username = ?").run(hosted.id('Acme'), ada);
  db.close();
  await open();
  await says(page, `Preparing. We email ${ada} when it is ready. You can leave this page.`);
  await expect(main(page).getByRole('button')).toHaveCount(0);
  expect(await look(page, {}, open), 'being made').toEqual([]);
});

test('PAY-AC33, org.settings: an admin reads who can export everything, and a member nothing of it', async ({ as, hosted }) => {
  for (const [who, reads] of [[mia, true], [ben, false]] as const) {
    const page = await as(who);
    await page.goto(hosted.at('Acme', '/admin/organization'));
    await expect(main(page)).toContainText('Acme');
    await expect(main(page).getByRole('link', { name: 'Data', exact: true })).toHaveCount(0);
    await expect(main(page).getByText('Only the owner can export everything or delete the organization.')).toHaveCount(reads ? 1 : 0);
  }
});
