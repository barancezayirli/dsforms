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
    test(`GRD-AC26: ${name}, with a mistake in it`, async ({ page, seeded }) => {
      await signIn(page);
      await page.goto(path(seeded.form.id));
      await page.getByLabel('Name').fill('Contact');
      await page.getByLabel('Redirect after submit').fill('shop.example/thanks');
      await page.getByRole('button', { name: button }).click();
      await expect(page.getByText('Redirect must be a full http(s) URL')).toBeVisible();
      await expect(page.getByLabel('Redirect after submit')).toHaveValue('shop.example/thanks');
      await fitsAndCanBeRead(page);
    });
  }
});

test.describe('on a phone', () => {
  test.use({ viewport: phone });

  for (const [name, item] of [['home', 'GRD-AC18'], ['forms', 'GRD-AC19']] as const) {
    test(`${item}: ${name}: every link and button is 44 px high and wide`, async ({ page, allowStatus, seeded }) => {
      await open(page, allowStatus, pages.find((p) => p.name === name)!, seeded);
      const { small, looked } = await page.getByRole('main').evaluate((main) => {
        // A choice is pressed on its label, which is drawn in its place.
        const all = [...main.querySelectorAll<HTMLElement>('a[href], button, summary, label:has(input)')].filter((el) => el.checkVisibility());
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
});
