import type { Page } from '@playwright/test';
import { newForm, tag, write } from './support/made.ts';
import { afterOneMore } from './support/open.ts';
import { drawer, main, rowOf, rows, senders } from './support/parts.ts';
import { focused, readPage, tabTo } from './support/read.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The tags on messages (T51): what only a browser shows. What the pages say is in message_tags_test.go and
// inbox_tags_test.go, how they look in look.spec.ts by the states in support/pages.ts, and that they work without a script
// in no-script.spec.ts.

test.use(inOwnApp);

/** The line over the list, as somebody reads it: each tag with its number. */
const line = (page: Page) => main(page).getByRole('navigation', { name: 'Filter by tag' }).getByRole('link');

/** A new form with a message of each of these people, whose list is open: its address, and the message of each. */
async function inbox(page: Page, people: string[]): Promise<{ path: string; ids: Record<string, string> }> {
  await signIn(page);
  const form = await newForm(page, { name: 'Contact' });
  await write(page, form, people.map((name) => ({ name, message: `A question from ${name}` })));
  const path = `/admin/forms/${form}`;
  await page.goto(path);
  const ids: Record<string, string> = {};
  for (const name of people) ids[name] = /\/submissions\/([^/?]+)/.exec((await rowOf(page, name).getByRole('link', { name }).getAttribute('href'))!)![1]!;
  return { path, ids };
}

/** Marks the page that is loaded now, and says whether it is still that one: nothing was loaded anew. */
const staysLoaded = async (page: Page) => {
  await page.evaluate(() => { document.documentElement.dataset.loaded = 'before'; });
  return () => page.evaluate(() => document.documentElement.dataset.loaded === 'before');
};

/** What the list says is what it says when it is loaded again. */
const isUpToDate = async (page: Page) => {
  const now = (await readPage(page)).text;
  await page.reload();
  expect(now, 'the same as when it is loaded again').toBe((await readPage(page)).text);
};

test('TAG-AC1, TAG-AC2: a tag is put on and taken off with the keyboard, in the panel, and the list behind it has it at once', async ({ page }) => {
  const { path } = await inbox(page, ['Ada', 'Kenji']);
  const ticked = rowOf(page, 'Kenji').getByRole('checkbox');
  await rowOf(page, 'Kenji').locator('label').click();
  await expect(ticked).toBeChecked();
  const same = await staysLoaded(page);
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).focus();
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByText('A question from Ada')).toBeVisible();
  await tabTo(page, /^New tag$/);
  await page.keyboard.type('Sales lead');
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: 'Remove tag Sales lead', exact: true })).toBeVisible();
  await expect.poll(async () => (await focused(page)).name, 'the next one can be typed').toMatch(/^New tag$/);
  await page.keyboard.type('big order');
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(2);
  await expect(line(page), 'the line behind the panel').toHaveText([/^\s*All\s*2\s*$/, /^\s*big order\s*1\s*$/, /^\s*Sales lead\s*1\s*$/]);
  await expect(rowOf(page, 'Ada'), 'its row').toContainText('Sales lead');

  await tabTo(page, /^Remove tag big order$/);
  await page.keyboard.press('Enter');
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(1);
  await expect.poll(() => focused(page), 'the focus stays there and can be seen').toMatchObject({ where: 'the panel', shown: true });
  await expect(line(page)).toHaveText([/^\s*All\s*2\s*$/, /^\s*Sales lead\s*1\s*$/]);

  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await page.waitForURL((url) => url.pathname === path);
  expect(await same(), 'nothing was loaded anew').toBe(true);
  await expect(ticked, 'what was picked stays so').toBeChecked();
  await rowOf(page, 'Kenji').locator('label').click();
  await isUpToDate(page);
});

test('TAG-AC2: the last message of a tag is untagged in its filter, and the list says that nothing has it', async ({ page }) => {
  const { path, ids } = await inbox(page, ['Ada', 'Kenji', 'Omar']);
  await tag(page, ids['Ada']!, 'big order', 'urgent');
  await tag(page, ids['Kenji']!, 'big order');
  await page.goto(`${path}?tag=big+order`);
  expect((await senders(page)).sort()).toEqual(['Ada', 'Kenji']);
  const same = await staysLoaded(page);
  const untags = async (who: string) => {
    await rowOf(page, who).getByRole('link', { name: who }).click();
    await drawer(page).getByRole('button', { name: 'Remove tag big order', exact: true }).click();
    await expect(drawer(page).getByRole('button', { name: 'Remove tag big order', exact: true })).toHaveCount(0);
  };
  await untags('Kenji');
  await expect(line(page)).toHaveText([/^\s*All\s*3\s*$/, /^\s*big order\s*1\s*$/, /^\s*urgent\s*1\s*$/]);
  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await expect(rows(page), 'one is left').toHaveCount(1);

  await untags('Ada');
  await page.keyboard.press('Escape');
  await expect(drawer(page).getByRole('dialog')).toHaveCount(0);
  await expect(main(page).getByRole('heading', { name: /^Nothing has the tag/ })).toContainText('big order');
  await expect(rows(page)).toHaveCount(0);
  await expect(line(page)).toHaveText([/^\s*All\s*3\s*$/, /^\s*urgent\s*1\s*$/]);
  expect(await same(), 'nothing was loaded anew').toBe(true);
  expect(new URL(page.url()).search, 'it is the filter still').toBe('?tag=big+order');
  await main(page).getByRole('link', { name: 'See all messages' }).click();
  await expect(rows(page)).toHaveCount(3);
});

test('TAG-R1: a tag that is refused in the panel says why there, and the message stays open', async ({ page }) => {
  await inbox(page, ['Ada']);
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).click();
  await drawer(page).getByLabel('New tag', { exact: true }).fill('https://shop.example');
  await drawer(page).getByRole('button', { name: 'Add', exact: true }).click();
  await expect(drawer(page).getByText("A tag has only letters, digits, blanks and - _ / & . ' in it.")).toBeVisible();
  await expect(drawer(page).getByText('A question from Ada')).toBeVisible();
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(0);
});

test('TAG-AC1: a tag that is answered late does not come into the message opened after it', async ({ page }) => {
  const { ids, path } = await inbox(page, ['Ada', 'Kenji']);
  let release = () => {};
  const late = new Promise<void>((go) => { release = go; });
  let sent = false;
  let answered = () => {};
  const done = new Promise<void>((is) => { answered = is; });
  await page.route((url) => url.pathname === `/admin/submissions/${ids['Ada']}/tag`, async (route) => {
    sent = true;
    await late;
    await route.continue().catch(() => undefined);
    answered();
  });
  await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).click();
  await drawer(page).getByLabel('New tag', { exact: true }).fill('sales lead');
  await drawer(page).getByRole('button', { name: 'Add', exact: true }).click();
  await expect.poll(() => sent, 'the tag is sent').toBe(true);
  await page.keyboard.press('Escape');
  await rowOf(page, 'Kenji').getByRole('link', { name: 'Kenji' }).click();
  await expect(drawer(page).getByText('A question from Kenji')).toBeVisible();
  release();
  await done;
  await expect(rowOf(page, 'Ada'), 'it was kept, and its row says so').toContainText('sales lead');
  await afterOneMore(page, path);
  await expect(drawer(page).getByText('A question from Kenji')).toBeVisible();
  await expect(drawer(page).getByRole('button', { name: /^Remove tag / })).toHaveCount(0);
});
