import type { Browser, Page } from '@playwright/test';
import { startApp, type App } from './support/app.ts';
import { expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { startHosted, type Hosted } from './support/hosted.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { button, fills, heading, main, rowOf } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, test } from './support/test.ts';

// Leaving a waitlist in a browser (T40 of phase 4, ACT-AC42, ACT-AC43, ACT-AC46): from the email to the page and back on
// the list, on an install and on the hosted service, at the two widths of the drawings, with and without scripts. What is
// sent and stored is tested in leave_test.go and those beside it.

const hannah = 'hannah@example.com';
const list = 'Workshop places';

/** The two programs, each with this waitlist, and how somebody signs in who may see it. */
const programs: Record<string, { of: string; starts(browser: Browser, mail: KeptMail): Promise<{ app: App; id: string; at: string; owner(page: Page): Promise<void> }> }> = {
  'an install': {
    of: '',
    async starts(browser, mail) {
      const app = await startApp({ binary: process.env.E2E_BINARY!, mail });
      const page = await browser.newPage({ baseURL: app.url });
      await signIn(page);
      const made = await page.request.post('/admin/waitlists/new', { form: { name: list, confirm_subject: 'You are number {{position}}', confirm_body: 'Hi {{name}}' }, maxRedirects: 0 });
      const id = /^\/admin\/waitlists\/([^/]+)\/edit$/.exec(made.headers()['location'] ?? '')?.[1];
      if (!id) throw new Error(`the waitlist was not made: ${made.status()}`);
      await page.context().close();
      return { app, id, at: '/admin', owner: (page) => signIn(page) };
    },
  },
  'the hosted service': {
    of: ' from \u2068Acme\u2069',
    async starts(browser, mail) {
      const ada = 'ada@example.com';
      const app: Hosted = await startHosted({ organizations: [{ name: 'Acme', members: [{ email: ada, role: 'owner' }], waitlists: [{ id: 'places', name: list }] }] }, { mail });
      const owner = (page: Page) => page.context().addCookies([{ name: 'formward_session', value: app.session(ada), url: app.url, httpOnly: true, sameSite: 'Lax' }]);
      const page = await browser.newPage({ baseURL: app.url });
      await owner(page);
      await page.goto(app.at('Acme', '/admin/waitlists/places/edit'));
      await fills(page, { Subject: 'You are number {{position}}', Text: 'Hi {{name}}' });
      await button(page, 'Save changes').click();
      await expect(main(page)).toContainText('Saved.');
      await page.context().close();
      return { app, id: 'places', at: app.at('Acme'), owner };
    },
  },
};

/** The link in the foot of an email, as somebody presses it who reads the plain text. */
const wayOut = (text: string) => {
  const link = /^Leave the list: (\S+)$/m.exec(text)?.[1];
  if (!link) throw new Error(`the email has no way out:\n${text}`);
  return link;
};

/** What every page that somebody outside sees has to be. */
async function isWhole(page: Page, presses: number) {
  await expectNoSidewaysScroll(page);
  await expectAccessible(page);
  await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
  if (presses && page.viewportSize()?.width === phone.width) await expectFitForAFinger(main(page), { atLeast: presses });
}

for (const [name, { of, starts }] of Object.entries(programs)) {
  for (const { width, javaScriptEnabled } of [{ width: wide, javaScriptEnabled: true }, { width: phone, javaScriptEnabled: true }, { width: phone, javaScriptEnabled: false }]) {
    test(`ACT-AC42, ACT-AC43, ACT-AC46: on ${name}, ${width.width} px wide and with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, somebody leaves and is back`, async ({ browser, allowStatus }) => {
      const mail = await keptMail();
      const { app, id, at, owner } = await starts(browser, mail);
      // A page without scripts can't be measured by one either: it looks the same as with them.
      const whole = (page: Page, presses: number) => (javaScriptEnabled ? isWhole(page, presses) : Promise.resolve());
      const looksRight = async (page: Page) => {
        if (!javaScriptEnabled) return;
        await expectNoSidewaysScroll(page);
        await expectAccessible(page);
      };
      try {
        const page = await browser.newPage({ baseURL: app.url, viewport: width, javaScriptEnabled });
        const joins = (email: string, n: number) =>
          page.request.post(`/w/${id}`, { form: { email, name: email.split('@')[0] }, headers: { 'X-Forwarded-For': `203.0.113.${n}` }, maxRedirects: 0 });
        for (const [n, email] of [hannah, 'elif@example.com', 'leon@example.com'].entries()) await joins(email, n + 1);
        const link = wayOut((await mail.letter(hannah)).text);

        await page.goto(link);
        await heading(page, 'Leave this list?');
        await expect(main(page)).toContainText(`You get no more emails about \u2068${list}\u2069${of}.`);
        await expect(main(page)).not.toContainText(hannah);
        await whole(page, 1);
        await button(page, 'Leave the list').focus();
        await page.keyboard.press('Enter');
        await heading(page, 'You have left the list');
        await expect(main(page)).toContainText(`${hannah} gets no more emails about \u2068${list}\u2069.`);
        await whole(page, 1);
        await page.reload(); // which the browser may do by itself, and sends nothing twice that changes anything
        await heading(page, 'You have left the list');

        // What the owner sees meanwhile.
        const admin = await browser.newPage({ baseURL: app.url, viewport: width, javaScriptEnabled });
        await owner(admin);
        await admin.goto(`${at}/waitlists`);
        await expect(main(admin)).toContainText(/signups\s*3\s*unsubscribed\s*1/);
        await looksRight(admin);
        await admin.goto(`${at}/waitlists/${id}`);
        await expect(main(admin)).toContainText(/Unsubscribed\s*1\s*get no more emails/);
        await expect(rowOf(admin, hannah)).toContainText('unsubscribed');
        await expect(rowOf(admin, 'elif@example.com')).not.toContainText('unsubscribed');
        await expect(rowOf(admin, hannah)).toContainText('#1');
        await looksRight(admin);
        await admin.goto(`${at}/waitlists/${id}/broadcast`);
        await expect(button(admin, 'Send to 2 people')).toBeVisible();
        await expect(main(admin)).toContainText('1 person unsubscribed and gets nothing.');
        await looksRight(admin);

        await button(page, 'Join again').click();
        await heading(page, 'You are back on the list');
        await whole(page, 0);
        await admin.goto(`${at}/waitlists/${id}`);
        await expect(rowOf(admin, hannah)).not.toContainText('unsubscribed');

        allowStatus(404);
        await page.goto(`${link}x`);
        await heading(page, 'This link does not work');
        await expect(main(page)).toContainText('Open it again from the newest email. If it still fails, ask the people who sent it to take you off.');
        await whole(page, 0);
      } finally {
        await app.stop();
        await mail.stop();
      }
    });
  }
}

test('ACT-AC45: "Back" to the page that wrote to everyone keeps its number, and nothing is sent to another', async ({ browser }) => {
  const mail = await keptMail();
  const { app, id, at, owner } = await programs['an install']!.starts(browser, mail);
  try {
    const page = await browser.newPage({ baseURL: app.url });
    for (const [n, email] of [hannah, 'elif@example.com'].entries()) {
      await page.request.post(`/w/${id}`, { form: { email }, headers: { 'X-Forwarded-For': `203.0.113.${n + 1}` }, maxRedirects: 0 });
    }
    const link = wayOut((await mail.letter(hannah)).text);
    await owner(page);
    await page.goto(`${at}/waitlists/${id}/broadcast`);
    await fills(page, { Subject: 'Places open on Monday', Text: 'Come in' });
    const left = await page.request.post(link, { form: { 'List-Unsubscribe': 'One-Click' }, maxRedirects: 0 });
    expect(left.status(), 'the button of a mail program').toBe(200);
    await button(page, 'Send to 2 people').click();
    await page.getByRole('dialog').getByRole('button', { name: /^Send/ }).click();
    await expect(main(page)).toContainText('It would go to 1 person now.');
    await expect(button(page, 'Send to 1 person')).toBeVisible();
    await expect(main(page).getByLabel('Subject', { exact: true })).toHaveValue('Places open on Monday');
  } finally {
    await app.stop();
    await mail.stop();
  }
});
