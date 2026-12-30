import type { Locator, Page } from '@playwright/test';
import { ofChoicesNotMade } from './choices.ts';

export interface Read {
  /** Every word a person can see, one space between them. Not the menu's. */
  text: string;
  /** What can be pressed or filled in, by the name a person reads or hears. Not the menu's. */
  controls: string[];
  /** The controls that are there and can't be used, each with why: not drawn, off the screen, or under something. */
  outOfReach: string[];
}

/**
 * Reads the open page as a person would, all but the menu (an <aside>). A control is tried where it is, after
 * scrolling to it. What the page hides on purpose (`hidden`, a closed <details>) counts as not there. A box of a choice
 * that is not chosen is one of the controls, and is not drawn until it is.
 */
export async function readPage(page: Page): Promise<Read> {
  return (await ofChoicesNotMade(page)).evaluate((notMade) => {
    // The marks that keep the direction of a name to itself are not read.
    const tidy = (s: string | null | undefined) => (s ?? '').replace(/[\u2068\u2069]/g, '').replace(/\s+/g, ' ').trim();
    const left = (el: Element) => {
      if (el.closest('aside, [hidden], script, style, noscript')) return true;
      const closed = el.parentElement?.closest('details:not([open])');
      return !!closed && !el.closest('summary');
    };

    const words: string[] = [];
    const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const el = node.parentElement!;
      if (!tidy(node.textContent) || left(el)) continue;
      if (!el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
      const range = document.createRange();
      range.selectNodeContents(node);
      if ([...range.getClientRects()].some((r) => r.width > 1 && r.height > 1)) words.push(tidy(node.textContent));
    }

    const controls: string[] = [];
    const outOfReach: string[] = [];
    for (const el of document.querySelectorAll<HTMLElement>('a[href], button, input, select, textarea, summary')) {
      if (left(el) || (el as HTMLInputElement).type === 'hidden') continue;
      const labels = [...((el as HTMLInputElement).labels ?? [])];
      const name = tidy(
        el.getAttribute('aria-label') || labels.map((l) => l.querySelector('span')?.textContent || l.textContent).join(' ') ||
        el.textContent || el.title || el.getAttribute('placeholder') || el.getAttribute('name'),
      );
      controls.push(name);
      // A tick box or a file field drawn by its label, or by the box around it, is used there.
      const spots: Element[] = [el, ...labels, ...[el.closest('[data-dropzone]') ?? []].flat()];
      const why = spots.map((spot) => {
        spot.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
        const box = [...spot.getClientRects()].find((r) => r.width > 2 && r.height > 2);
        if (!box || !spot.checkVisibility({ opacityProperty: true, visibilityProperty: true })) return 'not drawn';
        const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
        if (!hit) return 'off the screen';
        if (spots.some((s) => s.contains(hit))) return '';
        return `under <${hit.tagName.toLowerCase()} class="${hit.getAttribute('class') ?? ''}">`;
      });
      const waits = why.every((one) => one === 'not drawn') && notMade.some(({ box }) => box === el);
      if (!waits && !why.includes('')) outOfReach.push(`"${name}" (<${el.tagName.toLowerCase()}>): ${why[0]}`);
    }
    return { text: words.join(' '), controls, outOfReach };
  });
}

/**
 * Whether the page is dark or light: what lies behind everything, every sheet of some size on it, and the words, which
 * are the other way round. A button is no sheet, however high its words make it. All of them agree, or it is `mixed` and says what does not.
 */
