import type { Locator, Page } from '@playwright/test';
import { expect, ofSuspending, test as ofTheService, type Hosted } from './support/hosted.ts';
import { expectNoSidewaysScroll, phone } from './support/expect.ts';
import { wordsOn } from './support/program.ts';
import { tabInto } from './support/read.ts';
import { main, says } from './support/parts.ts';
import { drawn, fillIn, press, setUp, stillTyped } from './support/ready.ts';
import { notComeTo } from './support/seen.ts';
import { deletesForm, first, form, list, people, second, world } from './support/service-pages.ts';

// What somebody on a website sees whose form or waitlist belongs to an organization that was suspended since they opened
// the page (T62 of phase 6, LCH-R14, design E6). That nothing is kept is asked in hosted_suspended_test.go.

const test = ofTheService.extend<{ visitor(scripts: boolean): Promise<Page> }>({
  holds: world,
  visitor: async ({ browser }, use) => {
    const all: Page[] = [];
    await use(async (javaScriptEnabled) => {
      all.push(await (await browser.newContext({ javaScriptEnabled })).newPage());
      return all.at(-1)!;
    });
    await Promise.all(all.map((page) => page.context().close()));
  },
});

const wrote = { Name: 'Kenji Sato', Email: 'zz.kenji@example.com', Message: 'I need boxes.' };

/** The ready-made form of the first organization, open in the browser of a visitor and filled in. Then it is suspended. */
async function suspendedMeanwhile(hosted: Hosted, asOwner: Page, page: Page): Promise<void> {
  await setUp(asOwner, form.id, drawn, hosted.at(first, `/admin/forms/${form.id}/ready`));
  await page.goto(`${hosted.url}/f/${form.id}/form`);
  await fillIn(page, wrote);
  hosted.suspends(first);
}

test('LCH-R14: a form that was open as it was suspended says that it is closed, and not to try again', async ({ hosted, browserOf, visitor, allowStatus }) => {
  allowStatus(403);
  const page = await visitor(true);
  await suspendedMeanwhile(hosted, await (await browserOf(people.owner)).newPage(), page);
  await press(page).click();
  await expect(page.getByText('This form is closed').filter({ visible: true }).first()).toBeVisible();
  await expect(page.getByText(/try again|went wrong/i).filter({ visible: true })).toHaveCount(0);
  await stillTyped(page, wrote);
});

test('LCH-R14: the same without a script, on a page of its own', async ({ hosted, browserOf, visitor, allowStatus }) => {
  allowStatus(403);
  const page = await visitor(false);
  await suspendedMeanwhile(hosted, await (await browserOf(people.owner)).newPage(), page);
  await press(page).click();
  await expect(page.getByRole('heading', { name: 'This form is closed' })).toBeVisible();
  await expect(page.getByText(/try again|went wrong/i)).toHaveCount(0);
});

for (const scripts of [true, false]) {
  test(`LCH-R14: a waitlist on a website says that it is closed, scripts ${scripts}`, async ({ hosted, visitor, allowStatus }) => {
    allowStatus(403);
    const page = await visitor(scripts);
    await page.setContent(`<form method="post" action="${hosted.url}/w/${list.id}"><input type="email" name="email" aria-label="Email"><button>Join</button></form>`);
    await page.getByLabel('Email').fill('zz.kenji@example.com');
    hosted.suspends(first);
    await page.getByRole('button', { name: 'Join' }).click();
    await expect(page.getByRole('heading', { name: 'This list is closed' })).toBeVisible();
    await expect(page.getByText(/try again|went wrong/i)).toHaveCount(0);
  });
}

