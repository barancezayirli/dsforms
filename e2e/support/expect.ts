import AxeBuilder from '@axe-core/playwright';
import type { Frame, Locator, Page } from '@playwright/test';
import { expect } from './test.ts';

export const phone = { width: 390, height: 844 };
export const tablet = { width: 768, height: 1024 };
export const wide = { width: 1280, height: 800 };
/** What the website is drawn at. */
export const desk = { width: 1440, height: 900 };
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

/**
 * Every link, button and choice in a part of the page, and what `more` selects, has a place for a finger: a press
 * anywhere in some circle of 44 px hits it. So what stands over a part of it, as the line under a name, counts. `except`
 * is left out, as a selector.
 */
export async function expectFitForAFinger(part: Locator, { more = [], atLeast = 6, except }: { more?: string[]; atLeast?: number; except?: string } = {}): Promise<void> {
  const { small, looked } = await part.evaluate((el, { more, except, slides }) => {
    // A choice is pressed on its label, which is drawn in its place. A link within a sentence is as high as its line.
    const inSentence = (el: HTMLElement) => el.tagName === 'A' && getComputedStyle(el).display === 'inline' && el.parentElement!.textContent!.trim() !== el.textContent!.trim();
    const all = [...el.querySelectorAll<HTMLElement>(['a[href]', 'button', 'summary', 'label:has(input)', ...more].join())]
      .filter((el) => el.checkVisibility({ visibilityProperty: true }) && !inSentence(el) && !(except && el.closest(except)));
    const small: string[] = [];
    const around = Array.from({ length: 16 }, (_, i) => [21.5 * Math.cos((i * Math.PI) / 8), 21.5 * Math.sin((i * Math.PI) / 8)] as const);
    for (const what of all) {
      let box = what.getBoundingClientRect();
      const scrolled = [...function* () { for (let p = what.parentElement; p; p = p.parentElement) yield [p, p.scrollTop, p.scrollLeft] as const; }()];
      if (box.top < 0 || box.bottom > innerHeight || what.closest(slides)) {
        what.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
        box = what.getBoundingClientRect();
      }
      const hits = (x: number, y: number) => {
        const at = document.elementFromPoint(x, y);
        return !!at && (what.contains(at) || (at as HTMLElement).closest('label') === what);
      };
      const middle = { x: (box.left + box.right) / 2, y: (box.top + box.bottom) / 2 };
      const holds = (x: number, y: number) => hits(x, y) && around.every(([dx, dy]) => hits(x + dx, y + dy));
      let fits = box.width > 43 && box.height > 43 && holds(middle.x, middle.y);
      for (let y = box.top + 21.5; !fits && y <= box.bottom - 21.5; y += 1) for (let x = box.left + 21.5; !fits && x <= box.right - 21.5; x += 4) fits = holds(x, y);
      if (!fits) {
        let [up, down] = [0, 0];
        for (let y = box.top; y < box.bottom; y += 1) if (hits(middle.x, y + 0.5)) [up, down] = [up || y, y + 1];
        small.push(`"${(what.getAttribute('aria-label') || what.textContent!.trim() || what.querySelector('input')?.getAttribute('aria-label') || '').replace(/\s+/g, ' ').trim().slice(0, 60)}": ${Math.round(box.width)} by ${Math.round(box.height)}, and in its middle a press hits ${Math.round(down - up)} of the height`);
      }
      for (const [p, top, left] of scrolled) if (p.scrollTop !== top || p.scrollLeft !== left) p.scrollTo({ top, left, behavior: 'instant' });
    }
    return { looked: all.length, small };
  }, { more, except, slides });
  expect(looked, 'links and buttons found').toBeGreaterThanOrEqual(atLeast);
  expect(small).toEqual([]);
}

/**
 * The reason at the first field that is wrong, where whoever sent the page does not see all of it: it is out of the window,
 * or under something. A script may still bring it there, so it is given a while. `part` is what lies in front (inFront).
 */
