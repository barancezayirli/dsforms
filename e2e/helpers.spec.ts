import { expectAccessible, expectNoSidewaysScroll } from './support/expect.ts';
import { noApp } from './support/harness.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What the other specs lean on (T2, Produces). They are switched on for every page in T16.

test.describe('signIn', () => {
  test('T2-AC1: signs in, and pages that need it open', async ({ page }) => {
    await signIn(page);
    await page.goto('/admin/account');
    expect(new URL(page.url()).pathname).toBe('/admin/account');
  });

  test('T2-AC1: signs in as the person it is given', async ({ page, seeded }) => {
    await signIn(page, seeded.user);
    await page.goto('/admin/account');
    expect(await page.content()).toContain(seeded.user.username);
  });

  test('T2-AC1: a refused sign-in is an error, never a test that goes on signed out', async ({ page }) => {
    await expect(signIn(page, { username: 'nobody-here', password: 'wrong' })).rejects.toThrow(/nobody-here/);
  });
});

test.describe('seed', () => {
  test.use(inOwnApp);
  test('T2-AC1: seed can be called again, and makes a second set beside the first', async ({ page, ownApp }) => {
    const one = await seed(ownApp);
    const two = await seed(ownApp);
    expect(two.form.id).not.toBe(one.form.id);
    await signIn(page);
    await page.goto('/admin/forms');
    const html = await page.content();
    for (const form of [one.form, one.emptyForm, two.form, two.emptyForm]) expect(html).toContain(form.id);
  });
});

test.describe('expectNoSidewaysScroll', () => {
  const wide = (width: number) =>
    `<!doctype html><title>t</title><body style="margin:0"><div id="banner" style="width:${width}px;height:10px"></div>`;
  test.use({ baseURL: noApp, viewport: { width: 390, height: 800 } });

  test('T2-AC1: a page exactly as wide as the window passes', async ({ page }) => {
    await page.setContent(wide(390));
    await expectNoSidewaysScroll(page);
  });

  test('T2-AC1: one pixel wider fails, and says how wide and what sticks out', async ({ page }) => {
    await page.setContent(wide(391));
    await expect(expectNoSidewaysScroll(page)).rejects.toThrow(/391[^]*390|390[^]*391/);
    await expect(expectNoSidewaysScroll(page)).rejects.toThrow(/banner/);
  });

  test('T2-AC1: a wide table that scrolls inside its own box passes', async ({ page }) => {
    await page.setContent(
      '<!doctype html><title>t</title><body style="margin:0"><div style="overflow-x:auto"><div style="width:900px">x</div></div>',
    );
    await expectNoSidewaysScroll(page);
  });
});

test.describe('expectAccessible', () => {
  const doc = (body: string) =>
    `<!doctype html><html lang="en"><head><title>t</title></head><body style="background:#fff;color:#111"><main><h1>Forms</h1>${body}</main></body></html>`;
  test.use({ baseURL: noApp });

  test('T2-AC1: a page with nothing wrong passes', async ({ page }) => {
    await page.setContent(doc('<label>Name <input></label>'));
    await expectAccessible(page);
  });

  for (const [what, body, rule] of [
    ['a field with no label', '<input id="lonely">', /label[^]*lonely|lonely[^]*label/],
    ['words too pale to read', '<p id="pale" style="color:#ddd">Hello</p>', /color-contrast[^]*pale|pale[^]*color-contrast/],
  ] as const) {
    test(`T2-AC1: ${what} fails, and names the rule and the element`, async ({ page }) => {
      await page.setContent(doc(body));
      await expect(expectAccessible(page)).rejects.toThrow(rule);
    });
  }
});