test('org.suspended: the card, its buttons and the line at its foot are as wide and as far apart as drawn', async ({ hosted, browserOf, allowStatus }) => {
  allowStatus(403);
  hosted.suspends(first);
  const page = await (await browserOf(people.owner)).newPage();
  const box = async (name: string | RegExp, role: 'link' | 'button' = 'link') => (await page.getByRole(role, { name }).boundingBox())!;
  for (const width of [320, 390, 768, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(hosted.at(first, '/admin'));
    if (width >= 768) expect((await page.locator('.bare .card').boundingBox())!.width, `the card at ${width}`).toBe(430);
    const [writes, takes] = [await box('Write to us'), await box('Export everything')];
    expect(takes.y - writes.y - writes.height, `between the buttons at ${width}`).toBeCloseTo(18, 0);
    const foot = { change: page.getByRole('link', { name: 'Change organization' }), out: page.getByRole('button', { name: 'Sign out' }) };
    for (const [name, one] of Object.entries(foot)) {
      await expect(one, `${name} at ${width}`).toHaveCSS('font-size', '13px');
      await expect(one, `${name} at ${width}`).toHaveCSS('font-weight', '400');
    }
  }
});

for (const [who, sentence] of [['owner', 'We sent the reason to'], ['member', 'what happened']] as const) {
  test(`UI2, org.suspended: the mark after an address stands beside its last letter, for the ${who}`, async ({ hosted, browserOf, allowStatus }) => {
    allowStatus(403);
    hosted.suspends(first);
    const page = await (await browserOf(people[who])).newPage();
    for (const width of [390, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(hosted.at(first, '/admin'));
      const words = page.getByRole('main').locator('p', { hasText: sentence });
      await expect(words.locator('strong'), `at ${width}`).toHaveText(people.owner);
      // The address there is, and every shorter one: one of them ends just where the line does.
      const alone = await words.evaluate((p) => {
        const strong = p.querySelector('strong')!;
        const whole = strong.textContent!;
        const box = (text: Node, at: number) => {
          const range = document.createRange();
          range.setStart(text, at);
          range.setEnd(text, at + 1);
          return range.getBoundingClientRect();
        };
        const mark = strong.nextSibling;
        if (!mark || !/^[.,]/.test(mark.textContent ?? '')) return [`no full stop and no comma after the address, but ${JSON.stringify(mark?.textContent)}`];
        const wrong: string[] = [];
        for (let length = whole.length; length > 12; length--) {
          strong.textContent = whole.slice(-length);
          const text = strong.firstChild!;
          const [last, after] = [box(text, length - 1), box(mark, 0)];
          if (Math.abs(last.bottom - after.bottom) > last.height / 2 || after.left < last.right - 2) wrong.push(`${length} letters`);
        }
        return wrong;
      });
      expect(alone, `addresses whose mark stands alone, at ${width}`).toEqual([]);
      await expectNoSidewaysScroll(page);
    }
  });
}

for (const javaScriptEnabled of [true, false]) {
  test(`LCH-R14, ORG-AC13: a member leaves from the closed page of a phone, by the keyboard, scripts ${javaScriptEnabled}`, async ({ hosted, browserOf, allowStatus }) => {
    allowStatus(403);
    hosted.suspends(first);
    const page = await (await browserOf(people.member, { javaScriptEnabled, viewport: phone })).newPage();
    const asked = javaScriptEnabled ? page.getByRole('dialog') : page.getByRole('main');
    const asks = async () => {
      const leave = page.getByRole('button', { name: /^Leave/ });
      await expect(leave).toBeVisible();
      await tabInto(page, leave);
      await page.keyboard.press('Enter');
      await expect(asked.getByText('You lose access at once')).toBeVisible();
      await expectNoSidewaysScroll(page);
    };
    await page.goto(hosted.at(first, '/admin'));
    await asks();
    await tabInto(page, asked.getByRole(javaScriptEnabled ? 'button' : 'link', { name: 'Cancel' }));
    await page.keyboard.press('Enter');
    await expect(page.getByRole('heading', { name: /is suspended$/ }), 'after "Cancel"').toBeVisible();
    await asks();
    await tabInto(page, asked.getByRole('button', { name: /^Leave/ }));
    await page.keyboard.press('Enter');
    await expect(page, 'in the other one').toHaveURL(new RegExp(`${hosted.at(second)}$`));
    await says(page, `You left ${first}.`);
  });
}

test.describe('its forms, deleted one by one', () => {
  const [wide, never] = [{ id: 'zz-wide', name: 'W'.repeat(200), messages: ['The only one'] }, { id: 'zz-never', name: 'Never used' }];
  test.use({ holds: { ...world, organizations: world.organizations.map((one, n) => (n ? one : { ...one, forms: [form, wide, never] })) } });

  for (const [who, javaScriptEnabled] of [['owner', true], ['admin', true], ['admin', false]] as const) {
    test(`LCH-R18, LCH-AC17: the ${who} deletes them on a phone, by the keyboard, scripts ${javaScriptEnabled}`, async ({ hosted, browserOf, allowStatus }) => {
      allowStatus(403);
      hosted.suspends(first);
      const page = await (await browserOf(people[who], { javaScriptEnabled, viewport: phone })).newPage();
      const asked = javaScriptEnabled ? page.getByRole('dialog') : main(page);
      const asks = async (id: string, question: string) => {
        await tabInto(page, deletesForm(page, id));
        await page.keyboard.press('Enter');
        await expect(asked.getByText(question)).toBeVisible();
        await expectNoSidewaysScroll(page);
      };
      const saysYes = async () => {
        await tabInto(page, asked.getByRole('button', { name: 'Delete form', exact: true }));
        await page.keyboard.press('Enter');
        await says(page, 'Form deleted.');
        await expect(page, 'back on the list').toHaveURL(hosted.url + hosted.at(first, '/admin/organization/forms'));
      };
      await page.goto(hosted.at(first, '/admin'));
      await expect(page.getByRole('link', { name: 'Delete a form', exact: true })).toBeVisible();
      await tabInto(page, page.getByRole('link', { name: 'Delete a form', exact: true }));
      await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: 'Delete a form' })).toBeVisible();
      await expectNoSidewaysScroll(page);

      await asks(wide.id, 'Its 1 submission goes with it');
      await tabInto(page, asked.getByRole(javaScriptEnabled ? 'button' : 'link', { name: 'Cancel' }));
      await page.keyboard.press('Enter');
      await expect(deletesForm(page, wide.id), 'after "Cancel"').toBeVisible();
      await asks(wide.id, 'Its 1 submission goes with it');
      await saysYes();
      await expect(deletesForm(page, wide.id)).toHaveCount(0);
      for (const one of [form, never]) await expect(deletesForm(page, one.id), `${one.name} is there`).toBeVisible();

      await asks(form.id, 'Its 4 submissions go with it');
      await saysYes();
      await asks(never.id, 'The address stops working');
      await saysYes();
      await says(page, 'No forms');
      await tabInto(page, page.getByRole('link', { name: 'Go back', exact: true }));
      await page.keyboard.press('Enter');
      await expect(page.getByRole('heading', { name: /is suspended$/ })).toBeVisible();
    });
  }

  test('LCH-R18, design E6: each button stands at the end of its card, whatever the name', async ({ hosted, browserOf, allowStatus }) => {
    allowStatus(403);
    hosted.suspends(first);
    const page = await (await browserOf(people.owner)).newPage();
    await page.goto(hosted.at(first, '/admin/organization/forms'));
    for (const width of [320, 390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      for (const one of [form, wide, never]) {
        await expect(deletesForm(page, one.id)).toBeVisible();
        const gap = await deletesForm(page, one.id).evaluate((el) => {
          const card = el.closest('.card')!;
          const { paddingRight, borderRightWidth } = getComputedStyle(card);
          return Math.round(card.getBoundingClientRect().right - parseFloat(paddingRight) - parseFloat(borderRightWidth) - el.getBoundingClientRect().right);
        });
        expect.soft(Math.abs(gap), `px between the button of "${one.name.slice(0, 10)}" and the end of its line, at ${width}`).toBeLessThanOrEqual(1);
      }
    }
  });

  test('LCH-R18: opened again in between, the button on the page that is still open deletes, and leads to the forms', async ({ hosted, browserOf, allowStatus }) => {
    allowStatus(403);
    hosted.suspends(first);
    const page = await (await browserOf(people.admin)).newPage();
    await page.goto(hosted.at(first, '/admin/organization/forms'));
    await expect(deletesForm(page, wide.id)).toBeVisible();
    await deletesForm(page, wide.id).click();
    hosted.restores(first);
    await page.getByRole('dialog').getByRole('button', { name: 'Delete form', exact: true }).click();
    await says(page, 'Form deleted.');
    await expect(page).toHaveURL(hosted.url + hosted.at(first, '/admin/forms'));
    await expect(main(page).getByText(never.name).first()).toBeVisible();
  });
});

