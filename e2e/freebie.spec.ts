import { createServer, type IncomingMessage } from 'node:http';
import type { AddressInfo } from 'node:net';
import { join } from 'node:path';
import type { Dialog, Page } from '@playwright/test';
import { comes } from './support/comes.ts';
import { expectAccessible, expectNoSidewaysScroll, phone, stickOut, wide } from './support/expect.ts';
import { emailsEnded } from './support/happened.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { getsOne, gives, newForm } from './support/made.ts';
import { button, contentOf, field, fileOf, main, says, tabsTo } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';
import { linkWaits } from './support/waits.ts';

// What a form gives (T41 of phase 4): what only a browser shows. What is saved and refused is in freebie_page_test.go, who
// gets it in freebie_thanks_test.go, every state of the pages in support/pages.ts, and that all of it is done without a
// script in support/actions.ts.

const tenMegabytes = 10 * 1024 * 1024;
const files = (page: Page) => main(page).locator('input[type=file]');
const pdf = (name: string, buffer: Buffer) => ({ name, mimeType: 'application/pdf', buffer });
const section = (form: string) => `/admin/forms/${form}/freebie`;

/** Presses "Download" in the page or a frame of it, and says what comes. */
const downloads = (page: Page, within: Pick<Page, 'getByRole'> = page) => fileOf(within.getByRole('link', { name: 'Download' }));
/** Opens where the first freebie is chosen, as somebody does who has none yet. */
async function adds(page: Page, form: string): Promise<void> {
  await page.goto(section(form));
  await main(page).getByRole('link', { name: 'Add a freebie' }).click();
  await expect(button(page, 'Save changes')).toBeVisible();
}

/** A website of somebody else, on this computer, until the test is done with it. */
async function website<T>(answers: (path: string) => string, does: (url: string, asked: IncomingMessage[]) => Promise<T>): Promise<T> {
  const asked: IncomingMessage[] = [];
  const server = createServer((req, res) => {
    asked.push(req);
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end(answers(req.url ?? ''));
  });
  await new Promise<void>((ready) => server.listen(0, '127.0.0.1', ready));
  try {
    return await does(`http://127.0.0.1:${(server.address() as AddressInfo).port}`, asked);
  } finally {
    server.closeAllConnections();
    server.close();
  }
}

