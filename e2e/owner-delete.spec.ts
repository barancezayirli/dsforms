import type { Page } from '@playwright/test';
import { desk, expectAccessible, expectNoSidewaysScroll, narrow, phone, reasonOutOfSight } from './support/expect.ts';
import { expect, passphrase, test, two } from './support/hosted.ts';
import { button, field, heading, main, says } from './support/parts.ts';
import { tabInto, tabTo, themeOf } from './support/read.ts';
import { asksToDelete, deletesIt } from './support/service-pages.ts';

// Whoever runs the hosted service says yes or no to a deletion that their agent asks for, in a browser (T68 of phase 6;
// service.delete). Who may see the page, and what goes, is tested in hosted_owner_delete_test.go and
// hosted_owner_deleted_test.go.

const ben = 'ben@example.com';
const notCurrent = 'This is not your current password.';
const yes = (page: Page) => button(page, 'Delete everything');
const no = (page: Page) => button(page, 'Keep it');

test.use({ holds: two, hostedOptions: { env: { SERVICE_OWNER: ben } } });

test('LCH-AC12, service.delete: at three widths, light and dark, the page is as drawn, with a wrong password too', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asksToDelete({ page, hosted }, 'Acme');
  await heading(page, 'Delete Acme?');
  await expect(page.locator('nav'), 'it stands alone, without the menu').toHaveCount(0);
  const looks = async (state: string) => {
    for (const size of [narrow, phone, desk]) {
      await page.setViewportSize(size);
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await test.step(`${state}, ${size.width} px, ${colorScheme}`, async () => {
          expect(await themeOf(page)).toBe(colorScheme);
          await expectNoSidewaysScroll(page);
          await expectAccessible(page);
          const card = (await page.locator('.bare .card').boundingBox())!;
          expect(card.width, 'the card is drawn 520 px wide').toBeLessThanOrEqual(520);
          expect(card.width, 'on a phone the card has the room there is').toBeGreaterThanOrEqual(Math.min(520, size.width - 48));
          const [go, keep] = [(await yes(page).boundingBox())!, (await no(page).boundingBox())!];
          if (size === desk) expect(go.y, 'both answers stand in one row').toBe(keep.y);
          expect(go.x + go.y, 'the drawing has the deletion first').toBeLessThan(keep.x + keep.y);
        });
      }
    }
  };
  await looks('as it opens');
  await deletesIt(page, 'another');
  await says(page, notCurrent);
  await looks('a wrong password');
});

for (const javaScriptEnabled of [true, false]) {
  const how = javaScriptEnabled ? 'with a script' : 'without a script';

  test(`LCH-R12: ${how} it is kept without a password, and asked for anew it is deleted with one`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ben, { javaScriptEnabled })).newPage();
    const link = await asksToDelete({ page, hosted }, 'Acme');
    await no(page).click();
    await heading(page, 'Nothing was deleted');
    await page.goto(link);
    await heading(page, 'This question is closed');
    await expect(main(page).getByRole('button')).toHaveCount(0);

    await asksToDelete({ page, hosted }, 'Acme');
    await deletesIt(page, 'another');
    await says(page, notCurrent);
    await expect(field(page, 'Your password'), 'what was typed is not in the page').toHaveValue('');
    await deletesIt(page);
    await heading(page, 'Acme is deleted');
    await page.goBack();
    if (await yes(page).count()) await deletesIt(page); // the page of before, as the browser kept it
    await heading(page, 'This question is closed');
  });

  for (const size of [{ width: 320, height: 568 }, { width: 844, height: 390 }]) {
    test(`LCH-R12, LCH-R17: ${how}, at ${size.width}x${size.height}, why nothing was deleted is seen at once`, async ({ browserOf, hosted }) => {
      const page = await (await browserOf(ben, { javaScriptEnabled })).newPage();
      await page.setViewportSize(size);
      await asksToDelete({ page, hosted }, 'Acme');
      await deletesIt(page, 'another');
      await says(page, notCurrent);
      expect(await reasonOutOfSight(page), 'the reason is in the window').toEqual([]);
    });
  }
}

test('LCH-R12: by keyboard, Enter in the field deletes nothing without the password, and the way to "Keep it" is short', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asksToDelete({ page, hosted }, 'Acme');
  await tabInto(page, field(page, 'Your password'));
  await page.keyboard.press('Enter');
  await expect(yes(page), 'the question is still there').toBeVisible();
  await tabInto(page, field(page, 'Your password'));
  await page.keyboard.type(passphrase);
  await tabTo(page, /^Delete everything$/);
  await tabTo(page, /^Keep it$/);
  await page.keyboard.press('Enter');
  await heading(page, 'Nothing was deleted');
  await page.goto(hosted.at('Boxworks', '/admin'));
  expect((await page.request.get(hosted.at('Acme', '/admin'), { maxRedirects: 0 })).status(), 'it is there, and none of his').not.toBe(200);
});

test('LCH-R12: signed out, the link leads to signing in and from there to the page', async ({ browserOf, browser, hosted }) => {
  const link = await asksToDelete({ page: await (await browserOf(ben)).newPage(), hosted }, 'Acme');
  const context = await browser.newContext({ baseURL: hosted.url });
  const page = await context.newPage();
  await page.goto(link);
  await expect(page.locator('body'), 'whoever is signed out reads no name').not.toContainText('Acme');
  await field(page, 'Email').fill(ben);
  await field(page, 'Password').fill(passphrase);
  await button(page, 'Sign in').click();
  await heading(page, 'Delete Acme?');
  await context.close();
});
