import { join } from 'node:path';
import type { Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { beside } from './support/happened.ts';
import { newForm, write } from './support/made.ts';
import { main, rows } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What the list says after messages were opened, stepped through and closed in any order, with the server's answers
// coming in any order (T9). There are too many orders to wait for a server each time. So the page's own script runs
// against a server that is a few lines long and answers when it is told to, with what the real one had answered.

/** The message that is ticked all along: neither the first nor the last of the list, and one that the steps open. */
const picked = 1;

/** What is compared: the page's own part, and each live part that stands outside it, such as the number in the menu. */
const compared = 'main, [data-live]:not(main *, [data-live] *, #drawer-root *)';

/** All of that as somebody sees it now, and what is ticked in the list. */
const loaded = (page: Page) => page.evaluate((compared) => ({
  parts: [...document.querySelectorAll(compared)].map((el) => el.outerHTML),
  ticked: [...document.querySelectorAll<HTMLInputElement>('main input[data-bulk-item]')].filter((box) => box.checked).map((box) => box.value),
}), compared);

/**
 * The list with each set of its three messages read, a bit for each: as the server sends it, and as a reload shows it,
 * when the page's own script has been over it. And each message as the panel gets it.
 */
async function answersOf(page: Page, app: App) {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, ['Ada', 'Kenji', 'Omar'].map((name) => ({ name, email: `${name.toLowerCase()}@example.com`, message: `Hello from ${name}` })));
  const path = `/admin/forms/${form}`;
  const text = async (address: string, headers = {}) => {
    const a = await page.request.get(address, { headers });
    expect(a.status(), address).toBe(200);
    return a.text();
  };
  await page.goto(path);
  const messages: { url: string; id: string; html: string }[] = [];
  for (const link of await page.getByRole('main').locator('tbody tr a.person-name').all()) {
    const url = (await link.getAttribute('href'))!;
    messages.push({ url, id: /\/submissions\/([^/?]+)/.exec(url)![1]!, html: await text(url, { 'x-fragment': '1' }) });
  }
  expect(messages).toHaveLength(3);
  const states: { sent: string; parts: string[] }[] = [];
  for (let read = 7; read >= 0; read--) {
    beside(join(app.folder, 'app.db'), (db) => {
      for (const [i, { id }] of messages.entries()) db.prepare('UPDATE submissions SET read = ? WHERE id = ?').run((read >> i) & 1, id);
    });
    const sent = await text(path);
    await page.goto(path);
    await expect(main(page).locator('tbody tr.unread'), `state ${read}`).toHaveCount(3 - [0, 1, 2].filter((i) => read & (1 << i)).length);
    await rows(page).nth(picked).locator('label').click();
    const { parts, ticked } = await loaded(page);
    expect(parts.length, 'the menu says a number too').toBeGreaterThan(1);
    expect(ticked, 'one is ticked').toEqual([messages[picked]!.id]);
    states[read] = { sent, parts };
  }
  expect(new Set(states.map((s) => s.parts.join())).size, 'each state is another page').toBe(8);
  return { states, messages };
}

test.use(inOwnApp);

// The parts, by their first two choices: each is a test of its own, so that they run beside each other. A part fails
// when the page offers another choice there than the parts begin with, so together they are every order.
const parts = [
  ['open 0', 'open 0'], ['open 0', 'open 1'], ['open 0', 'answer 0'],
  ['open 1', 'open 0'], ['open 1', 'open 1'], ['open 1', 'answer 0'],
];

// Undrawn, a page gives nothing the focus, and Escape is pressed on the page as a whole. So all orders of fewer steps
// are tried drawn too, where it is pressed in the panel, as a person does.
const tries = [
  ...parts.map((part) => ({ part, most: 4, drawn: false, title: `any four steps and answers in any order, the list and the panel say what a reload says: ${part.join(', ')}, and on` })),
  { part: [] as string[], most: 3, drawn: true, title: 'any three steps and answers in any order, with the focus where it is for a person, the list and the panel say what a reload says' },
];

