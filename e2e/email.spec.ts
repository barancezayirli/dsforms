import { execFileSync } from 'node:child_process';
import type { Page } from '@playwright/test';
import { contrast } from './support/drawn.ts';
import { expectNoSidewaysScroll } from './support/expect.ts';
import { expect, test } from './support/test.ts';

// The emails as a browser draws them. What they say, and what they never load, is checked in Go (internal/letter,
// internal/mail).

interface Link { Text: string; URL: string }
/** letter.Letter, as much of it as is used here. */
interface Letter {
  Brand: string; Mark?: boolean; Title: string; Intro?: string; Quoted?: boolean;
  Facts?: { Name: string; Value: string }[];
  Body?: { Text: string; Own?: boolean }[];
  Items?: { Title: string; Note: string; Value: string }[];
  MoreFacts?: string; MoreBody?: string; MoreItems?: string;
  Button?: Link; After?: string; Foot: string; FootLink?: Link;
}

const site = 'https://forms.example.com/admin';

/** What a person typed, and the app's words around it, in every part there is. */
const message = (typed: string): Letter => ({
  Brand: 'Formward', Mark: true, Title: typed, Intro: typed, Quoted: true,
  Facts: [{ Name: 'city', Value: typed }, { Name: 'phone', Value: '030' }],
  Body: [{ Text: typed }],
  Items: [{ Title: typed, Note: 'Contact: Link markup', Value: 'score 6' }, { Title: 'Bot', Note: 'Contact', Value: 'score 7' }],
  Button: { Text: 'Read and answer', URL: `${site}/forms/f1/submissions/s1` },
  After: 'Received on Jan 15, 2025 at 10:30 UTC from 1.2.3.4.',
  Foot: 'You get this because you asked for an email for each new message in Contact.',
  FootLink: { Text: 'Change it', URL: `${site}/forms/f1/edit` },
});

const long = 'w'.repeat(100) + '…';
const daily = (names: string[]): Letter => ({
  Brand: 'Formward', Mark: true, Title: '128 messages are waiting', Intro: 'Look for a real one before they are deleted. Each waits 30 days.',
  Items: names.map((Title, i) => ({ Title, Note: i % 2 ? 'Quote request: Link markup, Too many links, Blocked word' : `${long}: Link markup`, Value: `score ${i ? 6 : 128}` })),
  Button: { Text: 'Open quarantine', URL: `${site}/quarantine` },
  Foot: 'You get this once a day, only when something was held.',
});

const named = (word: string): Letter => ({
  Brand: 'Formward', Mark: true, Title: `Join ${word}`, Intro: `Ada asks you to join ${word}.`,
  Facts: [{ Name: word, Value: word }], MoreFacts: `And 2 more fields of ${word}.`, Body: [{ Text: word }], MoreBody: `More of ${word}.`,
  Items: [{ Title: word, Note: word, Value: 'score 6' }], MoreItems: `And 2 more of ${word}.`,
  Button: { Text: `Join ${word}`, URL: `${site}/invite/x` }, After: `You don't know ${word}?`,
  Foot: `You get this because of ${word}.`, FootLink: { Text: `Leave ${word}`, URL: site },
});

const letters = {
  arabic: message('مرحبا يا آدا.'),
  hebrew: message('שלום, עדה!'),
  english: message('Hello, Ada.'),
  daily: daily(['Ada', 'Mehmet Yılmaz', long, 'مرحبا '.repeat(16).trim(), 'mehmet.yilmaz.with.a.long.address@example.net']),
  long: message(long.repeat(5)),
  waitlist: { Brand: long, Title: `You are number 3, ${long}`, Body: [{ Text: `Hi ${long}, see https://boxworks.example/${long}`, Own: true }], Foot: `You get this because you joined ${long}` },
  // What a form gives: its subject and text are its owner's, and the name of a file may have no place to break (T42 of phase 4).
  freebie: { Brand: 'Formward', Mark: true, Title: 'Your price list for 2027', Body: [{ Text: 'Hi Elif,\n\nhere is the price list you asked for. Write back if you have a question.\n\nAda, Boxworks', Own: true }], Button: { Text: `Download ${'Donaudampfschifffahrt'.repeat(5)}.pdf`, URL: `https://forms.example.com/f/f1/thanks/${'k'.repeat(22)}` }, Foot: 'You get this because you filled in a form at boxworks.example.' },
  // The longest name an organization can have, in quotes and set apart, in a sentence of each part.
  name: named(`“\u2068${'W'.repeat(60)}\u2069”`),
  // A word of nobody's quotes, as an email address is.
  word: named(`${'W'.repeat(48)}@example.com`),
} satisfies Record<string, Letter>;