export async function reasonOutOfSight(page: Page, part = 'main'): Promise<string[]> {
  const unseen = () => page.locator(part).first().evaluate((el) => {
    const field = [...el.querySelectorAll('[aria-invalid="true"]')].find((one) => one.checkVisibility());
    const reasons = (field?.getAttribute('aria-describedby') ?? '').split(/\s+/).flatMap((id) => (id && document.getElementById(id)) || []).filter((one) => one.checkVisibility() && one.textContent!.trim());
    return reasons.flatMap((reason) => {
      const box = reason.getBoundingClientRect();
      const what = `"${reason.textContent!.trim().slice(0, 60)}" from ${Math.round(box.top)} to ${Math.round(box.bottom)}, in a window of ${innerHeight}`;
      if (box.top < 0 || box.bottom > innerHeight) return [what];
      const over = document.elementFromPoint((box.left + box.right) / 2, (box.top + box.bottom) / 2);
      return over && (reason.contains(over) || over.contains(reason)) ? [] : [`${what}, under something`];
    }).join('; ');
  });
  let last = '';
  await expect.poll(async () => (last = await unseen()), { timeout: 2_000 }).toBe('').catch(() => {});
  return last ? [last] : [];
}

/**
 * What a page that asks before something is done lacks for it: the box, and the scripts that put the question into it.
 * Without them the attribute is ignored in silence, and what should have been asked about is done at once.
 */
export const asksNothing = (page: Page) =>
  page.evaluate(() => {
    const first = document.querySelector('[data-confirm], [data-confirm-named]');
    if (!first) return [];
    const needs = { 'the box of the question': '.question:not([aria-modal])', 'question.js': 'script[src^="/static/question.js"]', 'app.js': 'script[src^="/static/app.js"]' };
    return Object.entries(needs).flatMap(([what, at]) => (document.querySelector(at) ? [] : [`"${first.getAttribute('data-confirm-title') ?? first.textContent!.trim().slice(0, 40)}" is not asked without ${what}`]));
  });

/** The buttons in the head of a page that stand on more than one row, though there is room for all of them on one. */
export const headApart = (page: Page) =>
  page.locator('.header-actions').evaluateAll((all) =>
    all.flatMap((actions) => {
      const buttons = [...actions.querySelectorAll<HTMLElement>('.btn')].filter((b) => b.checkVisibility()).map((b) => ({ name: b.textContent!.trim() || b.getAttribute('aria-label'), box: b.getBoundingClientRect() }));
      const gap = parseFloat(getComputedStyle(actions).columnGap) || 0;
      const needs = buttons.reduce((sum, { box }) => sum + box.width + gap, -gap);
      const rows = new Set(buttons.map(({ box }) => Math.round((box.top + box.bottom) / 2)));
      return rows.size > 1 && needs <= actions.clientWidth ? [`${buttons.map(({ name, box }) => `"${name}" at ${Math.round(box.top)}`).join(', ')}: ${Math.round(needs)} px of ${actions.clientWidth}`] : [];
    }));

/**
 * The one line that may be longer than the page, and is scrolled within itself: the tags over an inbox on a phone (T51,
 * as drawn). It has to scroll, not to be cut. That each tag can be reached is in tags.spec.ts.
 */
export const slides = 'nav[aria-label="Filter by tag"]';

/** Makes all letters of a page, or of a frame in it, twice as large and nothing else, as a browser does whose letters alone are made larger. */
export const twiceTheLetters = (page: Page | Frame) =>
  page.evaluate(() => {
    const all = [...document.querySelectorAll<HTMLElement>('body, body *')].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
    for (const [el, size] of all) el.style.fontSize = `${size * 2}px`;
  });