for (const javaScriptEnabled of [true, false]) {
  test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({ ...inOwnApp, javaScriptEnabled });

    test('ACT-AC32, form.freebie.big: a file of 10 MB is taken; one with a byte more is refused by its name and size, and the one from before is still given', async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      const whole = Buffer.alloc(tenMegabytes, 'a line of the catalogue\n');
      await adds(page, id);
      await files(page).setInputFiles(pdf('Catalogue.pdf', whole));
      await field(page, 'Subject').fill('Your catalogue');
      await field(page, 'Text').fill('Here it is.');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await says(page, 'Catalogue.pdf');

      let sent = 0;
      page.on('request', (r) => (sent += r.method() === 'POST' ? 1 : 0));
      // The second is as drawn. Without a script a browser that is still sending has to come to the answer all the same.
      for (const [more, size] of [
        [1, /^Bigger\.pdf is 10\.1 MB\. Choose a file up to 10 MB, or give a link\.$/],
        [14 * 1024 * 1024, /^Bigger\.pdf is 24(\.1)? MB\. Choose a file up to 10 MB, or give a link\.$/],
      ] as const) {
        await page.goto(section(id));
        await field(page, 'Subject').fill('Your bigger catalogue');
        await files(page).setInputFiles(pdf('Bigger.pdf', Buffer.concat([whole, Buffer.alloc(more)])));
        if (await button(page, 'Save changes').isEnabled()) await button(page, 'Save changes').click();
        await says(page, size);
        if (!javaScriptEnabled) continue;
        expect(sent, 'a script says it before anything is sent').toBe(0);
        await expect(field(page, 'Subject'), 'what was typed is still there').toHaveValue('Your bigger catalogue');
      }

      await page.goto(section(id));
      await expect(main(page)).not.toContainText('Bigger.pdf');
      await page.goto(await getsOne(page, id));
      const given = await downloads(page);
      expect(given.name).toBe('Catalogue.pdf');
      expect(given.content.equals(whole), 'the same bytes').toBe(true);
    });

    test('ACT-AC32, form.freebie.link: after a file that is too large a link is given instead, and it is saved with its words', async ({ page }) => {
      await signIn(page);
      // Without a script the file goes with it: as much of it as the service reads.
      for (const mega of javaScriptEnabled ? [12, 41] : [12]) {
        const id = await newForm(page, { name: 'Contact' });
        await adds(page, id);
        await files(page).setInputFiles(pdf('Bigger.pdf', Buffer.alloc(mega * 1024 * 1024, 'a line of the catalogue\n')));
        if (javaScriptEnabled) await says(page, `Bigger.pdf is ${mega} MB. Choose a file up to 10 MB, or give a link.`);
        await main(page).getByText('A link', { exact: true }).click();
        if (javaScriptEnabled) {
          await expect(files(page), `${mega} MB: the file does not go with a link`).toBeDisabled();
          await main(page).getByText('A file', { exact: true }).click();
          await expect(files(page), `${mega} MB: back at the file`).toBeEnabled();
          expect(await files(page).evaluate((el: HTMLInputElement) => el.files?.[0]?.name), 'the file is still chosen').toBe('Bigger.pdf');
          await says(page, `Bigger.pdf is ${mega} MB. Choose a file up to 10 MB, or give a link.`);
          await main(page).getByText('A link', { exact: true }).click();
        }
        await field(page, 'Link').fill('https://boxworks.example/guide');
        await field(page, 'Subject').fill('Your guide');
        await field(page, 'Text').fill('Here it is.');
        await button(page, 'Save changes').click();
        await says(page, 'Saved.');
        await expect(field(page, 'Link'), `${mega} MB`).toHaveValue('https://boxworks.example/guide');
        await expect(field(page, 'Subject'), `${mega} MB`).toHaveValue('Your guide');
        await expect(field(page, 'Text'), `${mega} MB`).toHaveValue('Here it is.');
      }
    });

    test('ACT-AC32, form.freebie.link: only what is chosen is asked for, a file or a link, and what was typed is there again', async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await adds(page, id);
      await expect(main(page).getByRole('radio', { name: 'A file' })).toBeChecked();
      await expect(field(page, 'Link')).toBeHidden();
      await main(page).getByText('A link', { exact: true }).click();
      await field(page, 'Link').fill('https://boxworks.example/guide');
      await expect(main(page).getByText('Up to 10 MB')).toBeHidden();
      await main(page).getByText('A file', { exact: true }).click();
      await expect(field(page, 'Link')).toBeHidden();
      await expect(main(page).getByText('Up to 10 MB')).toBeVisible();
      await main(page).getByText('A link', { exact: true }).click();
      await expect(field(page, 'Link')).toHaveValue('https://boxworks.example/guide');
    });
  });
}

