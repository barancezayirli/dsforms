import { randomBytes } from 'node:crypto';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Locator, Page } from '@playwright/test';
import { expectAccessible, expectNoSidewaysScroll } from './support/expect.ts';
import { open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { readPage, themeOf } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// Overview, the forms and a form's settings (T7): what only a browser shows. What they say is in overview_test.go and
// forms_test.go, that nothing of a page is gone in look.spec.ts, and the question before a form is deleted in
// question.spec.ts.

const phone = { width: 390, height: 844 };
const tablet = { width: 768, height: 1024 };
const wide = { width: 1280, height: 800 };

/** A form made through its page, signed in: its id. */
async function newForm(page: Page, fields: Record<string, string>): Promise<string> {
  const made = await page.request.post('/admin/forms/new', { form: fields, maxRedirects: 0 });
  const id = /^\/admin\/forms\/([^/]+)\/edit$/.exec(made.headers()['location'] ?? '')?.[1];
  if (!id) throw new Error(`the form was not made: ${made.status()} ${await made.text()}`);
  return id;
}

/** The page fits at every width, and can be read in both themes. */
async function fitsAndCanBeRead(page: Page): Promise<void> {
  for (const size of [wide, tablet, phone]) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page);
    for (const colorScheme of ['dark', 'light'] as const) {
      await page.emulateMedia({ colorScheme });
      expect(await themeOf(page)).toBe(colorScheme);
      if (size !== tablet) await expectAccessible(page);
    }
  }
}

test.describe('it fits, and can be read in both themes', () => {
  const items: Record<string, string> = {
    'home, new install': 'GRD-AC18', home: 'GRD-AC18', 'forms, none': 'GRD-AC19', forms: 'GRD-AC19', 'new form': 'GRD-AC26', 'form settings': 'GRD-AC26',
  };
  for (const data of ['empty', 'seeded'] as const) {
    test.describe(data, () => {
      if (data === 'empty') test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
      for (const entry of pages.filter((p) => p.data === data && p.name in items)) {
        test(`${items[entry.name]}: ${entry.name}`, async ({ page, allowStatus, seeded }) => {
          await open(page, allowStatus, entry, seeded);
          await fitsAndCanBeRead(page);
        });
      }
    });
  }

  for (const [name, path, button] of [
    ['a new form', () => '/admin/forms/new', 'Create form'],
    ['settings', (id: string) => `/admin/forms/${id}/edit`, 'Save changes'],
  ] as const) {
    test(`GRD-AC26: ${name}, with mistakes in it: all are said at once, and the first has the focus`, async ({ page, seeded }) => {
      await signIn(page);
      await page.goto(path(seeded.form.id));
      await page.getByLabel('Name').fill('Contact');
      await page.getByLabel('Redirect after submit').fill('shop.example/thanks');
      await page.getByLabel('Webhook URL').fill('ftp://hooks.example/x');
      await page.getByRole('button', { name: button }).click();
      await expect(page.getByText('Redirect must be a full http(s) URL')).toBeVisible();
      await expect(page.getByText('Webhook URL must use http or https.')).toBeVisible();
      await expect(page.getByLabel('Redirect after submit')).toHaveValue('shop.example/thanks');
      await expect(page.getByLabel('Redirect after submit'), 'the first mistake').toBeFocused();
      await page.getByLabel('Name').fill('   ');
      await page.getByRole('button', { name: button }).click();
      await expect(page.getByText('Form name is required.')).toBeVisible();
      await expect(page.getByLabel('Name'), 'the first mistake').toBeFocused();
      await fitsAndCanBeRead(page);
    });
  }
});

