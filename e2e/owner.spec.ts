import type { Page } from '@playwright/test';
import { appThatAsks, calls, given } from './support/asks.ts';
import { brokenWords, desk, expectNoSidewaysScroll, narrow, phone, reasonOutOfSight, tablet, wide } from './support/expect.ts';
import { expect, passphrase, test, two, type Hosted } from './support/hosted.ts';
import { tables } from './support/look.ts';
import { button, field, heading, main, says } from './support/parts.ts';
import { allows, asksToBeLetIn, asksToRunIt, letsRunIt } from './support/question.ts';
import { tabInto, tabTo } from './support/read.ts';
import { asACard } from './support/state.ts';

// Whoever runs the hosted service lets an agent help with it, in a browser (T66 of phase 6; service.approve). What is
// granted, refused and kept is tested in hosted_owner_access_test.go.

const ben = 'ben@example.com';
const wrong = 'Pick at least one thing it may do.';
const may = (page: Page, right: string) => main(page).getByRole('checkbox', { name: new RegExp(`^${right}`) });
const rights = ['Look things up', 'Stop and start', 'Ask to delete'];

/** Lets an agent in, down to its token, and gives what its address answers it with then. */
async function letIn(page: Page, hosted: Hosted, client?: string) {
  const token = await letsRunIt({ page, hosted }, client);
  return async () => (await calls(hosted.url, token, 'tools/list', undefined, '/service')).status;
}

const disconnected = 'Agent disconnected. It has to be approved again to come back.';

test.use({ holds: two, hostedOptions: { env: { SERVICE_OWNER: ben } } });

test('LCH-AC9, service.approve: at three widths, light and dark, the page is as drawn, with nothing ticked too', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asksToRunIt({ page, hosted });
  await expect(page).toHaveTitle(/^Let an app in/);
  const looks = (state: string) =>
    asACard(page, state, async (size) => {
      const [allow, not] = [(await button(page, 'Allow').boundingBox())!, (await button(page, "Don't allow").boundingBox())!];
      if (size === desk) expect([allow.y, Math.round(allow.width)], 'both answers stand in one row, equally wide').toEqual([not.y, Math.round(not.width)]);
    });
  for (const [n, right] of rights.entries()) await expect(may(page, right), right).toBeChecked({ checked: n < 2 });
  await expect(page.locator('nav'), 'it stands alone, without the menu').toHaveCount(0);
  await looks('as it opens');

  for (const right of rights.slice(0, 2)) await may(page, right).uncheck();
  await allows(page);
  await expect(main(page).getByText(wrong)).toBeVisible();
  for (const right of rights) await expect(may(page, right), `${right}, after nothing was ticked`).not.toBeChecked();
  expect(new URL(page.url()).pathname, 'nobody is sent back').toBe('/service/oauth/authorize');
  await looks('nothing ticked');
});

