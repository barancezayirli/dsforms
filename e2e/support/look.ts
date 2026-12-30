// How a state of a page is looked at: opened once, and then at every width, in light and dark, by axe, with the keyboard.
// every-page.spec.ts does it to the pages of an install, and every-service-page.spec.ts to those of the hosted service.
import type { Page } from '@playwright/test';
import { ofAnotherChoice } from './choices.ts';
import { inFront, tooPale } from './drawn.ts';
import { asksNothing, brokenWords, cutInHeight, cutInside, expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, headApart, narrow, phone, pushedSideways, reasonOutOfSight, slides, stickOut, tablet, wide } from './expect.ts';
import { byKeyboard, notInOrderOfThePage } from './keyboard.ts';
import type { State } from './pages.ts';
import { typed } from './ready.ts';
import { themeOf } from './read.ts';
import { notSaid, unknownFields } from './said.ts';

/** The look the owner chose, 2026-12-21 (planning/design/formward.css): the page, its words and its main button. */
const chosen = {
  light: { page: 'rgb(242, 244, 244)', words: 'rgb(16, 42, 59)', button: 'rgb(18, 55, 79)' },
  dark: { page: 'rgb(11, 23, 31)', words: 'rgb(232, 241, 246)', button: 'rgb(140, 205, 246)' },
};
/** That of a ready-made form (planning/design/batch-3, public.form): the page of a site, not of the app. */
const ofAForm = { light: { ...chosen.light, page: 'rgb(255, 255, 255)' }, dark: { ...chosen.dark, page: 'rgb(18, 35, 46)' } };

/** The same of the open page. A page without a main button that can be pressed is given the one it should have. */
const drawn = (page: Page, button: string) =>
  page.evaluate((button) => {
    const main = [...document.querySelectorAll('.btn-primary')].find((b) => b.checkVisibility() && !b.matches(':disabled, :hover'));
    const body = getComputedStyle(document.body);
    return { page: body.backgroundColor, words: body.color, button: main ? getComputedStyle(main).backgroundColor : button };
  }, button);

/** What of a part of the page can be pressed or filled in, and stands outside the window or is cut off by a box around it. */
const offTheSide = (page: Page, part: string) =>
  page.locator(part).first().evaluate((el, slides) =>
    [...el.querySelectorAll<HTMLElement>('a[href], button, select, textarea, input, label:has(input)')]
      .filter((c) => c.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && !c.closest('.code') && !c.closest(slides))
      .flatMap((c) => {
        const box = c.getBoundingClientRect();
        let [from, to] = [0, document.documentElement.clientWidth];
        for (let p = c.parentElement; p; p = p.parentElement) {
          if (getComputedStyle(p).overflowX === 'visible') continue;
          const cut = p.getBoundingClientRect();
          [from, to] = [Math.max(from, cut.left), Math.min(to, cut.right)];
        }
        return box.left < from - 1 || box.right > to + 1 ? [`"${(c.getAttribute('aria-label') || c.textContent || c.getAttribute('name') || '').trim().slice(0, 60)}" from ${Math.round(box.left)} to ${Math.round(box.right)}, seen from ${Math.round(from)} to ${Math.round(to)}`] : [];
      }), slides);

/** Lists that are still a table on a phone. */
export const tables = (page: Page, part: string) =>
  page.locator(part).first().evaluate((el) =>
    [...el.querySelectorAll('table')].filter((t) => t.checkVisibility() && (t.tHead?.checkVisibility() || [...t.tBodies[0]!.rows].some((r) => getComputedStyle(r).display === 'table-row'))).map((t) => t.className));

/**
 * Opens a state once and looks at it in every way, and says all that is wrong with it, each with the width and the look.
 * What the state is, as in support/pages.ts; `except` is what lies under something open, as a selector: there is no
 * place to press. `largest` is the size of a computer it is drawn at, where that is not `wide`.
 */
