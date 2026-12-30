// What a page looks like once it is drawn: its pixels, and the contrast of what stands on them.
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { until } from './until.ts';

/** A part of the page, from its top left corner. */
export interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/**
 * The colours in some boxes of what the window shows: for each box its rows of pixels, one after another. `fullPage`
 * looks at the whole page, and `distinct` gives each colour of a box once.
 */
export async function pixels(page: Page, boxes: Box[], { fullPage = false, distinct = false } = {}): Promise<number[][][]> {
  const picture = (await page.screenshot({ fullPage, scale: 'css' })).toString('base64');
  return page.evaluate(async ({ picture, boxes, distinct }) => {
    const drawn = await createImageBitmap(new Blob([Uint8Array.from(atob(picture), (c) => c.charCodeAt(0))], { type: 'image/png' }));
    const canvas = document.createElement('canvas');
    [canvas.width, canvas.height] = [drawn.width, drawn.height];
    const look = canvas.getContext('2d', { willReadFrequently: true })!;
    look.drawImage(drawn, 0, 0);
    return boxes.map(({ x, y, width, height }) => {
      const { data } = look.getImageData(x, y, width, height);
      const all = Array.from({ length: width * height }, (_, i) => (data[i * 4]! << 16) | (data[i * 4 + 1]! << 8) | data[i * 4 + 2]!);
      return (distinct ? [...new Set(all)] : all).map((c) => [c >> 16, (c >> 8) & 255, c & 255]);
    });
  }, { picture, boxes, distinct });
}

/** Something that has to stand out from what is behind or beside it. */
interface Part {
  what: string;
  atLeast: number;
  /** Its own colour, 0 to 255, and how much of what is behind it shows through. */
  colour: [number, number, number, number];
  /** Where what is behind or beside it is seen. */
  on: Box[];
}

