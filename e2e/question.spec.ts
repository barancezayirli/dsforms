import type { Locator, Page } from '@playwright/test';
import { naming } from './support/naming.ts';
import { drawer, heldPanel, main } from './support/parts.ts';
import type { Seeded } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, test } from './support/test.ts';

// The question before something that can't be undone (T5-AC2, design §3a): what is sent, and when. No request that
// changes something reaches the app here: it is counted and answered with "nothing new" (204), which leaves the page
// open, so that the same button can be pressed again.

interface Sent {
  to: string;
  fields: [string, string][];
}

/** What a question is to send, where a part of it may be said by what it is like. */
type Expected = { [K in keyof Sent]: Sent[K] | ReturnType<typeof expect.stringMatching> };

interface Asks {
  name: string;
  path: (d: Seeded) => string;
  /** What is done on the page before the button can be pressed. */
  before?: (page: Page, d: Seeded) => Promise<void>;
  button: (page: Page, d: Seeded) => Locator;
  /** Where Enter sends the form from, when that is not the button. */
  enter?: (page: Page) => Locator;
  says: string | RegExp;
  /** The heading over it. Most questions have none. */
  title?: (d: Seeded) => string | RegExp;
  yes: string | RegExp;
  sends: (d: Seeded) => Expected;
}

const tick = (page: Page, who: string) => page.getByRole('row').filter({ hasText: who }).locator('label').click();

