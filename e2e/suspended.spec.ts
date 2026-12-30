import type { Page } from '@playwright/test';
import { expect, test as ofTheService, type Hosted } from './support/hosted.ts';
import { drawn, fillIn, press, setUp, stillTyped } from './support/ready.ts';
import { first, form, list, people, world } from './support/service-pages.ts';

// What somebody on a website sees whose form or waitlist belongs to an organization that was suspended since they opened
// the page (T62 of phase 6, LCH-R14, design E6). That nothing is kept is asked in hosted_suspended_test.go.

const test = ofTheService.extend<{ visitor(scripts: boolean): Promise<Page> }>({
  holds: world,
  visitor: async ({ browser }, use) => {
    const all: Page[] = [];
    await use(async (javaScriptEnabled) => {
      all.push(await (await browser.newContext({ javaScriptEnabled })).newPage());
      return all.at(-1)!;
    });
    await Promise.all(all.map((page) => page.context().close()));
  },
});

const wrote = { Name: 'Kenji Sato', Email: 'zz.kenji@example.com', Message: 'I need boxes.' };

/** The ready-made form of the first organization, open in the browser of a visitor and filled in. Then it is suspended. */
async function suspendedMeanwhile(hosted: Hosted, asOwner: Page, page: Page): Promise<void> {
  await setUp(asOwner, form.id, drawn, hosted.at(first, `/admin/forms/${form.id}/ready`));
  await page.goto(`${hosted.url}/f/${form.id}/form`);
  await fillIn(page, wrote);
  hosted.suspends(first);
}

test('LCH-R14: a form that was open as it was suspended says that it is closed, and not to try again', async ({ hosted, browserOf, visitor, allowStatus }) => {
  allowStatus(403);
  const page = await visitor(true);
  await suspendedMeanwhile(hosted, await (await browserOf(people.owner)).newPage(), page);
  await press(page).click();
  await expect(page.getByText('This form is closed').filter({ visible: true }).first()).toBeVisible();
  await expect(page.getByText(/try again|went wrong/i).filter({ visible: true })).toHaveCount(0);
  await stillTyped(page, wrote);
});

test('LCH-R14: the same without a script, on a page of its own', async ({ hosted, browserOf, visitor, allowStatus }) => {
  allowStatus(403);
  const page = await visitor(false);
  await suspendedMeanwhile(hosted, await (await browserOf(people.owner)).newPage(), page);
  await press(page).click();
  await expect(page.getByRole('heading', { name: 'This form is closed' })).toBeVisible();
  await expect(page.getByText(/try again|went wrong/i)).toHaveCount(0);
});

for (const scripts of [true, false]) {
  test(`LCH-R14: a waitlist on a website says that it is closed, scripts ${scripts}`, async ({ hosted, visitor, allowStatus }) => {
    allowStatus(403);
    const page = await visitor(scripts);
    await page.setContent(`<form method="post" action="${hosted.url}/w/${list.id}"><input type="email" name="email" aria-label="Email"><button>Join</button></form>`);
    await page.getByLabel('Email').fill('zz.kenji@example.com');
    hosted.suspends(first);
    await page.getByRole('button', { name: 'Join' }).click();
    await expect(page.getByRole('heading', { name: 'This list is closed' })).toBeVisible();
    await expect(page.getByText(/try again|went wrong/i)).toHaveCount(0);
  });
}
