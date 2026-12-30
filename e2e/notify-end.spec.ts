import type { Page } from '@playwright/test';
import { expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { startHosted, two } from './support/hosted.ts';
import { keptMail } from './support/mailserver.ts';
import { button, heading, main } from './support/parts.ts';
import { linkTo } from './support/people.ts';
import { expect, test } from './support/test.ts';

// An address outside of the organization ends its emails, in a browser (T45 of phase 4, ACT-AC47): from the foot of an
// email to the page, and what the form says after it. What is sent and stored is tested in hosted_notify_end_test.go and
// the one beside it; how each page looks in both themes, by support/service-pages.ts.

const ada = 'ada@example.com';
const stranger = 'sales@lind.example';

for (const { width, javaScriptEnabled } of [{ width: wide, javaScriptEnabled: true }, { width: phone, javaScriptEnabled: true }, { width: phone, javaScriptEnabled: false }]) {
  test(`ACT-AC47: ${width.width} px wide and with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, somebody ends the emails from the foot of one`, async ({ browser, allowStatus }) => {
    const mail = await keptMail();
    const hosted = await startHosted(two, { mail });
    /** What each page has to be. One without scripts can't be measured by one either: it looks the same as with them. */
    const whole = async (page: Page, presses = 0) => {
      if (!javaScriptEnabled) return;
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme });
        await expectNoSidewaysScroll(page);
        await expectAccessible(page);
      }
      if (presses && width === phone) await expectFitForAFinger(main(page), { atLeast: presses });
    };
    try {
      const signedIn = await browser.newContext({ baseURL: hosted.url, viewport: width, javaScriptEnabled });
      await signedIn.addCookies([{ name: 'formward_session', value: hosted.session(ada), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
      const owner = await signedIn.newPage();
      const settings = hosted.at('Acme', '/admin/forms/acme-form/edit');
      await owner.goto(settings);
      await main(owner).getByLabel('Send an email to', { exact: true }).fill(stranger);
      await button(owner, 'Save changes').click();
      await expect(main(owner)).toContainText(`We sent a link to ${stranger}.`);

      const theirs = await browser.newPage({ baseURL: hosted.url, viewport: width, javaScriptEnabled });
      await theirs.goto(await linkTo(mail, hosted, stranger));
      await button(theirs, 'Yes, send them here').click();
      await heading(theirs, /^You get the new messages of/);
      const writes = (message: string) =>
        theirs.request.post('/f/acme-form', { form: { message }, headers: { 'X-Forwarded-For': '203.0.113.9', Accept: 'text/html' }, maxRedirects: 0 });
      await writes('Written after the yes');
      const { text } = await mail.letter(stranger, 2);
      expect(text).toContain('Written after the yes');
      const link = /^End these emails: (\S+)$/m.exec(text)?.[1];
      expect(link, `the link in the foot of ${text}`).toBeTruthy();

      await theirs.goto(link!);
      await heading(theirs, 'End these emails?');
      await expect(main(theirs)).toContainText('all forms of \u2068Acme\u2069');
      await expect(main(theirs)).not.toContainText(stranger);
      await whole(theirs, 1);
      await owner.goto(settings);
      await expect(main(owner).getByLabel('Send an email to', { exact: true })).toHaveValue(stranger);
      await expect(main(owner), 'opening the page changes nothing').not.toContainText('said no');

      await button(theirs, 'End these emails').focus();
      await theirs.keyboard.press('Enter');
      await heading(theirs, 'You get no more emails');
      await expect(main(theirs).getByRole('button')).toHaveCount(0);
      await whole(theirs);
      await theirs.reload();
      await heading(theirs, 'You get no more emails');

      // What the form says, on both pages that name the address.
      await owner.goto(settings);
      await expect(main(owner)).toContainText(`${stranger} said no to these emails.`);
      await expect(button(owner, 'Send the link')).toBeVisible();
      await whole(owner);
      await owner.goto(hosted.at('Acme', '/admin/forms/acme-form/after'));
      await main(owner).getByRole('link', { name: /email/i }).first().click();
      await expect(main(owner)).toContainText(`${stranger} said no to these emails.`);
      await whole(owner);

      allowStatus(404);
      await theirs.goto(link!.slice(0, -1));
      await heading(theirs, 'This link does not work');
      await whole(theirs);
    } finally {
      await hosted.stop();
      await mail.stop();
    }
  });
}