export async function look(page: Page, state: Pick<State, 'widths' | 'frame' | 'again' | 'look'> & { except?: string; largest?: typeof wide }, open: () => Promise<unknown>): Promise<string[]> {
  const wrong: string[] = [];
  let opened = false;
  const largest = state.largest ?? wide;
  for (const { width } of [largest, tablet, phone, narrow]) {
    if (state.widths && !state.widths.includes(width)) continue;
    // Opened in a low window, as most are: what is wrong has to be seen there without looking for it (T72 of phase 6).
    if (!opened || state.again) {
      await page.setViewportSize({ width, height: 700 });
      await open();
      wrong.push(...(await reasonOutOfSight(page, state.frame ? 'body' : await inFront(page))).map((one) => `${width} px, a reason that is out of sight: ${one}`));
    }
    // High, so that all that is looked at stands in the window at once.
    await page.setViewportSize({ width, height: 1600 });
    const part = state.frame ? 'body' : await inFront(page);
    const note = (what: string, found: string[]) => wrong.push(...found.map((one) => `${width} px, ${what}: ${one}`));
    const holds = async (what: string, check: Promise<void>) => check.catch((e: Error) => note(what, [e.message]));

    if (!opened) { // the same at every width
      note('ORG-AC33, not said', await notSaid(page.locator(part)));
      note('ORG-AC33, a field that a password manager does not know', await unknownFields(page.locator(part)));
      note('LCH-AC9, a question that nobody is asked', await asksNothing(page));
      note('F1 of the check of phase 5, a box of what is not chosen', await ofAnotherChoice(page));
    }
    opened = true;

    await holds('GRD-AC31, wider than the window', expectNoSidewaysScroll(page));
    note('GRD-R12, the buttons of the head are apart', await headApart(page));
    note('ORG-AC33, the focus goes another way than the page', await notInOrderOfThePage(page.locator(part), state.except));
    note('GRD-AC31, cut or scrolled by itself', await pushedSideways(page.locator(part)));
    note('ORG-AC33, cut in its height', await cutInHeight(page.locator(part)));
    // A visitor's box is drawn for a message, and all others for a letter.
    note('ACT-AC27, ACT-AC32, scrolls inside itself', await cutInside(page.locator(part), state.look ? typed.Message : undefined));
    if (width <= phone.width) {
      note('GRD-AC31, words out of their place', await stickOut(page.locator(part)));
      note('GRD-AC32, a word broken inside', await brokenWords(page.locator(part)));
      note('GRD-AC32, still a table', await tables(page, part));
      note('GRD-AC32, out of sight', await offTheSide(page, part));
    }
    if (width <= phone.width) await holds('GRD-AC32, too small for a finger', expectFitForAFinger(page.locator(part), { more: ['select'], atLeast: 0, except: state.except }));
    // The website, which has a size of its own, is held to the narrowest too (LCH-AC1).
    if (width !== largest.width && width !== phone.width && !(state.largest && width === narrow.width)) continue;
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      const want = !state.look ? chosen[colorScheme] : ofAForm[state.look === 'visitor' ? colorScheme : state.look];
      const now = await drawn(page, want.button);
      if (JSON.stringify(now) !== JSON.stringify(want)) note(`${colorScheme}, GRD-D1, not the chosen look`, [JSON.stringify(now)]);
      if (part === 'main' && !state.look) note(`${colorScheme}, GRD-D1`, [await themeOf(page)].filter((theme) => theme !== colorScheme));
      note(`${colorScheme}, GRD-AC33, too pale`, await tooPale(page, part));
    }
    await holds('GRD-R12, not accessible', expectAccessible(page, { contrast: false, except: state.except }));
  }
  // Last, since it moves the focus. In a low window, so that the page has to follow it, down and up.
  for (const size of [{ ...largest, height: 600 }, phone]) {
    if (state.widths && !state.widths.includes(size.width)) continue;
    await page.setViewportSize(size);
    if (state.again) await open();
    wrong.push(...(await byKeyboard(page, state.frame ? 'body' : await inFront(page))).map((one) => `${size.width} px, GRD-R12, with the keyboard: ${one}`));
  }
  return wrong;
}
