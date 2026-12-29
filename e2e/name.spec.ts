import type { Page } from '@playwright/test';
import { choose, getsOne, gives, newForm, showsName } from './support/made.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// "Made with Formward" before visitors (T44 of phase 4): what only a browser shows. Where it stands, by the switch, is in
// made_with_test.go; its pages in light and dark in support/pages.ts and support/service-pages.ts, and that the switch works
// without a script in support/actions.ts.

const line = (page: Page) => page.getByText('Made with Formward');

for (const javaScriptEnabled of [true, false]) {
  test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled });

    test('ACT-R19: our name opens our site in a new tab, which is not told where from, and the page of thanks stays', async ({ page, context }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await gives(page, id, { name: 'Price list 2027.pdf', content: Buffer.from('a list') });
      await showsName(page, true);
      const at = await getsOne(page, id);
      // Nothing leaves this computer: our site is answered here.
      const asked: { url: string; from: string | undefined }[] = [];
      await context.route((url) => url.hostname !== '127.0.0.1' && url.hostname !== 'localhost', async (route) => {
        asked.push({ url: route.request().url(), from: (await route.request().allHeaders())['referer'] });
        await route.fulfill({ contentType: 'text/html', body: '<title>Ours</title>' });
      });
      await page.goto(at);
      const [tab] = await Promise.all([context.waitForEvent('page'), page.getByRole('link', { name: 'Formward' }).click()]);
      await expect(tab).toHaveTitle('Ours');
      expect(asked[0]?.from, 'the address of the page has the key of a freebie').toBeUndefined();
      expect(asked[0]?.url).not.toMatch(new RegExp(`[?#]|${id}`));
      expect(new URL(page.url()).pathname, 'the page of thanks is still there').toBe(at);
    });

    test('ACT-AC41, ACT-R19: the ready-made form has our name once, before it is sent and after, and as the switch is then', async ({ page, browser, ownApp }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await choose(page, id, [['name', 'text', false], ['email', 'email', false], ['message', 'long', true]]);
      await showsName(page, true);
      const theirs = await browser.newContext({ baseURL: ownApp.url, javaScriptEnabled });
      try {
        const visitor = await theirs.newPage();
        const sends = async () => {
          await visitor.getByLabel(/^Message/).fill('How much are the tea boxes?');
          await visitor.getByRole('button').first().click();
          await expect(visitor.getByText(/^Thanks/).filter({ visible: true }).first()).toBeVisible();
        };
        await visitor.goto(`/f/${id}/form`);
        await expect(line(visitor).filter({ visible: true })).toHaveCount(1);
        await sends();
        await expect(line(visitor).filter({ visible: true })).toHaveCount(1);

        await visitor.goto(`/f/${id}/form`);
        await showsName(page, false);
        await sends();
        // Without a script it is another page, which goes by the switch; with one what is open stays as it was.
        if (!javaScriptEnabled) await expect(line(visitor)).toHaveCount(0);
        await visitor.goto(`/f/${id}/form`);
        await expect(line(visitor)).toHaveCount(0);
      } finally {
        await theirs.close();
      }
    });
  });
}
