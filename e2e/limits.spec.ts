import type { Locator, Page } from '@playwright/test';
import { expect, test, two } from './support/hosted.ts';
import { bar, main, rows } from './support/parts.ts';
import { looksRight } from './support/state.ts';

// What an owner reads where the plan of Acme has one message a month and one form, in a browser (T10 of phase 2). What is
// stored, sent and refused is tested in hosted_limits_test.go and the files beside it. The numbers are made up.

const ada = 'ada@example.com';
const notices = (page: Page) => main(page).locator('.notice');
/** The messages of a form, and not the days on which others came that wait. */
const messages = (page: Page) => rows(page).filter({ has: page.getByRole('checkbox') });
/** The mark of a notice: a clock where something waits, never the tick of something done. */
const mark = (page: Page) => notices(page).locator('use');
/** The one box of a limit leads an owner to whoever runs the service, with the name of the organization and no more. */
const asksUs = (box: Locator) => expect(box.getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', 'mailto:hello@forms.example?subject=Acme');
/** Sends a message to Acme's form, each from a computer of its own, and says where the visitor is led. */
const writes = async (page: Page, url: string, message: string, n: number) => {
  const answer = await page.request.post(`${url}/f/acme-form`, { form: { message }, headers: { 'X-Forwarded-For': `203.0.113.${n}`, Accept: 'text/html' }, maxRedirects: 0 });
  return `${answer.status()} ${answer.headers().location}`;
};

test.use({ holds: { ...two, limits: { messages: 1, forms: 1 } } });

test('ORG-AC19: the page of a form says how many wait, and shows none of them', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  const last = await writes(page, hosted.url, 'The last one of the month', 1);
  expect(await writes(page, hosted.url, 'One that waits', 2), 'the next visitor is answered as the last one').toBe(last);
  await page.goto(hosted.at('Acme', '/admin/forms/acme-form'));
  await expect(messages(page)).toHaveCount(3); // two that were there, and the last
  await expect(notices(page)).toHaveText(/^\s*1 message waits[\s\S]*\u2068Acme\u2069 used its 1 message of [A-Z][a-z]+\./);
  await asksUs(notices(page));
  await expect(mark(page)).toHaveAttribute('href', '#ph-clock');
  await expect(page.locator('body')).not.toContainText('One that waits');
  await looksRight(page, 'one message waits');
});

for (const javaScriptEnabled of [true, false]) {
  test(`ORG-AC21: two are no spam and one place is left, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, async ({ browserOf, hosted }) => {
    const page = await (await browserOf(ada, { javaScriptEnabled })).newPage();
    await page.goto(hosted.at('Acme', '/admin/quarantine'));
    await expect(rows(page)).toHaveCount(2);
    for (const row of await rows(page).all()) await row.locator('label').click();
    await bar(page).getByRole('button', { name: 'Not spam', exact: true }).click();
    await expect(rows(page)).toHaveCount(0);
    await expect(notices(page)).toHaveText([/^\s*1 message moved to the inbox, 1 waits for room[\s\S]*kept until [A-Z][a-z]+ \d+/]);
    await asksUs(notices(page));
    await expect(mark(page)).toHaveAttribute('href', '#ph-clock');
    if (javaScriptEnabled) await looksRight(page, 'one is back and one waits');
  });
}

test('ORG-AC21: a held message over the allowance shows why it was held, and not what it says', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(ada)).newPage();
  for (const [n, words] of ['can be read', 'is hidden from them'].entries()) await writes(page, hosted.url, `[url=http://example.com]look[/url] ${words}`, n + 1);
  await page.goto(hosted.at('Acme', '/admin/quarantine'));
  await expect(rows(page)).toHaveCount(4); // two that were there, and these
  await rows(page).first().getByRole('link').first().click();
  const panel = page.locator('#held-panel');
  await expect(panel.locator('.held-card')).toBeVisible();
  // They came within one second, so either may stand first.
  if (await panel.getByText('can be read').count()) await rows(page).nth(1).getByRole('link').first().click();
  await expect(panel).toContainText('Text and sender are hidden');
  await expect(panel).toContainText('"Not spam" moves it to the inbox if a place is left this month. If not, it waits.');
  await expect(panel).not.toContainText('Restoring moves');
  await asksUs(panel);
  await expect(panel).toContainText('Link markup');
  await expect(page.locator('body')).not.toContainText('is hidden from them');
  await expect(panel.getByRole('button', { name: /sender|address/i })).toHaveCount(0);
  await looksRight(page, 'a hidden message');
});

test('ORG-AC25, waitlist.write.plan: without emails to waitlists the box stands in place of the form', async ({ browserOf, hosted }) => {
  hosted.allows({ waitlistMail: false });
  const page = await (await browserOf(ada)).newPage();
  await page.goto(hosted.at('Acme', '/admin/waitlists/acme-list/broadcast'));
  await expect(main(page)).toContainText('Email is not in your plan');
  await expect(main(page)).toContainText('2 people on this list');
  await expect(main(page)).toContainText('You can still export them.');
  await asksUs(main(page));
  await expect(main(page).getByRole('textbox')).toHaveCount(0);
  await expect(main(page).getByRole('button', { name: /send/i })).toHaveCount(0);
  await looksRight(page, 'waitlist.write.plan');
});

test('ORG-AC25: a box among the fields stands as far from the next one as they do from each other', async ({ browserOf, hosted }) => {
  hosted.allows({ notices: false, waitlistMail: false, forms: 100 });
  const page = await (await browserOf(ada)).newPage();
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    for (const path of ['/admin/forms/new', '/admin/forms/acme-form/edit', '/admin/waitlists/acme-list/edit']) {
      await page.goto(hosted.at('Acme', path));
      const box = notices(page).filter({ hasText: 'Email is not in your plan' });
      await expect(box, path).toHaveCount(1);
      const gaps = await box.evaluate((el) => {
        const parts = [...el.parentElement!.children];
        const from = parts.indexOf(el);
        const gap = (n: number) => Math.round(parts[n + 1].getBoundingClientRect().top - parts[n].getBoundingClientRect().bottom);
        return { classes: [1, 2].map((n) => parts[from + n].classList.contains('field')), box: gap(from), fields: gap(from + 1) };
      });
      expect(gaps.classes, `${path}: two fields follow the box`).toEqual([true, true]);
      expect(gaps.fields, `${path} at ${width}: a gap to compare with`).toBeGreaterThan(8);
      expect(gaps.box, `${path} at ${width}: under the box, as under a field`).toBe(gaps.fields);
    }
  }
});

