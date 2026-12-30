import type { Page } from '@playwright/test';
import { appThatAsks } from './support/asks.ts';
import { desk, expectAccessible, expectNoSidewaysScroll, narrow, phone } from './support/expect.ts';
import { expect, test, two } from './support/hosted.ts';
import { button, heading, main } from './support/parts.ts';
import { tabInto, tabTo, themeOf } from './support/read.ts';

// Whoever runs the hosted service lets an agent help with it, in a browser (T66 of phase 6; service.approve). What is
// granted, refused and kept is tested in hosted_owner_access_test.go.

const ben = 'ben@example.com';
const wrong = 'Pick at least one thing it may do.';
const may = (page: Page, right: string) => main(page).getByRole('checkbox', { name: new RegExp(`^${right}`) });
const rights = ['Look things up', 'Stop and start', 'Ask to delete'];

/** Opens the question of an agent that has just registered. It sends the person back to an address that is there. */
async function asked(page: Page, url: string, client = 'Claude') {
  const app = await appThatAsks(url, client, { redirect: `${url}/success`, at: '/service' });
  await page.goto(app.path);
  await heading(page, `Let ${client} run the service?`);
  return app;
}

/** What the agent gets with the browser that is sent back to it. */
async function given(page: Page): Promise<URLSearchParams> {
  await page.waitForURL('**/success?*');
  return new URL(page.url()).searchParams;
}

test.use({ holds: two, hostedOptions: { env: { SERVICE_OWNER: ben } } });

test('LCH-AC9, service.approve: at three widths, light and dark, the page is as drawn, with nothing ticked too', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asked(page, hosted.url);
  await expect(page).toHaveTitle(/^Let an app in/);
  const looks = async (state: string) => {
    for (const size of [narrow, phone, desk]) {
      await page.setViewportSize(size);
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await test.step(`${state}, ${size.width} px, ${colorScheme}`, async () => {
          expect(await themeOf(page)).toBe(colorScheme);
          await expectNoSidewaysScroll(page);
          await expectAccessible(page);
          const card = (await page.locator('.bare .card').boundingBox())!;
          expect(card.width, 'the card is drawn 520 px wide').toBeLessThanOrEqual(520);
          expect(card.width, 'on a phone the card has the room there is').toBeGreaterThanOrEqual(Math.min(520, size.width - 48));
          expect(Math.abs(card.x + card.width / 2 - size.width / 2), 'the card is in the middle').toBeLessThanOrEqual(1);
          const [allow, not] = [(await button(page, 'Allow').boundingBox())!, (await button(page, "Don't allow").boundingBox())!];
          if (size === desk) expect([allow.y, Math.round(allow.width)], 'both answers stand in one row, equally wide').toEqual([not.y, Math.round(not.width)]);
        });
      }
    }
  };
  for (const [n, right] of rights.entries()) await expect(may(page, right), right).toBeChecked({ checked: n < 2 });
  await expect(page.locator('nav'), 'it stands alone, without the menu').toHaveCount(0);
  await looks('as it opens');

  for (const right of rights.slice(0, 2)) await may(page, right).uncheck();
  await button(page, 'Allow').click();
  await expect(main(page).getByText(wrong)).toBeVisible();
  for (const right of rights) await expect(may(page, right), `${right}, after nothing was ticked`).not.toBeChecked();
  expect(new URL(page.url()).pathname, 'nobody is sent back').toBe('/service/oauth/authorize');
  await looks('nothing ticked');
});

test('LCH-AC9: by keyboard alone, and what is wrong is told with the ticks', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asked(page, hosted.url);
  for (const right of rights.slice(0, 2)) {
    await tabInto(page, may(page, right));
    await page.keyboard.press('Space');
  }
  await tabTo(page, /^Allow$/);
  await page.keyboard.press('Enter');
  await expect(main(page).getByText(wrong)).toBeVisible();
  const told = await may(page, rights[0]!).evaluate((tick) => {
    const ids = [tick, tick.closest('fieldset, [role=group]')].flatMap((el) => (el?.getAttribute('aria-describedby') ?? '').split(/\s+/)).filter(Boolean);
    return ids.map((id) => document.getElementById(id)?.textContent ?? `nothing is called ${id}`).join(' ');
  });
  expect(told, 'whoever hears the page is told at the ticks').toContain(wrong);
  await tabInto(page, may(page, rights[0]!));
  await page.keyboard.press('Space');
  await tabTo(page, /^Allow$/);
  await page.keyboard.press('Enter');
  expect((await given(page)).get('code'), 'the agent gets a code').toBeTruthy();
});

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-AC9, LCH-R9: ${javaScriptEnabled ? 'with a script' : 'without a script'} an agent is let in, is on the account page, and is disconnected`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ben, { javaScriptEnabled })).newPage();
    const { path, verifier } = await asked(page, hosted.url);
    await button(page, 'Allow').click();
    const asks = new URLSearchParams(path.split('?')[1]);
    const back = await given(page);
    expect(back.get('state')).toBe(asks.get('state'));
    const got = await fetch(`${hosted.url}/service/oauth/token`, { method: 'POST', body: new URLSearchParams({
      grant_type: 'authorization_code', code: back.get('code')!, client_id: asks.get('client_id')!, redirect_uri: asks.get('redirect_uri')!, code_verifier: verifier }) });
    expect(got.status, 'the code is worth a token').toBe(200);
    const { access_token: token } = (await got.json()) as { access_token: string };
    const works = async () => (await fetch(`${hosted.url}/service/mcp`, { method: 'POST',
      headers: { authorization: `Bearer ${token}`, 'content-type': 'application/json', accept: 'application/json, text/event-stream' },
      body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/list' }) })).status;
    expect(await works(), 'the agent is let in').toBe(200);

    await page.goto('/admin/account');
    await button(page, 'Disconnect Claude').click();
    if (javaScriptEnabled) await page.getByRole('dialog').getByRole('button', { name: /^Disconnect/ }).click();
    await expect(button(page, 'Disconnect Claude')).toHaveCount(0);
    expect(new URL(page.url()).pathname, 'the owner is on the account page again').toMatch(/\/admin\/account$/);
    expect(await works(), 'its access ended at once').toBe(404);
  });
}

test('LCH-R9: to anybody else the page of approving is not there', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(404);
  const { path } = await appThatAsks(hosted.url, 'Claude', { at: '/service' });
  const page = await (await browserOf('mia@example.com')).newPage(); // in Ben's organization, as an admin
  const answer = await page.goto(path);
  expect(answer!.status()).toBe(404);
  await expect(main(page)).not.toContainText(/Claude|run the service/);
});