for (const suspended of [false, true]) {
  const of = suspended ? 'a suspended organization' : 'an open one';

  test(`org.delete.confirm: ${of} is deleted by the keyboard alone, and not before its name is typed`, async ({ hosted, browserOf, allowStatus }) => {
    if (suspended) hosted.suspends(first);
    allowStatus(403);
    const page = await (await browserOf(people.owner)).newPage();
    const question = page.getByRole('dialog');
    const its = { name: question.getByRole('textbox'), yes: question.getByRole('button', { name: 'Delete everything', exact: true }), no: question.getByRole('link', { name: 'Cancel', exact: true }) };
    await page.goto(hosted.at(first, '/admin/organization/delete'));
    await expect(its.name, 'the focus is in the question').toBeFocused();
    expect(await question.evaluate((el) => el.matches(':modal')), 'nothing behind it can be reached').toBe(true);
    await expect(its.yes, 'before its name is typed').toBeDisabled();
    const outside = () => page.evaluate(() => { const at = document.activeElement!; return at === document.body || at.closest('dialog') ? '' : at.outerHTML.slice(0, 120); });
    for (let n = 0; n < 6; n++) {
      await page.keyboard.press('Tab');
      expect(await outside(), 'Tab goes behind the question').toBe('');
    }
    await page.keyboard.press('Escape');
    await expect(question, 'Escape says no').toHaveCount(0);

    await page.goto(hosted.at(first, '/admin/organization/delete'));
    await expect(its.name).toBeFocused();
    await page.keyboard.type('Another name');
    await expect(its.yes, 'with another name').toBeDisabled();
    await its.name.fill('');
    await page.keyboard.type(first);
    await expect(its.yes, 'with its name').toBeEnabled();
    await page.keyboard.press('Tab');
    await expect(its.yes).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('heading', { name: /is deleted$/ })).toBeVisible();
  });
}

