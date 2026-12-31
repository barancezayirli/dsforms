import type { Page } from '@playwright/test';
import { phone, reasonOutOfSight } from './support/expect.ts';
import { expect, test as ofTheService, type Holds } from './support/hosted.ts';
import { button, field, fills, main } from './support/parts.ts';

// The postal address before the first email to a waitlist, in a browser (T72 of phase 6, LCH-AC16, waitlist.write.address).
// What is refused, kept and sent is tested in waitlist_postal_test.go, hosted_postal_test.go and internal/letter. How each
// state looks is every-service-page.spec.ts. The address is made up.

const ada = 'ada@example.com';
const holds: Holds = {
  organizations: [{ name: 'Acme', members: [{ email: ada, role: 'owner' }], waitlists: [{ id: 'acme-list', name: 'Early access', people: ['one@silent.example', 'two@silent.example'] }] }],
};
const test = ofTheService.extend({ holds });
const [subject, text, address] = ['Places open on Monday', 'Hello, the first places open on Monday at nine.', '1 Sample Street\n00000 Exampletown'];

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-AC16, waitlist.write.address: ${javaScriptEnabled ? 'with a script' : 'without a script'}, asked for once, and there the next time`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ada, { javaScriptEnabled })).newPage();
    const write = hosted.at('Acme', '/admin/waitlists/acme-list/broadcast');
    const yes = async () => {
      if (javaScriptEnabled) await page.getByRole('dialog').getByRole('button', { name: 'Send to 2 people' }).click();
    };
    await page.goto(write);
    await expect(main(page).getByText('Where can people write to you?')).toBeVisible();
    await fills(page, { Subject: subject, Text: text });

    // Nothing at all is stopped by the browser, at the field.
    await button(page, 'Send to 2 people').click();
    await expect(field(page, 'Postal address')).toBeFocused();
    expect(new URL(page.url()).pathname, 'nothing was sent').toBe(new URL(write, hosted.url).pathname);

    // Blanks are not asked about, and the page says why.
    await field(page, 'Postal address').fill('   ');
    await button(page, 'Send to 2 people').click();
    await expect(main(page).getByText('Type the address people can write to.')).toBeVisible();
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(field(page, 'Postal address')).toBeFocused();
    await expect(field(page, 'Subject')).toHaveValue(subject);
    await expect(field(page, 'Text')).toHaveValue(text);

    await field(page, 'Postal address').fill(address);
    await button(page, 'Send to 2 people').click();
    await yes();
    await page.waitForURL(/\/broadcasts\/[^/]+$/);
    await expect(main(page).getByRole('heading', { name: subject })).toBeVisible();

    await page.goto(write);
    await expect(field(page, 'Postal address')).toHaveValue(address);
    await fills(page, { Subject: 'The next one', Text: text });
    await button(page, 'Send to 2 people').click();
    await yes();
    await page.waitForURL(/\/broadcasts\/[^/]+$/);
    await expect(main(page).getByRole('heading', { name: 'The next one' })).toBeVisible();
  });
}

for (const size of [phone, { width: 1440, height: 700 }]) {
  test(`waitlist.write.address: at ${size.width} px the reason is seen without looking for it, and the card is spaced as drawn`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ada, {})).newPage();
    await page.setViewportSize(size);
    await page.goto(hosted.at('Acme', '/admin/waitlists/acme-list/broadcast'));
    const words = (await main(page).getByText('It stands at the end of every email').boundingBox())!;
    const label = (await main(page).locator('label', { hasText: 'Postal address' }).boundingBox())!;
    expect.soft(Math.round(label.y - words.y - words.height), 'px between the words of the card and the label').toBe(16);

    await fills(page, { Subject: subject, Text: text, 'Postal address': 'boxworks.example' });
    await button(page, 'Send to 2 people').click();
    await page.getByRole('dialog').getByRole('button', { name: 'Send to 2 people' }).click();
    await expect(field(page, 'Postal address')).toHaveAttribute('aria-invalid', 'true');
    expect(await reasonOutOfSight(page), 'the reason is in the window').toEqual([]);
  });
}

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-R17: ${javaScriptEnabled ? 'with a script' : 'without a script'}, a page that was left open takes back no address that was given meanwhile`, async ({ browserOf, hosted }) => {
    const write = hosted.at('Acme', '/admin/waitlists/acme-list/broadcast');
    const [left, other] = [await (await browserOf(ada, { javaScriptEnabled })).newPage(), await (await browserOf(ada, { javaScriptEnabled })).newPage()];
    const sends = async (page: Page, letter: Record<string, string>) => {
      await fills(page, letter);
      await button(page, 'Send to 2 people').click();
      if (javaScriptEnabled) await page.getByRole('dialog').getByRole('button', { name: 'Send to 2 people' }).click();
      await page.waitForURL(/\/broadcasts\/[^/]+$/);
    };
    const kept = async (is: string, when: string) => {
      const page = await left.context().newPage();
      await page.goto(write);
      await expect(field(page, 'Postal address'), when).toHaveValue(is);
      await page.close();
    };
    await other.goto(write);
    await sends(other, { Subject: subject, Text: text, 'Postal address': address });

    // Opened with an address of two lines, which the browser sends back with line ends of its own.
    await left.goto(write);
    await other.goto(write);
    const moved = 'PO Box 12\n00000 Otherville';
    await sends(other, { Subject: 'We moved', Text: text, 'Postal address': moved });
    await sends(left, { Subject: 'From the open page', Text: text });
    await kept(moved, 'nobody changed the field of the open page');

    // The same after a refusal of the open page.
    await left.goto(write);
    await fills(left, { Subject: '   ', Text: text });
    await button(left, 'Send to 2 people').click();
    await expect(main(left).getByText('Type a subject.')).toBeVisible();
    await other.goto(write);
    await sends(other, { Subject: 'We moved back', Text: text, 'Postal address': address });
    await sends(left, { Subject: 'From the refused page', Text: text });
    await kept(address, 'nobody changed the field of the page that was refused');
  });
}