const luminance = (colour: number[]) => {
  const [r, g, b] = colour.map((c) => (c / 255 <= 0.04045 ? c / 255 / 12.92 : ((c / 255 + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};

/** The contrast of two colours as WCAG counts it, from 1 to 21. */
export function contrast(a: number[], b: number[]): number {
  const [light, dark] = [luminance(a), luminance(b)].toSorted((x, y) => y - x);
  return (light + 0.05) / (dark + 0.05);
}

/**
 * The words of the open page that are too pale to read on paper, each with its contrast, and how many pieces of text were
 * looked at. A browser prints no backgrounds unless it is asked to, so a colour is held against white, whatever is behind it.
 */
export async function paleOnPaper(page: Page): Promise<{ looked: number; pale: string[] }> {
  const all = await page.evaluate(() => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
    const onWhite = (colour: string, opacity: number) => {
      ctx.globalAlpha = 1;
      ctx.fillStyle = 'white';
      ctx.fillRect(0, 0, 1, 1);
      ctx.globalAlpha = opacity;
      ctx.fillStyle = colour;
      ctx.fillRect(0, 0, 1, 1);
      return [...ctx.getImageData(0, 0, 1, 1).data].slice(0, 3);
    };
    const opacity = (el: Element | null): number => (el ? parseFloat(getComputedStyle(el).opacity) * opacity(el.parentElement) : 1);
    return [...document.body.querySelectorAll('*')].filter((el) => el.checkVisibility({ visibilityProperty: true })).flatMap((el) => {
      const own = [...el.childNodes].filter((node) => node.nodeType === Node.TEXT_NODE).map((node) => node.textContent!.trim()).join(' ').trim();
      const words: [string, string][] = [[own, getComputedStyle(el).color]];
      for (const beside of ['::before', '::after']) {
        const style = getComputedStyle(el, beside);
        if (style.display !== 'none') words.push([/^"(.*)"$/.exec(style.content)?.[1] ?? '', style.color]);
      }
      return words.filter(([says]) => /[\p{L}\p{N}]/u.test(says)).map(([says, colour]) => ({ what: `"${says.slice(0, 40)}" in ${colour}`, colour: onWhite(colour, opacity(el)) }));
    });
  });
  const pale = all.map((one) => ({ ...one, by: contrast(one.colour, [255, 255, 255]) })).filter((one) => one.by < 4.5);
  return { looked: all.length, pale: pale.map((one) => `${one.what}: ${one.by.toFixed(2)} to 1, not 4.5`) };
}

/** What a person looks at: the question, the side panel or the menu that lies over the page, else the page inside its frame. */
export async function inFront(page: Page): Promise<string> {
  for (const over of ['dialog[open]', '#drawer-root .drawer', 'body.nav-open .sidebar', '.sidebar:target']) if (await page.locator(over).count()) return over;
  return 'main';
}

/**
 * What stands out too little in a part of the open page, scrolled to its top, each with what it is and by how much: text by axe, at 4.5 to 1 whatever
 * its size, and by the drawn pixels what axe leaves open (text over a gradient), the hint in an empty field, and at 3 to
 * 1 the edge of each field and tick box and each icon that has no word beside it.
 *
 * What was opened by a click may still be gliding into sight, so a picture counts only when everything is where it was
 * measured, at the top of the page, before it and after it.
 */
export async function tooPale(page: Page, within = 'body'): Promise<string[]> {
  const toTheTop = () => page.evaluate(() => {
    for (const el of [document.documentElement, ...document.querySelectorAll('.drawer-scroll')]) el.scrollTo({ top: 0, behavior: 'instant' });
  });
  await toTheTop();
  const all = { contrastRatio: { normal: { expected: 4.5 }, large: { expected: 4.5 } } };
  const { violations, incomplete } = await new AxeBuilder({ page })
    .include(within)
    .setLegacyMode(true) // Nothing here is in a frame, and this way axe opens no second page.
    .options({ runOnly: ['color-contrast'], checks: { 'color-contrast': { options: all } } } as Parameters<AxeBuilder['options']>[0])
    .analyze();
  const found = violations.flatMap((v) => v.nodes.map((n) => `${n.target.join(' ')}: ${n.any[0]?.message ?? n.failureSummary}`));
  const open = incomplete.flatMap((v) => v.nodes.map((n) => n.target.join(' ')));

  const measured = () => page.evaluate(({ open, within }): { parts: Part[]; down: number } => {
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = 1;
    const ctx = canvas.getContext('2d', { willReadFrequently: true })!;
    const read = (colour: string): Part['colour'] => {
      ctx.clearRect(0, 0, 1, 1);
      ctx.fillStyle = colour;
      ctx.fillRect(0, 0, 1, 1);
      const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
      return [r!, g!, b!, a! / 255];
    };
    const named = (el: Element) => {
      const words = (el.getAttribute('aria-label') || el.textContent || (el as HTMLInputElement).placeholder || el.getAttribute('name') || '').replace(/\s+/g, ' ').trim().slice(0, 40);
      return `<${el.tagName.toLowerCase()}${[...el.classList].map((c) => `.${c}`).join('')}>${words && ` "${words}"`}`;
    };
    const seen = (el: Element) => el.checkVisibility({ opacityProperty: true, visibilityProperty: true });
    /** What can't be used may be pale. */
    const off = (el: Element) => !!el.closest(':disabled, [aria-disabled="true"]');
    const part = document.querySelector(within)!;
    interface Edges { left: number; top: number; right: number; bottom: number }
    /** What is seen of it: what a box around it cuts off, or a panel scrolls out of sight, is not there. */
    const seenOf = (el: Element, { left, top, right, bottom }: Edges): Box | null => {
      for (let p: Element | null = el; p && p !== document.body; p = p.parentElement) {
        if (getComputedStyle(p).overflowX === 'visible') continue;
        const cut = p.getBoundingClientRect();
        [left, top, right, bottom] = [Math.max(left, cut.left), Math.max(top, cut.top), Math.min(right, cut.right), Math.min(bottom, cut.bottom)];
      }
      return inPage({ left, top, right, bottom });
    };
    const inPage = (r: Edges): Box | null => {
      const [x, y] = [Math.max(0, Math.round(r.left)), Math.max(0, Math.round(r.top))];
      const width = Math.min(document.documentElement.scrollWidth, Math.round(r.right)) - x;
      const height = Math.min(document.documentElement.scrollHeight, Math.round(r.bottom)) - y;
      return width > 0 && height > 0 ? { x, y, width, height } : null;
    };
    const out: Part[] = [];
    const add = (el: Element, what: string, atLeast: number, colour: string, on: (Box | null)[]) => {
      const boxes = on.filter((b) => b !== null);
      if (boxes.length && seen(el) && !off(el) && part.contains(el)) out.push({ what: `${what} of ${named(el)}`, atLeast, colour: read(colour), on: boxes });
    };

    for (const target of open) {
      for (const el of document.querySelectorAll(target)) {
        const range = document.createRange();
        for (const node of el.childNodes) {
          if (node.nodeType !== Node.TEXT_NODE || !node.textContent!.trim()) continue;
          range.selectNodeContents(node);
          add(el, 'text', 4.5, getComputedStyle(el).color, [...range.getClientRects()].filter((r) => r.width > 1).map((r) => {
            // The letters, without the room over and under a line.
            const [middle, high] = [(r.top + r.bottom) / 2, parseFloat(getComputedStyle(el).fontSize) * 0.3];
            return seenOf(el, { left: r.left, right: r.right, top: middle - high, bottom: middle + high });
          }));
        }
      }
    }
    for (const el of document.querySelectorAll<HTMLInputElement>('input, select, textarea')) {
      // A tick box that is drawn by what stands beside it, and a field drawn by the box around it.
      const drawn = el.closest('.field-tick')?.querySelector('.field-tick-box') ?? (el.type === 'file' ? el.closest('.dropzone') : el.type === 'search' ? el.closest('.search') : el);
      if (el.type === 'hidden' || !drawn) continue;
      const style = getComputedStyle(drawn);
      const box = drawn.getBoundingClientRect();
      if (el.placeholder && !el.value) {
        add(el, 'the hint', 4.5, getComputedStyle(el, '::placeholder').color, [inPage({ left: box.left + 14, right: box.right - 14, top: box.top + box.height / 2 - 4, bottom: box.top + box.height / 2 + 4 })]);
      }
      if (['checkbox', 'radio'].includes(el.type) && drawn === el) continue; // drawn by the browser itself, or not at all
      // The browser draws a ring as a shadow or as a border: whichever it is, it is what the field ends with.
      const ring = parseFloat(style.borderTopWidth) > 0 ? style.borderTopColor : /^(rgba?\([^)]*\)|color\([^)]*\)|oklab\([^)]*\)) 0px 0px 0px [\d.]+px/.exec(style.boxShadow)?.[1];
      const beside = inPage({ left: box.left - 5, right: box.left - 3, top: box.top + box.height / 2 - 2, bottom: box.top + box.height / 2 + 2 });
      add(drawn, 'the edge', 3, ring ?? style.backgroundColor, [beside]);
    }
    const focus = document.activeElement;
    const ring = focus && getComputedStyle(focus);
    if (focus && ring && ring.outlineStyle !== 'none') {
      const box = focus.getBoundingClientRect();
      const out = parseFloat(ring.outlineOffset) + parseFloat(ring.outlineWidth) + 2;
      add(focus, 'the ring', 3, ring.outlineColor, [inPage({ left: box.left - out, right: box.left - out + 1, top: box.top + box.height / 2 - 2, bottom: box.top + box.height / 2 + 2 })]);
    }
    for (const el of document.querySelectorAll('svg.i')) {
      const control = el.closest('a, button, label, [role=button]');
      const alone = control ? !(control as HTMLElement).innerText.trim() : !!el.closest('.notice, .field-error, .empty-icon');
      if (!alone) continue;
      const box = el.getBoundingClientRect();
      if (box.width > 1) add(control ?? el.parentElement!, 'the icon', 3, getComputedStyle(el).color, [seenOf(el, box)]);
    }
    return { parts: out, down: Math.max(...[document.documentElement, ...document.querySelectorAll('.drawer-scroll')].map((el) => el.scrollTop)) };
  }, { open, within });

  /** What is behind each part: the same page with nothing written on it. */
  const without = async (parts: Part[]) => {
    await page.evaluate(() => {
      const bare = new CSSStyleSheet();
      bare.replaceSync('*, *::before, *::after { transition: none !important; animation: none !important; color: transparent !important; caret-color: transparent !important; text-decoration: none !important } ::placeholder { color: transparent !important } svg.i { visibility: hidden !important }');
      document.adoptedStyleSheets.push(bare);
    });
    const drawn = await pixels(page, parts.flatMap((p) => p.on), { fullPage: true, distinct: true });
    await page.evaluate(() => void document.adoptedStyleSheets.pop());
    return drawn;
  };
  let moves = '';
  const { parts, behind } = await until(() => `a picture, and the page does not stand still: ${moves}`, async () => {
    await toTheTop();
    const before = await measured();
    const behind = await without(before.parts);
    const after = await measured();
    if (!before.down && JSON.stringify(before) === JSON.stringify(after)) return { parts: before.parts, behind };
    const moved = before.parts.find((part, i) => JSON.stringify(part) !== JSON.stringify(after.parts[i]));
    moves = `${moved?.what ?? 'the page'} moves, and it is scrolled ${before.down} and then ${after.down} px down`;
  }, 5_000);
  let next = 0;
  for (const part of parts) {
    const colours = part.on.flatMap(() => behind[next++]);
    const worst = Math.min(...colours.map((under) => contrast(part.colour.slice(0, 3).map((c, i) => c * part.colour[3] + under[i] * (1 - part.colour[3])), under)));
    if (worst < part.atLeast) found.push(`${part.what}: ${worst.toFixed(2)} to 1, not ${part.atLeast}`);
  }
  return [...new Set(found)];
}