/** What scrolls sideways inside a part of the page, or is cut at its edge without "…". A field moves its own text along. */
export const pushedSideways = (part: Locator) =>
  part.evaluate((el, slides) =>
    [el, ...el.querySelectorAll<HTMLElement>('*')]
      .filter((e) => {
        const s = getComputedStyle(e);
        return e.checkVisibility() && s.overflowX !== 'visible' && s.textOverflow !== 'ellipsis' && !e.closest('.code') && e.tagName !== 'INPUT' && !(e.matches(slides) && ['auto', 'scroll'].includes(s.overflowX)) && e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1;
      })
      .map((e) => `<${e.tagName.toLowerCase()} class="${e.getAttribute('class') ?? ''}"> ${e.scrollWidth} in ${e.clientWidth}`), slides);

/** The buttons at the foot of the cards that run out of the room their card has, or lie on each other. */
export const buttonsOutOfCard = (page: Page) =>
  page.locator('.card-actions').evaluateAll((rows) =>
    rows.filter((row) => row.checkVisibility()).flatMap((row) => {
      const card = row.closest('.card')!;
      const [edge, style] = [card.getBoundingClientRect(), getComputedStyle(card)];
      const [left, right] = [edge.left + parseFloat(style.paddingLeft), edge.right - parseFloat(style.paddingRight)];
      const all = [...row.children].filter((b) => b.checkVisibility()).map((b) => ({ name: b.textContent!.trim() || b.getAttribute('aria-label'), box: b.getBoundingClientRect(), needs: b.scrollWidth - b.clientWidth }));
      const out = all.filter(({ box, needs }) => box.left < left - 1 || box.right > right + 1 || needs > 1).map(({ name, box, needs }) => `"${name}" from ${Math.round(box.left)} to ${Math.round(box.right)}, in ${Math.round(left)} to ${Math.round(right)}, with ${needs} px more in it`);
      const over = all.flatMap((a, i) => all.slice(i + 1).filter((b) => a.box.left < b.box.right - 1 && b.box.left < a.box.right - 1 && a.box.top < b.box.bottom - 1 && b.box.top < a.box.bottom - 1).map((b) => `"${a.name}" lies on "${b.name}"`));
      return [...out, ...over];
    }));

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
 * they stand in, or as the rest of the cell in a list, which has at least its fair share of the row. For a plain word it is
 * at least half of its entry or its card: a cell that its neighbour has pressed to a few pixels is no reason to break
 * "now". What is longer has to break: an address after its "@", and within a part only when that part is too long.
 * A line may end after a hyphen or a slash, unless `whole` asks for a name in a list to stay on one line
 * where it has the room.
 */
