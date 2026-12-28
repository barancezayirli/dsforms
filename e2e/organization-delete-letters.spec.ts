import type { Page } from '@playwright/test';
import { expect, test as ofTheService, type Holds } from './support/hosted.ts';
import { withoutMarks } from './support/naming.ts';

// The name that is typed before an organization is deleted (T29 of phase 3, PAY-AC36). A letter with a sign over it can be
// written as one character or as two, and which of them a keyboard gives nobody sees. The rest of the question is in
// organization-delete.spec.ts, and what the service itself refuses in internal/service.

const jon = 'jon@example.com';
const asOne = 'Caf\u00e9 Z\u00fcrich';
const asTwo = 'Cafe\u0301 Zu\u0308rich';
const ways = [
  { what: 'kept with letters of two characters', kept: asTwo, typed: asOne },
  { what: 'kept with letters of one', kept: asOne, typed: asTwo },
];

const field = (page: Page) => page.getByRole('textbox', { name: /to go on$/ });
const all = (page: Page) => page.getByRole('button', { name: 'Delete everything', exact: true });
const words = async (page: Page) => withoutMarks(await page.locator('body').innerText()).replace(/\s+/g, ' ').normalize('NFC');
const says = (page: Page, what: string) => expect.poll(() => words(page), 'what the page says').toContain(what);

for (const { what, kept, typed } of ways) {
  const holds: Holds = { organizations: [{ name: kept, members: [{ email: jon, role: 'owner' }], forms: [], waitlists: [] }] };

  for (const javaScriptEnabled of [true, false]) {
    ofTheService.describe(`${what}, ${javaScriptEnabled ? 'with a script' : 'without a script'}`, () => {
      ofTheService.use({ holds, javaScriptEnabled });

      ofTheService('PAY-AC36, org.delete.confirm: the same letters written the other way', async ({ browserOf, hosted }) => {
        const page = await (await browserOf(jon, { javaScriptEnabled })).newPage();
        await page.goto(hosted.at(kept, '/admin/organization/delete'));
        await says(page, `Delete ${asOne}?`);
        if (!javaScriptEnabled) {
          // Then the name is to be copied, and the answer says that this one was not it.
          await field(page).fill(typed);
          await all(page).click();
          await says(page, 'This is not the name of the organization.');
          await field(page).fill(kept);
          await all(page).click();
          await says(page, `${asOne} is deleted`);
          return;
        }
        for (const other of ['', 'Cafe Zurich', typed.toLowerCase(), `${typed}.`, typed.replace(' ', '')]) {
          await field(page).fill(other);
          await expect(all(page), `with ${other || 'nothing'} typed`).toBeDisabled();
        }
        await field(page).fill(`  ${typed} `);
        await expect(all(page), 'with the same letters typed').toBeEnabled();
        const sent = page.waitForRequest((r) => r.method() === 'POST');
        await field(page).press('Enter');
        expect(new URLSearchParams((await sent).postData() ?? '').get('name'), 'the name that is sent').toBe(kept);
        await says(page, `${asOne} is deleted`);
      });
    });
  }
}
