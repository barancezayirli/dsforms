// Going through a page with the Tab key alone, both ways.
import type { Page } from '@playwright/test';
import { focused } from './read.ts';

/** How many places are looked at each way: the rows of a long list are alike. */
const most = 40;

/**
 * What has the focus and is covered by the head of the page, or has a ring that runs through words: its own, or those
 * of what stands beside it.
 */
const wrongHere = (page: Page) =>
  page.evaluate(() => {
    const at = document.activeElement as HTMLElement;
    const wrong: string[] = [];
    // A tick box shows its ring on what is drawn in its place.
    const ringed = [at, ...(at.closest('.field-tick')?.querySelectorAll('*') ?? [])].find((el) => getComputedStyle(el).outlineStyle !== 'none' && parseFloat(getComputedStyle(el).outlineWidth) >= 1);
    const { outlineOffset, outlineWidth } = getComputedStyle(ringed ?? at);
    const box = (ringed ?? at).getBoundingClientRect();
    const grown = (by: number) => ({ left: box.left - by, top: box.top - by, right: box.right + by, bottom: box.bottom + by });
    const [inside, outside] = [grown(parseFloat(outlineOffset)), grown(parseFloat(outlineOffset) + (ringed ? parseFloat(outlineWidth) : 0))];

    const head = document.querySelector('header.header');
    if (head && !head.contains(at) && head.parentElement!.contains(at)) {
      const { top, bottom } = head.getBoundingClientRect();
      if (outside.top < bottom - 0.5 && outside.bottom > top) wrong.push(`is under the head, with its ring, by ${Math.round(bottom - outside.top)} px`);
    }

    // A field has its words inside it, and a link within a sentence stands as near to its neighbours as any word.
    if (!ringed || ringed.matches('input, select, textarea') || getComputedStyle(ringed).display === 'inline') return wrong;
    const near = at.closest('tr, .card-form, .recent-row, .rule-allowed, .bar, .card, header, .drawer, dialog, nav') ?? document.body;
    const walk = document.createTreeWalker(near, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const holder = node.parentElement!;
      if (!node.textContent!.trim() || holder.closest('option, textarea') || !holder.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      const high = parseFloat(getComputedStyle(holder).fontSize) * 0.3; // the letters, without the room over and under a line
      for (const line of range.getClientRects()) {
        let word = { left: line.left, right: line.right, top: (line.top + line.bottom) / 2 - high, bottom: (line.top + line.bottom) / 2 + high };
        for (let p: Element | null = holder; p && p !== document.body; p = p.parentElement) {
          if (getComputedStyle(p).overflowX === 'visible') continue;
          const cut = p.getBoundingClientRect();
          word = { left: Math.max(word.left, cut.left), right: Math.min(word.right, cut.right), top: Math.max(word.top, cut.top), bottom: Math.min(word.bottom, cut.bottom) };
        }
        if (word.right - word.left < 1 || word.bottom - word.top < 1) continue;
        const touches = word.left < outside.right - 0.5 && word.right > outside.left + 0.5 && word.top < outside.bottom - 0.5 && word.bottom > outside.top + 0.5;
        const within = word.left >= inside.left - 0.5 && word.right <= inside.right + 0.5 && word.top >= inside.top - 0.5 && word.bottom <= inside.bottom + 0.5;
        // Not what lies under something else, as the text that was scrolled under a bar does.
        const seen = () => [0.1, 0.5, 0.9].some((share) => {
          const over = document.elementFromPoint(word.left + share * (word.right - word.left), (word.top + word.bottom) / 2);
          return !!over && (holder.contains(over) || over.contains(holder) && over !== document.body);
        });
        if (touches && !within && seen()) wrong.push(`has a ring through "${node.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40)}"`);
      }
    }
    return wrong;
  });

/**
 * Goes through a part of the open page with Tab and back with Shift and Tab, and says what had the focus and did not
 * show it, was under the head or has its ring through words, and what never had the focus.
 */
export async function byKeyboard(page: Page, part: string): Promise<string[]> {
  const from = page.locator(part).first();
  await page.emulateMedia({ reducedMotion: 'reduce' }); // The window follows the focus at once.
  const wrong = new Set<string>();
  for (const key of ['Tab', 'Shift+Tab']) {
    await from.evaluate((el: HTMLElement, back) => {
      for (const at of el.querySelectorAll('[data-passed]')) at.removeAttribute('data-passed');
      const last = [...el.querySelectorAll<HTMLElement>('a[href], button, select, textarea, input')].filter((c) => c.checkVisibility({ visibilityProperty: true }) && c.tabIndex >= 0 && !c.matches(':disabled')).at(-1);
      if (back && last) return last.focus();
      el.tabIndex = -1;
      window.scrollTo({ top: 0, behavior: 'instant' });
      el.focus({ preventScroll: true });
    }, key !== 'Tab');
    let stops = 0;
    for (; stops < most; stops++) {
      await page.keyboard.press(key);
      const goesOn = await from.evaluate((el) => {
        const at = document.activeElement!;
        if (!el.contains(at) || at === el || at.hasAttribute('data-passed')) return false;
        at.setAttribute('data-passed', '');
        return true;
      });
      if (!goesOn) break;
      const { name, shown } = await focused(page);
      for (const what of [...(shown ? [] : ['has the focus, and that can not be seen']), ...(await wrongHere(page))]) wrong.add(`${key}: "${name.slice(0, 60)}" ${what}`);
    }
    if (key !== 'Tab' || stops === most) continue;
    const missed = await from.evaluate((el) =>
      [...el.querySelectorAll<HTMLInputElement>('a[href], button, select, textarea, input, summary')]
        // One of a set of choices has the focus for all, and the arrows go to the others.
        .filter((c) => c.checkVisibility({ visibilityProperty: true }) && c.tabIndex >= 0 && !c.matches(':disabled, [data-passed]') && !(c.type === 'radio' && el.querySelector(`[data-passed][name="${c.name}"]`)))
        .map((c) => `"${(c.getAttribute('aria-label') || c.textContent || c.name).trim().slice(0, 60)}" is never reached`));
    for (const what of missed) wrong.add(what);
  }
  return [...wrong];
}