// The freebie by email, and who got it (T42 of phase 4). What is sent, once, and what a line says is in freebie_email_test.go
// and freebie_recipients_test.go.
for (const javaScriptEnabled of [true, false]) {
  test.describe(`by email, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    let mail: KeptMail;
    test.beforeAll(async () => { mail = await keptMail(); });
    test.afterAll(() => mail.stop());

    test('ACT-AC34, ACT-AC38, form.recipients.failed: the email leads to the file, and "Send again" sends another, by keyboard', async ({ startOwn, browser }) => {
      const app = await startOwn({ SMTP_HOST: mail.host, SMTP_PORT: String(mail.port), SMTP_FROM: 'forms@example.com' });
      const theirs = await browser.newContext({ baseURL: app.url, javaScriptEnabled });
      const owner = await browser.newContext({ baseURL: app.url, javaScriptEnabled });
      try {
        const [visitor, admin] = [await theirs.newPage(), await owner.newPage()];
        await signIn(admin);
        const id = await newForm(admin, { name: 'Contact' });
        const content = Buffer.from('a list');
        await gives(admin, id, { name: 'Price list 2027.pdf', content });
        const email = `elif-${javaScriptEnabled}@example.com`;
        const onThePage = await getsOne(admin, id, { name: 'Elif Demir', email });
        const opens = async (n: number): Promise<string> => {
          const { subject, text } = await mail.letter(email, n);
          expect(subject).toBe('Your price list for 2027');
          expect(text).toContain('Hi Elif Demir,');
          const link = /https?:\/\/[^\s<>]+\/thanks\/[\w-]+/.exec(text)?.[0];
          expect(link, `the email leads to the freebie: ${text}`).toBeDefined();
          const path = new URL(link!).pathname;
          await visitor.goto(path);
          expect((await downloads(visitor)).content.equals(content), 'the same bytes').toBe(true);
          return path;
        };
        const first = await opens(1);
        expect(first, 'the email has a key of its own').not.toBe(onThePage);

        const list = `${section(id)}/recipients`;
        await emailsEnded(admin, join(app.folder, 'app.db'), list, [email], /email failed/);
        const again = button(admin, /^Send again/);
        await again.focus();
        await admin.keyboard.press('Enter');
        const second = await opens(2);
        expect(second, 'the second email has another').not.toBe(first);
        await comes(admin, main(admin).getByText('email', { exact: true }), { at: list, what: 'the line says that it was sent' });
        await expect(main(admin)).not.toContainText('email failed');
        await expect(again, 'and has no button').toHaveCount(0);
        expect(new URL(admin.url()).pathname).toBe(list);
      } finally {
        await theirs.close();
        await owner.close();
      }
    });
  });
}

test.describe('in an app of its own', () => {
  test.use(inOwnApp);

  test('TAG-R6, GRD-AC31: the email of a link that waits keeps its lines on a phone, and stays in its place at every width', async ({ page, ownApp }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await gives(page, id, { link: 'https://boxworks.example/guide', called: 'The box guide' });
    linkWaits(join(ownApp.folder, 'app.db'), id, 'https://files.example.net/new-guide');
    await page.goto(`/admin/forms/${id}/freebie`);
    const wrong: string[] = [];
    for (let width = 300; width <= 360; width++) { // where a line ends in a blank is a matter of the font
      await page.setViewportSize({ width, height: 640 });
      wrong.push(...(await stickOut(main(page))).map((one) => `${width} px: ${one}`));
    }
    expect(wrong).toEqual([]);
    expect(await main(page).innerText()).toContain('Hi {{name}},\n\nhere is the price list you asked for.');
  });

  test('ACT-AC32: a link is given with the keyboard alone, and a file can be chosen with it', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await adds(page, id);
    await main(page).getByRole('radio', { name: 'A file' }).focus();
    await page.keyboard.press('Tab');
    await expect(files(page), 'the next thing is the file').toBeFocused();
    await main(page).getByRole('radio', { name: 'A file' }).focus();
    await page.keyboard.press('ArrowRight');
    await expect(main(page).getByRole('radio', { name: 'A link' })).toBeChecked();
    await page.keyboard.press('Tab');
    await expect(field(page, 'Link')).toBeFocused();
    await page.keyboard.type('https://boxworks.example/guide');
    await main(page).locator('input[name=link_name]').fill('The box guide');
    await field(page, 'Subject').fill('Your guide');
    await field(page, 'Text').fill('Here it is.');
    await tabsTo(page, 'Save changes');
    await page.keyboard.press('Enter');
    await says(page, 'Saved.');
    await expect(field(page, 'Link')).toHaveValue('https://boxworks.example/guide');
  });

  test('ACT-AC32, form.freebie.big: a file is dropped where it says so, its name is shown, and one that falls beside it is not opened', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await adds(page, id);
    const drop = (on: ReturnType<Page['locator']>, name: string) =>
      on.evaluate((el, name) => {
        const dataTransfer = new DataTransfer();
        dataTransfer.items.add(new File(['a list'], name));
        // The browser opens the file when nobody says otherwise, in either of the two.
        return ['dragover', 'drop'].filter((type) => el.dispatchEvent(new DragEvent(type, { dataTransfer, bubbles: true, cancelable: true })));
      }, name);
    for (const place of ['body', 'main', 'main h1']) expect(await drop(page.locator(place).first(), 'beside.pdf'), `left to the browser on ${place}`).toEqual([]);
    await expect(main(page)).not.toContainText('beside.pdf');
    expect(await drop(main(page).getByText('Drop a file here, or choose one'), 'Price list 2027.pdf'), 'left to the browser where it says to drop it').toEqual([]);
    await says(page, 'Price list 2027.pdf');
    await field(page, 'Subject').fill('Your price list for 2027');
    await field(page, 'Text').fill('Here it is.');
    await button(page, 'Save changes').click();
    await says(page, 'Saved.');
    await page.goto(await getsOne(page, id));
    expect((await downloads(page)).content.toString()).toBe('a list');
  });

  test('ACT-AC32, form.freebie.big: the name of a file is shown as it is, whatever signs are in it', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await adds(page, id);
    const name = "A $& B $$ C $` D $' {size}.pdf";
    await files(page).setInputFiles(pdf(name, Buffer.from('a list')));
    await expect(main(page).locator('[data-dropzone-name]')).toHaveText(name);
    await files(page).setInputFiles(pdf(name, Buffer.alloc(12 * 1024 * 1024)));
    await expect(main(page).getByRole('alert').filter({ visible: true })).toHaveText(`${name} is 12 MB. Choose a file up to 10 MB, or give a link.`);
  });

  test('ACT-AC32, form.freebie.link: back at the page, the file goes by what is chosen there', async ({ page }) => {
    await signIn(page);
    page.on('dialog', (dialog) => dialog.accept()); // what was changed is left
    for (const [was, now] of [['A link', 'A file'], ['A file', 'A link']] as const) {
      const id = await newForm(page, { name: 'Contact' });
      await gives(page, id, was === 'A link' ? { link: 'https://boxworks.example/guide', called: 'The guide' } : { name: 'list.pdf', content: Buffer.from('a list') });
      await page.goto(section(id));
      await main(page).getByText(now, { exact: true }).click();
      await page.goto('/admin/account');
      await page.goBack();
      // The browser has the choice as it was left.
      await expect(main(page).getByRole('radio', { name: now }), `${was} is given, ${now} was chosen`).toBeChecked();
      if (now === 'A link') {
        await expect(files(page), 'no file goes with a link').toBeDisabled();
        continue;
      }
      await expect(files(page), 'a file can be chosen').toBeEnabled();
      const [chooser] = await Promise.all([page.waitForEvent('filechooser'), files(page).click()]);
      await chooser.setFiles(pdf('new.pdf', Buffer.from('a new list')));
      await says(page, 'new.pdf');
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      await page.goto(await getsOne(page, id));
      expect((await downloads(page)).content.toString()).toBe('a new list');
    }
  });

  test('ACT-AC52: a file that was chosen, and a text, are asked about before they are lost, and not once they are saved', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await gives(page, id, { name: 'list.pdf', content: Buffer.from('a list') });
    const asked: string[] = [];
    page.on('dialog', (dialog: Dialog) => {
      asked.push(dialog.type());
      return dialog.dismiss();
    });
    const at = () => new URL(page.url()).pathname;
    for (const [what, changes] of [
      ['a file', () => files(page).setInputFiles(pdf('newer.pdf', Buffer.from('a newer list')))],
      ['a text', () => field(page, 'Text').fill('Another text')],
    ] as const) {
      await page.goto(section(id));
      await changes();
      await main(page).getByRole('link', { name: 'Spam', exact: true }).click({ noWaitAfter: true });
      await expect.poll(() => asked, `${what}: asked before it is lost`).toEqual(['beforeunload']);
      expect(at(), 'and it stays').toBe(section(id));
      await button(page, 'Save changes').click();
      await says(page, 'Saved.');
      expect(asked, `${what}: saving asks nothing`).toHaveLength(1);
      await main(page).getByRole('link', { name: 'Spam', exact: true }).click();
      await expect.poll(at, `${what}: saved, and it leads on`).toBe(`/admin/forms/${id}/spam`);
      asked.length = 0;
    }
  });

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`ACT-AC34, form.freebie.file: "See the email" shows it, runs nothing that was typed, and gives nothing, in ${colorScheme}`, async ({ page }) => {
      await page.emulateMedia({ colorScheme });
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      const typed = '</title><img src=x onerror="alert(1)"><script>alert(2)</script>';
      await gives(page, id, { name: `${'Preisliste'.repeat(9)}.pdf`, content: Buffer.from('a list') }, { subject: `Prices ${typed}`, text: `Hi {{name}}, ${typed}` });
      page.context().on('dialog', (dialog) => {
        throw new Error(`something of the text ran: ${dialog.message()}`);
      });
      await page.goto(section(id));
      const link = main(page).getByRole('link', { name: 'See the email' });
      await expect(link).toBeVisible();
      const to = await link.getAttribute('href');
      let given = 0;
      page.on('download', () => given++);
      for (const { width } of [wide, phone, { width: 320 }]) {
        await page.setViewportSize({ width, height: 800 });
        expect((await page.goto(to!))?.status()).toBe(200);
        await expect(page.getByText(`Hi`, { exact: false }).filter({ hasText: typed }).first()).toBeVisible();
        await expectNoSidewaysScroll(page);
      }
      await page.locator('a').first().click();
      await page.waitForLoadState();
      await expect(page.getByText('Here is your freebie.')).toHaveCount(0);
      expect(given, 'files that came').toBe(0);
    });
  }

  test('ACT-AC33: a page of the web that a form gives is downloaded and never shown, whatever it is called', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    const content = Buffer.from('<!DOCTYPE html><title>ran</title><script>document.title = "ran"; alert(1)</script>');
    await gives(page, id, { name: 'Übersicht "2027".html', content });
    page.on('dialog', (dialog) => {
      throw new Error(`something of the file ran: ${dialog.message()}`);
    });
    const thanks = await getsOne(page, id);
    await page.goto(thanks);
    const given = await downloads(page);
    expect(given.content.equals(content), 'the same bytes').toBe(true);
    expect(given.name, 'a browser may leave the quotes out').toMatch(/^Übersicht .?2027.?\.html$/u);
    // Opened by hand it is not shown either.
    const [file] = await Promise.all([page.waitForEvent('download'), page.goto(`${thanks}/file`).catch(() => null)]);
    expect((await contentOf(file)).equals(content)).toBe(true);
    await expect(page.getByRole('link', { name: 'Download' }), 'the page of thanks is still there').toBeVisible();
  });

  test('ACT-AC33, public.thanks.link: "Open" leads to the link, and the website there does not learn the key', async ({ page }) => {
    await signIn(page);
    const id = await newForm(page, { name: 'Contact' });
    await website(() => '<!DOCTYPE html><title>guide</title><link rel="icon" href="data:,"><h1>The guide</h1>', async (url, asked) => {
      await gives(page, id, { link: `${url}/guide?a=1&b=2`, called: 'The box guide' });
      const thanks = await getsOne(page, id);
      await page.goto(thanks);
      await expect(page.getByText('The box guide')).toBeVisible();
      expect(asked, 'nobody asked for the link yet').toHaveLength(0);
      await page.getByRole('link', { name: 'Open' }).click();
      await expect.poll(() => asked.map((r) => r.url), 'the link is opened').toContain('/guide?a=1&b=2');
      const key = thanks.split('/').at(-1)!;
      expect(asked.filter((r) => JSON.stringify(r.headers).includes(key) || r.url!.includes(key)), 'who was told the key').toEqual([]);
    });
  });

  for (const size of [wide, phone]) {
    test(`ACT-AC33, public.thanks.file: a form in a frame of a website shows the freebie there, and gives it, at ${size.width}`, async ({ page, ownApp }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      const content = Buffer.from('a list');
      await gives(page, id, { name: 'Price list 2027.pdf', content });
      await page.setViewportSize(size);
      const pages = (path: string) => (path === '/form'
        ? `<!DOCTYPE html><title>form</title><form method="post" action="${ownApp.url}/f/${id}"><label>Email <input name="email"></label><label>Message <input name="message"></label><button>Send</button></form>`
        : '<!DOCTYPE html><meta name="viewport" content="width=device-width"><title>shop</title><link rel="icon" href="data:,"><h1>The shop</h1><iframe title="contact" src="/form" width="340" height="560"></iframe>');
      await website(pages, async (url) => {
        await page.goto(url);
        const frame = page.frameLocator('iframe');
        await frame.getByLabel('Email').fill('elif@example.com');
        await frame.getByLabel('Message').fill('Hello');
        await frame.getByRole('button', { name: 'Send' }).click();
        await expect(frame.getByText('Thanks, that came through')).toBeVisible();
        await expect(frame.getByText('Price list 2027.pdf')).toBeVisible();
        const given = await downloads(page, frame);
        expect(given.name).toBe('Price list 2027.pdf');
        expect(given.content.equals(content), 'the same bytes').toBe(true);
        await expect(page.getByRole('heading', { name: 'The shop' }), 'the website is still there').toBeVisible();
        await expect(frame.getByText('Price list 2027.pdf'), 'and so is the page of thanks').toBeVisible();
      });
    });
  }

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`ACT-AC33: the page of thanks stays usable at 320 with a file whose name has no blank, in ${colorScheme}`, async ({ page }) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Contact' });
      await gives(page, id, { name: `${'Preisliste'.repeat(9)}.pdf`, content: Buffer.from('a list') });
      await page.emulateMedia({ colorScheme });
      await page.setViewportSize({ width: 320, height: 640 });
      await page.goto(await getsOne(page, id));
      await expect(page.getByRole('link', { name: 'Download' })).toBeInViewport({ ratio: 1 });
      await expectNoSidewaysScroll(page);
      await expectAccessible(page);
    });
  }
});