test('design E6: the page of the account does with a script what it does in an open organization', async ({ hosted, browserOf }) => {
  const page = await (await browserOf(people.owner)).newPage();
  const does = async () => {
    await page.goto(hosted.at(first, '/admin/account'));
    const strength = () => page.locator('.field-strength').first().evaluate((el) => el.outerHTML);
    const before = await strength();
    await page.getByLabel('New password', { exact: true }).pressSequentially('a long passphrase of zz');
    const shown = await page.locator('main').evaluate((el) => [...el.querySelectorAll<HTMLElement>('[data-js], [data-no-js]')].map((one) => `${one.textContent!.trim()}: ${one.hidden ? 'hidden' : 'shown'}`));
    await page.evaluate(() => { document.body.dataset['zzHere'] = 'yes'; });
    const says = { strength: (await strength()) !== before, shown };
    await page.getByRole('link', { name: 'Delete my account', exact: true }).click();
    await expect.poll(() => page.getByRole('dialog').evaluateAll((all) => all.map((el) => el.matches(':modal')))).toEqual([true]);
    const over = (await page.locator('body[data-zz-here]').count()) === 1; // laid over the page, which stays
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog')).toHaveCount(0);
    return { ...says, over };
  };
  const open = await does();
  expect(open, 'in an open one, or this shows nothing').toMatchObject({ strength: true, over: true });
  hosted.suspends(first);
  expect(await does()).toEqual(open);
});