let pages: Record<keyof typeof letters, string>;
test.beforeAll(() => {
  const out = execFileSync('go', ['run', './testdata/letter'], { cwd: new URL('..', import.meta.url), input: JSON.stringify(Object.values(letters)) });
  const written = JSON.parse(out.toString()) as string[];
  pages = Object.fromEntries(Object.keys(letters).map((name, i) => [name, written[i]])) as typeof pages;
});

interface Place { first: { left: number; right: number }; last: { left: number; right: number }; top: number; box: { left: number; right: number } }

/** Where each text of the email that is these words is drawn: its first and last character, and the room it has. */
const places = (page: Page, words: string) =>
  page.evaluate((words): Place[] => {
    const found: Place[] = [];
    const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      const text = texts.currentNode as Text;
      const at = text.data.indexOf(words);
      if (at < 0 || text.data.trim() !== words) continue;
      const side = (from: number) => {
        const range = document.createRange();
        range.setStart(text, from);
        range.setEnd(text, from + 1);
        const { left, right, top } = range.getBoundingClientRect();
        return { left, right, top };
      };
      let around = text.parentElement!;
      while (getComputedStyle(around).display === 'inline') around = around.parentElement!;
      const style = getComputedStyle(around);
      const outer = around.getBoundingClientRect();
      const first = side(at);
      found.push({
        first, last: side(at + words.length - 1), top: first.top,
        box: { left: outer.left + parseFloat(style.paddingLeft), right: outer.right - parseFloat(style.paddingRight) },
      });
    }
    return found;
  }, words);

const parts = ['title', 'intro', 'value', 'text', 'name in the list'];
const ours = ['city', 'Contact: Link markup', 'score 6', 'Read and answer', 'Received on Jan 15, 2025 at 10:30 UTC from 1.2.3.4.', 'Change it'];

for (const width of [390, 1280]) {
  for (const name of ['arabic', 'hebrew'] as const) {
    test(`T10-S1: at ${width} ${name} text begins on the right and ends on the left, and the app's words stay`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.setContent(pages.english);
      const stood = [];
      for (const words of ours) stood.push((await places(page, words))[0].first.left);

      await page.setContent(pages[name]);
      const typed = await places(page, letters[name].Title);
      expect(typed.length, 'parts that a person typed').toBe(parts.length);
      typed.forEach(({ first, last, box }, i) => {
        expect.soft(last.right, `the ${parts[i]} ends left of where it begins`).toBeLessThan(first.left);
        // A name in the list stands above the app's words, in their column.
        if (parts[i] !== 'name in the list') expect.soft(box.right - first.right, `the ${parts[i]} begins this far from the right`).toBeLessThan(3);
      });
      for (const [i, words] of ours.entries()) {
        expect.soft(Math.abs((await places(page, words))[0].first.left - stood[i]), `"${words}" moved by`).toBeLessThan(1);
      }
    });
  }

  test(`T10-S1: at ${width} English text begins on the left`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.setContent(pages.english);
    const typed = await places(page, letters.english.Title);
    expect(typed.length).toBe(parts.length);
    typed.forEach(({ first, last, box }, i) => {
      expect.soft(first.left - box.left, `the ${parts[i]} begins this far from the left`).toBeLessThan(3);
      expect.soft(last.left, `the ${parts[i]} ends right of where it begins`).toBeGreaterThan(first.right);
    });
  });
}

// 195 is a phone of 390 at 200 %.
for (const width of [195, 320, 390, 1280]) {
  for (const name of ['daily', 'long', 'waitlist', 'freebie', 'arabic', 'name', 'word'] as const) {
    test(`T10-S2: at ${width} the ${name} email has no sideways scroll`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.setContent(pages[name]);
      const cut = await page.evaluate(() => {
        const beyond: string[] = [];
        const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        const drawn = document.createRange();
        while (texts.nextNode()) {
          const text = texts.currentNode as Text;
          drawn.selectNodeContents(text);
          const room = text.parentElement!.closest('a.b')?.getBoundingClientRect() ?? { left: 0, right: innerWidth };
          if (text.data.trim() && [...drawn.getClientRects()].some(({ left, right }) => left < room.left - 1 || right > room.right + 1)) beyond.push(text.data.trim().slice(0, 40));
        }
        return beyond;
      });
      expect.soft(cut, 'words beyond the window, or beyond their button').toEqual([]);
      await expectNoSidewaysScroll(page);
    });
  }
}

