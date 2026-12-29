import { randomBytes } from 'node:crypto';
import type { Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, tablet, wide } from './support/expect.ts';
import { newForm } from './support/made.ts';
import { readPage, scrolling } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// Overview, the forms and a form's settings (T7): what only a browser shows. What they say is in overview_test.go and
// forms_test.go, that nothing of a page is gone in look.spec.ts, and the question before a form is deleted in
// question.spec.ts. What happens after a submit is in steps.spec.ts.

test('GRD-AC26: a new form, with mistakes in it: all are said at once, and the first has the focus', async ({ page }) => {
  await signIn(page);
  await page.goto('/admin/forms/new');
  // A browser would send this address, whose mailbox has a sign too many.
  const address = `${'a'.repeat(65)}@shop.example`;
  await page.getByLabel('Name').fill('   ');
  await page.getByLabel('Send an email to').fill(address);
  await page.getByRole('button', { name: 'Create form' }).click();
  await expect(page.getByText('Type a name, so you can tell your forms apart.')).toBeVisible();
  await expect(page.getByText('This is not an email address.')).toBeVisible();
  await expect(page.getByLabel('Send an email to')).toHaveValue(address);
  await expect(page.getByLabel('Name'), 'the first mistake').toBeFocused();
});

test.describe('on a phone', () => {
  test.use({ viewport: phone });

  test("GRD-AC26: in a form's settings the choices of strictness keep one shape, and each can be tapped", async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/spam`);
    const group = page.getByRole('group', { name: 'How strict' });
    const names = ['As for every form', 'Lenient · 9', 'Balanced · 6', 'Strict · 4'];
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

  test('GRD-AC26: the address and the example code are scrolled with the keyboard', async ({ page, seeded }) => {
    await signIn(page);
    await page.goto(`/admin/forms/${seeded.form.id}/connect`);
    for (const [what, words] of [['the address', /^\s*http\S+\/f\//], ['the example code', /<form method="POST"/]] as const) {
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
    await page.goto(`/admin/forms/${id}/connect`);
    const copied = async (button: string) => {
      await page.evaluate(() => navigator.clipboard.writeText(''));
      await page.getByRole('button', { name: button, exact: true }).click();
      await expect.poll(() => page.evaluate(() => navigator.clipboard.readText()), `after "${button}"`).not.toBe('');
      return page.evaluate(() => navigator.clipboard.readText());
    };
    expect((await copied('Copy')).trim()).toBe(`${ownApp.url}/f/${id}`);
    await expect(page.getByRole('button', { name: 'Copied', exact: true }), 'and says so').toHaveCount(1);
    await page.reload();
    const code = await copied('Copy the form');
    expect(code.trim().startsWith(`<form method="POST" action="${ownApp.url}/f/${id}">`), code).toBe(true);
    expect(code).toContain('name="_honeypot"');
    expect(code).toContain('<input type="hidden" name="_redirect" value="https://shop.example/thanks">');
    expect(code.trim().endsWith('</form>'), code).toBe(true);
  });

  // Every copy button is the one of the shared part (templates/parts.html). The time is the test's: a second press comes while
  // the first still says so.
  test('GRD-AC26, form.connect.copied: "Copy" has the check while it says "Copied", and is as before after it, pressed once or again meanwhile', async ({ page, context, ownApp }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ownApp.url });
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await page.clock.install();
    await page.goto(`/admin/forms/${id}/connect`);
    await page.clock.pauseAt(Date.now() + 60_000); // from here on it moves only by runFor
    const button = (name: string | RegExp) => page.getByRole('button', { name, exact: true });
    const icon = (name: string | RegExp) => button(name).locator('use');
    const asBefore = async (when: string) => {
      await expect(button('Copy'), when).toHaveText('Copy');
      await expect(icon('Copy'), when).toHaveAttribute('href', '#ph-copy');
      await expect(button('Copied'), when).toHaveCount(0);
    };
    await asBefore('at first');
    for (const again of [0, 1, 3]) {
      await button('Copy').click();
      for (let n = 0; n <= again; n++) {
        await expect(button('Copied'), `pressed ${n + 1} times`).toHaveText('Copied');
        await expect(icon('Copied'), `pressed ${n + 1} times`).toHaveAttribute('href', '#ph-check');
        await page.clock.runFor(400);
        if (n < again) await button('Copied').click();
      }
      await page.clock.runFor(10_000);
      await asBefore(`after ${again + 1} times`);
    }
  });

  test('GRD-AC26: where a browser lets no page copy, "Press Ctrl+C" keeps the copy icon, pressed once or again meanwhile', async ({ page }) => {
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { value: undefined })); // as on plain http
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await page.clock.install();
    await page.goto(`/admin/forms/${id}/connect`);
    await page.clock.pauseAt(Date.now() + 60_000); // from here on it moves only by runFor
    const pressKeys = page.getByRole('button', { name: /^Press (Ctrl\+C|⌘C)$/ });
    const copy = page.getByRole('button', { name: 'Copy', exact: true });
    for (const again of [false, true]) {
      await copy.click();
      await expect(pressKeys.locator('use')).toHaveAttribute('href', '#ph-copy');
      await page.clock.runFor(400);
      if (again) await pressKeys.click();
      await page.clock.runFor(10_000);
      await expect(copy, again ? 'after a second press' : 'after one').toHaveText('Copy');
      await expect(copy.locator('use')).toHaveAttribute('href', '#ph-copy');
    }
  });

  test('GRD-AC26: the copied code of a form and of a waitlist sends people to any saved landing page', async ({ page, context, ownApp }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ownApp.url });
    await signIn(page);
    const redirect = `https://shop.example/thanks?q="a"&copy=<b>&amp;c='d'`;
    for (const kind of ['forms', 'waitlists']) {
      const made = await page.request.post(`/admin/${kind}/new`, { form: { name: 'Contact', redirect }, maxRedirects: 0 });
      await page.goto(kind === 'forms' ? made.headers()['location'].replace(/[a-z]+$/, 'connect') : made.headers()['location']);
      await page.evaluate(() => navigator.clipboard.writeText(''));
      await page.getByRole('button', { name: kind === 'forms' ? 'Copy the form' : 'Copy snippet', exact: true }).click();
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

test('GRD-AC26, form.connect.html: in a wide card the button that copies stands beside its box', async ({ page, seeded }) => {
  await signIn(page);
  await page.setViewportSize({ ...wide, width: 1440 });
  await page.goto(`/admin/forms/${seeded.form.id}/connect`);
  const main = page.getByRole('main');
  const at = (await main.getByRole('button', { name: 'Copy', exact: true }).boundingBox())!;
  const box = (await main.locator('#endpoint-url').boundingBox())!;
  expect(box.width, 'the card is wide').toBeGreaterThan(400);
  expect.soft(at.x, 'at the right of its box').toBeGreaterThanOrEqual(box.x + box.width - 1);
  expect.soft(Math.abs(at.y - box.y), 'at the top of its box').toBeLessThanOrEqual(8);
});
