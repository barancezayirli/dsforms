import type { Page } from '@playwright/test';

/** Fails when the page can be scrolled sideways in its window, naming both widths and what sticks out. */
export async function expectNoSidewaysScroll(_page: Page): Promise<void> {
  throw new Error('todo: expectNoSidewaysScroll');
}

/** Fails on anything axe finds on the page, naming the rule and the element. */
export async function expectAccessible(_page: Page): Promise<void> {
  throw new Error('todo: expectAccessible');
}