test.describe('on a phone', () => {
  test.use({ viewport: phone });

  for (const [name, item] of [['home', 'GRD-AC18'], ['forms', 'GRD-AC19'], ['form settings', 'GRD-AC26']] as const) {
    test(`${item}: ${name}: every link and button is 44 px high and wide`, async ({ page, allowStatus, seeded }) => {
      await open(page, allowStatus, pages.find((p) => p.name === name)!, seeded);
      const { small, looked } = await page.getByRole('main').evaluate((main) => {
        // A choice is pressed on its label, which is drawn in its place. A link within a sentence is as high as its line.
        const inSentence = (el: HTMLElement) => el.tagName === 'A' && getComputedStyle(el).display === 'inline' && el.parentElement!.textContent!.trim() !== el.textContent!.trim();
        const all = [...main.querySelectorAll<HTMLElement>('a[href], button, summary, label:has(input)')].filter((el) => el.checkVisibility() && !inSentence(el));
        const boxes = all.map((el) => ({ name: (el.getAttribute('aria-label') || el.textContent || '').replace(/\s+/g, ' ').trim(), box: el.getBoundingClientRect() }));
        const few = boxes.filter(({ box }) => box.width < 43.5 || box.height < 43.5);
        return { looked: all.length, small: few.map(({ name, box }) => `"${name}": ${Math.round(box.width)} by ${Math.round(box.height)}`) };
      });
      expect(looked, 'links and buttons found').toBeGreaterThan(5);
      expect(small).toEqual([]);
    });
  }

  test("GRD-AC26: in a form's settings the choices of strictness keep one shape, and each can be tapped", async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/edit`);
    const group = page.getByRole('group', { name: 'Spam sensitivity' });
    const names = ['Instance default', 'Lenient · 9', 'Balanced · 6', 'Strict · 4'];
    const around = (await group.boundingBox())!;
    const rows = new Map<number, number>();
    const heights = new Set<number>();
    for (const name of names) {
      const box = (await group.locator('label').filter({ hasText: name }).boundingBox())!;
      expect.soft(box.height, `"${name}" is high enough`).toBeGreaterThanOrEqual(43.5);
      expect.soft(box.x >= around.x && box.x + box.width <= around.x + around.width + 0.5, `"${name}" is inside`).toBe(true);
      rows.set(Math.round(box.y), (rows.get(Math.round(box.y)) ?? 0) + 1);
      heights.add(Math.round(box.height));
    }
    expect.soft([...new Set(rows.values())], 'as many on each line').toHaveLength(1);
    expect.soft([...heights], 'one height').toHaveLength(1);
    for (const name of names) {
      await group.locator('label').filter({ hasText: name }).click();
      await expect(group.getByRole('radio', { name })).toBeChecked();
    }
  });

  test('GRD-AC26: the link to the quarantine can be told from the words around it without its colour', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/edit`);
    const link = page.getByRole('main').getByRole('link', { name: 'Quarantine' });
    const looks = await link.evaluate((a) => {
      const of = (el: Element) => getComputedStyle(el);
      const [own, around] = [of(a), of(a.parentElement!)];
      return own.textDecorationLine.includes('underline') || parseFloat(own.borderBottomWidth) > 0 || +own.fontWeight >= +around.fontWeight + 200;
    });
    expect(looks, 'underlined, or clearly heavier').toBe(true);
  });

  test('GRD-AC26: the address and the example code are scrolled with the keyboard', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/edit`);
    for (const [what, words] of [['the address', /^\s*POST http/], ['the example code', /<form method="POST"/]] as const) {
      const box = await scrolling(page.getByRole('main').getByText(words).last());
      if (!box) continue; // It wraps, so all of it can be read.
      // Chromium lets the keyboard into such a box by itself, and other browsers don't.
      expect.soft(await box.evaluate((el) => (el as HTMLElement).tabIndex), `${what}: Tab reaches it in every browser`).toBe(0);
      await box.focus();
      await page.keyboard.press('ArrowRight');
      await expect.poll(() => box.evaluate((el) => el.scrollLeft), `${what}: the right arrow moves it`).toBeGreaterThan(0);
    }
  });
});

/** The box around some words that has to be scrolled sideways to read them all, or null when it fits. */
async function scrolling(words: Locator) {
  const box = await words.evaluateHandle((el) => {
    for (let at: Element | null = el; at && at.tagName !== 'MAIN'; at = at.parentElement) {
      if (getComputedStyle(at).overflowX !== 'visible' && at.scrollWidth > at.clientWidth + 1) return at;
    }
    return null;
  });
  return box.asElement();
}

test.describe('with JavaScript off', () => {
  test.use({ javaScriptEnabled: false });
  test('GRD-R13: another period is picked on Overview', async ({ page, seeded }) => {
    expect(seeded.form.id).toBeTruthy();
    await signIn(page);
    await page.goto('/admin');
    for (const days of ['7', '90', '30']) {
      await page.getByRole('main').getByText(`${days}d`, { exact: true }).click();
      if (new URL(page.url()).searchParams.get('range') !== days) {
        // Not a link or a button itself: then there is one that applies it.
        await page.getByRole('main').getByRole('button', { name: /^(show|apply)/i }).click({ timeout: 3_000 });
      }
      await page.waitForURL((url) => url.searchParams.get('range') === days);
      await expect(page.getByText(`last ${days} days`)).toBeVisible();
      await expect(page.getByText(`previous ${days}d`)).toBeVisible();
    }
  });
});

for (const javaScriptEnabled of [false, true]) {
  test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, in an app of its own`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled });
    test("GRD-R13: a chat address is tried from a form's settings", async ({ page }) => {
      const got: string[] = [];
      let status = 200;
      const chat = createServer((req, res) => {
        let body = '';
        req.on('data', (part) => (body += part));
        req.on('end', () => {
          got.push(body);
          res.writeHead(status).end();
        });
      });
      await new Promise<void>((ready) => chat.listen(0, '127.0.0.1', ready));
      try {
        await signIn(page);
        const id = await newForm(page, { name: 'Contact', webhook_url: `http://127.0.0.1:${(chat.address() as AddressInfo).port}/`, webhook_format: 'slack' });
        await page.goto(`/admin/forms/${id}/edit`);
        await page.getByRole('button', { name: 'Test webhook' }).click();
        await expect(page.getByText('Delivered.', { exact: true })).toBeVisible();
        expect(got, 'what the chat service was sent').toHaveLength(1);
        expect(got[0]).toContain('This is a test from Formward');
        status = 500;
        await page.goto(`/admin/forms/${id}/edit`);
        await page.getByRole('button', { name: 'Test webhook' }).click();
        await expect(page.getByText(/Failed: .*500/)).toBeVisible();
        expect(got).toHaveLength(2);
      } finally {
        chat.closeAllConnections();
        await new Promise((closed) => chat.close(closed));
      }
    });
  });
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('GRD-AC19: a form with a name of 200 letters that notifies nobody keeps its card, and its buttons, in place', async ({ page }) => {
    await signIn(page);
    const long = 'w'.repeat(200);
    const id = await newForm(page, { name: long });
    const other = await newForm(page, { name: 'Contact', email_to: 'hello@example.com' });
    const cards = async () => {
      // A card's settings button and its inbox button: the card is as wide as both are apart.
      const at = async (form: string) => {
        const links = await page.getByRole('main').locator(`a[href^="/admin/forms/${form}"]`).filter({ visible: true }).all();
        const boxes = await Promise.all(links.map(async (l) => (await l.boundingBox())!));
        return { left: Math.min(...boxes.map((b) => b.x)), right: Math.max(...boxes.map((b) => b.x + b.width)), links: links.length };
      };
      return [await at(id), await at(other)];
    };
    await page.goto('/admin/forms');
    await expect(page.getByText('no notification address')).toBeVisible();
    for (const size of [wide, tablet, phone]) {
      await page.setViewportSize(size);
      await expectNoSidewaysScroll(page);
      const [mine, others] = await cards();
      expect(mine.links, 'the same links').toBe(others.links);
      expect(Math.abs(mine.right - mine.left - (others.right - others.left)), `as wide as the other card at ${size.width}`).toBeLessThanOrEqual(1);
      expect((await readPage(page)).outOfReach, `out of reach at ${size.width}`).toEqual([]);
    }
    for (const path of ['/admin', `/admin/forms/${id}/edit`]) {
      await page.goto(path);
      for (const size of [wide, tablet, phone]) {
        await page.setViewportSize(size);
        await expectNoSidewaysScroll(page);
      }
      expect((await readPage(page)).outOfReach, `out of reach on ${path}`).toEqual([]);
    }
  });

  test('GRD-AC18: on a phone the greeting of a user whose name has 60 letters wraps, and the page is no wider', async ({ page, browser, ownApp }) => {
    const long = { username: randomBytes(30).toString('hex').replace(/\d/g, 'w'), password: 'a long password' };
    await signIn(page);
    const made = await page.request.post('/admin/users/new', { form: { ...long, confirm_password: long.password }, maxRedirects: 0 });
    expect(made.status()).toBe(302);
    const theirs = await browser.newContext({ baseURL: ownApp.url, viewport: phone });
    const p = await theirs.newPage();
    await signIn(p, long);
    await p.goto('/admin');
    await expectNoSidewaysScroll(p);
    const greeting = p.getByRole('main').getByText(new RegExp(`^Good (morning|afternoon|evening), ${long.username}$`));
    const { cut, lines, right } = await greeting.evaluate((el) => {
      const words = document.createRange();
      words.selectNodeContents(el);
      let cut = false;
      for (let at: Element | null = el; at && at !== document.body; at = at.parentElement) {
        cut ||= getComputedStyle(at).overflowX !== 'visible' && at.scrollWidth > at.clientWidth + 1;
      }
      const rects = [...words.getClientRects()];
      return { cut, lines: new Set(rects.map((r) => Math.round(r.y))).size, right: Math.max(...rects.map((r) => r.right)) };
    });
    expect(cut, 'the name is cut short').toBe(false);
    expect(lines, 'lines of the greeting').toBeGreaterThan(1);
    expect(right).toBeLessThanOrEqual(phone.width);
    await theirs.close();
  });

  test('GRD-AC26: "Copy" copies the address and the example code, whole', async ({ page, context, ownApp }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ownApp.url });
    await signIn(page);
    const id = await newForm(page, { name: 'Contact', redirect: 'https://shop.example/thanks' });
    await page.goto(`/admin/forms/${id}/edit`);
    const copied = async (button: string) => {
      await page.evaluate(() => navigator.clipboard.writeText(''));
      await page.getByRole('button', { name: button, exact: true }).click();
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText()), `after "${button}"`).not.toBe('');
      return page.evaluate(() => navigator.clipboard.readText());
    };
    expect((await copied('Copy')).trim()).toBe(`POST ${ownApp.url}/f/${id}`);
    await page.reload();
    const code = await copied('Copy snippet');
    expect(code.trim().startsWith(`<form method="POST" action="${ownApp.url}/f/${id}">`), code).toBe(true);
    expect(code).toContain('name="_honeypot"');
    expect(code).toContain('<input type="hidden" name="_redirect" value="https://shop.example/thanks">');
    expect(code.trim().endsWith('</form>'), code).toBe(true);
  });

  test('GRD-AC26: the copied code of a form and of a waitlist sends people to any saved landing page', async ({ page, context, ownApp }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ownApp.url });
    await signIn(page);
    const redirect = `https://shop.example/thanks?q="a"&copy=<b>&amp;c='d'`;
    for (const kind of ['forms', 'waitlists']) {
      const made = await page.request.post(`/admin/${kind}/new`, { form: { name: 'Contact', redirect }, maxRedirects: 0 });
      await page.goto(made.headers()['location']);
      await page.evaluate(() => navigator.clipboard.writeText(''));
      await page.getByRole('button', { name: 'Copy snippet', exact: true }).click();
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText()), kind).not.toBe('');
      const landings = await page.evaluate(async () => {
        const site = new DOMParser().parseFromString(await navigator.clipboard.readText(), 'text/html');
        return [...site.querySelectorAll<HTMLInputElement>('form input[name="_redirect"]')].map((el) => el.value);
      });
      expect.soft(landings, `pasted from ${kind}`).toEqual([redirect]);
    }
  });
});

