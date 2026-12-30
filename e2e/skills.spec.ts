import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { phone, wide } from './support/expect.ts';
import { main } from './support/parts.ts';
import { focused, tabTo } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { downloaded, skill, skills, textOf } from './support/skills.ts';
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
    // The end of the last line is all that a copy may leave out.
    expect((await copied(page)).trimEnd(), title).toBe(written(title).trimEnd());
    expect(await downloaded(card, skills[title]), title).toBe(written(title));
  }
});

test('TAG-AC12: on plain http, where a browser lets no page copy, the text is opened and selected, and the button says what to press', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { value: undefined })); // as it is there
  await opens(page);
  const card = skill(page, 'Sort by intent');
  await expect(textOf(card), 'closed until somebody wants it').toBeHidden();
  await card.getByRole('button', { name: 'Copy for Claude', exact: true }).click();
  await expect(card.getByRole('button', { name: /^Press (Ctrl\+C|⌘C)$/ })).toBeVisible();
  await expect(textOf(card), 'what is selected can be seen').toBeVisible();
  expect((await page.evaluate(() => String(getSelection()))).trimEnd()).toBe(written('Sort by intent').trimEnd());
  await expect(textOf(skill(page, 'Build a form')), 'the others stay closed').toBeHidden();
});

test('TAG-AC12: by keyboard alone a skill is copied, taken as a file and read', async ({ page, context, app }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: app.url });
  await opens(page);
  await page.evaluate(() => navigator.clipboard.writeText(''));
  await tabTo(page, /^Copy for Claude$/);
  await page.keyboard.press('Enter');
  await expect.poll(async () => (await copied(page)).trimEnd()).toBe(written('Spam that learns').trimEnd());
  await tabTo(page, /^Download$/);
  const [file] = await Promise.all([page.waitForEvent('download'), page.keyboard.press('Enter')]);
  expect(file.suggestedFilename()).toBe('spam-that-learns.md');
  await tabTo(page, /^Read it$/);
  await page.keyboard.press('Enter');
  await expect(textOf(skill(page, 'Spam that learns'))).toBeVisible();
  expect((await focused(page)).name, 'the focus stays where it was').toMatch(/^Read it$/);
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
