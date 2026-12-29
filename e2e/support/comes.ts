// What the program does after it has answered (the steps of a form, emails, exports, news of a payment) is on no page
// that was opened before: such a page is loaded again until it is there.
import type { Locator, Page } from '@playwright/test';
import { withoutMarks } from './naming.ts';
import { main } from './parts.ts';
import { expect } from './test.ts';

/**
 * Loads the page, or the one `at` an address, until it says these words or shows this one part, and leaves it open. Each
 * load is looked at once, as the server gave it, so what is said once is still there afterwards. When it never comes the
 * error says `what` was waited for and what the last page had.
 *
 * To wait until something is gone, ask for a part that is there without it (`hasNot`): a page that is another one, or
 * is empty, lacks it too.
 */
export const comes = (page: Page, is: string | RegExp | Locator, { at, what, within = 15_000 }: { at?: string; what?: string; within?: number } = {}) =>
  expect(async () => {
    await (at === undefined ? page.reload() : page.goto(at));
    const says = withoutMarks(await main(page).innerText()).replace(/\s+/g, ' ');
    if (typeof is === 'string') expect(says).toContain(is);
    else if (is instanceof RegExp) expect(says).toMatch(is);
    else expect(await is.isVisible(), `there is no ${is} on the page, which says: ${says}`).toBe(true);
  }, what ?? `loaded again until it is there: ${is}`).toPass({ timeout: within });