/** What is drawn of a table's cell: the words in it, without its label. */
interface Cell {
  label: string;
  left: number;
  right: number;
  top: number;
  bottom: number;
  words: { left: number; right: number };
}

/** The rows of "By form", each with the cells after the name. */
function rowsOf(page: Page): Promise<Cell[][]> {
  return page.getByRole('main').locator('table').evaluate((table) =>
    [...table.querySelectorAll('tbody tr')].map((row) =>
      [...row.querySelectorAll('td')].slice(1).map((td) => {
        const words = document.createRange();
        words.selectNodeContents(td);
        const [box, own] = [td.getBoundingClientRect(), words.getBoundingClientRect()];
        const label = getComputedStyle(td, '::before').content.replace(/^"|:?\s*"$/g, '');
        return { label, left: box.left, right: box.right, top: box.top, bottom: box.bottom, words: { left: own.left, right: own.right } };
      })));
}

test.describe('how the numbers stand', () => {
  test.use(inOwnApp);

  test('GRD-AC18: a form with a long name leaves the numbers of "By form" in sight', async ({ page }) => {
    await signIn(page);
    const names = ['w'.repeat(200), 'Spring open day '.repeat(13).slice(0, 200).trim()];
    for (const name of names) await newForm(page, { name });
    for (const size of [wide, tablet]) {
      await page.setViewportSize(size);
      await page.goto('/admin');
      const table = page.getByRole('main').locator('table');
      for (const name of ['Received', 'Held', 'Unread', 'Read rate']) {
        const head = table.getByRole('columnheader', { name, exact: true });
        expect(!(await scrolling(head)), `${size.width}: "${name}" is there without scrolling sideways`).toBe(true);
        const box = (await head.boundingBox())!;
        expect(box.x >= 0 && box.x + box.width <= size.width, `${size.width}: "${name}" is on the screen`).toBe(true);
      }
      for (const row of await rowsOf(page)) {
        for (const cell of row) expect(cell.words.right, `${size.width}: a number is on the screen`).toBeLessThanOrEqual(size.width);
      }
      for (const name of names) {
        const shown = await table.locator('tbody a').evaluateAll((links, whole) => {
          const a = links.find((l) => l.textContent!.trim() === whole);
          if (!a) return 'not there';
          for (let at: Element = a; at.tagName !== 'TABLE'; at = at.parentElement!) {
            if (at.getAttribute('title') === whole) return 'whole';
            if (getComputedStyle(at).overflowX !== 'visible' && at.scrollWidth > at.clientWidth + 1) return 'cut, without a title';
          }
          return 'whole';
        }, name);
        expect(shown, `${size.width}: the name ${name.slice(0, 12)}…`).toBe('whole');
      }
    }
  });

  test('GRD-AC18: on a phone "By form" is a list, the label at the left and its number at the right', async ({ page }) => {
    await signIn(page);
    await newForm(page, { name: 'Contact' });
    await page.setViewportSize(phone);
    await page.goto('/admin');
    const [row] = await rowsOf(page);
    expect(row.map((cell) => cell.label)).toEqual(['Received', 'Held', 'Unread', 'Read rate']);
    for (const [i, cell] of row.entries()) {
      expect.soft(cell.right - cell.words.right, `${cell.label}: from its number to the right side`).toBeLessThanOrEqual(8);
      expect.soft(cell.words.left - cell.left, `${cell.label}: room for the label at the left`).toBeGreaterThan(40);
      expect.soft(cell.bottom - cell.top, `${cell.label}: one line`).toBeLessThanOrEqual(40);
      if (i) expect.soft(cell.top - row[i - 1].bottom, `${cell.label}: under the one before`).toBeGreaterThanOrEqual(-1);
    }
  });

  test('GRD-AC18: the four numbers stand beside each other, and two by two on a tablet and a phone', async ({ page }) => {
    await signIn(page);
    await newForm(page, { name: 'Contact' });
    for (const [size, want] of [[wide, 4], [tablet, 2], [phone, 2]] as const) {
      await page.setViewportSize(size);
      await page.goto('/admin');
      const at = [];
      for (const label of ['Submissions', 'Unread', 'Spam held', 'Waitlist']) {
        at.push((await page.getByRole('main').getByText(label, { exact: true }).filter({ visible: true }).first().boundingBox())!);
      }
      const rows = new Map<number, number[]>();
      for (const box of at) rows.set(Math.round(box.y), [...(rows.get(Math.round(box.y)) ?? []), Math.round(box.x)]);
      const lines = [...rows.values()];
      expect(lines.map((l) => l.length), `on each line at ${size.width}`).toEqual(want === 4 ? [4] : [2, 2]);
      if (want === 2) expect(lines[1], `under each other at ${size.width}`).toEqual(lines[0]);
    }
  });
});

