import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { beside } from './support/happened.ts';
import { emptyForAMember, expect, nothingYet, test } from './support/hosted.ts';
import { bar, drawer, main, notices, rows } from './support/parts.ts';

// What somebody sees whose role is too small (planning/design/batch-7: role.no.page, role.no.action). Mia is an admin of
// Acme, until a test makes her a member. Its name stands apart from the sentence, between two signs that show nothing.

const mia = 'mia@example.com';
const notForYou = 'This page is for owners and admins';
const notDeleted = 'Nothing was deleted. You are a member of \u2068Acme\u2069 now, and only owners and admins delete messages.';

for (const javaScriptEnabled of [true, false]) {
  test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test('ORG-AC12, role.no.page: a page that is not for members says who can help, and leads Home', async ({ browserOf, hosted, allowStatus }) => {
      allowStatus(403);
      hosted.becomes(mia, 'Acme', 'member');
      const page = await (await browserOf(mia, { javaScriptEnabled })).newPage();
      await page.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
      await expect(main(page).getByRole('heading', { name: notForYou })).toBeVisible();
      await expect(main(page)).toContainText('You are a member of \u2068Acme\u2069: you read messages and mark them. ada@example.com can change your role.');
      await expect(main(page).getByRole('textbox')).toHaveCount(0);
      await main(page).getByRole('link', { name: 'Back to Home' }).click();
      await expect(page).toHaveURL(hosted.url + hosted.at('Acme'));
    });

    test('ORG-AC12, role.no.action: a message is not deleted by who became a member, and the page they were on says so', async ({ browserOf, hosted }) => {
      const page = await (await browserOf(mia, { javaScriptEnabled })).newPage();
      const inbox = hosted.at('Acme', '/admin/forms/acme-form');
      await page.goto(inbox);
      const remove = () => rows(page).first().getByRole('button', { name: /^Delete/ });
      await expect(remove()).toHaveCount(1);
      hosted.becomes(mia, 'Acme', 'member');
      await remove().click();
      if (javaScriptEnabled) await page.getByRole('dialog').getByRole('button', { name: /^Delete/ }).click();
      await expect(notices(page)).toHaveText([notDeleted]);
      await expect(page).toHaveURL(hosted.url + inbox);
      await expect(rows(page), 'both messages are there').toHaveCount(2);
      await expect(remove(), 'and are not offered for deleting').toHaveCount(0);
      await page.reload();
      await expect(notices(page), 'it is said once').toHaveCount(0);
    });
  });
}

test('T58, GRD-AC34: a member closes a message and no row is left: the focus is on what the list says, which has no link', async ({ browserOf, hosted }) => {
  hosted.becomes(mia, 'Acme', 'member');
  const page = await (await browserOf(mia)).newPage();
  const inbox = hosted.at('Acme', '/admin/forms/acme-form');
  await page.goto(inbox);
  let release = () => {};
  const late = new Promise<void>((go) => { release = go; });
  await page.route((url) => url.pathname === inbox, async (route) => {
    if (route.request().resourceType() === 'fetch') await late;
    await route.continue().catch(() => undefined);
  });
  await rows(page).first().getByRole('link').first().click();
  await expect(drawer(page).getByRole('dialog')).toBeVisible();
  // Somebody else deletes all of them, before the list behind is asked for again.
  beside(join(hosted.folder, 'hosted', 'orgs', `${hosted.id('Acme')}.db`), (db) => { db.prepare("DELETE FROM submissions WHERE form_id = 'acme-form' AND is_held = 0").run(); });
  release();
  await expect(rows(page)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  const says = main(page).getByRole('heading', { name: 'No submissions yet' });
  await expect(says).toBeFocused();
  await expect(says.locator('xpath=..').getByRole('link'), 'nothing to press').toHaveCount(0);
});

test('ORG-AC12: a member marks what is held as not spam, one and several, and is offered nothing that deletes', async ({ browserOf, hosted }) => {
  hosted.becomes(mia, 'Acme', 'member');
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Acme', '/admin/quarantine'));
  await expect(rows(page)).toHaveCount(2);
  await expect(page.getByRole('button', { name: /delete|empty|block/i })).toHaveCount(0);
  await rows(page).first().locator('label').click();
  await expect(page.getByRole('button', { name: /delete|empty|block/i }), 'with one picked').toHaveCount(0);
  await bar(page).getByRole('button', { name: 'Not spam', exact: true }).click();
  await expect(rows(page)).toHaveCount(1);
  await expect(notices(page)).toHaveText([/back in its form/]);
});

test('ORG-AC12: the button that tries a chat address says to who became a member that it is not theirs', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(403);
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Acme', '/admin/forms/acme-form/after/new/slack'));
  await main(page).getByLabel('Webhook address').fill('https://hooks.example.com/services/of-acme');
  hosted.becomes(mia, 'Acme', 'member');
  await main(page).getByRole('button', { name: 'Send a test' }).click();
  await expect(main(page)).toContainText(/This page is for owners and admins|only owners and admins/);
  await expect(page.locator('body')).not.toContainText('did not arrive');
  await expect(page.locator('body')).not.toContainText('of-acme');
});

test.describe('where there is nothing yet', () => {
  test.use({ holds: nothingYet });
  test('ORG-AC12: a member reads what will show there, and is not led to make it; an owner is', async ({ browserOf, hosted }) => {
    test.slow(); // five pages, each opened by two
    const [page, owners] = [await (await browserOf(mia)).newPage(), await (await browserOf('ada@example.com')).newPage()];
    for (const empty of emptyForAMember) {
      await page.goto(hosted.at(empty.in, empty.path));
      for (const words of empty.says) await expect(main(page).getByText(words, { exact: true }), empty.template).toBeVisible();
      const toMake = (of: Page) => main(of).getByRole('link', { name: /new|create|snippet|settings/i });
      await expect(toMake(page), `${empty.template}, for a member`).toHaveCount(0);
      await owners.goto(hosted.at(empty.in, empty.path));
      await expect(main(owners).getByText(empty.says.at(-1)!, { exact: true }), `${empty.template}, for an owner`).toHaveCount(0);
      await expect(toMake(owners).first(), `${empty.template}, for an owner`).toBeVisible();
    }
  });
});
