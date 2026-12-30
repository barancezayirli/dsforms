import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { main } from './support/parts.ts';
import { tabTo } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { downloaded, skill, skills } from './support/skills.ts';
import { expect, test } from './support/test.ts';

// The skills for an agent (T55 of phase 5; settings.skills): what only a browser shows. What the page says to whom is in
// skills_page_test.go, how it looks in look.spec.ts and every-page.spec.ts by the states in support/pages.ts, and that it
// works without a script in no-script.spec.ts.

type Title = keyof typeof skills;
const titles = Object.keys(skills) as Title[];
/** The skill as it stands in the repository: the program that is tested runs in a folder without it. */
const written = (title: Title) => readFileSync(new URL(`../skills/${skills[title]}`, import.meta.url), 'utf8');
const copied = (page: Page) => page.evaluate(() => navigator.clipboard.readText());

/** The page of the skills, on a new install. */
async function opens(page: Page): Promise<void> {
  await signIn(page);
  await page.goto('/admin/skills');
  await expect(main(page).getByRole('heading', { name: 'Agent skills' })).toBeVisible();
}

test('TAG-AC12: what is copied, what is downloaded and what is written are one text, for each skill', async ({ page, context, app }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: app.url });
  await opens(page);
  for (const title of titles) {
    const card = skill(page, title);
    await page.evaluate(() => navigator.clipboard.writeText(''));
    await card.getByRole('button', { name: 'Copy for Claude', exact: true }).click();
    await expect(card.getByRole('button', { name: 'Copied', exact: true }), title).toBeVisible();
    await expect.poll(() => copied(page), `${title}: what was copied`).not.toBe('');
    expect(await copied(page), title).toBe(written(title)); // to the last byte
    expect(await downloaded(card, skills[title]), title).toBe(written(title));
  }
});

const cantCopy = "Can't copy here. Use Download.";

test('TAG-AC12: on plain http, where a browser lets no page copy, the button says to use Download, and that gives the skill', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { value: undefined })); // as it is there
  await page.setViewportSize(phone);
  await opens(page);
  const card = skill(page, 'Sort by intent');
  await card.getByRole('button', { name: 'Copy for Claude', exact: true }).click();
  await expect(card.getByRole('button', { name: cantCopy, exact: true })).toBeVisible();
  await expectNoSidewaysScroll(page);
  expect(await downloaded(card, 'sort-by-intent.md')).toBe(written('Sort by intent'));
  await expect(card.getByRole('button', { name: 'Copy for Claude', exact: true }), 'and then what it said before').toBeVisible();
});

test('TAG-AC12: whoever was signed out meanwhile copies no other page in place of the skill', async ({ page, context, app, allowTrouble }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: app.url });
  await opens(page);
  await page.evaluate(() => navigator.clipboard.writeText('as before'));
  await context.clearCookies();
  allowTrouble(/build-a-form\.md failed to load/); // where the script lets nothing lead it on
  const card = skill(page, 'Build a form');
  await card.getByRole('button', { name: 'Copy for Claude', exact: true }).click();
  await expect(card.getByRole('button', { name: cantCopy, exact: true })).toBeVisible();
  expect(await copied(page)).toBe('as before');
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });
  test('TAG-AC12: no button is shown that would do nothing, and Download gives each skill', async ({ page }) => {
    await opens(page);
    await expect(main(page).getByRole('button')).toHaveCount(0);
    for (const title of titles) expect(await downloaded(skill(page, title), skills[title]), title).toBe(written(title));
  });
});

test('TAG-AC12: by keyboard alone a skill is copied, and taken as a file', async ({ page, context, app }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: app.url });
  await opens(page);
  for (const title of titles) for (const one of [skill(page, title).getByRole('button'), skill(page, title).getByRole('link')]) await expect(one).toHaveAccessibleDescription(title);
  await page.evaluate(() => navigator.clipboard.writeText(''));
  await tabTo(page, /^Copy for Claude$/);
  await page.keyboard.press('Enter');
  await expect.poll(() => copied(page)).toBe(written('Spam that learns'));
  await tabTo(page, /^Download$/);
  const [file] = await Promise.all([page.waitForEvent('download'), page.keyboard.press('Enter')]);
  expect(file.suggestedFilename()).toBe('spam-that-learns.md');
});

test('settings.skills.on: the three stand beside each other with their buttons in one line, and on a phone under each other', async ({ page }) => {
  await opens(page);
  const boxes = async (of: (title: Title) => ReturnType<typeof skill>) => Promise.all(titles.map(async (title) => (await of(title).boundingBox())!));
  await page.setViewportSize(wide);
  const [cards, buttons] = [await boxes((title) => skill(page, title)), await boxes((title) => skill(page, title).getByRole('button', { name: 'Copy for Claude' }))];
  expect(new Set(cards.map((one) => Math.round(one.y))).size, `the cards stand at ${JSON.stringify(cards)}`).toBe(1);
  expect(cards[1]!.x >= cards[0]!.x + cards[0]!.width && cards[2]!.x >= cards[1]!.x + cards[1]!.width, 'one right of the other').toBe(true);
  expect(new Set(buttons.map((one) => Math.round(one.y))).size, `the buttons stand at ${JSON.stringify(buttons)}`).toBe(1);
  await page.setViewportSize(phone);
  const under = await boxes((title) => skill(page, title));
  expect(under[1]!.y >= under[0]!.y + under[0]!.height && under[2]!.y >= under[1]!.y + under[1]!.height, `the cards stand at ${JSON.stringify(under)}`).toBe(true);
});
