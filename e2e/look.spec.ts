import { randomBytes } from 'node:crypto';
import { expectAccessible, expectNoSidewaysScroll } from './support/expect.ts';
import { menuButton, openMenu, place, places } from './support/menu.ts';
import { open } from './support/open.ts';
import { pages, type PageEntry } from './support/pages.ts';
import { readPage, themeOf } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, test } from './support/test.ts';
import { today } from './support/today.ts';
import type { Page } from '@playwright/test';

const phone = { width: 390, height: 844 };
const tablet = { width: 768, height: 1024 };
const wide = { width: 1280, height: 800 };

/** The two apps of the page list, with one test for each page of it. */
function eachPage(check: (entry: PageEntry, show: { page: Page; goto: () => Promise<void> }) => Promise<void>): void {
  for (const data of ['empty', 'seeded'] as const) {
    test.describe(data === 'empty' ? 'a new install' : 'an app in use', () => {
      if (data === 'empty') test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
      for (const entry of pages.filter((p) => p.data === data)) {
        test(entry.name, async ({ page, allowStatus, seeded }) =>
          check(entry, { page, goto: () => open(page, allowStatus, entry, seeded) }));
      }
    });
  }
}

test.describe('GRD-R10: a page has all it had, and all of it can be used, at every width', () => {
  eachPage(async (entry, { page, goto }) => {
    const had = today[entry.name];
    expect(had, `support/today.ts says what "${entry.name}" had`).toBeTruthy();
    await goto();
    for (const size of [wide, tablet, phone]) {
      await page.setViewportSize(size);
      const now = await readPage(page);
      const missing = [
        ...[...had.words, ...(size === phone ? [] : (had.headings ?? []))].filter((w) => !now.text.includes(w)),
        ...had.controls.filter((c) => !now.controls.some((name) => name.startsWith(c))).map((c) => `to press or fill in: ${c}`),
      ];
      expect(missing, `gone from the page at ${size.width}`).toEqual([]);
      expect(now.outOfReach, `there and can't be used at ${size.width}`).toEqual([]);
    }
  });
});

test.describe('GRD-AC30: a page follows the device, also while it is open, with JavaScript off', () => {
  test.use({ javaScriptEnabled: false, colorScheme: 'dark' });
  eachPage(async (_entry, { page, goto }) => {
    await goto();
    expect(await themeOf(page), 'on a device set to dark').toBe('dark');
    await page.emulateMedia({ colorScheme: 'light' });
    expect(await themeOf(page), 'the device switched to light, no reload').toBe('light');
    await page.emulateMedia({ colorScheme: 'dark' });
    expect(await themeOf(page), 'and back to dark').toBe('dark');
  });
});

test.describe('the pages without a menu, in both themes', () => {
  /** What the browser is told to do before the page is looked at. */
  const bare: [name: string, item: string, goto: (page: Page) => Promise<unknown>, status?: number][] = [
    ['sign in', 'GRD-AC17', (page) => page.goto('/admin/login')],
    ['sign in, refused', 'GRD-AC17', (page) => page.goto('/admin/login?error=1')],
    ['sign in, after a sign-out that did not finish', 'GRD-AC17', (page) => page.goto('/admin/login?logout=incomplete')],
    ['sign in, too many wrong tries', 'GRD-AC17', async (page) => {
      // From an address of its own, so that nobody else is locked out.
      const headers = { 'x-forwarded-for': `2001:db8::${randomBytes(2).toString('hex')}` };
      await page.setExtraHTTPHeaders(headers);
      for (let i = 0; i < 5; i++) {
        await page.request.post('/admin/login', { headers, form: { username: 'admin', password: 'wrong' }, maxRedirects: 0 });
      }
      await page.goto('/admin/login');
      await page.getByLabel('Username').fill('admin');
      await page.getByLabel('Password').fill('admin');
      await page.getByRole('button', { name: 'Log in' }).click();
      await expect(page.getByText(/15 minutes/).first()).toBeVisible();
    }, 429],
    ['thank you', 'GRD-AC29', (page) => page.goto('/success')],
    ['not found', 'GRD-AC25', (page) => page.goto('/no-such-page'), 404],
  ];
  for (const [name, item, goto, status] of bare) {
    test(`${item}: ${name}: can be read, and fits`, async ({ page, allowStatus }) => {
      if (status) allowStatus(status);
      await goto(page);
      for (const size of [phone, tablet, wide]) {
        await page.setViewportSize(size);
        await expectNoSidewaysScroll(page);
        for (const colorScheme of ['dark', 'light'] as const) {
          await page.emulateMedia({ colorScheme });
          expect(await themeOf(page)).toBe(colorScheme);
          if (size !== tablet) await expectAccessible(page);
        }
      }
    });
  }

  test('GRD-AC17: a wrong password is said above the fields, and the keyboard goes name, password, button', async ({ page }) => {
    await page.goto('/admin/login?error=1');
    const said = await page.getByText('Invalid username or password.').boundingBox();
    const field = await page.getByLabel('Username').boundingBox();
    expect(said!.y).toBeLessThan(field!.y);
    await page.getByLabel('Username').focus();
    await page.keyboard.press('Tab');
    await expect(page.getByLabel('Password')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: 'Log in' })).toBeFocused();
  });
});