test('GRD-AC19: on a card each number stands under its word', async ({ page, seeded }) => {
  await signIn(page);
  await page.goto('/admin/forms');
  await expect(page.getByRole('link', { name: seeded.form.name }).first()).toBeVisible();
  const pairs = await page.getByRole('main').evaluate((main) =>
    ['total', 'unread', 'held'].map((word) => {
      const label = [...main.querySelectorAll('*')].find((el) => !el.children.length && el.textContent!.trim() === word)!;
      const number = [...label.parentElement!.children].find((el) => /^(\d+|—)$/.test(el.textContent!.trim()))!;
      const [over, under] = [label.getBoundingClientRect(), number.getBoundingClientRect()];
      return { word, under: under.top >= over.bottom - 1, inLine: Math.abs(over.left - under.left) <= 1 };
    }));
  expect(pairs).toEqual(['total', 'unread', 'held'].map((word) => ({ word, under: true, inLine: true })));
});

test('GRD-AC26: in the narrow side column a button that copies stands in blue under its box, which has the whole width', async ({ page, seeded }) => {
  await signIn(page);
  const main = page.getByRole('main');
  const forms: [path: string, boxes: [name: string, words: RegExp][]][] = [
    [`/admin/forms/${seeded.form.id}/edit`, [['Copy', /^\s*POST http/], ['Copy snippet', /<form method="POST"/]]],
    [`/admin/waitlists/${seeded.waitlist.id}/edit`, [['Copy snippet', /<form method="POST"/]]],
  ];
  for (const [path, boxes] of forms) {
    await page.goto(path);
    for (const size of [wide, phone]) {
      await page.setViewportSize(size);
      for (const [name, words] of boxes) {
        const where = `${path}: "${name}" at ${size.width}`;
        const button = main.getByRole('button', { name, exact: true });
        const code = main.getByText(words).last();
        const [at, box] = [(await button.boundingBox())!, (await code.boundingBox())!];
        const { red, blue } = await button.evaluate((el) => {
          const canvas = document.createElement('canvas').getContext('2d')!;
          canvas.fillStyle = getComputedStyle(el).color;
          canvas.fillRect(0, 0, 1, 1);
          const [red, , blue] = canvas.getImageData(0, 0, 1, 1).data;
          return { red, blue };
        });
        expect.soft(blue - red, `${where} is blue`).toBeGreaterThan(60);
        expect.soft(at.y, `${where} stands under its box`).toBeGreaterThanOrEqual(box.y + box.height - 1);
        expect.soft(at.y - box.y - box.height, `${where} stands close to it`).toBeLessThanOrEqual(12);
        const icon = (await button.locator('svg').boundingBox())!;
        const { text, card } = await code.evaluate((el) => {
          const px = (of: Element, side: 'Left' | 'Right') => parseFloat(getComputedStyle(of)[`padding${side}`]) + parseFloat(getComputedStyle(of)[`border${side}Width`]);
          const card = el.closest('.card')!;
          return { text: el.getBoundingClientRect().left + px(el, 'Left'), card: card.getBoundingClientRect().width - px(card, 'Left') - px(card, 'Right') };
        });
        expect.soft(Math.abs(icon.x - text), `${where} begins where the text of its box does`).toBeLessThanOrEqual(3);
        expect.soft(Math.abs(box.width - card), `${where}: its box is ${box.width} px wide, and its card has room for ${card}`).toBeLessThanOrEqual(1);
      }
    }
  }
});