export const brokenWords = (part: Locator, { whole: kept = false } = {}) =>
  part.evaluate((el, kept) => {
    const out: string[] = [];
    const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      const [holder, text] = [node.parentElement!, node.textContent!];
      if (!text.trim() || holder.closest('.code, option, textarea') || !holder.checkVisibility()) continue;
      let block = holder;
      while (['inline', 'contents'].includes(getComputedStyle(block).display)) block = block.parentElement!;
      const style = getComputedStyle(block);
      const own = block.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
      const entry = block.closest('tr, .card-form, .recent-row, .rule-allowed');
      const around = entry ?? block.closest('.card, .drawer') ?? el;
      const pads = (el: Element) => parseFloat(getComputedStyle(el).paddingLeft) + parseFloat(getComputedStyle(el).paddingRight);
      const half = around.getBoundingClientRect().width / 2;
      // In a cell of a list it may go on to the end of the cell, or of the cell's fair share of the row.
      const cell = block.closest('td');
      let inCell = 0;
      if (cell) {
        const [box, inner, row] = [cell.getBoundingClientRect(), getComputedStyle(cell), cell.parentElement!];
        const left = Math.max(box.left + parseFloat(inner.paddingLeft), block.getBoundingClientRect().left);
        const share = inner.display === 'table-cell' ? box.left + row.getBoundingClientRect().width / row.children.length : 0;
        inCell = Math.max(box.right, share) - parseFloat(inner.paddingRight) - left;
      }
      // What stands beside its label may go to a line of its own, under it.
      const pair = block.closest('.field-grid');
      const wholeLine = !entry && pair ? pair.clientWidth - pads(pair) : own;
      const pieces = (from: number, length: number) => {
        const range = document.createRange();
        range.setStart(node!, from);
        range.setEnd(node!, from + length);
        return [...range.getClientRects()].filter((r) => r.width > 0);
      };
      const long = (all: DOMRect[]) => all.reduce((sum, r) => sum + r.width, 0);
      for (const { 0: whole, index } of text.matchAll(/\S+/g)) {
        const plain = /^[\p{L}\p{M}\p{N}'\u2019.,;:!?()\u201c\u201d]+$/u.test(whole) && !/[.:]\S/.test(whole);
        const room = Math.max(own, inCell, plain ? half : 0, wholeLine);
        const fits = (from: number, length: number) => long(pieces(index + from, length)) <= room;
        // An address that needs two lines breaks after its "@".
        const name = whole.indexOf('@') + 1;
        const parts = fits(0, whole.length) ? [[0, whole.length]] : [[0, name], [name, whole.length - name]].filter(([from, length]) => name && length && fits(from, length));
        for (const [from, length] of parts) for (const { 0: word, index: at } of whole.slice(from, from + length).matchAll(kept && cell ? /.+/g : /[^\-\/?\u2010-\u2014]+/g)) {
          const seen = pieces(index + from + at, word.length);
          const lines = new Set(seen.map((r) => Math.round(r.top))).size;
          // Or once in a word, with a hyphen that the browser puts there by the rules of the language.
          if (lines > (style.hyphens === 'auto' ? 2 : 1)) out.push(`"${word.slice(0, 40)}" of "${block.textContent!.replace(/\s+/g, ' ').trim().slice(0, 40)}", ${Math.round(long(seen))} px long, in a box of ${Math.round(own)} px`);
        }
      }
    }
    return out;
  }, kept);

/**
 * Texts of a part of the page of which lines are out of sight, below the edge of their box, and that don't say so: a
 * `title` with all of it does, and so does the preview of a message, whose row opens it. innerText has the whole text
 * either way.
 */
export const cutInHeight = (part: Locator) =>
  part.evaluate((el) =>
    [...el.querySelectorAll<HTMLElement>('*')].flatMap((box) => {
      const [style, text] = [getComputedStyle(box), (box.textContent ?? '').replace(/\s+/g, ' ').trim()];
      const line = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * 1.2;
      // What only a screen reader reads is a box of one pixel.
      if (!text || box.closest('.cell-preview') || !['hidden', 'clip'].includes(style.overflowY) || box.clientHeight <= 1 || !box.checkVisibility({ visibilityProperty: true }) || box.scrollHeight - box.clientHeight < line / 2) return [];
      const says = box.closest('[title]')?.getAttribute('title')?.replace(/\s+/g, ' ').trim();
      return says?.includes(text) ? [] : [`"${text.slice(0, 60)}", ${box.scrollHeight} px high, in a box of ${box.clientHeight}`];
    }));

/** The letter of the drawings (form.freebie.file), whose long line wraps on a phone. */
export const aLetter = 'Hi {{name}},\n\nhere is the price list you asked for. Write back if you have a question.\n\nAda, Boxworks';

/**
 * The boxes for a text and the frames in a part of the page that show less than what is in them, and scroll by themselves.
 * Each box holds `text` while this looks, since what a test types is shorter, or much longer; its own is put back at once.
 * A frame becomes as high as its page only once that is there, so it is given the time.
 */
