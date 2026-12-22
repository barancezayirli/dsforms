import { randomBytes } from 'node:crypto';
import { expectAccessible, expectNoSidewaysScroll } from './support/expect.ts';
import { menuButton, openMenu, place, places } from './support/menu.ts';
import { open } from './support/open.ts';
import { pages, type PageEntry } from './support/pages.ts';
import { readPage, themeOf } from './support/read.ts';
import { seed, type Seeded } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';
import { today } from './support/today.ts';
import type { Locator, Page } from '@playwright/test';

const phone = { width: 390, height: 844 };
const tablet = { width: 768, height: 1024 };
const wide = { width: 1280, height: 800 };

/** The two apps of the page list, with one test for each page of it. */
function eachPage(check: (entry: PageEntry, show: { page: Page; goto: () => Promise<void>; seeded: Seeded }) => Promise<void>): void {
  for (const data of ['empty', 'seeded'] as const) {
    test.describe(data === 'empty' ? 'a new install' : 'an app in use', () => {
      if (data === 'empty') test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
      for (const entry of pages.filter((p) => p.data === data)) {
        test(entry.name, async ({ page, allowStatus, seeded }) =>
          check(entry, { page, seeded, goto: () => open(page, allowStatus, entry, seeded) }));
      }
    });
  }
}

