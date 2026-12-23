import type { Page } from '@playwright/test';
import { appThatAsks } from './support/asks.ts';
import { expect, test, two } from './support/hosted.ts';
import { main } from './support/parts.ts';
import { tabTo } from './support/read.ts';
import { looksRight } from './support/state.ts';

// Letting an app into one organization, in a browser (T11 of phase 2; settings.approve.org and settings.tokens.plan). What is
// granted, refused and kept is tested in hosted_approve_test.go and the files beside it.

const mia = 'mia@example.com';
const onlyThisOne = "It can't see your other organizations.";
const choice = (page: Page) => main(page).getByLabel('Organization', { exact: true });
const chosen = (page: Page) => choice(page).locator('option:checked');
const may = (page: Page, right: string) => main(page).getByRole('checkbox', { name: new RegExp(`^${right}\\b`, 'i') });
const allow = (page: Page) => main(page).getByRole('button', { name: 'Allow', exact: true });

/** Opens the question of an app that has just registered. It sends the person back to an address that is there. */
async function asked(page: Page, url: string, client = 'Assistant') {
  const app = await appThatAsks(url, client, { redirect: `${url}/success`, scope: 'read write delete' });
  await page.goto(app.path);
  await expect(main(page).getByRole('heading', { level: 1 })).toContainText(client);
  return app;
}

/** What the app gets with the browser that is sent back to it. */
async function given(page: Page): Promise<URLSearchParams> {
  await page.waitForURL('**/success?*');
  return new URL(page.url()).searchParams;
}

test.use({ hostedOptions: { env: { MCP_ENABLED: 'true', MCP_OAUTH: 'true' } } });

test('ORG-AC15, settings.approve.org: the organization stands above the rights, and another one shows its own forms', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Boxworks')); // used last
  const { path } = await asked(page, hosted.url);
  await expect(choice(page).locator('option')).toHaveText(['Acme', 'Boxworks']);
  await expect(chosen(page)).toHaveText('Boxworks');
  await expect(main(page)).toContainText(onlyThisOne);
  await expect(main(page)).toContainText('Boxworks quotes');
  await expect(main(page)).not.toContainText('Acme quotes');
  const [above, below] = [await choice(page).boundingBox(), await may(page, 'Read').boundingBox()];
  expect(above!.y, 'the choice is above the rights').toBeLessThan(below!.y);
  await looksRight(page, 'settings.approve.org', { atLeast: 2 });

  // With JavaScript nothing has to be pressed.
  await choice(page).selectOption({ label: 'Acme' });
  await expect(main(page)).toContainText('Acme quotes');
  await expect(main(page)).not.toContainText('Boxworks quotes');
  await expect(chosen(page)).toHaveText('Acme');
  await allow(page).click();
  const back = await given(page);
  expect(back.get('code'), 'the app gets a code').toBeTruthy();
  expect(back.get('state')).toBe(new URLSearchParams(path.split('?')[1]).get('state'));
  await page.goto(hosted.at('Acme', '/admin/tokens'));
  await expect(main(page), 'the code is not fetched yet').not.toContainText('Assistant');
});

test('ORG-AC15: without JavaScript a button shows the forms of the one that is chosen', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(mia, { javaScriptEnabled: false })).newPage();
  await page.goto(hosted.at('Boxworks'));
  await asked(page, hosted.url);
  await choice(page).selectOption({ label: 'Acme' });
  await expect(main(page)).toContainText('Boxworks quotes');
  await main(page).getByRole('button', { name: 'Show its forms' }).click();
  await expect(chosen(page)).toHaveText('Acme');
  await expect(main(page)).toContainText('Acme quotes');
  await expect(main(page)).not.toContainText('Boxworks quotes');
  await allow(page).click();
  expect((await given(page)).get('code')).toBeTruthy();
});

test('ORG-AC15: by keyboard alone an app is let into the other organization', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(mia)).newPage();
  await page.goto(hosted.at('Boxworks'));
  await asked(page, hosted.url);
  await choice(page).focus();
  await page.keyboard.press('a'); // as a list is chosen from by its first letter
  await expect(main(page)).toContainText('Acme quotes');
  await tabTo(page, /^Allow$/);
  await page.keyboard.press('Enter');
  expect((await given(page)).get('code')).toBeTruthy();
});

test('ORG-AC15: somebody in one organization is told which, and a member is offered no deleting', async ({ browserOf, hosted }) => {
  const ada = await (await browserOf('ada@example.com')).newPage();
  await asked(ada, hosted.url);
  await expect(choice(ada).locator('option')).toHaveText(['Acme']);
  await expect(may(ada, 'Delete')).toHaveCount(1);
  await looksRight(ada, 'one organization');
  hosted.becomes(mia, 'Acme', 'member');
  const member = await (await browserOf(mia)).newPage();
  await member.goto(hosted.at('Acme'));
  await asked(member, hosted.url);
  await expect(chosen(member)).toHaveText('Acme');
  await expect(may(member, 'Read')).toBeChecked();
  await expect(may(member, 'Write')).toHaveCount(1);
  await expect(may(member, 'Delete')).toHaveCount(0);
});

test.describe('with long names', () => {
  const long = `Aachen ${'Verpackungsmaschinenbau'.repeat(3)}`;
  test.use({ holds: { organizations: [long, 'مكتب الشحن'].map((name, n) => ({ name, members: [{ email: mia, role: 'owner' as const }], forms: [{ id: `long-${n}`, name: `${'Rahmenangebot'.repeat(6)} ${n}` }] })) } });

  test('ORG-AC15: they fit a phone, whatever they are written in', async ({ browserOf, hosted }) => {
    const page = await (await browserOf(mia)).newPage();
    await page.goto(hosted.at(long));
    await asked(page, hosted.url, 'Assistentin'.repeat(8));
    await expect(chosen(page)).toHaveText(long);
    await looksRight(page, 'long names');
  });
});

test.describe('with a plan that has no agents', () => {
  test.use({ holds: { ...two, limits: { agents: false } } });

  test('ORG-AC26, settings.tokens.plan: the page says so and whom to ask', async ({ browserOf, hosted }) => {
    const page = await (await browserOf(mia)).newPage();
    await page.goto(hosted.at('Acme', '/admin/tokens'));
    await expect(main(page)).toContainText('Agents are not in your plan');
    await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', /^mailto:hello@forms\.example/);
    await expect(page.getByRole('link', { name: 'New token' })).toHaveCount(0);
    await looksRight(page, 'settings.tokens.plan');
  });

  test('ORG-AC26: no app can be allowed, and the page says why', async ({ browserOf, hosted }) => {
    const page = await (await browserOf(mia)).newPage();
    await page.goto(hosted.at('Acme'));
    await asked(page, hosted.url);
    await expect(chosen(page)).toHaveText('Acme');
    await expect(main(page)).toContainText('Agents are not in your plan');
    await expect(allow(page)).toHaveCount(0);
    await expect(main(page).getByRole('checkbox')).toHaveCount(0);
    await expect(main(page).getByRole('button', { name: "Don't allow", exact: true })).toBeVisible();
    await looksRight(page, 'approving without agents in the plan');
  });
});