for (const { part, most, drawn, title } of tries) test(`GRD-AC20, GRD-AC21: after ${title}`, async ({ page, ownApp }) => {
  const { states, messages } = await answersOf(page, ownApp);
  await page.reload(); // None is read there, and none is ticked.
  const result = await page.evaluate(async ({ states, messages, compared, picked, part, most, drawn }) => {
    type Asked = { what: string; of: number; last: () => boolean; answer: () => void };
    const page = document.querySelector('main')!;
    const parts = () => [...document.querySelectorAll(compared)];
    const first = parts().map((el) => el.cloneNode(true));
    const boxes = () => [...page.querySelectorAll<HTMLInputElement>('input[data-bulk-item]')];
    const ticked = () => boxes().filter((box) => box.checked).map((box) => messages.findIndex((m) => m.id === box.value));
    /** Has the page be as it was loaded, with none read, and ticks the one message. */
    const begin = () => {
      for (const [i, el] of parts().entries()) {
        const again = first[i]!.cloneNode(true);
        if (el === page) page.replaceChildren(...again.childNodes);
        else el.replaceWith(again);
      }
      boxes()[picked]!.click();
    };
    /** Where two pages are first not the same: the element of each, with its own words. */
    const difference = (part: Element, want: string) => {
      const as = document.createElement('div');
      as.innerHTML = want;
      const own = (el?: Element) => el ? `${(el.cloneNode() as Element).outerHTML.replace(/<\/.*/, '')} ${[...el.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent!.trim()).join('')}`.trim() : 'nothing';
      const [is, should] = [[part, ...part.querySelectorAll('*')], [...as.querySelectorAll('*')]];
      const at = is.findIndex((el, i) => own(el) !== own(should[i]));
      const row = (at < 0 ? undefined : is[at]!.closest('tr'))?.querySelector('.person-name')?.textContent;
      return at < 0 ? 'the blanks, or something at the end' : `${row ? `in the row of ${row}, ` : ''}${own(is[at])} instead of ${own(should[at])}`;
    };
    const idOf = (url: string) => messages.findIndex((m) => new URL(m.url, location.href).pathname === new URL(url, location.href).pathname);

    const made = { list: 0, message: 0 }; // how many of each were asked for
    let read = 0; // what the server has marked as read
    let asked: Asked[] = [];
    let told: (() => void)[] = []; // what the browser still has to say: "Back" is told a moment later
    let entries: unknown[] = [null];
    let entry = 0;
    window.fetch = ((url: string, options: RequestInit = {}) => new Promise((resolve, reject) => {
      const answer = (body: string) => resolve({ ok: true, status: 200, redirected: false, url, text: async () => body } as Response);
      const message = new Headers(options.headers).get('x-fragment') ? idOf(url) : -1;
      if (message < 0) {
        const then = states[read]!.sent; // The list as it is now, whenever it arrives.
        const nth = ++made.list;
        asked.push({ what: 'the list', of: read, last: () => nth === made.list, answer: () => answer(then) });
        return;
      }
      // Dropped by the page or not, the server gets to it, and marks it as read.
      options.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')));
      const nth = ++made.message;
      asked.push({ what: `message ${message}`, of: message, last: () => nth === made.message, answer: () => { read |= 1 << message; answer(messages[message]!.html); } });
    })) as typeof fetch;
    Object.defineProperty(window, 'history', { configurable: true, value: {
      get state() { return entries[entry]; },
      pushState(state: unknown) { entries = [...entries.slice(0, entry + 1), state]; entry++; },
      replaceState(state: unknown) { entries[entry] = state; },
      back() { told.push(() => { entry--; window.dispatchEvent(new PopStateEvent('popstate', { state: entries[entry] })); }); },
    } });

    // Everything that was answered is done when a task of our own has its turn after it.
    const { port1, port2 } = new MessageChannel();
    const turn = () => new Promise<void>((next) => { port1.onmessage = () => next(); port2.postMessage(0); });
    const settle = async () => {
      await turn();
      while (told.length) { told.shift()!(); await turn(); }
    };

    const drawer = () => document.querySelector<HTMLElement>('#drawer-root .drawer');
    const shown = () => {
      const form = drawer()?.querySelector('form[action*="/delete"]')?.getAttribute('action');
      return form ? messages.findIndex((m) => form.includes(m.url.split('?')[0]!.split('/').at(-1)!)) : -1;
    };
    let wanted = -1; // the message that the person asked for last, or none
    const step: Record<string, { can: () => boolean; go: () => void }> = {};
    const link = (i: number) => document.querySelectorAll<HTMLElement>('main tbody tr a.person-name')[i]!;
    for (const i of [0, 1]) step[`open ${i}`] = { can: () => !drawer(), go: () => { wanted = i; link(i).click(); } };
    for (const way of ['older', 'newer']) {
      const to = () => drawer()?.querySelector<HTMLElement>(`[data-step="${way}"]`);
      step[way] = { can: () => !!to(), go: () => { wanted = idOf(to()!.getAttribute('href')!); to()!.click(); } };
    }
    step['Escape'] = { can: () => !!drawer(), go: () => {
      wanted = -1;
      const at = document.activeElement ?? document.body;
      if (drawer()!.contains(at)) inPanel++;
      at.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    } };
    step['Back'] = { can: () => entry > 0, go: () => { wanted = -1; (window.history as History).back(); } };

    const wrong: string[] = [];
    let orders = 0;
    let inPanel = 0; // how often Escape was pressed with the focus in the panel
    const offered: string[][] = []; // the choices there were where this part has only its own
    const seen = new Set<string>();
    const took = new Set<string>();
    const check = (path: string[]) => {
      const say = (what: string) => { if (wrong.length < 12) wrong.push(`${path.join(', ')}: ${what}`); };
      if (shown() !== wanted) say(`the panel shows ${shown()}, and ${wanted} was asked for last`);
      const at = (entries[entry] as { drawer?: string } | null)?.drawer;
      if ((at ? idOf(at) : -1) !== wanted) say(`the address is that of ${at ?? 'the list'}`);
      const should = states[read]!.parts;
      if (parts().length !== should.length) say(`${parts().length} parts, and a reload has ${should.length}`);
      for (const [i, el] of parts().entries()) if (el.outerHTML !== should[i]) say(`not as a reload has it: ${difference(el, should[i] ?? '')}`);
      if (ticked().join() !== `${picked}`) say(`message ${picked} was ticked, and now ${ticked().join(' and ') || 'none'} is`);
    };
    /**
     * What the page is in, and what is still to come: from there on, all goes as it went before. Of a request it counts
     * whether another of its kind was made after it, and of the script's own memory what the person asked for last.
     */
    const pages = new Map<string, number>(); // each page that was seen, by a number
    const pageNow = () => { const is = parts().map((el) => el.outerHTML).join(); if (!pages.has(is)) pages.set(is, pages.size); return pages.get(is); };
    const now = (steps: number) => JSON.stringify([steps, read, shown(), wanted, entries.map((e) => (e as { drawer?: string } | null)?.drawer ?? ''), entry, pageNow(), ticked(), asked.map((a) => [a.what, a.of, a.last()])]);
    // But for the focus nothing here depends on how the page looks, and drawing it takes a slow computer most of the time.
    if (!drawn) document.documentElement.style.display = 'none';
    const from = performance.now();
    // Each round takes one way to its end: the choices of the round before, but for the last that had another one.
    let choices: { of: string[]; taken: number }[] = [];
    do {
      read = 0; asked = []; told = []; entries = [null]; entry = 0; wanted = -1;
      document.querySelector('#drawer-root')?.replaceChildren();
      document.body.classList.remove('locked');
      begin();
      let steps = 0;
      const path: string[] = [];
      for (let depth = 0; ; depth++) {
        if (depth === choices.length) {
          if (!asked.length) check(path);
          const here = now(steps);
          const known = seen.has(here);
          seen.add(here);
          let of = known ? [] : [...(steps < most ? Object.keys(step).filter((s) => step[s]!.can()) : []), ...asked.map((_, i) => `answer ${i}`)];
          if (depth < part.length) {
            offered.push(of);
            of = of.filter((one) => one === part[depth]);
          }
          if (!of.length) break;
          choices.push({ of, taken: 0 });
        }
        const act = choices[depth]!.of[choices[depth]!.taken]!;
        const n = /^answer (\d+)/.exec(act)?.[1];
        if (n) {
          const [answered] = asked.splice(Number(n), 1);
          path.push(`${answered!.what} is answered`);
          answered!.answer();
        } else {
          path.push(act);
          steps++;
          took.add(act);
          step[act]!.go();
        }
        await settle();
      }
      orders++;
      while (choices.length && ++choices.at(-1)!.taken === choices.at(-1)!.of.length) choices.pop();
    } while (choices.length);
    return { orders, inPanel, states: seen.size, offered, wrong, took: [...took].sort(), ms: Math.round(performance.now() - from) };
  }, { states, messages, compared, picked, part, most, drawn });
  test.info().annotations.push({ type: 'orders', description: `${result.orders} in ${result.ms} ms, ${result.states} states, Escape in the panel ${result.inPanel} times` });
  const begun = part.map((_, at) => [...new Set(parts.filter((one) => one.slice(0, at).join() === part.slice(0, at).join()).map((one) => one[at]))]);
  expect(result.offered, 'the choices that the parts begin with').toEqual(begun);
  expect(result.orders, 'orders tried').toBeGreaterThan(drawn ? 100 : 500);
  if (drawn) expect(result.inPanel, 'Escape was pressed in the panel').toBeGreaterThan(0);
  expect(result.took, 'each kind of step was taken').toEqual(['Back', 'Escape', 'newer', 'older', 'open 0', 'open 1']);
  expect(result.wrong).toEqual([]);
});