test('GRD-AC26: in a wide card the button that copies stands beside its box', async ({ page, seeded }) => {
  // No page has such a card yet, so the part is put into one here.
  await signIn(page);
  await page.setViewportSize(wide);
  await page.goto(`/admin/forms/${seeded.form.id}/edit`);
  const main = page.getByRole('main');
  await main.getByRole('button', { name: 'Copy', exact: true }).evaluate((button) => {
    const card = document.createElement('div');
    card.className = 'card';
    card.append(button.parentElement!);
    document.querySelector('main')!.append(card);
  });
  const at = (await main.getByRole('button', { name: 'Copy', exact: true }).boundingBox())!;
  const box = (await main.getByText(/^\s*POST http/).last().boundingBox())!;
  expect(box.width, 'the card is wide').toBeGreaterThan(600);
  expect.soft(at.x, 'at the right of its box').toBeGreaterThanOrEqual(box.x + box.width - 1);
  expect.soft(Math.abs(at.y - box.y), 'at the top of its box').toBeLessThanOrEqual(8);
});

test.describe('a chat address with JavaScript', () => {
  test.use(inOwnApp);
  const saved = 'https://hooks.example/kept'; // Never asked: nothing is sent in these two.

  test('GRD-AC26: it can be tried only while the field shows the saved one', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact', webhook_url: saved, webhook_format: 'slack' });
    await page.goto(`/admin/forms/${id}/edit`);
    const button = page.getByRole('button', { name: 'Test webhook' });
    const field = page.getByLabel('Webhook URL');
    /** Gone, or there and not to be pressed, with the reason. */
    const off = async (when: string) => {
      await expect.poll(async () => !(await button.isVisible()) || (await button.isDisabled()), `off ${when}`).toBe(true);
      if (await button.isVisible()) await expect(page.getByText(/\bsaved? .*\b(address|first|try)\b/i), `it says why, ${when}`).toBeVisible();
    };
    await expect(button).toBeEnabled();
    await expect(page.getByText('This tries the saved address.')).toBeVisible();
    await field.press('End');
    await field.press('x');
    await off('after one letter');
    await field.fill('');
    await off('with nothing in it');
    await field.fill(saved);
    await expect(button, 'the saved address again').toBeEnabled();
    await expect(page.getByText('This tries the saved address.')).toBeVisible();
  });

  test('GRD-AC26: it can not be tried when the browser puts another address back', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact', webhook_url: saved, webhook_format: 'slack' });
    const button = page.getByRole('button', { name: 'Test webhook' });
    const field = page.getByLabel('Webhook URL');
    await page.goto(`/admin/forms/${id}/edit`);
    await field.fill('https://hooks.example/other');
    await expect(button).toBeHidden();
    await page.goto('/admin/forms');
    await page.goBack();
    await expect(field, 'the browser puts back what was typed').toHaveValue('https://hooks.example/other');
    await expect(button, 'after Back').toBeHidden();
    await field.fill(saved);
    await expect(button, 'the saved address again').toBeVisible();
    await page.goto('/admin/forms');
    await page.goBack();
    await expect(field).toHaveValue(saved);
    await expect(button, 'after Back, with the saved address').toBeVisible();

    // A reload, or a page the browser had kept: the field is filled in without an "input".
    await field.evaluate((el: HTMLInputElement) => {
      el.value = 'https://hooks.example/other';
      dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
    });
    await expect(button, 'when the page is shown again').toBeHidden();
  });

  test('GRD-AC26: tried after the sign-in has ended, it goes to the sign-in page and does not say "Failed"', async ({ page, context }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact', webhook_url: saved, webhook_format: 'slack' });
    await page.goto(`/admin/forms/${id}/edit`);
    await context.clearCookies();
    await page.getByRole('button', { name: 'Test webhook' }).click();
    await expect(page.getByLabel('Password'), 'the sign-in page').toBeVisible();
    expect(new URL(page.url()).pathname).toBe('/admin/login');
    await expect(page.getByText('Failed')).toHaveCount(0);
  });
});

for (const javaScriptEnabled of [false, true]) {
  test.describe(`plain JSON, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled });
    test('GRD-AC26: an address that answers by sending us on is delivered, and to be checked', async ({ page }) => {
      const got: string[] = [];
      const target = createServer((req, res) => {
        got.push(`${req.method} ${req.url}`);
        req.resume();
        req.on('end', () => (req.url === '/take' ? res.writeHead(302, { location: '/done' }) : res.writeHead(200)).end());
      });
      await new Promise<void>((ready) => target.listen(0, '127.0.0.1', ready));
      try {
        await signIn(page);
        const id = await newForm(page, { name: 'Contact', webhook_url: `http://127.0.0.1:${(target.address() as AddressInfo).port}/take`, webhook_format: 'generic' });
        await page.goto(`/admin/forms/${id}/edit`);
        await page.getByRole('button', { name: 'Test webhook' }).click();
        await expect(page.getByText('Delivered. The address answered by sending us on, so check that the message arrived.', { exact: true })).toBeVisible();
        expect(got).toEqual(['POST /take', 'GET /done']);
      } finally {
        target.closeAllConnections();
        await new Promise((closed) => target.close(closed));
      }
    });
  });
}
