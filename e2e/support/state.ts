// How a state of a page is looked at whole: in both looks, in the narrowest window and in a wide one.
// It is for a state that is not on the list of support/service-pages.ts, whose states look.ts sees at every width.
import type { Page } from '@playwright/test';
import { tooPale } from './drawn.ts';
import { expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, narrow, wide } from './expect.ts';
import { byKeyboard } from './keyboard.ts';
import { main } from './parts.ts';
import { themeOf } from './read.ts';
import { expect, test } from './test.ts';

/**
 * Fails on what is wrong with the state that is open: cut, pale, too small for a finger, or out of reach of the keyboard.
 * `atLeast` is how many links and buttons the page has beside its menu, so that a page that lost them is noticed.
 */
export async function looksRight(page: Page, state: string, { atLeast = 1 } = {}) {
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      await test.step(`${state}, ${size.width} px, ${colorScheme}`, async () => {
        expect(await themeOf(page)).toBe(colorScheme);
        await expectNoSidewaysScroll(page);
        await expectAccessible(page, { contrast: false });
        expect(await tooPale(page), 'too pale').toEqual([]);
      });
    }
    if (size === narrow) await expectFitForAFinger(main(page), { atLeast });
    expect(await byKeyboard(page, 'main'), `${state}, ${size.width} px, by keyboard`).toEqual([]);
  }
}