export async function themeOf(page: Page): Promise<string> {
  return page.evaluate(() => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
    /** How light a colour is, 0 to 1, or null when it lets most of what is behind it through. */
    const lightness = (colour: string) => {
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = colour;
      ctx.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
      return a < 128 ? null : (0.299 * r + 0.587 * g + 0.114 * b) / 255;
    };
    const behind = [document.body, document.documentElement].map((el) => lightness(getComputedStyle(el).backgroundColor)).find((l) => l !== null);
    if (behind === undefined) return 'the page has no background of its own';
    const theme = behind < 0.5 ? 'dark' : 'light';
    const odd: string[] = [];
    for (const el of document.body.querySelectorAll<HTMLElement>('*')) {
      const box = el.getBoundingClientRect();
      if (!el.checkVisibility() || box.width < 200 || box.height < 60 || el.matches('button, .btn')) continue;
      const own = lightness(getComputedStyle(el).backgroundColor);
      if (own !== null && own < 0.5 !== (behind < 0.5)) odd.push(`<${el.tagName.toLowerCase()} class="${el.className}">`);
    }
    const words = document.querySelector('h1, h2, h3, h4, main p, main label');
    if (words) {
      const ink = lightness(getComputedStyle(words).color);
      if (ink !== null && ink < 0.5 === (behind < 0.5)) odd.push(`the words "${words.textContent?.trim().slice(0, 40)}"`);
    }
    return odd.length ? `mixed: ${theme}, but not ${odd.slice(0, 5).join(', ')}` : theme;
  });
}

/** What has the focus, where it is, and whether a person can see that it has it. */
export const focused = (page: Page) =>
  page.evaluate(() => {
    const el = document.activeElement as HTMLElement;
    const name = (el.getAttribute('aria-label') || el.innerText || el.getAttribute('name') || el.tagName).replace(/\s+/g, ' ').trim();
    // A tick box is drawn by what stands beside it, and the search field by the box around it, whose ring is a shadow.
    const drawn = [el, ...(el.matches('input[type=checkbox]') ? [...(el.closest('label')?.querySelectorAll('*') ?? [])] : [])];
    const search = el.closest<HTMLElement>('.search:focus-within');
    const outlined = drawn.find((d) => {
      const s = getComputedStyle(d);
      return s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) >= 1;
    }) ?? (search && / 0px 0px 0px 2px/.test(getComputedStyle(search).boxShadow) ? search : undefined);
    const box = (outlined ?? el).getBoundingClientRect();
    // The window follows the caret of a high field, and not the whole of it.
    const [top, bottom] = el.matches('textarea') ? [Math.max(0, box.top), Math.min(innerHeight, box.bottom)] : [box.top, box.bottom];
    const at = document.elementFromPoint(box.x + box.width / 2, (top + bottom) / 2);
    const inSight = !!at && (el.contains(at) || at.contains(el) || !!el.closest('label')?.contains(at));
    return {
      name,
      where: el === document.body ? 'nowhere' : el.closest('dialog') ? 'the question' : el.closest('#drawer-root') ? 'the panel' : el.closest('#held-panel') ? 'the open held message' : el.closest('tbody tr') ? 'a row' : 'the page',
      row: el.closest('tbody tr')?.querySelector('.person-name')?.textContent?.trim(),
      shown: !!outlined && inSight,
    };
  });

/** Presses Tab until something with such a name has the focus. */
export async function tabTo(page: Page, what: RegExp) {
  const passed: string[] = [];
  for (let i = 0; i < 40; i++) {
    const at = await focused(page);
    if (what.test(at.name)) return at;
    passed.push(at.name);
    await page.keyboard.press('Tab');
  }
  throw new Error(`Tab does not reach ${what}, only ${passed.join(', ')}`);
}

/** Presses Tab until this has the focus. */
export async function tabInto(page: Page, what: Locator) {
  for (let i = 0; i < 40; i++) {
    if (await what.evaluate((el) => el === document.activeElement)) return;
    await page.keyboard.press('Tab');
  }
  throw new Error(`Tab does not reach ${what}`);
}

/** The box around some words that has to be scrolled sideways to read them all, or null when it fits. */
export async function scrolling(words: Locator) {
  const box = await words.evaluateHandle((el) => {
    for (let at: Element | null = el; at && at.tagName !== 'MAIN'; at = at.parentElement) {
      if (getComputedStyle(at).overflowX !== 'visible' && at.scrollWidth > at.clientWidth + 1) return at;
    }
    return null;
  });
  return box.asElement();
}
