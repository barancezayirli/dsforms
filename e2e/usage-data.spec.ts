import type { Locator } from '@playwright/test';
import { desk, expectNoSidewaysScroll, narrow, phone, pushedSideways, twiceTheLetters } from './support/expect.ts';
import { main } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The page of the usage data of an install, with letters twice as large (T70 of phase 6, settings.analytics.off). What it says
// in each state, and how that looks, is in support/pages.ts, and what a press does in support/actions.ts.

/** The words that are broken inside: each of the two lists has room for its longest one. */
const broken = (list: Locator) =>
  list.evaluate((el) => {
    const out: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      for (const { 0: word, index } of node.textContent!.matchAll(/\S+/g)) {
        const range = document.createRange();
        range.setStart(node, index);
        range.setEnd(node, index + word.length);
        if (new Set([...range.getClientRects()].filter((r) => r.width > 0).map((r) => Math.round(r.top))).size > 1) out.push(word);
      }
    }
    return out;
  });

test.use(inOwnApp);

test('T70, settings.analytics: the two lists stand beside each other, and with letters twice as large no word in them breaks', async ({ page }) => {
  await signIn(page);
  const lists = ['The version of Formward', 'What is in a message'].map((has) => main(page).getByRole('list').filter({ hasText: has }));
  for (const twice of [false, true]) {
    for (const size of twice ? [phone, narrow] : [desk, phone, narrow]) {
      await page.setViewportSize(size);
      await page.goto('/admin/settings/usage');
      if (twice) await twiceTheLetters(page);
      const at = `${size.width} px${twice ? ', letters twice as large' : ''}`;
      for (const list of lists) {
        await expect(list, at).toHaveCount(1);
        expect.soft(await broken(list), `${at}: broken inside`).toEqual([]);
      }
      expect.soft(await pushedSideways(main(page)), `${at}: cut off at the side`).toEqual([]);
      await expectNoSidewaysScroll(page);
      if (twice) continue;
      const [sent, never] = await Promise.all(['What is sent, once a week', 'Never sent'].map(async (name) => (await main(page).getByRole('heading', { name, exact: true }).boundingBox())!));
      expect.soft(never!.x, `${at}: the second list is beside the first`).toBeGreaterThanOrEqual(sent!.x + sent!.width);
      expect.soft(Math.abs(never!.y - sent!.y), `${at}: and begins at its height`).toBeLessThan(2);
    }
  }
});