test('ORG-AC18, form.new.limit: the last place goes while a form is typed, and nothing typed is lost', async ({ browserOf, hosted }) => {
  hosted.allows({ forms: 2 });
  const page = await (await browserOf(ada)).newPage();
  await page.goto(hosted.at('Acme', '/admin/forms/new'));
  await main(page).getByLabel('Name', { exact: true }).fill('One too many');
  hosted.allows({ forms: 1 });
  await main(page).getByRole('button', { name: /create/i }).click();
  await expect(notices(page)).toHaveText(/^\s*You use 1 of 1 form(?!s)/);
  await asksUs(notices(page));
  await expect(main(page).getByLabel('Name', { exact: true }), 'what was typed').toHaveValue('One too many');
  await looksRight(page, 'form.new.limit, refused');
  await page.goto(hosted.at('Acme', '/admin/forms/new'));
  await expect(notices(page)).toHaveText(/^\s*You use 1 of 1 form(?!s)/);
  await expect(main(page).getByLabel('Name', { exact: true }), 'nothing to fill in for nothing').toHaveCount(0);
  await looksRight(page, 'form.new.limit');
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await expect(main(page)).toContainText('Acme quotes');
  await expect(main(page)).not.toContainText('One too many');
});

// What waits, as it was stored days ago. Each day is kept for a month: one of 27 days ago has one to four days left.
test.describe('with messages that wait since some days', () => {
  const waits = [{ daysAgo: 27, many: 9 }, { daysAgo: 1, many: 15 }, { daysAgo: 0, many: 18 }];
  test.use({ holds: { organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: 'mia@example.com', role: 'member' }], forms: [{ id: 'acme-form', name: 'Acme quotes', messages: ['There already'], waits }, { id: 'acme-other', name: 'Acme parts' }], waitlists: [{ id: 'acme-list', name: 'Acme launch', people: ['one@acme.example'], waits: [{ daysAgo: 2, many: 7 }] }] },
  ] } });

  test('limit.waiting.close, .some and .waitlist: how many, by day, and which go first', async ({ browserOf, hosted }) => {
    test.slow();
    const page = await (await browserOf(ada)).newPage();
    await page.goto(hosted.at('Acme', '/admin/forms/acme-form'));
    await expect(notices(page)).toHaveText([/^\s*42 messages are waiting[\s\S]*9 messages are deleted (in [1-4] days?|today)/]);
    await expect(mark(page)).toHaveAttribute('href', '#ph-clock');
    await asksUs(notices(page));
    const days = main(page).getByRole('table').filter({ hasText: 'Came on' });
    await expect(days.getByRole('columnheader')).toHaveText(['Came on', 'How many', 'Kept until']);
    await expect(days.locator('tbody tr')).toHaveText([/18 messages/, /15 messages/, /9 messages[\s\S]*(in [1-4] days?|today)/]);
    await expect(page.locator('body')).not.toContainText(/Wanda|One that waits/);
    await looksRight(page, 'limit.waiting.close');

    await page.goto(hosted.at('Acme', '/admin/waitlists/acme-list'));
    await expect(notices(page)).toHaveText([/^\s*7 sign-ups are waiting/]);
    await asksUs(notices(page));
    await expect(page.locator('body')).not.toContainText(/wanda/i);
    await looksRight(page, 'limit.waiting.waitlist');

    for (const path of ['/admin', '/admin/forms']) {
      await page.goto(hosted.at('Acme', path));
      await expect(notices(page), `once for all of Acme, on ${path}`).toHaveText([/^\s*42 messages and 7 sign-ups are waiting/]);
      await asksUs(notices(page));
      await looksRight(page, `what waits, on ${path}`);
    }
    await expect(main(page), 'the form with some says how many').toContainText(/waiting\s*42/);

    await page.goto(hosted.at('Acme', '/admin/forms/acme-other'));
    await expect(notices(page), 'nothing waits for this one').toHaveCount(0);
  });

  test('limit.reached.member: a member reads how many, and whom to ask', async ({ browserOf, hosted }) => {
    const page = await (await browserOf('mia@example.com')).newPage();
    await page.goto(hosted.at('Acme', '/admin/forms/acme-form'));
    await expect(notices(page)).toHaveText([/^\s*42 messages are waiting[\s\S]*Ask ada@example\.com, the owner, for more\.\s*$/]);
    expect(await page.content(), 'the address for an owner').not.toContain('hello@forms.example');
    await looksRight(page, 'limit.reached.member');
  });
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(`after there is more room, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({ holds: { organizations: [
      { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: 'mia@example.com', role: 'admin' }], forms: [{ id: 'acme-form', name: 'Acme quotes', tells: [ada], waits: [{ daysAgo: 1, many: 5 }], cameIn: 5 }] },
    ] } });

    test('ORG-AC20, limit.waiting.released: it is said once to each person', async ({ browserOf, hosted }) => {
      for (const email of [ada, 'mia@example.com']) {
        const page = await (await browserOf(email, { javaScriptEnabled })).newPage();
        const form = hosted.at('Acme', '/admin/forms/acme-form');
        await page.goto(form);
        await expect(notices(page), `to ${email}`).toHaveText([/^\s*5 messages moved to your inbox\. The emails you missed are on their way\.\s*$/]);
        await expect(rows(page)).toHaveCount(5);
        if (javaScriptEnabled) {
          // To open a message has the browser ask for the list again, behind it: the words stay for whoever reads them.
          await rows(page).first().getByRole('link').first().click();
          await expect(page.getByRole('dialog')).toBeVisible();
          await page.keyboard.press('Escape');
          await expect(page.getByRole('dialog')).toHaveCount(0);
          await expect(notices(page), 'still there').toHaveCount(1);
          await looksRight(page, 'limit.waiting.released');
        }
        await page.goto(form);
        await expect(rows(page)).toHaveCount(5);
        await expect(notices(page), 'the second time').toHaveCount(0);
      }
    });
  });
}

test.describe('with long names', () => {
  const owners = ['bartholomew.featherstonehaugh', 'konstantina.papadopoulou-fitzgerald', 'maximilian.von.hohenstein', 'wilhelmina.van.den.broek', 'zebulon.o'].map((name) => ({ email: `${name}@long-names-of-people.example`, role: 'owner' as const }));
  const arabic = 'مكتب الشحن الدولي للخدمات اللوجستية والتخزين والتوزيع'; // 53 of the 60 letters that one may have
  test.use({ holds: { limits: { forms: 1, messages: 1000 }, organizations: [
    { name: arabic, members: [...owners, { email: 'mia@example.com', role: 'admin' }], forms: [{ id: 'long-form', name: 'Rahmenangebot'.repeat(6), waits: [{ daysAgo: 0, many: 2 }] }] },
  ] } });

  test('the box names three of five owners, and keeps to the page', async ({ browserOf, hosted }) => {
    test.slow();
    const page = await (await browserOf('mia@example.com')).newPage();
    for (const path of ['/admin/forms/long-form', '/admin/forms/new', '/admin', '/admin/plan']) {
      await page.goto(hosted.at(arabic, path));
      await expect(notices(page).filter({ hasText: 'and 2 more, an owner, for more.' })).toHaveCount(1);
      await looksRight(page, `long names, ${path}`, { atLeast: 0 });
    }
  });
});
