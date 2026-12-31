// How the page that is open is looked at in light and in dark, and at more than one width.
// looksRight is for a state that is not on the list of support/service-pages.ts, whose states look.ts sees at every width.
import type { Page } from '@playwright/test';
import { tooPale } from './drawn.ts';
import { desk, expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, narrow, phone, wide } from './expect.ts';
import { byKeyboard } from './keyboard.ts';
import { main } from './parts.ts';
import { themeOf } from './read.ts';
import { expect, test } from './test.ts';

type Look = 'light' | 'dark';
type Size = typeof wide;

/** Does this with the page on a computer that is light, and then on one that is dark. */
export async function inBothLooks(page: Page, look: (colorScheme: Look) => Promise<void>): Promise<void> {
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme });
    await look(colorScheme);
  }
}

/** Holds, at each of these sizes and in both looks, that the page has that look and is no wider than its window, and what `holds` says of it. */
export async function atEachLook(page: Page, sizes: Size[], state: string, holds: (size: Size) => Promise<void>): Promise<void> {
  for (const size of sizes) {
    await page.setViewportSize(size);
    await inBothLooks(page, (colorScheme) =>
      test.step(`${state}, ${size.width} px, ${colorScheme}`, async () => {
        expect(await themeOf(page)).toBe(colorScheme);
        await expectNoSidewaysScroll(page);
        await holds(size);
      }));
  }
}

/** The same of a question that stands alone on a card, at the widths it is drawn at: by axe, that the card is as wide as drawn and in the middle, and what `holds` says of it. */
export const asACard = (page: Page, state: string, holds: (size: Size) => Promise<void>): Promise<void> =>
  atEachLook(page, [narrow, phone, desk], state, async (size) => {
    await expectAccessible(page);
    const card = (await page.locator('.bare .card').boundingBox())!;
    expect(card.width, 'the card is drawn 520 px wide').toBeLessThanOrEqual(520);
    expect(card.width, 'on a phone the card has the room there is').toBeGreaterThanOrEqual(Math.min(520, size.width - 48));
    expect(Math.abs(card.x + card.width / 2 - size.width / 2), 'the card is in the middle').toBeLessThanOrEqual(1);
    await holds(size);
  });

/**
 * Fails on what is wrong with the state that is open: cut, pale, too small for a finger, or out of reach of the keyboard.
 * `atLeast` is how many links and buttons the page has beside its menu, so that a page that lost them is noticed.
 */
export async function looksRight(page: Page, state: string, { atLeast = 1 } = {}) {
  for (const size of [narrow, wide]) {
    await atEachLook(page, [size], state, async () => {
      await expectAccessible(page, { contrast: false });
      expect(await tooPale(page), 'too pale').toEqual([]);
    });
    if (size === narrow) await expectFitForAFinger(main(page), { atLeast });
    expect(await byKeyboard(page, 'main'), `${state}, ${size.width} px, by keyboard`).toEqual([]);
  }
}
