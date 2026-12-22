import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';

/** Fails when the page can be scrolled sideways in its window, naming both widths and what sticks out. */
export async function expectNoSidewaysScroll(page: Page): Promise<void> {
  const found = await page.evaluate(() => {
    const root = document.documentElement;
    const width = root.clientWidth;
    if (root.scrollWidth <= width) return null;
    // What sits in a box that scrolls or cuts by itself does not widen the page.
    const boxed = (el: Element) => {
      for (let p = el.parentElement; p && p !== document.body && p !== root; p = p.parentElement) {
        if (getComputedStyle(p).overflowX !== 'visible') return true;
      }
      return false;
    };
    const sticking = [...document.body.querySelectorAll('*')]
      .filter((el) => el.getBoundingClientRect().right > width && !boxed(el))
      .map((el) => `${el.tagName.toLowerCase()}${el.id ? `#${el.id}` : ''}${[...el.classList].map((c) => `.${c}`).join('')}`);
    return { page: root.scrollWidth, width, sticking: sticking.slice(0, 10) };
  });
  if (found) {
    throw new Error(
      `${page.url()} scrolls sideways: the page is ${found.page}px wide in a window of ${found.width}px. ` +
        `Sticking out: ${found.sticking.join(', ') || 'no element by itself'}`,
    );
  }
}

/**
 * Fails on what axe's WCAG 2.0 to 2.2 A and AA rules find on the page, naming the rule and the element. `except` is
 * left out, as a selector.
 */
export async function expectAccessible(page: Page, { except }: { except?: string } = {}): Promise<void> {
  const axe = new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']);
  if (except) axe.exclude(except);
  const { violations } = await axe.analyze();
  if (violations.length) {
    const lines = violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${v.help}: ${n.target.join(' ')}`));
    throw new Error(`${page.url()} is not accessible:\n${lines.join('\n')}`);
  }
}