test.describe('F4 of the check of phase 5: a link that waits', () => {
  test.use(inOwnApp);
  for (const size of [wide, phone]) {
    test(`its card is as wide as the ones under it at ${size.width} px, and as every form page where it stands alone`, async ({ page, ownApp }) => {
      await page.setViewportSize(size);
      await signIn(page);
      const [beside, alone] = [await newForm(page, { name: 'Contact' }), await newForm(page, { name: 'Quotes' })];
      await gives(page, beside, { link: 'https://boxworks.example/guide', called: 'The box guide' });
      for (const id of [beside, alone]) linkWaits(join(ownApp.folder, 'app.db'), id, 'https://files.example.net/new-guide');
      /** Where the card with these words stands, from the left to the right. */
      const card = async (words: string) => {
        const box = (await main(page).locator('.card').filter({ hasText: words }).filter({ visible: true }).first().boundingBox())!;
        return { left: Math.round(box.x), right: Math.round(box.x + box.width) };
      };
      await page.goto(section(beside));
      const waits = await card('Do you know this link?');
      expect(waits, 'beside "The freebie"').toEqual(await card('The freebie'));
      expect(waits, 'beside "The email"').toEqual(await card('The email'));
      await expectNoSidewaysScroll(page);
      await page.goto(`/admin/forms/${alone}/spam`);
      const usual = await card('How strict');
      await page.goto(section(alone));
      expect(await card('Do you know this link?'), 'alone, as drawn').toEqual(usual);
    });
  }
});
