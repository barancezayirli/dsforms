import AxeBuilder from '@axe-core/playwright';
import type { Locator, Page } from '@playwright/test';
import { expect } from './test.ts';

export const phone = { width: 390, height: 844 };
export const tablet = { width: 768, height: 1024 };
export const wide = { width: 1280, height: 800 };
export const narrow = { width: 320, height: 640 };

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
 * left out, as a selector, and so is contrast when tooPale (drawn.ts) looks at it.
 */
export async function expectAccessible(page: Page, { except, contrast = true }: { except?: string; contrast?: boolean } = {}): Promise<void> {
  const axe = new AxeBuilder({ page }).setLegacyMode(true).withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa']);
  if (!contrast) axe.disableRules('color-contrast');
  if (except) axe.exclude(except);
  const { violations } = await axe.analyze();
  if (violations.length) {
    const lines = violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${v.help}: ${n.target.join(' ')}`));
    throw new Error(`${page.url()} is not accessible:\n${lines.join('\n')}`);
  }
}

/** Every link, button and choice in a part of the page, and what `more` selects, is 44 px high and wide, as a finger needs. */
export async function expectFitForAFinger(part: Locator, { more = [], atLeast = 6 }: { more?: string[]; atLeast?: number } = {}): Promise<void> {
  const { small, looked } = await part.evaluate((el, more) => {
    // A choice is pressed on its label, which is drawn in its place. A link within a sentence is as high as its line.
    const inSentence = (el: HTMLElement) => el.tagName === 'A' && getComputedStyle(el).display === 'inline' && el.parentElement!.textContent!.trim() !== el.textContent!.trim();
    const all = [...el.querySelectorAll<HTMLElement>(['a[href]', 'button', 'summary', 'label:has(input)', ...more].join())].filter((el) => el.checkVisibility() && !inSentence(el));
    const boxes = all.map((el) => ({ name: (el.getAttribute('aria-label') || el.textContent || '').replace(/\s+/g, ' ').trim(), box: el.getBoundingClientRect() }));
    const few = boxes.filter(({ box }) => box.width < 43.5 || box.height < 43.5);
    return { looked: all.length, small: few.map(({ name, box }) => `"${name}": ${Math.round(box.width)} by ${Math.round(box.height)}`) };
  }, more);
  expect(looked, 'links and buttons found').toBeGreaterThanOrEqual(atLeast);
  expect(small).toEqual([]);
}

/** What scrolls sideways inside a part of the page, or is cut at its edge without "…". A field moves its own text along. */
export const pushedSideways = (part: Locator) =>
  part.evaluate((el) =>
    [el, ...el.querySelectorAll<HTMLElement>('*')]
      .filter((e) => {
        const s = getComputedStyle(e);
        return e.checkVisibility() && s.overflowX !== 'visible' && s.textOverflow !== 'ellipsis' && !e.closest('.code') && e.tagName !== 'INPUT' && e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1;
      })
      .map((e) => `<${e.tagName.toLowerCase()} class="${e.getAttribute('class') ?? ''}"> ${e.scrollWidth} in ${e.clientWidth}`));

/** The words of a part of the page that stick out of the cell, card, button, tag or notice they stand in. */
export const stickOut = (part: Locator) =>
  part.evaluate((el) => {
    const out: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const holder = node.parentElement!;
      const box = holder.closest('td, th, .card, .btn, .tag, .notice, .bar, .panel-box, .rule-box');
      if (!box || !node.textContent!.trim() || !holder.checkVisibility()) continue;
      let cut = false; // one that scrolls or ends in "…" keeps its words by itself
      for (let at: Element | null = holder; at && at !== box.parentElement; at = at.parentElement) cut ||= getComputedStyle(at).overflowX !== 'visible';
      if (cut) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const s = getComputedStyle(box);
      const edge = box.getBoundingClientRect();
      const [left, right] = [edge.left + parseFloat(s.paddingLeft), edge.right - parseFloat(s.paddingRight)];
      for (const r of range.getClientRects()) {
        if (r.width > 1 && (r.right > right + 1 || r.left < left - 1)) out.push(`"${node.textContent!.trim().slice(0, 40)}" from ${Math.round(r.left)} to ${Math.round(r.right)}, in ${Math.round(left)} to ${Math.round(right)}`);
      }
    }
    return out;
  });

/**
 * The words of a part of the page that are broken inside, though they would fit on a line. A line is as wide as the box
 * they stand in, and for a plain word at least half of its entry in a list or its card: a cell that its neighbour has
 * pressed to a few pixels is no reason to break "now". What is longer has to break, as an address of 200 letters does.
 */
export const brokenWords = (part: Locator) =>
  part.evaluate((el) => {
    const out: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const [holder, text] = [node.parentElement!, node.textContent!];
      if (!text.trim() || holder.closest('.code, option, textarea') || !holder.checkVisibility()) continue;
      let block = holder;
      while (['inline', 'contents'].includes(getComputedStyle(block).display)) block = block.parentElement!;
      const style = getComputedStyle(block);
      const own = block.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
      const half = (block.closest('tr, .card-form, .recent-row, .rule-allowed, .card') ?? el).getBoundingClientRect().width / 2;
      const pieces = (from: number, length: number) => {
        const range = document.createRange();
        range.setStart(node!, from);
        range.setEnd(node!, from + length);
        return [...range.getClientRects()].filter((r) => r.width > 0);
      };
      const long = (all: DOMRect[]) => all.reduce((sum, r) => sum + r.width, 0);
      for (const { 0: whole, index } of text.matchAll(/\S+/g)) {
        const plain = /^[\p{L}\p{M}\p{N}'\u2019.,;:!?()\u201c\u201d]+$/u.test(whole) && !/[.:]\S/.test(whole);
        if (long(pieces(index, whole.length)) > (plain ? Math.max(own, half) : own)) continue;
        // A line may end after a hyphen or a slash.
        for (const { 0: word, index: at } of whole.matchAll(/[^\-\/?\u2010-\u2014]+/g)) {
          const seen = pieces(index + at, word.length);
          const lines = new Set(seen.map((r) => Math.round(r.top))).size;
          // Or once in a word, with a hyphen that the browser puts there by the rules of the language.
          if (lines > (style.hyphens === 'auto' ? 2 : 1)) out.push(`"${word.slice(0, 40)}" of "${block.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40)}", ${Math.round(long(seen))} px long, in a box of ${Math.round(own)} px`);
        }
      }
    }
    return out;
  });
