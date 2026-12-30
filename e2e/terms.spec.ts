import type { Locator, Page } from '@playwright/test';
import { desk, narrow, phone } from './support/expect.ts';
import { expect, navigations, ofNewTerms, passphrase, test as ofTheService, type Holds } from './support/hosted.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { button, heading, main, says } from './support/parts.ts';
import { acceptsTheTerms, sentAsItIs } from './support/people.ts';
import { notComeTo } from './support/seen.ts';

// New terms, as somebody goes through them in a browser (T65 of phase 6: LCH-AC5, LCH-R5, E5, E20), drawn in
// planning/design/batch-10/terms.changed. Who is asked, from when, and what stays open meanwhile is in hosted_terms_test.go;
// how the page looks at every width, in light and dark, by axe and with the keyboard in every-service-page.spec.ts.

const [ada, mia, eve] = ['ada@example.com', 'mia@example.com', 'eve@example.com'];
const holds: Holds = {
  organizations: [{ name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'member' }, { email: eve, role: 'admin' }], forms: [{ id: 'quotes', name: 'Quotes' }], waitlists: [] }],
  earlier: [ada, mia],
};
const test = ofTheService.extend<{ as(email: string): Promise<Page>; post: KeptMail }>({
  holds,
  post: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  hostedOptions: async ({ post }, use) => use({ mail: post }),
  as: async ({ browserOf, javaScriptEnabled, viewport }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled, viewport })).newPage()),
});
const box = (page: Page) => main(page).getByRole('checkbox', { name: 'I accept the new terms', exact: true });
const asks = (page: Page) => heading(page, 'Our terms have changed');
/** Beside the words of the box, not on the link in them. */
const ticks = (page: Page) => main(page).getByText('I accept the new').click({ position: { x: 4, y: 6 } });

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? 'with a script' : 'without a script, on a phone', () => {
    test.use({ javaScriptEnabled, ...(!javaScriptEnabled && { viewport: phone }) });

    test('LCH-AC5, terms.changed: asked once, and then where she wanted to go', async ({ as, hosted, post, allowStatus }) => {
      allowStatus(403);
      const page = await as(ada);
      const asked = navigations(page.context());
      await page.goto(hosted.at('Acme', '/admin/forms'));
      await expect(page, 'before she was told 30 days ago').toHaveURL(hosted.at('Acme', '/admin/forms'));
      await expect(main(page).getByText('Quotes')).toBeVisible();

      await hosted.areToAccept(post);
      const wanted = hosted.at('Acme', '/admin/forms/quotes?view=read');
      await page.goto(wanted);
      await asks(page);
      await expect(page).toHaveTitle('New terms — Formward');
      const { text } = await post.letter(ada);
      const day = /hold for you from (\w+ \d+), \d{4}/.exec(text)?.[1];
      expect(day, `the day in the email: ${text.slice(0, 200)}`).toBeTruthy();
      await says(page, `They hold from ${day}. In short:`);
      await expect(main(page).getByRole('listitem')).toHaveText(['The first version.']);
      await expect(box(page), 'LCH-R5: nobody ticks it for her').not.toBeChecked();
      await expect(main(page).getByRole('link', { name: 'terms', exact: true })).toHaveAttribute('href', '/terms');

      // A browser stops it by itself, and nothing is sent.
      const sent = asked.length;
      await button(page, 'Go on').click();
      await expect(box(page)).toBeFocused();
      expect(asked.length, 'sent without a tick').toBe(sent);

      await ticks(page);
      await expect(box(page)).toBeChecked();
      await button(page, 'Go on').click();
      await expect(page).toHaveURL(wanted);
      await page.goto(hosted.at('Acme', '/admin/waitlists'));
      await expect(page.getByText('Our terms have changed')).toHaveCount(0);
      expect(notComeTo({ ...ofNewTerms, templates: [] }, { asked, seen: '' }).filter((one) => !one.startsWith('internal/hosted'))).toEqual([]);

      // Who has accepted them is asked nothing.
      const other = await as(eve);
      await other.goto(hosted.at('Acme', '/admin/forms'));
      await expect(main(other).getByText('Quotes')).toBeVisible();
    });

    test('LCH-R5, terms.changed: who does not agree takes everything along, and deletes the account', async ({ as, hosted, post, allowStatus }) => {
      allowStatus(403);
      await hosted.areToAccept(post);
      const page = await as(ada);
      await page.goto(hosted.at('Acme'));
      await asks(page);
      await main(page).getByRole('link', { name: 'Export everything', exact: true }).click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme', '/admin/organization')}`));
      await expect(button(page, 'Prepare the export')).toBeVisible();

      const his = await as(mia);
      await his.goto(hosted.at('Acme'));
      await asks(his);
      await expect(main(his).getByRole('link', { name: 'Export everything', exact: true }), 'it is for owners').toHaveCount(0);
      await main(his).getByRole('link', { name: 'delete your account', exact: true }).click();
      await his.getByLabel('Your password', { exact: true }).fill(passphrase);
      await his.locator('form').filter({ has: his.getByLabel('Your password', { exact: true }) }).getByRole('button', { name: 'Delete my account', exact: true }).click();
      await says(his, 'Your account is deleted');
    });
  });
}