for (const width of [195, 320, 390, 1280]) {
  test(`T10-S2: at ${width} the score of a held message can be read, ${width > 500 ? 'beside' : 'beside or under'} the name`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.setContent(pages.daily);
    const rows = await page.evaluate((rows) => {
      const all = [...document.querySelectorAll('body *')].flatMap((el) => [...el.childNodes].filter((n): n is Text => n.nodeType === Node.TEXT_NODE && !!(n as Text).data.trim()));
      const drawn = (words: string, from: number) => {
        const at = all.findIndex((t, i) => i >= from && t.data.trim() === words);
        const range = document.createRange();
        range.selectNodeContents(all[at]);
        return { at, lines: [...range.getClientRects()].map(({ left, right, top, bottom }) => ({ left, right, top, bottom })) };
      };
      let from = 0;
      return rows.map(({ Title, Value }) => {
        const name = drawn(Title, from);
        const score = drawn(Value, name.at);
        from = score.at;
        return { name: name.lines, score: score.lines };
      });
    }, letters.daily.Items!);
    expect(rows.length).toBe(5);
    for (const [i, { name, score }] of rows.entries()) {
      const [drawn] = score;
      expect.soft(score.length, `lines of score ${i}`).toBe(1);
      expect.soft(drawn.left >= 0 && drawn.right <= width, `score ${i} is in the window: ${drawn.left} to ${drawn.right}`).toBe(true);
      const over = name.some((l) => l.left < drawn.right - 1 && drawn.left < l.right - 1 && l.top < drawn.bottom - 1 && drawn.top < l.bottom - 1);
      expect.soft(over, `score ${i} is drawn over the name`).toBe(false);
      if (width > 500) {
        expect.soft(drawn.left, `score ${i} is right of the name`).toBeGreaterThanOrEqual(Math.max(...name.map((l) => l.right)));
        expect.soft(Math.abs(drawn.top - name[0].top), `score ${i} is on the name's first line`).toBeLessThan(8);
      }
    }
  });
}

/** The words of an email, each with its colour and with that of what is behind it, as they are drawn. */
const coloursOf = (page: Page) =>
  page.evaluate(() => {
    const read = (colour: string) => (colour.match(/[\d.]+/g) ?? []).map(Number);
    const found: { words: string; colour: number[]; on: number[]; button: boolean }[] = [];
    const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      const words = texts.currentNode.textContent!.trim();
      const el = texts.currentNode.parentElement!;
      if (!words || !el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) continue;
      let behind: Element | null = el;
      while (behind && read(getComputedStyle(behind).backgroundColor)[3] === 0) behind = behind.parentElement;
      if (!behind) throw new Error(`nothing is behind "${words}"`);
      found.push({
        words: words.slice(0, 40), colour: read(getComputedStyle(el).color).slice(0, 3), on: read(getComputedStyle(behind).backgroundColor).slice(0, 3),
        button: getComputedStyle(behind).borderRadius === '999px',
      });
    }
    return found;
  });

const [black, white] = [[0, 0, 0], [255, 255, 255]];
const isDark = (colour: number[]) => contrast(colour, white) > contrast(colour, black);

for (const name of ['english', 'daily', 'waitlist', 'freebie'] as const) {
  test(`ORG-AC32: the ${name} email is dark where the computer is, light where it is not, and can be read in both`, async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 900 });
    const drawn = {} as Record<'light' | 'dark', Awaited<ReturnType<typeof coloursOf>>>;
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      await page.setContent(pages[name]);
      drawn[colorScheme] = await coloursOf(page);
      expect(drawn[colorScheme].length, 'the words of the email').toBeGreaterThan(3);
      const around = await page.evaluate(() => (getComputedStyle(document.body).backgroundColor.match(/[\d.]+/g) ?? []).map(Number));
      expect.soft(isDark(around), `${colorScheme}: what is around the card is dark`).toBe(colorScheme === 'dark');
      for (const { words, colour, on, button } of drawn[colorScheme]) {
        expect.soft(contrast(colour, on), `${colorScheme}: the contrast of "${words}", ${colour} on ${on}`).toBeGreaterThanOrEqual(4.5);
        // The button stands out from what it is on: light on dark, and dark on light.
        expect.soft(isDark(on), `${colorScheme}: what is behind "${words}" is dark, ${on}`).toBe((colorScheme === 'dark') !== button);
      }
    }
    expect(drawn.dark.map(({ words }) => words), 'the same words in both').toEqual(drawn.light.map(({ words }) => words));
  });
}