test.describe('org.suspended: who is named', () => {
  const [short, long] = [{ owner: 'ada@boxworks.example', member: 'jon@boxworks.example' }, { owner: people.owner, member: people.member }];
  /** The lines that an email stands on, and how far it reaches out of its card. */
  const linesOf = (at: Locator) =>
    at.evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const [all, card] = [[...range.getClientRects()].filter((r) => r.width > 0), el.closest('.card')!.getBoundingClientRect()];
      return { lines: new Set(all.map((r) => Math.round(r.top))).size, beyond: Math.max(0, ...all.map((r) => Math.max(r.right - card.right, card.left - r.left))) };
    });

  for (const [what, who] of Object.entries({ short, long })) {
    test.describe(what, () => {
      test.use({ holds: { organizations: [{ name: 'Boxworks', members: [{ email: who.owner, role: 'owner' }, { email: who.member, role: 'member' }] }] } });
      test(`an email that is ${what} ${what === 'short' ? 'stands whole on one line' : 'is broken, and pushes nothing sideways'}`, async ({ hosted, browserOf, allowStatus }) => {
        allowStatus(403);
        hosted.suspends('Boxworks');
        for (const by of [who.owner, who.member]) {
          const page = await (await browserOf(by)).newPage();
          for (const width of [320, 390, 768, 1280, 1440]) {
            await page.setViewportSize({ width, height: 900 });
            await page.goto(hosted.at('Boxworks', '/admin'));
            const at = page.locator('.card').getByText(who.owner, { exact: true });
            const { lines, beyond } = await linesOf(at);
            const when = `for ${by === who.owner ? 'the owner' : 'the member'} at ${width}`;
            if (what === 'short') expect.soft(lines, `lines of the email, ${when}`).toBe(1);
            expect.soft(beyond, `px out of the card, ${when}`).toBe(0);
            expect.soft(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), `px sideways, ${when}`).toBeLessThanOrEqual(0);
          }
        }
      });
    });
  }
});

test('design E6: "Go back" has a place for a finger', async ({ hosted, browserOf }) => {
  hosted.suspends(first);
  const page = await (await browserOf(people.owner)).newPage();
  for (const width of [320, 390]) {
    await page.setViewportSize({ width, height: 844 });
    for (const path of ['/admin/organization/data', '/admin/organization/forms', '/admin/account']) {
      await page.goto(hosted.at(first, path));
      // A link in a sentence is left out of the look at every page, so it is asked here: by what a press hits.
      const high = await page.getByRole('link', { name: 'Go back', exact: true }).evaluate((el) => {
        el.scrollIntoView({ block: 'center' });
        const box = el.getBoundingClientRect();
        const [x, y] = [(box.left + box.right) / 2, (box.top + box.bottom) / 2];
        return Array.from({ length: 81 }, (_, i) => y - 40 + i).filter((at) => el.contains(document.elementFromPoint(x, at))).length;
      });
      expect.soft(high, `${path} at ${width}`).toBeGreaterThanOrEqual(44);
    }
  }
});

test('GRD-R11: every sentence that only a suspended organization has is come to', async ({ hosted, browserOf, allowStatus }) => {
  allowStatus(403);
  hosted.suspends(first);
  let seen = '';
  const asked: { method: string; path: string }[] = [];
  const listens = (page: Page) => page.on('request', (r) => void asked.push({ method: r.method(), path: new URL(r.url()).pathname }));
  for (const who of [people.owner, people.member]) {
    const page = await (await browserOf(who)).newPage();
    listens(page);
    for (const path of ['/admin', '/admin/account', '/admin/organization/forms']) {
      await page.goto(hosted.at(first, path));
      seen += await wordsOn(page);
    }
  }
  // And the last form is deleted.
  const page = await (await browserOf(people.owner)).newPage();
  await page.goto(hosted.at(first, '/admin/organization/forms'));
  await expect(deletesForm(page, form.id)).toBeVisible();
  await deletesForm(page, form.id).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete form', exact: true }).click();
  await says(page, 'Form deleted.');
  seen += await wordsOn(page);
  const unseen = { person: 'whom an email was for, in the log' };
  // A row of a list has a class of that name, which nobody reads.
  expect(notComeTo(ofSuspending, { asked, seen: seen.replace(/\bperson\b/g, ''), unseen })).toEqual([]);
});
