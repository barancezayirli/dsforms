import type { Page } from '@playwright/test';
import { newForm, write } from './support/made.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What the list says after messages were opened, stepped through and closed in any order, with the server's answers
// coming in any order (T9). There are too many orders to wait for a server each time. So the page's own script runs
// against a server that is a few lines long and answers when it is told to, with what the real one had answered.

/** The list with none, one, two and all three of its messages read, and each message as the panel gets it. */
async function answersOf(page: Page) {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, ['Ada', 'Kenji', 'Omar'].map((name) => ({ name, email: `${name.toLowerCase()}@example.com`, message: `Hello from ${name}` })));
  const path = `/admin/forms/${form}`;
  const text = async (address: string, headers = {}) => {
    const a = await page.request.get(address, { headers });
    expect(a.status(), address).toBe(200);
    return a.text();
  };
  const lists = [await text(path)];
  await page.goto(path);
  const messages: { url: string; html: string }[] = [];
  for (const link of await page.getByRole('main').locator('tbody tr a.person-name').all()) {
    const url = (await link.getAttribute('href'))!;
    messages.push({ url, html: '' });
    await text(url, { 'x-fragment': '1' });
    lists.push(await text(path));
  }
  for (const m of messages) m.html = await text(m.url, { 'x-fragment': '1' });
  expect(messages).toHaveLength(3);
  return { lists, messages };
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

for (const { part, most, drawn, title } of tries) test(`GRD-AC20, GRD-AC21: after ${title}`, async ({ page }) => {
  const { lists, messages } = await answersOf(page);
  const result = await page.evaluate(async ({ lists, messages, part, most, drawn }) => {
    type Asked = { what: string; of: number; last: () => boolean; answer: () => void };
    const live = (doc: ParentNode) => [...doc.querySelectorAll<HTMLElement>('[data-live]')];
    const parse = (html: string) => new DOMParser().parseFromString(html, 'text/html');
    const parsed = lists.map(parse);
    const idOf = (url: string) => messages.findIndex((m) => new URL(m.url, location.href).pathname === new URL(url, location.href).pathname);

    // What a reload would show when the messages of `read`, a bit each, are read: the numbers of a list with as many
    // read, and each row as it is in the list with none or all read.
    const reloads = Array.from({ length: 8 }, (_, read) => {
      const count = [0, 1, 2].filter((i) => read & (1 << i)).length;
      return live(parsed[0]!).map((el) => {
        const name = el.dataset.live!;
        const i = messages.findIndex((m) => m.url.includes(name.replace('row-', '')));
        const from = i < 0 ? parsed[count]! : parsed[read & (1 << i) ? 3 : 0]!;
        return from.querySelector(`[data-live="${name}"]`)!.cloneNode(true) as HTMLElement;
      });
    });
    const html = reloads.map((parts) => {
      const row = (el: HTMLElement) => el.matches('tr');
      return `<!doctype html><body>${parts.filter((el) => !row(el)).map((el) => el.outerHTML).join('')}<table><tbody>${parts.filter(row).map((el) => el.outerHTML).join('')}</tbody></table>`;
    });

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
        const then = html[read]!; // The list as it is now, whenever it arrives.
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
      const stale = live(document).filter((el) => !reloads[read]!.some((now) => now.isEqualNode(el)));
      if (stale.length) say(`not as a reload has it: ${stale.map((el) => `${el.dataset.live!.replace(/^row-.*/, 'a row')} says "${el.textContent!.replace(/\s+/g, ' ').trim()}"`).join('; ')}`);
    };
    /**
     * What the page is in, and what is still to come: from there on, all goes as it went before. Of a request it counts
     * whether another of its kind was made after it, and of the script's own memory what the person asked for last.
     */
    const now = (steps: number) => JSON.stringify([steps, read, shown(), wanted, entries.map((e) => (e as { drawer?: string } | null)?.drawer ?? ''), entry, live(document).map((el) => el.textContent), asked.map((a) => [a.what, a.of, a.last()])]);
    // But for the focus nothing here depends on how the page looks, and drawing it takes a slow computer most of the time.
    if (!drawn) document.documentElement.style.display = 'none';
    const from = performance.now();
    // Each round takes one way to its end: the choices of the round before, but for the last that had another one.
    let choices: { of: string[]; taken: number }[] = [];
    do {
      read = 0; asked = []; told = []; entries = [null]; entry = 0; wanted = -1;
      document.querySelector('#drawer-root')?.replaceChildren();
      document.body.classList.remove('locked');
      for (const el of live(document)) el.replaceWith(reloads[0]!.find((as) => as.dataset.live === el.dataset.live)!.cloneNode(true));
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
  }, { lists, messages, part, most, drawn });
  test.info().annotations.push({ type: 'orders', description: `${result.orders} in ${result.ms} ms, ${result.states} states, Escape in the panel ${result.inPanel} times` });
  const begun = part.map((_, at) => [...new Set(parts.filter((one) => one.slice(0, at).join() === part.slice(0, at).join()).map((one) => one[at]))]);
  expect(result.offered, 'the choices that the parts begin with').toEqual(begun);
  expect(result.orders, 'orders tried').toBeGreaterThan(drawn ? 100 : 500);
  if (drawn) expect(result.inPanel, 'Escape was pressed in the panel').toBeGreaterThan(0);
  expect(result.took, 'each kind of step was taken').toEqual(['Back', 'Escape', 'newer', 'older', 'open 0', 'open 1']);
  expect(result.wrong).toEqual([]);
});
