import { expect, startHosted, test, two } from './support/hosted.ts';
import { keptMail } from './support/mailserver.ts';
import { main } from './support/parts.ts';
import { linkTo } from './support/people.ts';

// An address outside of the organization says yes before messages go there (T17 of phase 2), from the settings of a
// form to the first email about a message, in a browser. What is sent and refused is tested in hosted_notify_test.go;
// how the pages look is in support/service-pages.ts.

const ada = 'ada@example.com';
const stranger = 'sales@lind.example';

for (const javaScriptEnabled of [true, false]) {
  test(`ORG-AC36: the yes of a stranger, by keyboard and with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, async ({ browser }) => {
    const mail = await keptMail();
    const hosted = await startHosted(two, { mail });
    try {
      const signedIn = await browser.newContext({ baseURL: hosted.url, javaScriptEnabled });
      await signedIn.addCookies([{ name: 'formward_session', value: hosted.session(ada), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
      const owner = await signedIn.newPage();
      await owner.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
      await main(owner).getByLabel('Send an email to', { exact: true }).fill(stranger);
      await main(owner).getByLabel('Send an email to', { exact: true }).press('Enter');
      await expect(main(owner).locator('.notice').filter({ hasText: `Saved. We sent a link to ${stranger}.` })).toBeVisible();

      const theirs = await (await browser.newContext({ baseURL: hosted.url, javaScriptEnabled })).newPage();
      await theirs.goto(await linkTo(mail, hosted, stranger));
      const yes = theirs.getByRole('button', { name: 'Yes, send them here', exact: true });
      await yes.focus();
      await expect(yes).toBeFocused();
      await theirs.keyboard.press('Enter');
      await expect(theirs.getByRole('heading', { name: /^You get the new messages of/ })).toBeVisible();

      await owner.request.post(`${hosted.url}/f/acme-form`, { form: { message: 'Written after the yes' }, headers: { 'X-Forwarded-For': '203.0.113.9', Accept: 'text/html' }, maxRedirects: 0 });
      expect((await mail.letter(stranger, 2)).text).toContain('Written after the yes');
      await owner.goto(hosted.at('Acme', '/admin/forms/acme-form/edit'));
      await expect(main(owner).getByLabel('Send an email to', { exact: true })).toHaveValue(stranger);
      await expect(main(owner)).not.toContainText('gets no emails yet');
    } finally {
      await hosted.stop();
      await mail.stop();
    }
  });
}