test.describe('the frame around every page', () => {
  test('GRD-AC16: it can be read in both themes, with a notice, the password warning and numbers', async ({ page, seeded }) => {
    expect(seeded.held.id, 'something is held').toBeTruthy();
    await signIn(page);
    await page.goto('/admin/rules');
    await page.setViewportSize(phone);
    await page.getByLabel('Rule to block').fill(`frame-${randomBytes(4).toString('hex')}@example.com`);
    await page.getByRole('button', { name: 'Block', exact: true }).click();
    const notice = page.getByText('Rule added.');
    await expect(notice).toBeInViewport();
    await expect(page.getByText('The default password is still in use.')).toBeVisible();
    expect((await readPage(page)).outOfReach, 'what the notice covers').toEqual([]);
    await page.evaluate(() => scrollTo(0, 0));

    for (const size of [phone, wide]) {
      await page.setViewportSize(size);
      await openMenu(page);
      for (const colorScheme of ['dark', 'light'] as const) {
        await page.emulateMedia({ colorScheme });
        await expectAccessible(page, { except: 'main' });
      }
    }
  });

  for (const javaScriptEnabled of [false, true]) {
    test.describe(`JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
      test.use({ javaScriptEnabled, viewport: phone });
      test('GRD-R13: on a phone the menu opens and every place in it is reached', async ({ page }) => {
        await signIn(page);
        await expect(place(page, 'Backups'), 'closed until it is asked for').not.toBeInViewport();
        for (const [name, path] of places) {
          await openMenu(page);
          await place(page, name).click();
          await page.waitForURL((url) => url.pathname === path);
          await expect(place(page, 'Backups'), 'closed on the next page').not.toBeInViewport();
        }
        await openMenu(page);
        await page.getByRole('button', { name: 'Log out' }).click();
        await page.waitForURL('**/admin/login');
      });
    });
  }

  /** What has the focus: its name, and whether a person can see it. */
  const focused = (page: Page) =>
    page.evaluate(() => {
      const el = document.activeElement as HTMLElement;
      const name = (el.getAttribute('aria-label') || el.innerText || el.title || el.getAttribute('placeholder') || el.tagName).replace(/\s+/g, ' ').trim();
      const { left, right, width } = el.getBoundingClientRect();
      return { name, seen: el.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && width > 0 && right > 0 && left < innerWidth };
    });

  test('GRD-AC16: on a phone the keyboard passes a closed menu by, opens it, and closes it', async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    for (let i = 0; i < 8; i++) {
      await page.keyboard.press('Tab');
      const at = await focused(page);
      expect(at.seen, `"${at.name}" has the focus and can't be seen`).toBe(true);
    }
    await menuButton(page).focus({ timeout: 3_000 });
    await page.keyboard.press('Enter');
    await expect(place(page, 'Backups')).toBeInViewport();
    await page.keyboard.press('Escape');
    await expect(place(page, 'Backups')).not.toBeInViewport();
  });

  test('GRD-AC16: on a wide screen the keyboard goes down the menu in its order, then to the page', async ({ page }) => {
    await page.setViewportSize(wide);
    await signIn(page);
    const stops: string[] = [];
    while (stops.length < 20 && !stops.at(-1)?.startsWith('Search')) {
      await page.keyboard.press('Tab');
      const at = await focused(page);
      expect(at.seen, `"${at.name}" has the focus and can't be seen`).toBe(true);
      stops.push(at.name);
    }
    const first = stops.findIndex((s) => s.startsWith('Home'));
    expect(stops.slice(first, first + places.length).map((s) => s.replace(/ \d+$/, ''))).toEqual(places.map(([name]) => name));
    expect(stops.indexOf('Log out')).toBeGreaterThan(first);
    expect(stops.at(-1)).toMatch(/^Search/);
  });

  test('GRD-AC16: a user name of 60 letters is cut short, and "Log out" stays in reach', async ({ page, browser, app }) => {
    const long = { username: randomBytes(30).toString('hex').replace(/\d/g, 'w'), password: 'a long password' };
    await signIn(page);
    const made = await page.request.post('/admin/users/new', { form: { ...long, confirm_password: long.password }, maxRedirects: 0 });
    expect(made.status()).toBe(302);
    const theirs = await browser.newContext({ baseURL: app.url });
    const p = await theirs.newPage();
    await signIn(p, long);

    const logOut = p.getByRole('button', { name: 'Log out' });
    const inReach = async (where: string) => {
      await expect(logOut, where).toBeInViewport({ ratio: 1 });
      await logOut.click({ trial: true });
      expect(await logOut.evaluate((b) => b.querySelector('svg')?.checkVisibility() || b.textContent?.trim()), `${where}: it shows what it is`).toBeTruthy();
      await expectNoSidewaysScroll(p);
    };
    const cut = (where: string) =>
      expect(p.getByText(long.username).first().evaluate((el) => {
        const whole = document.createRange();
        whole.selectNodeContents(el);
        let box: Element | null = el;
        while (box && getComputedStyle(box).overflowX === 'visible') box = box.parentElement;
        return !!box && box.tagName !== 'ASIDE' && box !== document.body && whole.getBoundingClientRect().width > box.clientWidth;
      }), `${where}: the name is cut short`).resolves.toBe(true);

    await p.setViewportSize(wide);
    await inReach('wide');
    await cut('wide');
    await menuButton(p).click({ timeout: 3_000 });
    await inReach('beside a narrow menu');
    await p.setViewportSize(phone);
    await openMenu(p);
    await inReach('on a phone');
    await cut('on a phone');
    await logOut.click();
    await p.waitForURL('**/admin/login');
    await theirs.close();
  });

  test.describe('GRD-R10: the menu as it was left before the upgrade', () => {
    const width = async (page: Page) => (await page.getByRole('navigation').first().boundingBox())!.width;
    for (const [was, held, size] of [['collapsed', '1', wide], ['open, on a small laptop', '0', { width: 800, height: 700 }]] as const) {
      test(was, async ({ page }) => {
        await page.setViewportSize(wide);
        await signIn(page);
        const whole = await width(page);
        const narrow = whole / 2;
        await page.evaluate((v) => localStorage.setItem('dsforms.rail', v), held);
        await page.setViewportSize(size);
        await page.goto('/admin/users');
        if (held === '1') expect(await width(page), 'still collapsed').toBeLessThan(narrow);
        else expect(await width(page), 'still open').toBeGreaterThan(narrow);

        // From now on it is the person's new choice that counts: the old one was read once.
        await menuButton(page).click({ timeout: 3_000 });
        for (const path of ['/admin/rules', '/admin']) {
          await page.goto(path);
          if (held === '1') expect(await width(page), `opened again, on ${path}`).toBeGreaterThan(narrow);
          else expect(await width(page), `collapsed now, on ${path}`).toBeLessThan(narrow);
        }
      });
    }
  });

  test('GRD-R10: a message opens in the side panel over its list, and the list is there after it', async ({ page, seeded }) => {
    await page.setViewportSize(wide);
    await signIn(page);
    const list = `/admin/forms/${seeded.form.id}`;
    await page.goto(list);
    await page.getByRole('link', { name: 'A visitor' }).first().click();
    const reply = page.getByRole('link', { name: 'Reply' });
    await expect(reply).toBeInViewport();
    expect(new URL(page.url()).pathname).toBe(`${list}/submissions/${seeded.message.id}`);
    await expect(page.getByRole('link', { name: 'Export CSV' }), 'the list is still behind it').toBeAttached();
    await page.keyboard.press('Escape');
    await expect(reply).toHaveCount(0);
    await page.waitForURL((url) => url.pathname === list);
    expect((await readPage(page)).outOfReach).toEqual([]);
  });
});
