import type { Dialog, Page } from '@playwright/test';
import { expectNoSidewaysScroll, phone, wide } from './support/expect.ts';
import { steps as whatHappened } from './support/happened.ts';
import { choose, newForm, write } from './support/made.ts';
import { button, field, main, rows, says, steps } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';
import { aTwenty } from './support/twenty.ts';

// Saving who writes in Twenty (T36 of phase 4; planning/design/batch-3, connect.twenty and form.action.twenty), from the
// first page to the person there, as a browser does it. What is saved, refused and said is in twenty_*_test.go, every state
// of the pages in support/pages.ts, and that each thing is done with a script and without one in support/actions.ts.

/** What goes where: each row as it reads, "name to Name". */
async function goes(page: Page): Promise<string[]> {
  const chosen = await main(page).getByRole('combobox').evaluateAll((all) => all.map((one) => (one as HTMLSelectElement).selectedOptions[0]!.text.trim()));
  return chosen.flatMap((from, n) => (n % 2 ? [] : [`${from} to ${chosen[n + 1]}`]));
}

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, () => {
      test.use({ ...inOwnApp, javaScriptEnabled, viewport: size });

      test('ACT-AC2, ACT-AC16, connect.twenty.fields: from the list to a person in Twenty', async ({ page }) => {
        await aTwenty(async (twenty) => {
          await signIn(page);
          const id = await newForm(page, { name: 'Quote request' });
          await choose(page, id, [['name', 'text', true], ['email', 'email', true], ['company', 'text', false], ['quantity', 'number', false], ['message', 'long', false]]);
          await page.goto(`/admin/forms/${id}/after/new`);
          await main(page).getByRole('link', { name: /^Save in Twenty/ }).click();

          await expect(field(page, 'Address of your Twenty')).toHaveValue('https://api.twenty.com');
          await expect(field(page, 'API key')).toHaveAttribute('type', 'password');
          await field(page, 'Address of your Twenty').fill(twenty.at);
          await field(page, 'API key').fill('zz-other.key.typed');
          await button(page, 'Connect').click();
          await expect(field(page, 'API key'), 'a wrong key is said at its field').toHaveAttribute('aria-invalid', 'true');
          await expect(field(page, 'API key'), 'and does not come back').toHaveValue('');
          await expect(field(page, 'Address of your Twenty'), 'what was typed stays').toHaveValue(twenty.at);
          await expectNoSidewaysScroll(page);
          await field(page, 'API key').fill(twenty.key);
          await button(page, 'Connect').click();

          await says(page, 'Connected to Twenty.');
          expect(await goes(page)).toEqual(['name to Name', 'email to Email', 'company to Company', 'quantity to Do not save', 'message to Note']);
          await expectNoSidewaysScroll(page);
          await main(page).getByRole('combobox').nth(7).selectOption({ label: 'Job Title' });
          await button(page, 'Save').click();
          await expect(steps(page)).toHaveCount(1);
          await expect(steps(page)).toContainText('Save the person in Twenty');
          await expect(steps(page)).toContainText('5 fields');

          await write(page, id, [{ name: 'Ada Lovelace', email: 'ada@example.com', company: 'Acme', quantity: '4', message: 'Hello.' }]);
          await expect.poll(() => twenty.people()).toEqual(['Ada Lovelace <ada@example.com>']);
          await page.goto(`/admin/forms/${id}`);
          await page.goto((await rows(page).first().getByRole('link').first().getAttribute('href'))!); // with a script it opens beside the list
          await expect(whatHappened(page).filter({ hasText: 'Twenty' })).toHaveCount(1);
        });
      });
    });
  }
}

test.describe('with JavaScript on', () => {
  test.use(inOwnApp);

  test('ACT-AC3: what goes where is not left without a question once something was changed', async ({ page }) => {
    await aTwenty(async (twenty) => {
      await signIn(page);
      const id = await newForm(page, { name: 'Quote request' });
      await page.goto(`/admin/forms/${id}/after/new/twenty`);
      await field(page, 'Address of your Twenty').fill(twenty.at);
      await field(page, 'API key').fill(twenty.key);
      await button(page, 'Connect').click();
      await says(page, 'Connected to Twenty.');
      await main(page).getByRole('combobox').nth(1).selectOption({ label: 'Do not save' });
      const asked: string[] = [];
      page.on('dialog', (dialog: Dialog) => { asked.push(dialog.type()); return dialog.dismiss(); });
      await page.getByRole('link', { name: 'All actions' }).click({ noWaitAfter: true });
      await expect.poll(() => asked, 'asked before it is lost').toEqual(['beforeunload']);
      expect(await goes(page)).toContain('name to Do not save');
    });
  });
});
