import { readdirSync, readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { boxesOf, ofAnotherChoice, withoutABox } from './support/choices.ts';
import { phone, wide } from './support/expect.ts';
import { newForm, newWaitlist, tag, write } from './support/made.ts';
import { button, field, main, rowOf, says, steps } from './support/parts.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';
import { aTwenty, connects } from './support/twenty.ts';

// A box that belongs to a choice is there only while that is chosen (F1 of the check of phase 5; planning/design/batch-3
// and batch-9, form.action.*). That none is in sight in any state of any page is in every-page.spec.ts, by support/look.ts.

test('F1: every choice of a page is known, with the boxes that belong to it or as one without', () => {
  const templates = new URL('../templates/', import.meta.url).pathname;
  const there = new Set(readdirSync(templates).flatMap((f) => [...readFileSync(templates + f, 'utf8').matchAll(/<input type="radio" name="([^"]+)"/g)].map((m) => m[1]!)));
  expect(there.size, 'the search finds the choices').toBeGreaterThan(5);
  expect([...there].sort(), 'say in support/choices.ts which boxes belong to it').toEqual([...Object.keys(boxesOf), ...Object.keys(withoutABox)].sort());
});

/** A form with two tags, whose message Ada wrote. */
async function tagged(page: Page): Promise<string> {
  const form = await newForm(page, { name: 'Quote request' });
  await write(page, form, [{ name: 'Ada', message: 'A question' }]);
  await page.goto(`/admin/forms/${form}`);
  const at = await rowOf(page, 'Ada').getByRole('link', { name: 'Ada' }).getAttribute('href');
  await tag(page, /\/submissions\/([^/?]+)/.exec(at!)![1]!, 'sales lead', 'support');
  return form;
}

/** What stands with "Only messages with a tag": the box, and the tags of the form under it. */
async function hasItsBox(page: Page, when: string, there: boolean): Promise<void> {
  await expect(field(page, 'Tag'), `${when}: the box`).toBeVisible({ visible: there });
  await expect(main(page).getByText(/Used on this form: .*sales lead/), `${when}: the tags of the form`).toBeVisible({ visible: there });
  expect(await ofAnotherChoice(page), when).toEqual([]);
}
const every = (page: Page) => main(page).getByText('Every message', { exact: true });
const withATag = (page: Page) => main(page).getByText('Only messages with a tag', { exact: true });

for (const javaScriptEnabled of [true, false]) {
  for (const size of [wide, phone]) {
    test.describe(`with JavaScript ${javaScriptEnabled ? 'on' : 'off'}, at ${size.width}`, () => {
      test.use({ ...inOwnApp, javaScriptEnabled, viewport: size });

      /** Opens the page of a new action, and then of the one that was saved, and chooses for whom it runs. */
      const isAskedOnlyThere = async (page: Page, form: string, kind: string, fills: () => Promise<unknown>) => {
        await page.goto(`/admin/forms/${form}/after/new/${kind}`);
        await expect(main(page).getByRole('radio', { name: 'Every message' })).toBeChecked();
        await hasItsBox(page, 'a new one', false);
        await fills();
        await withATag(page).click();
        await hasItsBox(page, 'with a tag', true);
        await field(page, 'Tag').fill('sales lead');
        await every(page).click();
        await hasItsBox(page, 'every message again', false);
        await withATag(page).click();
        await expect(field(page, 'Tag'), 'what was typed is there still').toHaveValue('sales lead');
        await field(page, 'Tag').fill('');
        await button(page, 'Save action').click();
        await says(page, 'Type a tag, or choose "Every message".');
        await expect(field(page, 'Tag')).toBeVisible();
        await every(page).click();
        await expect(field(page, 'Tag'), 'the mistake goes with its choice').toBeHidden();
        await expect(main(page).getByText('Type a tag, or choose "Every message".')).toBeHidden();
        await button(page, 'Save action').click();
        await says(page, 'Saved.');
        await steps(page).getByRole('link').last().click();
        await hasItsBox(page, 'saved for every message', false);
        await withATag(page).click();
        await field(page, 'Tag').fill('sales lead');
        await button(page, 'Save action').click();
        await says(page, 'Saved.');
        await expect(steps(page).last()).toContainText('only with the tag sales lead');
        await steps(page).getByRole('link').last().click();
        await expect(main(page).getByRole('radio', { name: 'Only messages with a tag' })).toBeChecked();
        await hasItsBox(page, 'saved for a tag', true);
        await expect(field(page, 'Tag')).toHaveValue('sales lead');
      };

      for (const [kind, box, to] of [['email', 'To', 'sales@example.com'], ['webhook', 'Address', 'https://crm.example/hook'], ['slack', undefined, 'https://hooks.example.com/services/zz9f3k'], ['discord', undefined, 'https://discord.example.com/api/zz9f3k'], ['waitlist', undefined, '']] as const) {
        test(`F1, TAG-AC4, form.action.${kind}: a tag is asked for only where the action is for messages with one`, async ({ page }) => {
          await signIn(page);
          const form = await tagged(page);
          if (kind === 'waitlist') await newWaitlist(page, { name: 'Launch' });
          await isAskedOnlyThere(page, form, kind, async () => {
            if (kind === 'waitlist') await main(page).getByRole('combobox').selectOption({ label: 'Launch' });
            else await (box ? field(page, box) : main(page).locator('[name="target"]')).fill(to);
          });
        });
      }

      test('F1, TAG-AC4, form.action.twenty: so it is for Twenty', async ({ page }) => {
        await aTwenty(async (twenty) => {
          await signIn(page);
          const form = await tagged(page);
          await connects(page, twenty);
          await isAskedOnlyThere(page, form, 'twenty', async () => undefined);
        });
      });

      test('F1, ACT-AC3, form.action.page: an address is asked for only where visitors land on a page of your own', async ({ page }) => {
        await signIn(page);
        const form = await newForm(page, { name: 'Quote request' });
        await page.goto(`/admin/forms/${form}/after/new/page`);
        const asks = async (when: string, there: boolean) => {
          await expect(field(page, 'Address'), when).toBeVisible({ visible: there });
          expect(await ofAnotherChoice(page), when).toEqual([]);
        };
        await main(page).getByText('Our thank-you page', { exact: true }).click();
        await asks('ours', false);
        await main(page).getByText('A page of your own', { exact: true }).click();
        await asks('a page of your own', true);
        await button(page, 'Save action').click();
        await expect(field(page, 'Address'), 'without an address').toHaveAttribute('aria-invalid', 'true');
        await asks('with a mistake', true);
        await main(page).getByText('Our thank-you page', { exact: true }).click();
        await asks('ours again', false);
      });
    });
  }
}

test.describe('with the keyboard', () => {
  test.use(inOwnApp);
  test('F1: the box comes and goes with the arrows, and Tab goes to it only while it is there', async ({ page }) => {
    await signIn(page);
    const form = await tagged(page);
    await page.goto(`/admin/forms/${form}/after/new/webhook`);
    await main(page).getByRole('radio', { name: 'Every message' }).focus();
    await page.keyboard.press('Tab');
    await expect(button(page, 'Save action')).toBeFocused();
    await main(page).getByRole('radio', { name: 'Every message' }).focus();
    await page.keyboard.press('ArrowDown');
    await expect(field(page, 'Tag')).toBeVisible();
    await page.keyboard.press('Tab');
    await expect(field(page, 'Tag')).toBeFocused();
  });
});
