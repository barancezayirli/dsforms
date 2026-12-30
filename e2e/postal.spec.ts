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