test('terms.changed: the card is as wide as it is drawn in the middle of a computer, and fills a phone', async ({ as, hosted, post, allowStatus }) => {
  allowStatus(403);
  await hosted.areToAccept(post);
  const page = await as(ada);
  await page.goto(hosted.at('Acme'));
  await asks(page);
  for (const [size, onAComputer] of [[desk, true], [{ width: 1440, height: 900 }, true], [phone, false], [narrow, false]] as const) {
    await page.setViewportSize(size);
    const [card, press] = [(await page.locator('.card').boundingBox())!, (await button(page, 'Go on').boundingBox())!];
    if (onAComputer) {
      expect(Math.abs(card.width - 430), `the card is ${card.width} wide at ${size.width} px, and drawn at 430`).toBeLessThanOrEqual(1);
    } else expect(card.width, `the card at ${size.width} px`).toBeGreaterThan(size.width - 60);
    expect(press.width, `the button at ${size.width} px`).toBeGreaterThan(card.width - 80);
    expect(Math.abs(card.x + card.width / 2 - size.width / 2), `the middle at ${size.width} px`).toBeLessThanOrEqual(2);
  }
});

test('terms.changed: what belongs together stands together', async ({ as, hosted, post, allowStatus }) => {
  allowStatus(403);
  await hosted.areToAccept(post);
  const page = await as(ada);
  await page.goto(hosted.at('Acme'));
  await asks(page);
  const card = page.locator('.card');
  const at = async (what: Locator) => {
    const { y, height } = (await what.boundingBox())!;
    return { top: y, end: y + height };
  };
  const [title, lead, list, tick, words, press] = [
    await at(card.locator('h1')), await at(card.getByText('They hold from')), await at(card.getByRole('list')),
    await at(card.locator('label')), await at(card.locator('label > span')), await at(button(page, 'Go on')),
  ];
  for (const [what, is, drawn] of [
    ['under the heading', lead.top - title.end, 4], ['above the list', list.top - lead.end, 6], ['below the list', tick.top - list.end, 14],
    ['from the words of the box to the button', press.top - words.top, 41],
  ] as const) expect.soft(Math.abs(is - drawn), `${what} it is ${is}, and drawn ${drawn}`).toBeLessThanOrEqual(1);
  await expect.soft(card.getByRole('listitem').first()).toHaveCSS('font-size', '14.5px');
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(javaScriptEnabled ? 'and with a script' : 'and without a script', () => {
    test.use({ javaScriptEnabled });
    test('LCH-R5: after "Accept the terms to go on." the box has the focus', async ({ as, hosted, post, allowStatus }) => {
      allowStatus(403);
      await hosted.areToAccept(post);
      const page = await as(ada);
      await page.goto(hosted.at('Acme'));
      await asks(page);
      await expect(box(page), 'nothing has the focus before').not.toBeFocused();
      await sentAsItIs(page);
      await button(page, 'Go on').click();
      await says(page, 'Accept the terms to go on.');
      await expect(box(page)).toBeFocused();
    });
  });
}

test('LCH-AC5: somebody who is in with another account signs out from the page that asks', async ({ as, hosted, post, allowStatus }) => {
  allowStatus(403);
  await hosted.areToAccept(post);
  const page = await as(ada);
  await page.goto(hosted.at('Acme'));
  await asks(page);
  await expect(button(page, 'Sign out')).toBeVisible();
  const [card, out] = [(await page.locator('.card').boundingBox())!, (await button(page, 'Sign out').boundingBox())!];
  expect(out.y, 'it stands below the card').toBeGreaterThanOrEqual(card.y + card.height);
  await button(page, 'Sign out').click();
  await expect(page).toHaveURL(/\/admin\/login/);
  await page.goto(hosted.at('Acme'));
  await expect(button(page, 'Sign in')).toBeVisible();
});

test('LCH-R5, E20: the box of a sign-up is for the terms alone, and nobody ticked it', async ({ page }) => {
  await page.goto('/signup');
  const tick = main(page).getByRole('checkbox', { name: 'I accept the terms', exact: true });
  await expect(tick).not.toBeChecked();
  await expect(main(page).locator('a[href="/privacy"]')).toHaveCount(1);
  await acceptsTheTerms(page);
  await expect(tick).toBeChecked();
});