test('the page is not pulled back to the reason from under somebody who has moved on', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada, {})).newPage();
  await page.setViewportSize(phone);
  // One picture comes late, and the page is loaded only after it.
  let go = () => {};
  const held = new Promise<void>((done) => { go = done; });
  await page.goto(hosted.at('Acme', '/admin/waitlists/acme-list/broadcast'));
  await fills(page, { Subject: subject, Text: text, 'Postal address': 'boxworks.example' });
  await page.route(/zz-late\.svg$/, async (route) => { await held; await route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg"/>' }); });
  await button(page, 'Send to 2 people').click();
  await page.route(/\/broadcast$/, async (route) => {
    const answer = await route.fetch();
    await route.fulfill({ response: answer, body: (await answer.text()).replace('</main>', '<img src="/zz-late.svg" alt=""></main>') });
  });
  await page.getByRole('dialog').getByRole('button', { name: 'Send to 2 people' }).click({ noWaitAfter: true });
  await expect(field(page, 'Postal address')).toHaveAttribute('aria-invalid', 'true');
  expect(await page.evaluate(() => document.readyState), 'the page still loads').not.toBe('complete');
  await page.keyboard.press('Shift');
  await page.evaluate(() => window.scrollTo({ top: 0, left: 0, behavior: 'instant' }));
  go();
  await page.waitForLoadState('load');
  await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
  // The browser may move by a few pixels of its own, to the edge of the field that it put the focus on.
  const reason = await field(page, 'Postal address').evaluate((el) => {
    const said = el.getAttribute('aria-describedby')!.split(/\s+/).map((id) => document.getElementById(id)).find((one) => one?.textContent!.trim());
    return said!.getBoundingClientRect().bottom - innerHeight;
  });
  expect(reason, 'px below the window, where the person had gone').toBeGreaterThan(50);
});
