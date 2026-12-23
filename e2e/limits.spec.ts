import type { Page } from '@playwright/test';
import { expect, test, two } from './support/hosted.ts';
import { wellMade } from './support/well-made.ts';
import { bar, main, rows } from './support/parts.ts';

// What an owner reads where the plan of Acme has one message a month and one form, in a browser (T10 of phase 2). What is
// stored, sent and refused is tested in hosted_limits_test.go and the files beside it. The numbers are made up.

const ada = 'ada@example.com';
const notices = (page: Page) => main(page).locator('.notice');
/** Sends a message to Acme's form, each from a computer of its own, and says where the visitor is led. */
const writes = async (page: Page, url: string, message: string, n: number) => {
  const answer = await page.request.post(`${url}/f/acme-form`, { form: { message }, headers: { 'X-Forwarded-For': `203.0.113.${n}`, Accept: 'text/html' }, maxRedirects: 0 });
  return `${answer.status()} ${answer.headers().location}`;
};

test.use({ holds: { ...two, limits: { messages: 1, forms: 1 } } });

test('ORG-AC19: the page of a form says how many wait, and shows none of them', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  const last = await writes(page, hosted.url, 'The last one of the month', 1);
  expect(await writes(page, hosted.url, 'One that waits', 2), 'the next visitor is answered as the last one').toBe(last);
  await page.goto(hosted.at('Acme', '/admin/forms/acme-form'));
  await expect(rows(page)).toHaveCount(3); // two that were there, and the last
  await expect(main(page)).toContainText(/\b1 (?:[a-z]+ ){0,3}waits?\b|\bwaiting:? 1\b/i);
  await expect(page.locator('body')).not.toContainText('One that waits');
  await wellMade(page);
});

for (const javaScriptEnabled of [true, false]) {
  test(`ORG-AC21: two are no spam and one place is left, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ada, { javaScriptEnabled })).newPage();
    await page.goto(hosted.at('Acme', '/admin/quarantine'));
    await expect(rows(page)).toHaveCount(2);
    for (const row of await rows(page).all()) await row.locator('label').click();
    await bar(page).getByRole('button', { name: 'Not spam', exact: true }).click();
    await expect(rows(page)).toHaveCount(0);
    await expect(notices(page)).toHaveText([/\b1 (?:message|submission)\b[\s\S]*\b1 (?:[a-z]+ ){0,3}waits?\b/i]);
    if (javaScriptEnabled) await wellMade(page);
  });
}

test('ORG-AC21: a held message over the allowance shows why it was held, and not what it says', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  for (const [n, words] of ['can be read', 'is hidden from them'].entries()) await writes(page, hosted.url, `[url=http://example.com]look[/url] ${words}`, n + 1);
  await page.goto(hosted.at('Acme', '/admin/quarantine'));
  await expect(rows(page)).toHaveCount(4); // two that were there, and these
  await rows(page).first().getByRole('link').first().click();
  const panel = page.locator('#held-panel');
  await expect(panel.locator('.held-card')).toBeVisible();
  // They came within one second, so either may stand first.
  if (await panel.getByText('can be read').count()) await rows(page).nth(1).getByRole('link').first().click();
  await expect(panel).toContainText(/hidden/i);
  await expect(panel).toContainText('Link markup');
  await expect(page.locator('body')).not.toContainText('is hidden from them');
  await expect(panel.getByRole('button', { name: /sender|address/i })).toHaveCount(0);
  await wellMade(page);
});

test('ORG-AC18: one form too many is refused, with what the plan has', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  await page.goto(hosted.at('Acme', '/admin/forms/new'));
  await main(page).getByLabel('Name', { exact: true }).fill('One too many');
  await main(page).getByRole('button', { name: /create/i }).click();
  await expect(main(page).getByText('Your plan has 1 form.')).toBeVisible();
  await wellMade(page);
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await expect(main(page)).not.toContainText('One too many');
});
