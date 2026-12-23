import type { Page } from '@playwright/test';
import { tooPale } from './support/drawn.ts';
import { expectAccessible, expectNoSidewaysScroll, narrow, wide } from './support/expect.ts';
import { emptyForAMember, expect, nothingYet, test } from './support/hosted.ts';
import { byKeyboard } from './support/keyboard.ts';
import { bar, main, rows } from './support/parts.ts';

// What somebody sees whose role is too small (planning/design/batch-7: role.no.page, role.no.action). Mia is an admin of
// Acme, until a test makes her a member. Its name stands apart from the sentence, between two signs that show nothing.

const mia = 'mia@example.com';
const notForYou = 'This page is for owners and admins';
const notDeleted = 'Nothing was deleted. You are a member of \u2068Acme\u2069 now, and only owners and admins delete messages.';
const notices = (page: Page) => main(page).locator('.notice');

/** In both looks and at both widths: nothing is cut or pale, and the keyboard goes everywhere. */
async function wellMade(page: Page): Promise<void> {
  for (const viewport of [narrow, wide]) {
    await page.setViewportSize(viewport);
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      const where = `${colorScheme}, ${viewport.width} wide`;
      await expectNoSidewaysScroll(page);
      await expectAccessible(page);
      expect(await tooPale(page, 'main'), `too pale, ${where}`).toEqual([]);
      expect(await byKeyboard(page, 'main'), `by keyboard, ${where}`).toEqual([]);
    }
  }
}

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
      if (javaScriptEnabled) await wellMade(page);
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
      if (javaScriptEnabled) await wellMade(page);
      await page.reload();
      await expect(notices(page), 'it is said once').toHaveCount(0);
    });
  });
}

test('ORG-AC12: a member marks what is held as not spam, one and several, and is offered nothing that deletes', async ({ browserOf, hosted }) => {
  hosted.becomes(mia, 'Acme', 'member');
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Acme', '/admin/quarantine'));
  await expect(rows(page)).toHaveCount(2);
  await expect(page.getByRole('button', { name: /delete|empty|block/i })).toHaveCount(0);
  await wellMade(page);
  await rows(page).first().locator('label').click();
  await expect(page.getByRole('button', { name: /delete|empty|block/i }), 'with one picked').toHaveCount(0);
  await bar(page).getByRole('button', { name: 'Not spam', exact: true }).click();
  await expect(rows(page)).toHaveCount(1);
  await expect(notices(page)).toHaveText([/back in its form/]);
});

test('ORG-AC12: the button that tries a chat address says to who became a member that it is not theirs', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(403);
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
  await main(page).getByLabel('Webhook URL').fill('https://hooks.example.com/services/of-acme');
  await main(page).getByRole('button', { name: 'Save changes' }).click();
  await page.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
  hosted.becomes(mia, 'Acme', 'member');
  await page.getByRole('button', { name: 'Test webhook' }).click();
  await expect(main(page)).toContainText(/This page is for owners and admins|only owners and admins/);
  await expect(page.locator('body')).not.toContainText('Failed');
  await expect(page.locator('body')).not.toContainText('of-acme');
});

test.describe('where there is nothing yet', () => {
  test.use({ holds: nothingYet });
  test('ORG-AC12: a member reads what will show there, and is not led to make it; an owner is', async ({ browserOf, hosted }) => {
    test.slow(); // five pages, each in both looks and at both widths
    const [page, owners] = [await (await browserOf(mia)).newPage(), await (await browserOf('ada@example.com')).newPage()];
    for (const empty of emptyForAMember) {
      await page.goto(hosted.at(empty.in, empty.path));
      for (const words of empty.says) await expect(main(page).getByText(words, { exact: true }), empty.template).toBeVisible();
      const toMake = (of: Page) => main(of).getByRole('link', { name: /new|create|snippet|settings/i });
      await expect(toMake(page), `${empty.template}, for a member`).toHaveCount(0);
      await wellMade(page);
      await owners.goto(hosted.at(empty.in, empty.path));
      await expect(main(owners).getByText(empty.says.at(-1)!, { exact: true }), `${empty.template}, for an owner`).toHaveCount(0);
      await expect(toMake(owners).first(), `${empty.template}, for an owner`).toBeVisible();
    }
  });
});