test('LCH-AC9: by keyboard alone, and what is wrong is told with the ticks', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ben)).newPage();
  await asksToRunIt({ page, hosted });
  for (const right of rights.slice(0, 2)) {
    await tabInto(page, may(page, right));
    await page.keyboard.press('Space');
  }
  await tabInto(page, field(page, 'Your password'));
  await page.keyboard.type(passphrase);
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
  await tabInto(page, field(page, 'Your password'));
  await page.keyboard.type(passphrase);
  await tabTo(page, /^Allow$/);
  await page.keyboard.press('Enter');
  expect((await given(page)).get('code'), 'the agent gets a code').toBeTruthy();
});

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-AC9, LCH-R9: ${javaScriptEnabled ? 'with a script' : 'without a script'} an agent is let in, is on the account page, and is disconnected`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ben, { javaScriptEnabled })).newPage();
    const works = await letIn(page, hosted);
    expect(await works(), 'the agent is let in').toBe(200);

    await page.goto('/admin/account');
    await button(page, 'Disconnect Claude').click();
    if (javaScriptEnabled) await page.getByRole('dialog').getByRole('button', { name: /^Disconnect/ }).click();
    await expect(button(page, 'Disconnect Claude')).toHaveCount(0);
    await says(page, disconnected);
    expect(new URL(page.url()).pathname, 'the owner is on the account page again').toMatch(/\/admin\/account$/);
    expect(await works(), 'its access ended at once').toBe(404);
  });
}

for (const javaScriptEnabled of [true, false]) {
  const how = javaScriptEnabled ? 'with a script' : 'without a script';

  test(`LCH-AC9: ${how} no needs no password, and a wrong password leaves the ticks`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ben, { javaScriptEnabled })).newPage();
    await asksToRunIt({ page, hosted });
    await may(page, rights[0]!).uncheck();
    await field(page, 'Your password').fill('another');
    await button(page, 'Allow').click();
    await says(page, 'This is not your current password.');
    for (const [n, right] of rights.entries()) await expect(may(page, right), `${right}, as it was ticked`).toBeChecked({ checked: n === 1 });
    await expect(field(page, 'Your password'), 'what was typed is not in the page').toHaveValue('');
    await button(page, "Don't allow").click();
    expect((await given(page)).get('error')).toBe('access_denied');
  });
}

test.describe('beside the page of the customers’ apps', () => {
  test.use({ hostedOptions: { env: { SERVICE_OWNER: ben, MCP_ENABLED: 'true', MCP_OAUTH: 'true' } } });

  for (const how of ['with a script', 'without a script']) {
    // The reason was below the window, so the page looked as if nothing had happened.
    for (const size of [{ width: 320, height: 568 }, { width: 844, height: 390 }]) {
      test(`LCH-AC9, LCH-R17: ${how}, at ${size.width}x${size.height}, on both pages of approving and where a token is made the reason is seen, above the ticks, on one line with its sign`, async ({ browserOf, hosted }) => {
        const above = async (page: Page, name: RegExp) => {
          expect.soft(await reasonOutOfSight(page), 'the reason is in the window').toEqual([]);
          const room = await main(page).getByRole('checkbox', { name }).evaluate((tick, words) => {
            const reason = [...document.querySelectorAll('main *')].filter((el) => el.textContent!.trim() === words).at(-1)!;
            return tick.getBoundingClientRect().top - reason.getBoundingClientRect().bottom; // at once, as the page may still be moving
          }, wrong);
          expect.soft(room, 'px between the reason and the first tick below it').toBeGreaterThanOrEqual(0);
          // The sign had a line of its own where the reason is the first of its group.
          const [sign, word] = await main(page).locator('.field-error', { hasText: wrong }).evaluate((reason) => {
            const text = [...reason.childNodes].find((one) => one.nodeType === Node.TEXT_NODE && one.textContent!.trim())!;
            const first = document.createRange();
            const from = text.textContent!.search(/\S/);
            first.setStart(text, from);
            first.setEnd(text, from + 4); // "Pick"
            return [reason.querySelector('svg')!, first].map((one) => { const { left, right, top, bottom, height } = one.getBoundingClientRect(); return { left, right, height, middle: (top + bottom) / 2 }; });
          });
          expect(sign!.height, 'the sign is drawn').toBeGreaterThan(0);
          expect.soft(Math.abs(sign!.middle - word!.middle), 'px between the middle of the sign and that of the first word').toBeLessThan(word!.height / 2);
          expect.soft(word!.left, 'the first word stands after the sign').toBeGreaterThanOrEqual(sign!.right);
        };
        await test.step('the customers\u2019 page', async () => {
          const page = await (await browserOf('ada@example.com', { javaScriptEnabled: how === 'with a script' })).newPage();
          await page.setViewportSize(size);
          await asksToBeLetIn({ page, hosted }, 'Reader', '');
          await may(page, 'Read ').uncheck();
          await button(page, 'Allow').click();
          await says(page, wrong);
          await above(page, /^Read /);
        });
        await test.step('where a token is made', async () => {
          const page = await (await browserOf('ada@example.com', { javaScriptEnabled: how === 'with a script' })).newPage();
          await page.setViewportSize(size);
          await page.goto(hosted.at('Acme', '/admin/tokens/new'));
          await field(page, 'Name').fill('Script');
          for (const one of await main(page).locator('[name="scopes"]:checked').all()) await one.uncheck();
          await main(page).locator('form[action$="/admin/tokens"] button[type="submit"]').click();
          await says(page, wrong);
          await above(page, /^Read /);
        });
        await test.step('the owner\u2019s page', async () => {
          const page = await (await browserOf(ben, { javaScriptEnabled: how === 'with a script' })).newPage();
          await page.setViewportSize(size);
          await asksToRunIt({ page, hosted });
          for (const right of rights.slice(0, 2)) await may(page, right).uncheck();
          await allows(page);
          await says(page, wrong);
          await above(page, /^Look things up/);
        });
      });
    }
  }
});

/** The list stands in a card of 520 px, where a table has no room for a name: its rows are stacked at every width. */
async function isStacked(page: Page) {
  await expect(button(page, /^Disconnect /)).toHaveCount(2);
  for (const size of [desk, wide, tablet, phone, narrow]) {
    await page.setViewportSize(size);
    expect.soft(await tables(page, 'main'), `${size.width} px, still a table`).toEqual([]);
    expect.soft(await brokenWords(main(page)), `${size.width} px, a word broken inside`).toEqual([]);
    await expectNoSidewaysScroll(page);
  }
}
const longNames = ['Claude for the evenings', 'Administrationsassistent'];

test('LCH-AC9: in a suspended organization the agents on the account page are stacked at every width', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(403);
  const page = await (await browserOf(ben)).newPage();
  for (const name of longNames) await letIn(page, hosted, name);
  hosted.suspends('Boxworks');
  await page.goto(hosted.at('Boxworks', '/admin/account'));
  await isStacked(page);
});

test.describe('whoever runs the service is in no organization', () => {
  const jon = 'jon@example.com';
  test.use({ hostedOptions: { env: { SERVICE_OWNER: jon } } });

  test('LCH-AC9: "Name your organization" asks before it disconnects an agent, and says so after', async ({ browserOf, hosted }) => {
    const page = await (await browserOf(jon)).newPage();
    const works = await letIn(page, hosted);
    await page.goto('/admin');
    await heading(page, 'Name your organization');
    const box = page.getByRole('dialog');
    await button(page, 'Disconnect Claude').click();
    await expect(box, 'it is asked first').toContainText('It stops working at once, and has to be approved again to come back.');
    await box.getByRole('button', { name: 'Cancel' }).click();
    await expect(box).toHaveCount(0);
    await expect(button(page, 'Disconnect Claude')).toHaveCount(1);
    expect(await works(), 'asked about and kept').toBe(200);
    await button(page, 'Disconnect Claude').click();
    await box.getByRole('button', { name: /^Disconnect/ }).click();
    await expect(button(page, 'Disconnect Claude')).toHaveCount(0);
    await says(page, disconnected);
    expect(await works(), 'its access ended at once').toBe(404);
  });

  test('LCH-AC9: on "Name your organization" the agents are stacked at every width', async ({ browserOf, hosted }) => {
    const page = await (await browserOf(jon)).newPage();
    for (const name of longNames) await letIn(page, hosted, name);
    await page.goto('/admin');
    await isStacked(page);
  });
});

test('LCH-R9: to anybody else the page of approving is not there', async ({ browserOf, hosted, allowStatus }) => {
  allowStatus(404);
  const { path } = await appThatAsks(hosted.url, 'Claude', { at: '/service' });
  const page = await (await browserOf('mia@example.com')).newPage(); // in Ben's organization, as an admin
  const answer = await page.goto(path);
  expect(answer!.status()).toBe(404);
  await expect(main(page)).not.toContainText(/Claude|run the service/);
});