export const cutInside = (part: Locator, text = aLetter) =>
  part.evaluate(async (el, text) => {
    const boxes = [...el.querySelectorAll('textarea')].filter((box) => box.checkVisibility()).flatMap((box) => {
      const was = box.value;
      box.value = text;
      const [needs, has] = [box.scrollHeight, box.clientHeight];
      box.value = was;
      const line = parseFloat(getComputedStyle(box).lineHeight);
      return needs > has + 1 ? [`the box "${(box.labels?.[0]?.textContent ?? box.name).trim()}" is ${Math.ceil((needs - has) / line)} lines too low for a letter, ${needs} px in ${has}`] : [];
    });
    const frames = () => [...el.querySelectorAll('iframe')].filter((frame) => frame.checkVisibility()).flatMap((frame) => {
      const root = frame.contentDocument?.scrollingElement;
      const named = `the frame "${frame.title}"`;
      if (!root) return [`${named} has a page that can't be looked at`];
      const [down, across] = [root.scrollHeight - frame.clientHeight, root.scrollWidth - frame.clientWidth];
      return down > 1 || across > 1 ? [`${named} is ${frame.clientWidth} by ${frame.clientHeight}, and its page ${root.scrollWidth} by ${root.scrollHeight}`] : [];
    });
    const until = performance.now() + 5_000;
    while (frames().length && performance.now() < until) await new Promise((next) => requestAnimationFrame(next));
    return [...boxes, ...frames()];
  }, text);

/** The heads of the tables in a part of the page that lie on each other, or leave the column they stand over. */
export const crowdedHeads = (part: Locator) =>
  part.evaluate((el) =>
    [...el.querySelectorAll('table')].flatMap((table) => {
      const heads = [...table.querySelectorAll('thead th')].filter((th) => th.checkVisibility() && th.textContent!.trim() && !th.querySelector('.unseen')).map((th) => {
        const range = document.createRange();
        range.selectNodeContents(th);
        return { name: `"${th.textContent!.trim()}"`, words: range.getBoundingClientRect(), column: th.getBoundingClientRect() };
      });
      return heads.flatMap(({ name, words, column }, i) => [
        ...(words.right > column.right + 1 || words.left < column.left - 1 ? [`the head ${name}, ${Math.round(words.width)} px wide, stands over a column of ${Math.round(column.width)}`] : []),
        ...heads.slice(i + 1).filter((next) => Math.min(words.right, next.words.right) - Math.max(words.left, next.words.left) > 1 && Math.min(words.bottom, next.words.bottom) - Math.max(words.top, next.words.top) > 1)
          .map((next) => `the heads ${name} and ${next.name} lie on each other`),
      ]);
    }));

/**
 * Where a name of up to `long` px is cut, with "…" or at an edge. Each of the names is that long while this looks, since
 * those of a test are shorter, or much longer; what is in the page is put back at once.
 */
export const cutNames = (names: Locator, long = 120) =>
  names.evaluateAll((all, long) => {
    const written = all.filter((el) => el.checkVisibility()).map((name) => {
      const walk = document.createTreeWalker(name, NodeFilter.SHOW_TEXT, (text) => (text.textContent!.trim() ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP));
      const text = walk.nextNode()!;
      return { name, text, was: text.textContent };
    });
    if (!written.length) return ['no name is seen'];
    const one = document.createElement('span');
    one.style.cssText = 'position: absolute; visibility: hidden; white-space: nowrap;';
    written[0]!.text.parentElement!.append(one);
    one.textContent = 'Maximiliane Bergmann-Kowalski';
    while (one.getBoundingClientRect().width > long) one.textContent = one.textContent!.slice(0, -1);
    const name = one.textContent!;
    one.remove();
    for (const { text } of written) text.textContent = name;
    const rooms = written.flatMap(({ text }) => {
      for (let p = text.parentElement; p && !p.matches('tbody, .card'); p = p.parentElement) {
        if (getComputedStyle(p).overflowX !== 'visible' && p.scrollWidth > p.clientWidth + 1) return [p.clientWidth];
      }
      return [];
    });
    for (const { text, was } of written) text.textContent = was;
    return rooms.length ? [`"${name}", at most ${long} px long, is cut to ${Math.min(...rooms)} in ${rooms.length} of ${written.length} entries`] : [];
  }, long);
