import type { Page } from '@playwright/test';
import { tooPale } from './drawn.ts';
import { expectAccessible, expectNoSidewaysScroll, narrow, wide } from './expect.ts';
import { byKeyboard } from './keyboard.ts';
import { expect } from './test.ts';

/** In both looks and at both widths: nothing is cut or pale, and the keyboard goes everywhere. */
export async function wellMade(page: Page): Promise<void> {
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