test.describe('GRD-R10: a page has all it had, and all of it can be used, at every width', () => {
  eachPage(async (entry, { page, goto, seeded }) => {
    const had = today[entry.name];
    expect(had, `support/today.ts says what "${entry.name}" had`).toBeTruthy();
    const words = had.words.map((w) => (typeof w === 'string' ? w : w(seeded)));
    await goto();
    for (const size of [wide, tablet, phone]) {
      await page.setViewportSize(size);
      const now = await readPage(page);
      const missing = [
        ...[...words, ...(size === phone ? [] : (had.headings ?? []))].filter((w) => !now.text.includes(w)),
        ...had.controls.filter((c) => !now.controls.some((name) => name.startsWith(c))).map((c) => `to press or fill in: ${c}`),
      ];
      expect(missing, `gone from the page at ${size.width}`).toEqual([]);
      const left = (size === phone ? had.notOnAPhone : had.onlyOnAPhone) ?? [];
      expect(now.outOfReach.filter((what) => !left.some((c) => what.startsWith(`"${c}`))), `there and can't be used at ${size.width}`).toEqual([]);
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
    ['sign in, after a password change', 'F2-R3', (page) => page.goto('/admin/login?password=changed')],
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
    ['a form that is gone', 'GRD-AC41', async (page) => {
      await page.goto('/success');
      await page.evaluate(() => {
        document.body.innerHTML = '<form method="post" action="/f/gone"><input name="message" value="Hello"></form>';
        document.forms[0]!.submit();
      });
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
      await expect(page.getByText('not sent')).toBeVisible();
      expect(new URL(page.url()).pathname).toBe('/f/gone');
    }, 404],
    ['the address of a form, opened', 'GRD-D20', async (page) => {
      await page.goto('/f/gone');
      await expect(page.getByRole('heading', { level: 1, name: 'This address only takes forms' })).toBeVisible();
    }, 405],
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
  test.describe('in an app of its own', () => {
    test.use(inOwnApp);
    test('GRD-AC16: it can be read in both themes, with a notice, the password warning and numbers', async ({ page, ownApp }) => {
      await seed(ownApp); // Something is unread, and something is held.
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

    test('GRD-AC16: a user name of 60 letters is cut short, and "Log out" stays in reach', async ({ page, browser, ownApp }) => {
      const long = { username: randomBytes(30).toString('hex').replace(/\d/g, 'w'), password: 'a long password' };
      await signIn(page);
      const made = await page.request.post('/admin/users/new', { form: { ...long, confirm_password: long.password }, maxRedirects: 0 });
      expect(made.status()).toBe(302);
      const theirs = await browser.newContext({ baseURL: ownApp.url });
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
      await expect(p.getByTitle(long.username, { exact: true }).first(), 'the whole name is its title').toBeVisible();
      await menuButton(p).click({ timeout: 3_000 });
      await inReach('beside a narrow menu');
      const account = p.getByRole('complementary').getByRole('link', { name: long.username });
      await expect(account, 'the way to the account, in a narrow menu').toBeVisible();
      await expect(account).toHaveAttribute('title', long.username);
      await account.click();
      await p.waitForURL('**/admin/account');
      await p.goto('/admin/forms');
      await p.setViewportSize(phone);
      await openMenu(p);
      await inReach('on a phone');
      await cut('on a phone');
      await logOut.click();
      await p.waitForURL('**/admin/login');
      await theirs.close();
    });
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
      return { name, inMenu: !!el.closest('aside'), seen: el.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && width > 0 && right > 0 && left < innerWidth };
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

  test('GRD-AC16: on a phone the keyboard goes round inside the open menu, both ways', async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    for (const key of ['Tab', 'Shift+Tab']) {
      await openMenu(page);
      await expect(place(page, 'Home'), 'the menu has come in').toBeInViewport({ ratio: 1 });
      const stops: string[] = [];
      while (stops.length < 40 && (stops.length < 2 || stops.at(-1) !== stops[0])) {
        await page.keyboard.press(key);
        const at = await focused(page);
        expect(at.inMenu, `${key}: "${at.name}", after ${stops.join(', ') || 'none'}, is in the menu`).toBe(true);
        expect(at.seen, `${key}: "${at.name}" has the focus and can't be seen`).toBe(true);
        stops.push(at.name);
      }
      expect(stops.at(-1), `${key}: it comes round to where it began`).toBe(stops[0]);
      const names = stops.map((s) => s.replace(/ \d+$/, ''));
      expect(names, key).toEqual(expect.arrayContaining([...places.map(([name]) => name), 'Log out']));
      await page.keyboard.press('Escape');
      await expect(place(page, 'Backups')).not.toBeInViewport();
    }
  });

  test('GRD-AC16: on a phone Escape closes the menu and goes back to its button, in view, wherever the page was', async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    await page.goto('/admin');
    const button = menuButton(page);
    for (const scrolled of [false, true]) {
      await openMenu(page);
      if (scrolled) {
        await page.evaluate(() => scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' }));
        expect(await page.evaluate(() => scrollY), 'the page is long enough to scroll').toBeGreaterThan(200);
      }
      await page.keyboard.press('Escape');
      await expect(place(page, 'Backups')).not.toBeInViewport();
      await expect(button).toBeFocused();
      await expect(button, `scrolled down: ${scrolled}`).toBeInViewport({ ratio: 1 });
    }
  });

  const menuWidth = async (page: Page) => (await page.getByRole('navigation').first().boundingBox())!.width;

  for (const key of ['Enter', 'Space']) {
    test(`GRD-AC16: the menu button is a button, which ${key} works, and it says whether the menu is open`, async ({ page }) => {
      await page.setViewportSize(phone);
      await signIn(page);
      // In the header, since the open menu has a button of its own to close it.
      const button = page.getByRole('banner').getByRole('button', { name: /\bmenu\b/i });
      await expect(button, 'a button in the header').toBeVisible();
      await expect(button, 'on a phone, closed').toHaveAttribute('aria-expanded', 'false');
      await button.press(key);
      await expect(place(page, 'Backups')).toBeInViewport();
      await expect(button, 'on a phone, open').toHaveAttribute('aria-expanded', 'true');
      await page.keyboard.press('Escape');
      await expect(button, 'on a phone, closed again').toHaveAttribute('aria-expanded', 'false');

      await page.setViewportSize(wide);
      await page.goto('/admin/users');
      const whole = await menuWidth(page);
      await expect(button, 'on a wide screen, whole').toHaveAttribute('aria-expanded', 'true');
      await button.press(key);
      await expect.poll(() => menuWidth(page), 'the menu is narrow').toBeLessThan(whole / 2);
      await expect(button, 'on a wide screen, narrow').toHaveAttribute('aria-expanded', 'false');
      await page.goto('/admin/rules');
      await expect(button, 'narrow on the next page too').toHaveAttribute('aria-expanded', 'false');
      await button.press(key);
      await expect.poll(() => menuWidth(page), 'the menu is whole again').toBe(whole);
      await expect(button, 'on a wide screen, whole again').toHaveAttribute('aria-expanded', 'true');
    });
  }

  test.describe('JavaScript off, on a phone', () => {
    test.use({ javaScriptEnabled: false, viewport: phone });
    test('GRD-R13: the menu closes again', async ({ page }) => {
      await signIn(page);
      await openMenu(page);
      await page.getByRole('complementary').getByRole('link', { name: 'Close menu' }).click();
      await expect(place(page, 'Backups')).not.toBeInViewport();
    });
  });

  for (const [where, size] of [['on a phone', phone], ['on a wide screen', wide]] as const) {
    test(`GRD-AC16: ${where} a press anywhere on the search puts the cursor in it`, async ({ page }) => {
      await page.setViewportSize(size);
      await signIn(page);
      const search = page.getByRole('search');
      const field = search.getByRole('searchbox');
      const { width, height } = (await search.boundingBox())!;
      // Its two ends, its middle, and just inside its upper and lower edge.
      for (const [x, y] of [[8, height / 2], [width - 8, height / 2], [width / 2, height / 2], [width / 2, 2], [width / 2, height - 2]]) {
        await field.blur();
        await search.click({ position: { x, y } });
        await expect(field, `pressed at ${x}, ${y} of ${width} by ${height}`).toBeFocused();
      }
    });
  }

  test('GRD-AC16: on a phone the search, the name of the app and the account are high enough for a finger', async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    const height = async (what: Locator) => (await what.boundingBox())!.height;
    expect.soft(await height(page.getByRole('search')), 'the search').toBeGreaterThanOrEqual(44);
    await openMenu(page);
    const menu = page.getByRole('complementary');
    expect.soft(await height(menu.getByRole('link', { name: 'Formward' })), '"Formward"').toBeGreaterThanOrEqual(44);
    const account = await menu.locator('a[href="/admin/account"]').filter({ visible: true }).all();
    expect(account.length, 'ways to the account').toBeGreaterThan(0);
    for (const way of account) expect.soft(await height(way), 'the account').toBeGreaterThanOrEqual(44);
  });

  test.describe('GRD-AC16: on a phone, before the script has loaded', () => {
    /** Opens a page whose script does not arrive until it is let through. */
    const early = async (page: Page) => {
      await page.setViewportSize(phone);
      await signIn(page);
      let letThrough = () => {};
      const held = new Promise<void>((go) => (letThrough = go));
      await page.route('**/static/*.js*', async (route) => {
        await held;
        await route.continue();
      });
      await page.goto('/admin/rules', { waitUntil: 'commit' });
      const link = page.getByRole('banner').getByRole('link', { name: 'Menu' });
      await expect(link, 'the link, without the script').toBeVisible();
      return { link, button: page.getByRole('banner').getByRole('button', { name: 'Menu' }), letThrough };
    };

    test('the menu opened by its link is open for the script too, and Escape closes it', async ({ page }) => {
      const { link, button, letThrough } = await early(page);
      await link.click();
      await expect(place(page, 'Backups')).toBeInViewport();
      expect(new URL(page.url()).hash).toBe('#menu');
      letThrough();
      await expect(button, 'the button of the script').toBeVisible();
      await expect(button).toHaveAttribute('aria-expanded', 'true');
      await expect(place(page, 'Backups'), 'still open').toBeInViewport();
      await page.keyboard.press('Escape');
      await expect(place(page, 'Backups')).not.toBeInViewport();
      await expect(button).toHaveAttribute('aria-expanded', 'false');
      expect(new URL(page.url()).hash, 'the address no longer opens the menu').toBe('');
      await openMenu(page);
      await expect(button).toHaveAttribute('aria-expanded', 'true');
    });

    test('the focus on the link stays on the button that takes its place', async ({ page }) => {
      const { link, button, letThrough } = await early(page);
      await link.focus();
      letThrough();
      await expect(button, 'the button of the script').toBeVisible();
      await expect(button).toBeFocused();
    });
  });

  test('GRD-AC16: on a phone, coming back to a page the browser kept in memory shows the menu closed', async ({ page }) => {
    await page.setViewportSize(phone);
    await signIn(page);
    await openMenu(page);
    // What the browser says when "Back" shows a page as it was left, instead of loading it.
    await page.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })));
    await expect(place(page, 'Backups')).not.toBeInViewport();
    await openMenu(page); // And it opens on the first press.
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