const all: Asks[] = [
  {
    name: 'a button in its form',
    path: (d) => `/admin/forms/${d.form.id}`,
    button: (page) => page.getByRole('row').getByRole('button', { name: 'Delete submission' }),
    says: 'Delete this submission? This cannot be undone.',
    yes: naming('Delete submission from ', 'A visitor'),
    sends: (d) => ({ to: `/admin/submissions/${d.message.id}/delete`, fields: [] }),
  },
  {
    name: 'the button over a list of messages, outside its form',
    path: (d) => `/admin/forms/${d.form.id}`,
    before: (page) => tick(page, 'A visitor'),
    button: (page) => main(page).getByRole('button', { name: 'Delete', exact: true }),
    says: 'Delete 1 submission? This cannot be undone.',
    yes: 'Delete',
    sends: (d) => ({ to: `/admin/forms/${d.form.id}/submissions/bulk-delete`, fields: [['ids', d.message.id]] }),
  },
  {
    name: 'the button over the held messages, outside its form',
    path: () => '/admin/quarantine',
    before: (page, d) => tick(page, d.form.name),
    button: (page) => page.locator('.bar').getByRole('button', { name: 'Delete', exact: true }),
    says: 'Delete 1 held submission? This cannot be undone.',
    yes: 'Delete',
    // The bar gives messages back too, so what it sends says which of the two.
    sends: (d) => ({ to: expect.stringMatching(/^\/admin\/quarantine\//), fields: expect.arrayContaining([['ids', d.held.id]]) }),
  },
  {
    name: 'the button of the held message that is open', // GRD-D8
    path: (d) => `/admin/quarantine?sel=${d.held.id}`,
    button: (page) => heldPanel(page).getByRole('button', { name: 'Delete', exact: true }),
    says: 'Delete this submission permanently?',
    yes: 'Delete',
    sends: (d) => ({ to: '/admin/quarantine/delete', fields: [['ids', d.held.id]] }),
  },
  {
    name: 'the button that empties the quarantine', // GRD-AC23
    path: () => '/admin/quarantine',
    button: (page) => page.getByRole('button', { name: 'Empty quarantine' }),
    says: /^.*\b1 held submission\b.* This cannot be undone\.$/,
    yes: 'Empty quarantine',
    // What was shown goes along, and nothing but that is deleted (T11 A2).
    sends: () => ({ to: '/admin/quarantine/empty', fields: expect.arrayContaining([[expect.any(String), '1']]) }),
  },
  {
    name: 'a form in the side panel',
    path: (d) => `/admin/forms/${d.form.id}`,
    before: (page) => page.getByRole('link', { name: 'A visitor' }).click(),
    button: (page) => drawer(page).getByRole('button', { name: 'Delete submission' }),
    says: 'Delete this submission? This cannot be undone.',
    yes: 'Delete submission',
    sends: (d) => ({ to: `/admin/submissions/${d.message.id}/delete`, fields: [] }),
  },
  {
    name: 'the button that deletes a form with all its messages', // GRD-AC26
    path: (d) => `/admin/forms/${d.form.id}/edit`,
    button: (page) => page.getByRole('button', { name: 'Delete form' }),
    title: (d) => naming('Delete ', d.form.name, '?'),
    says: 'Its 2 submissions go with it, and the address stops working. This cannot be undone.', // one in the inbox, one held
    yes: 'Delete form',
    sends: (d) => ({ to: `/admin/forms/${d.form.id}/delete`, fields: [] }),
  },
  {
    name: 'the button that deletes a waitlist with its people', // GRD-AC27
    path: (d) => `/admin/waitlists/${d.waitlist.id}/edit`,
    button: (page) => page.getByRole('button', { name: 'Delete waitlist' }),
    title: (d) => naming('Delete ', d.waitlist.name, '?'),
    says: /^Its 1 signup .*This can't be undone\.$/,
    yes: 'Delete waitlist',
    sends: (d) => ({ to: `/admin/waitlists/${d.waitlist.id}/delete`, fields: [] }),
  },
  {
    name: 'an email to a waitlist, whose question is on the button',
    path: (d) => `/admin/waitlists/${d.waitlist.id}/broadcast`,
    before: async (page) => {
      await page.getByLabel('Subject').fill('We open');
      await page.getByLabel('Text').fill('Today.');
    },
    button: (page) => page.getByRole('button', { name: 'Send to 1 person' }),
    enter: (page) => page.getByLabel('Subject'),
    title: () => 'Send to 1 person?', // GRD-AC27
    says: naming('“', 'We open', "” goes out now. You can't take it back."),
    yes: 'Send to 1 person',
    sends: (d) => ({ to: `/admin/waitlists/${d.waitlist.id}/broadcast`, fields: expect.arrayContaining([['subject', 'We open'], ['body', 'Today.'], [expect.any(String), '1']]) }), // with the number that was shown
  },
];

/** Opens the page, ready for the button to be pressed, and returns what is sent from then on. */
async function ready(page: Page, it: Asks, d: Seeded): Promise<Sent[]> {
  await signIn(page);
  await page.goto(it.path(d));
  await it.before?.(page, d);
  await expect(it.button(page, d)).toBeEnabled();
  const sent: Sent[] = [];
  await page.route('**/*', async (route) => {
    const request = route.request();
    if (request.method() !== 'POST') return route.fallback();
    sent.push({ to: new URL(request.url()).pathname, fields: [...new URLSearchParams(request.postData() ?? '')] });
    await route.fulfill({ status: 204 });
  });
  return sent;
}

for (const by of ['the mouse', 'Enter'] as const) {
  test.describe(`T5-AC2: it asks first, and only a yes sends, once, by ${by}`, () => {
    const use = async (what: Locator) => {
      if (by === 'the mouse') return what.click();
      await what.focus();
      await what.press('Enter');
    };
    for (const it of all) {
      test(it.name, async ({ page, seeded }) => {
        const sent = await ready(page, it, seeded);
        const question = page.getByRole('dialog').filter({ has: page.getByText(it.says) });
        const answer = (name: string | RegExp) => question.getByRole('button', { name, exact: true });
        const press = async (when: string) => {
          await use(by === 'Enter' && it.enter ? it.enter(page) : it.button(page, seeded));
          await expect(question, `it asks, ${when}`).toBeVisible();
          await expect(question.getByRole('heading'), 'its title').toHaveText(it.title ? [it.title(seeded)] : []);
          await expect(answer('Cancel'), 'Enter alone deletes nothing').toBeFocused();
        };

        await press('at first');
        await expect(question.getByRole('button'), 'as in the pictures').toHaveText([it.yes, 'Cancel']);
        const [yes, no] = [(await answer(it.yes).boundingBox())!, (await answer('Cancel').boundingBox())!];
        expect(yes.x + yes.width, `"${it.yes}" stands before "Cancel"`).toBeLessThanOrEqual(no.x);
        await use(answer('Cancel'));
        await expect(question).toBeHidden();
        const opener = by === 'Enter' && it.enter ? it.enter(page) : it.button(page, seeded);
        await expect(opener, 'ORG-AC33: the focus is where it was, after "Cancel"').toBeFocused();
        expect(sent, 'sent after "Cancel"').toEqual([]);

        await press('after "Cancel"');
        await page.keyboard.press('Escape');
        await expect(question).toBeHidden();
        await expect(opener, 'ORG-AC33: the focus is where it was, after Escape').toBeFocused();
        expect(sent, 'sent after Escape').toEqual([]);

        await press('after Escape');
        expect(sent, 'sent before the answer').toEqual([]);
        await use(answer(it.yes));
        await expect.poll(() => sent.length, 'sent after a yes').toBe(1);
        await expect(question).toBeHidden();

        // Still open, since the answer was "nothing new". A second one sent with the first is counted by now too.
        await press('after a yes');
        await use(answer('Cancel'));
        await expect(question).toBeHidden();
        expect(sent, 'sent in all').toEqual([it.sends(seeded)]);
      });
    }
  });
}

for (const [missing, without] of [
  ['showModal', () => Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')],
  ['requestSubmit', () => Reflect.deleteProperty(HTMLFormElement.prototype, 'requestSubmit')],
] as const) {
  test.describe(`T5-AC2: in a browser without ${missing} its own box asks, and only a yes sends, once`, () => {
    for (const it of all) {
      test(it.name, async ({ page, seeded }) => {
        await page.addInitScript(without);
        const sent = await ready(page, it, seeded);
        let yes = false;
        const asked: string[] = [];
        page.on('dialog', async (box) => {
          asked.push(box.message());
          await (yes ? box.accept() : box.dismiss());
        });
        // That box has no heading, so it says the title too: which form it is must not be lost.
        const words = [it.title?.(seeded), it.says].filter((w) => w !== undefined).map((w) => (typeof w === 'string' ? w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') : w.source.replace(/^\^|\$$/g, '')));
        const says = expect.stringMatching(new RegExp(`^${words.join('\\s+')}$`));

        await it.button(page, seeded).click();
        expect(asked, 'asked at first').toEqual([says]);
        yes = true;
        expect(sent, 'sent after a no').toEqual([]);
        await it.button(page, seeded).click();
        expect(asked, 'asked after a no').toEqual([says, says]);
        await expect.poll(() => sent.length, 'sent after a yes').toBe(1);
        yes = false;
        await it.button(page, seeded).click();
        expect(asked, 'asked after a yes').toEqual([says, says, says]);
        expect(sent, 'sent in all').toEqual([it.sends(seeded)]);
      });
    }
  });
}

test('T5-AC2: pressed again at once after a no it asks again, and a yes sends once', async ({ page, seeded }) => {
  const [it] = all;
  const sent = await ready(page, it, seeded);
  const question = page.getByRole('dialog').filter({ has: page.getByText(it.says) });
  const button = it.button(page, seeded);
  // All in one go: the browser tells of the first closing only when the question is open again.
  await button.evaluate(async (b: HTMLButtonElement) => {
    b.click();
    const box = document.querySelector<HTMLDialogElement>('dialog[open]')!;
    const closed = new Promise((told) => box.addEventListener('close', told, { once: true }));
    [...box.querySelectorAll('button')].find((no) => no.textContent === 'Cancel')!.click();
    b.click();
    await closed;
  });
  await expect(question, 'it is still asking').toBeVisible({ timeout: 1_000 });
  expect(sent, 'sent before the answer').toEqual([]);
  await question.getByRole('button', { name: it.yes, exact: true }).click();
  await expect.poll(() => sent.length, 'sent after a yes').toBe(1);
  await button.click();
  await question.getByRole('button', { name: 'Cancel' }).click();
  await expect(question).toBeHidden();
  expect(sent, 'sent in all').toEqual([it.sends(seeded)]);
});

test('T5-AC2: a button with no name of its own is answered with "Confirm", not with the last question\'s words', async ({ page, seeded }) => {
  const [it] = all;
  await ready(page, it, seeded);
  const question = page.getByRole('dialog').filter({ has: page.getByText(it.says) });
  const button = await it.button(page, seeded).elementHandle();
  await button!.click();
  await expect(question.getByRole('button', { name: it.yes, exact: true })).toBeVisible();
  await question.getByRole('button', { name: 'Cancel' }).click();
  await expect(question).toBeHidden();
  await button!.evaluate((b) => {
    for (const name of ['aria-label', 'title']) b.removeAttribute(name);
  });
  await button!.click();
  await expect(question.getByRole('button')).toHaveText(['Confirm', 'Cancel']);
});

test('GRD-AC26: a question without a title does not show the title of the one before it', async ({ page, seeded }) => {
  const it = all.find((one) => one.title)!;
  await ready(page, it, seeded);
  await it.button(page, seeded).click();
  const question = page.getByRole('dialog');
  await expect(question.getByRole('heading')).toHaveText(it.title!(seeded));
  await question.getByRole('button', { name: 'Cancel' }).click();
  await expect(question).toBeHidden();
  await main(page).evaluate((main) => {
    const other = document.createElement('form');
    other.method = 'post';
    other.dataset.confirm = 'Sure?';
    main.append(other);
    other.requestSubmit();
  });
  await expect(question.getByText('Sure?')).toBeVisible();
  await expect(question.getByRole('heading')).toHaveCount(0);
  await expect(question.getByText(it.title!(seeded))).toHaveCount(0);
  await expect(question.getByRole('button')).toHaveText(['Confirm', 'Cancel']);
});
