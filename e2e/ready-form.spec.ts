import type { Page, Route } from '@playwright/test';
import { AxeBuilder } from '@axe-core/playwright';
import type { App } from './support/app.ts';
import { expectFitForAFinger, expectNoSidewaysScroll, phone } from './support/expect.ts';
import { choose, gives, type Row } from './support/made.ts';
import { drawn, drawnFields, fillIn, isMissing, isNoAddress, isNoNumber, kept, labelled, press, readyForm, setUp, stillTyped, thanked, typed, typedAs } from './support/ready.ts';
import { takeAway } from './support/pages.ts';
import { signIn } from './support/signin.ts';
import { openSite } from './support/site.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// The page of a ready-made form (T39 of phase 4, drawn as public.form), as it stands in a frame or alone. What stands
// around it on another site is in ready.spec.ts, and what the page has without a browser in ready_form_test.go.

test.use(inOwnApp);

/** The box above the fields that says what became of it. */
const failed = 'It was not sent.';
const offline = 'Check your connection';

/** Answers what is sent to the form in place of the program, as often as `times`. Looking at it is left alone. */
const answers = (page: Page, id: string, answer: (route: Route) => Promise<void>, times = 1) =>
  page.route(`**/f/${id}`, answer, { times });

test.describe('ACT-AC29: its colours', () => {
  // As drawn, by the tokens of the app; the edge of a field was drawn as #7f949f and is #798e99 there since T16.
  const light = { page: 'rgb(255, 255, 255)', words: 'rgb(16, 42, 59)', label: 'rgb(82, 106, 119)', button: 'rgb(18, 55, 79)', on: 'rgb(255, 255, 255)', edge: 'rgb(121, 142, 153)' };
  const dark = { page: 'rgb(18, 35, 46)', words: 'rgb(232, 241, 246)', label: 'rgb(163, 184, 195)', button: 'rgb(140, 205, 246)', on: 'rgb(10, 36, 52)', edge: 'rgb(102, 133, 148)' };
  const seen = (page: Page) => page.evaluate(() => {
    const of = (what: string) => getComputedStyle(document.querySelector(what)!);
    return { page: of('body').backgroundColor, words: of('h1').color, label: of('label').color, button: of('button').backgroundColor, on: of('button').color, edge: of('input[type=email]').borderTopColor };
  });
  for (const [colours, looks] of [['light', [light, light]], ['dark', [dark, dark]], ['visitor', [light, dark]]] as const) {
    test(`${colours}: as drawn, also when the visitor changes theirs while it is open`, async ({ page }) => {
      await signIn(page);
      const id = await readyForm(page, { ...drawn, colours });
      await page.goto(`/f/${id}/form`);
      for (const [n, theirs] of (['light', 'dark'] as const).entries()) {
        await page.emulateMedia({ colorScheme: theirs });
        await expect.poll(() => seen(page), `with ${theirs} colours of the visitor`).toEqual(looks[n]);
      }
      await page.emulateMedia({ colorScheme: 'light' });
      await expect.poll(() => seen(page), 'and back').toEqual(looks[0]);
    });
  }
});

test('ACT-AC29, public.form.empty: it has the words and the fields as drawn', async ({ page }) => {
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Ask for a quote');
  await expect(page.locator('label').filter({ visible: true })).toHaveText(['Name', 'Email', 'How many (optional)', 'Message']);
  await expect(press(page)).toBeEnabled();
  await expect(page.getByRole('textbox'), 'what a screen reader finds to fill in').toHaveCount(4);
  await setUp(page, id, {});
  await page.reload();
  await expect(press(page), 'the button without a word of the owner').toBeEnabled();
  await expect(page.getByRole('heading'), 'without a title').toHaveCount(0);
  await fillIn(page);
  await press(page).click();
  await thanked(page, 'Thanks, that came through');
});

test('ACT-R14: the trap is out of sight and out of reach, with its style sheet and without', async ({ page, allowTrouble }) => {
  allowTrouble(/\.css.* failed to load/);
  await signIn(page);
  const id = await readyForm(page, drawn, [['message', 'long', true]]);
  await choose(page, id, [['message', 'long', true]], 'website');
  for (const styled of [true, false]) {
    if (!styled) await page.route('**/*.css*', (route) => route.abort());
    await page.goto(`/f/${id}/form`);
    const trap = page.locator('[name=website]');
    await expect(trap).toHaveCount(1);
    const at = await trap.evaluate((el) => {
      const box = el.getBoundingClientRect();
      return { shown: el.checkVisibility({ opacityProperty: true, visibilityProperty: true }) && box.width > 1 && box.height > 1 && box.right > 0 && box.bottom > 0, read: !el.closest('[aria-hidden=true], [hidden]') && el.checkVisibility() };
    });
    expect(at, styled ? 'with its style sheet' : 'without it').toEqual({ shown: false, read: false });
    await expect(page.getByRole('textbox')).toHaveCount(1);
    await expect(page.getByText('website', { exact: false }).filter({ visible: true })).toHaveCount(0);
    const reached: string[] = [];
    for (let n = 0; n < 5; n++) {
      await page.keyboard.press('Tab');
      reached.push(await page.evaluate(() => (document.activeElement as HTMLInputElement).name ?? ''));
    }
    expect(reached).toContain('message');
    expect(reached).not.toContain('website');
  }
});

test('ACT-AC31: with the keyboard alone, two wrong fields: the first has the focus, and each is told its own error', async ({ page, ownApp, allowStatus }) => {
  allowStatus(422);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await page.keyboard.press('Tab');
  await expect(labelled(page, 'Name')).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.type('kenji@');
  await page.keyboard.press('Tab');
  await page.keyboard.type('40');
  await page.keyboard.press('Tab');
  await page.keyboard.type('I need boxes.');
  await page.keyboard.press('Tab');
  await expect(press(page)).toBeFocused();
  await page.keyboard.press('Enter');
  for (const [label, why] of [['Name', isMissing], ['Email', isNoAddress]] as const) {
    const field = labelled(page, label);
    await expect(field).toHaveAttribute('aria-invalid', 'true');
    await expect(field, 'the error is read out with its field').toHaveAccessibleDescription(why);
    const [is, says] = [(await field.boundingBox())!, (await page.getByText(why, { exact: true }).boundingBox())!];
    expect(says.y, `${why} stands under ${label}`).toBeGreaterThanOrEqual(is.y + is.height - 1);
    expect(says.y, `and near it`).toBeLessThan(is.y + is.height + 16);
  }
  await expect(labelled(page, 'Name'), 'the first wrong one').toBeFocused();
  for (const label of ['How many (optional)', 'Message']) await expect(labelled(page, label)).not.toHaveAttribute('aria-invalid', 'true');
  expect(kept(ownApp, id), 'nothing is taken with a wrong field').toEqual([]);
  await page.keyboard.type('Kenji Sato');
  await page.keyboard.press('Tab');
  await page.keyboard.press('End');
  await page.keyboard.type('example.com');
  await page.keyboard.press('Enter');
  await thanked(page);
  await expect(page.getByText('Your message has arrived.')).toBeVisible();
  expect(await page.evaluate(() => (document.activeElement === document.body ? 'nothing has the focus' : document.activeElement!.textContent!.trim())), 'the focus is on the thank-you').toContain(drawn.thanks);
  expect(kept(ownApp, id)).toEqual([{ ...typedAs, message: 'I need boxes.' }]);
});

test('ACT-AC31: "Sending…", a failure and the thank-you are read out', async ({ page, allowStatus }) => {
  allowStatus(503);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  // What a screen reader is told: words that come into a part of the page that is said to change, or that get the focus.
  await page.evaluate(() => {
    const told: string[] = ((window as unknown as { told: string[] }).told = []);
    const tell = (el: Element | null | undefined) => el?.textContent && told.push(el.textContent.replace(/\s+/g, ' ').trim());
    new MutationObserver((all) => all.forEach(({ target }) => tell((target instanceof Element ? target : target.parentElement)?.closest('[role=status], [role=alert], [aria-live]:not([aria-live=off])'))))
      .observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
    document.addEventListener('focusin', (e) => tell(e.target as Element));
  });
  const told = () => page.evaluate(() => (window as unknown as { told: string[] }).told.join(' | '));
  await fillIn(page);
  let answer = () => {};
  const held = new Promise<void>((ready) => (answer = ready));
  await answers(page, id, async (route) => {
    await held;
    await route.fulfill({ status: 503, contentType: 'application/json', headers: { 'Retry-After': '1' }, body: '{"error":"busy, try again"}' });
  });
  await press(page).click();
  const sending = page.getByRole('button', { name: 'Sending…' });
  await expect(sending, 'public.form.sending').toBeVisible();
  await expect(sending).toBeDisabled();
  await stillTyped(page);
  await expect.poll(told, 'while it is sent').toContain('Sending…');
  answer();
  await expect(page.getByText(/busy/i).filter({ visible: true })).toBeVisible();
  await expect.poll(told, 'a failure').toMatch(/busy/i);
  await page.getByRole('button', { name: /^(Send|Try again)$/ }).click();
  await thanked(page);
  await expect.poll(told, 'the thank-you').toContain(drawn.thanks!);
});

// The freebie comes after the thank-you, from a page of its own: whoever hears the page is told of it by its name.
for (const [what, freebie, name] of [
  ['a file', { name: 'Price list 2027.pdf', content: Buffer.from('a price list') }, 'Price list 2027.pdf'],
  ['a link', { link: 'https://boxworks.example/guide', called: 'The box guide' }, 'The box guide'],
] as const) {
  test(`ACT-AC33: ${what} that the form gives is read out by its name, and the focus is where the thank-you and it stand`, async ({ page }) => {
    await signIn(page);
    const id = await readyForm(page);
    await gives(page, id, freebie);
    await page.goto(`/f/${id}/form`);
    let comes = () => {};
    const held = new Promise<void>((ready) => (comes = ready));
    await page.route(`**/f/${id}/thanks/*`, async (route) => {
      await held;
      await route.continue();
    });
    await fillIn(page);
    await press(page).click();
    await thanked(page);
    const status = page.getByRole('status');
    const hasFocus = page.locator(':focus');
    await expect(hasFocus, 'the thank-you does not wait for the freebie').toContainText(drawn.thanks!);
    await expect(status, 'nothing is said of what is not there yet').not.toContainText(name);
    comes();
    await expect(page.getByRole('link', { name: /^(Download|Open)$/ })).toBeVisible();
    await expect(status, 'what a screen reader is told').toContainText(name);
    await expect(hasFocus, 'the thank-you and the freebie').toContainText(drawn.thanks!);
    await expect(hasFocus).toContainText(name);
    await page.keyboard.press('Tab');
    await expect(page.getByRole('link', { name: /^(Download|Open)$/ }), 'the next stop from there').toBeFocused();
  });
}

test('ACT-AC33: a freebie that can not be read is not read out, and the thank-you is', async ({ page, allowTrouble, allowStatus }) => {
  await signIn(page);
  const id = await readyForm(page);
  await gives(page, id, { name: 'Price list 2027.pdf', content: Buffer.from('a price list') });
  await page.goto(`/f/${id}/form`);
  allowStatus(503);
  allowTrouble(/503/);
  await page.route(`**/f/${id}/thanks/*`, (route) => route.fulfill({ status: 503, contentType: 'text/html', body: '<p>busy</p>' }));
  await fillIn(page);
  const asked = page.waitForResponse(`**/f/${id}/thanks/*`);
  await press(page).click();
  await thanked(page);
  await (await asked).finished();
  await expect(page.locator(':focus')).toContainText(drawn.thanks!);
  await expect(page.getByRole('status')).not.toContainText(/price list|undefined|null|busy/i);
});

/** What an answer that is none of thanks says above the form, with what was typed left where it is. */
const refusals: { what: string; status?: number; answer: (route: Route) => Promise<void>; says: RegExp; not?: RegExp }[] = [
  { what: 'too many tries', status: 429, answer: (r) => r.fulfill({ status: 429, contentType: 'application/json', body: '{"error":"too many requests"}' }), says: /too many tries/i },
  { what: 'busy', status: 503, answer: (r) => r.fulfill({ status: 503, contentType: 'application/json', body: '{"error":"busy, try again"}' }), says: /busy/i },
  { what: 'a failure of ours', status: 500, answer: (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"error":"internal error"}' }), says: /It was not sent\./ },
  { what: 'a failure of what stands before us', status: 502, answer: (r) => r.fulfill({ status: 502, contentType: 'text/html', body: '<h1>Bad gateway</h1>' }), says: /It was not sent\./ },
  { what: 'a page that is not our answer', answer: (r) => r.fulfill({ status: 200, contentType: 'text/html', body: '<h1>Sign in to this network</h1>' }), says: /It was not sent\./ },
  { what: 'JSON that is not our answer', answer: (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '[]' }), says: /It was not sent\./ },
];
for (const { what, status, answer, says } of refusals) {
  test(`ACT-AC29, ACT-AC30: ${what}: it says so, keeps what was typed, and can be sent again`, async ({ page, ownApp, allowStatus }) => {
    if (status) allowStatus(status);
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await answers(page, id, answer);
    await press(page).click();
    const box = page.getByText(says).filter({ visible: true }).first();
    await expect(box).toBeVisible();
    await expect(page.getByText(offline).filter({ visible: true }), 'there was an answer').toHaveCount(0);
    expect((await box.boundingBox())!.y, 'it stands above the fields').toBeLessThan((await labelled(page, 'Name').boundingBox())!.y);
    await stillTyped(page);
    expect(kept(ownApp, id)).toEqual([]);
    await page.getByRole('button', { name: /^(Send|Try again)$/ }).click();
    await thanked(page);
    expect(kept(ownApp, id)).toEqual([typedAs]);
  });
}

test('ACT-AC29: an address that is none, where any field is accepted, is said at its field', async ({ page, ownApp, allowStatus }) => {
  allowStatus(400);
  await signIn(page);
  const id = await readyForm(page, drawn, null);
  await page.goto(`/f/${id}/form`);
  await fillIn(page, { Name: 'Kenji Sato', Message: 'I need boxes.' });
  for (const wrong of ['kenji', 'kenji..sato@example.com']) { // the second looks like one to a browser
    await labelled(page, 'Email').fill(wrong);
    await press(page).click();
    await expect(labelled(page, 'Email')).toHaveAccessibleDescription(isNoAddress);
    await expect(labelled(page, 'Email')).toBeFocused();
    await expect(labelled(page, 'Email')).toHaveValue(wrong);
    await expect(page.getByText(offline).filter({ visible: true })).toHaveCount(0);
  }
  await labelled(page, 'Email').fill('');
  await press(page).click();
  await expect(labelled(page, 'Email'), 'all three are needed').toHaveAccessibleDescription(isMissing);
  await labelled(page, 'Email').fill('kenji@example.com');
  await press(page).click();
  await thanked(page);
  expect(kept(ownApp, id)).toEqual([{ name: 'Kenji Sato', email: 'kenji@example.com', message: 'I need boxes.' }]);
});

test('ACT-AC29: a message that is too long is said to be, and stays to be made shorter', async ({ page, ownApp, allowStatus }) => {
  allowStatus(400);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  const long = 'a long one '.repeat(7_000);
  await fillIn(page, { ...typed, Message: long });
  await press(page).click();
  await expect(page.getByText(/too long/i).filter({ visible: true })).toBeVisible();
  await expect(page.getByText(offline).filter({ visible: true })).toHaveCount(0);
  await stillTyped(page, { ...typed, Message: long });
  await labelled(page, 'Message').fill('Shorter.');
  await page.getByRole('button', { name: /^(Send|Try again)$/ }).click();
  await thanked(page);
  expect(kept(ownApp, id)).toEqual([{ ...typedAs, message: 'Shorter.' }]);
});

test('ACT-AC30, public.form.failed: offline, everything typed is still there, and "Try again" sends it', async ({ page, ownApp, allowTrouble }) => {
  allowTrouble(/ERR_INTERNET_DISCONNECTED/);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await fillIn(page);
  await page.context().setOffline(true);
  for (let n = 0; n < 2; n++) {
    await page.getByRole('button', { name: n ? 'Try again' : 'Send', exact: true }).click();
    await expect(page.getByText(`${failed} ${offline} and try again. What you wrote is still here.`)).toBeVisible();
    await expect(press(page, 'Try again')).toBeEnabled();
    await stillTyped(page);
  }
  await page.context().setOffline(false);
  await press(page, 'Try again').click();
  await thanked(page);
  await expect(page.getByText(failed).filter({ visible: true })).toHaveCount(0);
  expect(kept(ownApp, id)).toEqual([typedAs]);
});

test('ACT-AC30: no answer for 30 seconds is no answer', async ({ page, ownApp }) => {
  await signIn(page);
  const id = await readyForm(page);
  await page.clock.install();
  await page.goto(`/f/${id}/form`);
  await fillIn(page);
  let asked = 0;
  await page.route(`**/f/${id}`, () => void asked++, { times: 1 }); // it is never answered
  await press(page).click();
  await expect.poll(() => asked).toBe(1);
  await page.clock.runFor(29_000);
  await expect(page.getByRole('button', { name: 'Sending…' }), 'after 29 seconds it still waits').toBeVisible();
  await page.clock.runFor(2_000);
  await expect(page.getByText(`${failed} ${offline}`)).toBeVisible();
  await stillTyped(page);
  await press(page, 'Try again').click();
  await thanked(page);
  expect(kept(ownApp, id)).toEqual([typedAs]);
});

test('ACT-AC30: a second try after only the answer was lost is not a second message', async ({ page, ownApp, allowTrouble }) => {
  allowTrouble(/ERR_(FAILED|CONNECTION)/);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await fillIn(page);
  await answers(page, id, async (route) => {
    await route.fetch(); // it has arrived
    await route.abort();
  });
  await press(page).click();
  await expect(page.getByText(failed)).toBeVisible();
  expect(kept(ownApp, id), 'it has arrived').toEqual([typedAs]);
  await press(page, 'Try again').click();
  await thanked(page);
  expect(kept(ownApp, id)).toEqual([typedAs]);
});

test('ACT-AC30: two quick clicks, or Enter and a click, are one message', async ({ page, ownApp }) => {
  await signIn(page);
  for (const twice of [() => press(page).dblclick(), async () => {
    await labelled(page, 'Email').press('Enter');
    await page.evaluate(() => document.querySelector('button')?.click());
  }, () => page.evaluate(() => { for (let i = 0; i < 5; i++) document.querySelector('button')!.click(); })]) {
    const id = await readyForm(page); // the third message of one computer to a form is held
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await twice();
    await thanked(page);
    expect(kept(ownApp, id)).toEqual([typedAs]);
  }
});

test('ACT-AC30: back at a page that the browser held, the button can be pressed', async ({ page, ownApp, allowTrouble }) => {
  allowTrouble(/ERR_ABORTED/);
  const site = await openSite({ '/thanks': '<h1>The shop thanks you</h1>' });
  try {
    await signIn(page);
    const id = await readyForm(page, drawn, drawnFields, { redirect: `${site.url}/thanks` });
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await press(page).click();
    await expect(page.getByRole('heading', { name: 'The shop thanks you' }), 'alone, it goes to the page of its owner').toBeVisible();
    await page.goBack();
    await expect(press(page), 'made anew').toBeEnabled();
    // Playwright's browser holds no page, so what one that does tells it is said by hand, while it is being sent.
    await fillIn(page);
    await page.route(`**/f/${id}`, () => {}, { times: 1 });
    await press(page).click();
    await expect(page.getByRole('button', { name: 'Sending…' })).toBeVisible();
    await page.evaluate(() => {
      window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
      window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
    });
    const again = page.getByRole('button', { name: /^(Send|Try again)$/ });
    await expect(again, 'never stuck').toBeEnabled();
    await stillTyped(page);
    await again.click();
    await expect(page.getByRole('heading', { name: 'The shop thanks you' })).toBeVisible();
    expect(kept(ownApp, id)).toEqual([typedAs, typedAs]);
  } finally {
    site.close();
  }
});

// Whoever fills it in can finish: the field that the owner took in meanwhile comes into the form, and nothing goes out of it.
for (const { what, taken, first, wrong, right, keeps } of [
  { what: 'a line of text', taken: [['phone_number', 'text', true]], first: 'Phone number', right: { 'Phone number': '+81 3 1234' }, keeps: { phone_number: '+81 3 1234' } },
  { what: 'one with a name that breaks a page', taken: [['"><b>', 'text', true]], first: '"><b>', right: { '"><b>': 'a sign' }, keeps: { '"><b>': 'a sign' } },
  { what: 'a longer text', taken: [['remarks', 'long', true]], first: 'Remarks', right: { Remarks: 'One.\nTwo.' }, keeps: { remarks: 'One.\nTwo.' } },
  { what: 'an address', taken: [['work_email', 'email', true]], first: 'Work email', wrong: ['kenji@', isNoAddress], right: { 'Work email': 'work@example.com' }, keeps: { work_email: 'work@example.com' } },
  { what: 'a number, and one that is not needed', taken: [['fax', 'text', false], ['budget', 'number', true]], first: 'Budget', wrong: ['much', isNoNumber], right: { Budget: '2,5' }, keeps: { budget: '2,5' } },
  { what: 'two of them', taken: [['phone_number', 'text', true], ['city', 'text', true]], first: 'Phone number', right: { 'Phone number': '1', City: 'Kyoto' }, keeps: { phone_number: '1', city: 'Kyoto' } },
] as { what: string; taken: Row[]; first: string; wrong?: [string, string]; right: Record<string, string>; keeps: Record<string, string> }[]) {
  test(`ACT-AC30: a needed field that was taken in while the form was open comes into it: ${what}`, async ({ page, ownApp, allowStatus }) => {
    allowStatus(422);
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await choose(page, id, [...drawnFields, ...taken]);
    await press(page).click();
    for (const label of Object.keys(right)) {
      const field = labelled(page, label);
      await expect(field, `${label} is in the form`).toBeVisible();
      await expect(field, 'empty').toHaveValue('');
      await expect(field, 'and says what it wants').toHaveAccessibleDescription(isMissing);
      expect((await field.boundingBox())!.y, 'over the button').toBeLessThan((await page.getByRole('button', { name: /^(Send|Try again)$/ }).boundingBox())!.y);
    }
    await expect(labelled(page, first), 'the first of them').toBeFocused();
    await stillTyped(page);
    await expect(page.locator('main b')).toHaveCount(0);
    expect(kept(ownApp, id), 'nothing is taken without it').toEqual([]);
    const again = page.getByRole('button', { name: /^(Send|Try again)$/ });
    if (wrong) { // it is a field like the others
      await labelled(page, first).fill(wrong[0]);
      await again.click();
      await expect(labelled(page, first)).toHaveAccessibleDescription(wrong[1]);
      await expect(labelled(page, first)).toBeFocused();
      await expect(labelled(page, first)).toHaveValue(wrong[0]);
      await stillTyped(page);
    }
    await fillIn(page, right);
    await again.click();
    await thanked(page);
    expect(kept(ownApp, id)).toEqual([{ ...typedAs, ...keeps }]);
  });
}

// Where something else answers for the form as it is now, the fields that are not in it are told above it, by the labels in the answer.
test('ACT-R15, ACT-AC30: fields that could not be brought in are told by their labels, whatever they are called and however many', async ({ page, ownApp, allowStatus }) => {
  allowStatus(422);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await fillIn(page);
  const taken: [name: string, label: string][] = [['phone_number', 'Phone number'], ['__proto__', 'Proto'], ['constructor', 'Constructor'], ['"><b>', '"><b>'], ['дата_рождения', 'Дата рождения'], ['お名前', 'お名前'],
    ...Array.from({ length: 24 }, (_, n): [string, string] => [`${'длинное_имя_'.repeat(15)}${n}`, `Д${'длинное имя '.repeat(15).slice(1)}${n}`])];
  await choose(page, id, [...drawnFields, ...taken.map(([name]): Row => [name, 'text', true])]);
  await page.route(`**/f/${id}/form`, (route) => route.fulfill({ status: 200, contentType: 'text/html', body: '<!DOCTYPE html><title>Sign in to this network</title>' }));
  const answer = page.waitForResponse((r) => r.request().method() === 'POST');
  await press(page).click();
  expect(Object.keys(await (await answer).allHeaders()), 'no header has the labels').not.toContain('formward-labels');
  const box = page.locator('[data-ready-failed]');
  await expect(box).toBeVisible();
  for (const [name, label] of taken) await expect(box, `${name.slice(0, 40)} by its label`).toContainText(`${label}: ${isMissing}`);
  await expect(page.locator('main b')).toHaveCount(0);
  await stillTyped(page);
  expect(kept(ownApp, id)).toEqual([]);
});

test('ACT-AC30: a form that was closed while it was open says so above what was typed', async ({ page, ownApp, allowStatus }) => {
  allowStatus(404);
  await signIn(page);
  const id = await readyForm(page);
  await page.goto(`/f/${id}/form`);
  await fillIn(page);
  expect((await page.request.post(`/admin/forms/${id}/delete`, { maxRedirects: 0 })).status()).toBe(302);
  await press(page).click();
  const closed = page.getByText('This form is closed').filter({ visible: true }).first();
  await expect(closed).toBeVisible();
  expect((await closed.boundingBox())!.y, 'above what was typed').toBeLessThan((await labelled(page, 'Name').boundingBox())!.y);
  await stillTyped(page);
  expect(kept(ownApp, id)).toEqual([]);
});

test('ACT-R15: no name of a field breaks the page: each is told its error, sent and kept', async ({ page, ownApp, allowStatus }) => {
  allowStatus(422);
  await signIn(page);
  const odd: Row[] = ['action', 'submit', 'name', '__proto__', '"><b>', 'elements', 'constructor', 'id', 'method', 'children', 'nodeName'].map((name) => [name, 'text', true]);
  const id = await readyForm(page, drawn, odd);
  await page.goto(`/f/${id}/form`);
  const fields = page.getByRole('textbox');
  await expect(fields).toHaveCount(odd.length);
  await press(page).click();
  for (let n = 0; n < odd.length; n++) await expect(fields.nth(n), `${odd[n]![0]} shows its error`).toHaveAccessibleDescription(isMissing);
  await expect(fields.first()).toBeFocused();
  for (let n = 0; n < odd.length; n++) await fields.nth(n).fill(`typed ${n}`);
  await press(page).click();
  await thanked(page);
  expect(Object.entries(kept(ownApp, id)[0]!).sort()).toEqual(odd.map(([name], n) => [name, `typed ${n}`]).sort());
  await expect(page.locator('b')).toHaveCount(0);
});

// A form gives its fields in place of what it has of its own, so whatever a script asks it for by name can be one of them.
const itsOwn = ['attributes', 'action', 'method', 'elements', 'submit', 'reset', 'requestSubmit', 'noValidate', 'checkValidity', 'querySelector', 'querySelectorAll', 'closest', 'getAttribute',
  'setAttribute', 'removeAttribute', 'children', 'parentNode', 'ownerDocument', 'addEventListener', 'dispatchEvent', 'dataset', 'hidden', 'id', 'name', 'length', 'constructor', '__proto__', 'hasOwnProperty', 'toString', 'valueOf'];
for (const trap of ['_honeypot', 'attributes', 'action', 'querySelector']) {
  test(`ACT-R15, ACT-AC30: a form with fields named as what a form has of its own, and the trap ${trap}, tells what is missing, is sent, and is stored whole`, async ({ page, ownApp }) => {
    await signIn(page);
    const names = itsOwn.filter((name) => name !== trap);
    const id = await readyForm(page, drawn, names.map((name) => [name, 'text', true]));
    await choose(page, id, names.map((name) => [name, 'text', true]), trap);
    await page.goto(`/f/${id}/form`);
    // With the keyboard, and read by the page itself: Playwright too asks the form by such names, for a role or before a click.
    const said = () => page.evaluate(() => [...document.querySelectorAll('main .field input')].map((el) => document.getElementById(el.getAttribute('aria-describedby') ?? '')?.textContent!.trim() ?? 'nothing'));
    expect(await said()).toEqual(names.map(() => 'nothing'));
    await page.keyboard.press('Tab');
    await page.keyboard.press('Enter');
    await expect.poll(said, 'each says that it is missing').toEqual(names.map(() => isMissing));
    expect(await page.evaluate(() => document.activeElement!.getAttribute('name')), 'the first has the focus').toBe(names[0]);
    for (const [n, name] of names.entries()) {
      if (n) await page.keyboard.press('Tab');
      await page.keyboard.type(`typed as ${name}`);
    }
    await page.keyboard.press('Enter');
    await expect(page.getByText(drawn.thanks!, { exact: true })).toBeVisible();
    expect(kept(ownApp, id).map((one) => Object.entries(one).sort())).toEqual([names.map((name) => [name, `typed as ${name}`]).sort()]);
  });
}

for (const [what, breaks] of Object.entries({
  'the sending': () => { window.fetch = () => { throw new TypeError('zz-broken'); }; },
  'the reading of what was typed': () => { window.FormData = class { constructor() { throw new TypeError('zz-broken'); } } as unknown as typeof FormData; },
  'the limit of 30 seconds': () => { window.AbortController = class { constructor() { throw new TypeError('zz-broken'); } } as unknown as typeof AbortController; },
})) {
  test(`ACT-AC30: ${what} breaks in the page itself: it was not sent, and the button is there again`, async ({ page, ownApp, allowTrouble }) => {
    allowTrouble(/zz-broken/);
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await page.evaluate(() => { Object.assign(window, { whole: { fetch: window.fetch, FormData: window.FormData, AbortController: window.AbortController } }); });
    await page.evaluate(breaks);
    for (let n = 0; n < 2; n++) {
      await page.getByRole('button', { name: /^(Send|Try again)$/ }).click();
      await expect(page.getByText(failed).filter({ visible: true }).first()).toBeVisible();
      await expect(press(page, 'Try again')).toBeEnabled();
      await stillTyped(page);
    }
    expect(kept(ownApp, id)).toEqual([]);
    await page.evaluate(() => { Object.assign(window, (window as unknown as { whole: object }).whole); });
    await press(page, 'Try again').click();
    await thanked(page);
    expect(kept(ownApp, id)).toEqual([typedAs]);
  });
}

test.describe('on a phone', () => {
  test.use({ viewport: phone, hasTouch: true, isMobile: true });

  test('ACT-R15: a field is not zoomed in on, a number gets the number keys with a comma, and all can be pressed', async ({ page, ownApp }) => {
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/f/${id}/form`);
    for (const label of Object.keys(typed)) {
      expect(await labelled(page, label).evaluate((el) => parseFloat(getComputedStyle(el).fontSize)), `${label}: a phone zooms in on smaller letters`).toBeGreaterThanOrEqual(16);
      expect((await labelled(page, label).boundingBox())!.height, label).toBeGreaterThanOrEqual(44);
    }
    await expect(labelled(page, 'How many (optional)')).toHaveAttribute('inputmode', 'decimal');
    await expect(labelled(page, 'How many (optional)')).not.toHaveAttribute('type', 'number');
    await expectFitForAFinger(page.locator('body'), { atLeast: 1 });
    await expectNoSidewaysScroll(page);
    await fillIn(page, { ...typed, 'How many (optional)': '2,5' });
    await press(page).tap();
    await thanked(page);
    await expectNoSidewaysScroll(page);
    expect(kept(ownApp, id)).toEqual([{ ...typedAs, how_many: '2,5' }]);
  });
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });
  test('ACT-AC28, E36: opened on its own it is sent as any form, and answered as any', async ({ page, ownApp, allowStatus }) => {
    allowStatus(422);
    await signIn(page);
    const id = await readyForm(page, drawn, [['quantity', 'number', false], ['message', 'long', true]]);
    await page.goto(`/f/${id}/form`);
    await fillIn(page, { 'Quantity (optional)': 'many', Message: 'I need boxes.' });
    await press(page).click();
    await expect(page.getByText('Go back to the form')).toBeVisible();
    await expect(page.getByText(isNoNumber)).toBeVisible();
    await page.goto(`/f/${id}/form`);
    await fillIn(page, { 'Quantity (optional)': '4', Message: 'I need boxes.' });
    await press(page).click();
    await expect(page.getByText('came through')).toBeVisible();
    expect(kept(ownApp, id)).toEqual([{ quantity: '4', message: 'I need boxes.' }]);
  });

  // The browser holds these back by itself, and says why in words of its own.
  for (const [what, fields, values, wrong] of [
    ['a needed field is empty', drawnFields, { ...typed, Name: '' }, 'Name'],
    ['an address is none', drawnFields, { ...typed, Email: 'kenji' }, 'Email'],
    ['nothing is filled in, where any field is accepted', null, {}, 'Name'],
  ] as const) {
    test(`ACT-AC28, GRD-AC35: ${what}: nothing is sent, and all that was typed is still there`, async ({ page, ownApp }) => {
      await signIn(page);
      const id = await readyForm(page, drawn, fields && [...fields]);
      await page.goto(`/f/${id}/form`);
      await fillIn(page, values);
      await press(page).click();
      await expect(labelled(page, wrong), 'the browser goes to what is wrong').toBeFocused();
      expect(await labelled(page, wrong).evaluate((input: HTMLInputElement) => input.matches(':invalid'))).toBe(true);
      expect(new URL(page.url()).pathname).toBe(`/f/${id}/form`);
      await stillTyped(page, values);
      expect(kept(ownApp, id)).toEqual([]);
    });
  }

  // The words are those that any form is refused with (internal/handler/turned_away_test.go).
  for (const [what, status, title, goes] of [
    ['too long', 400, 'That was too long', async (page) => labelled(page, 'Message').fill('a long one '.repeat(7_000))],
    ['closed meanwhile', 404, 'This form is no longer here', async (page, app, id) => void await page.request.post(`/admin/forms/${id}/delete`, { maxRedirects: 0 })],
    ['not stored', 500, 'Something went wrong', async (_, app) => takeAway(app, 'submissions')],
    ['to be tried in a moment, as its fields can not be read', 503, 'Busy right now', async (_, app) => takeAway(app, 'form_fields')],
  ] as [string, number, string, (page: Page, app: App, id: string) => Promise<void>][]) {
    test(`ACT-AC28, GRD-AC35: ${what}: a page says so, and to go back to the form`, async ({ page, ownApp, allowStatus }) => {
      allowStatus(status);
      await signIn(page);
      const id = await readyForm(page);
      await page.goto(`/f/${id}/form`);
      await fillIn(page);
      await goes(page, ownApp, id);
      await press(page).click();
      await expect(page.getByRole('heading', { name: title })).toBeVisible();
      await expect(page.locator('body')).toContainText('Your message was not sent.');
      await expect(page.locator('body')).toContainText(/go back/i);
    });
  }

  test.describe('from one place too often', () => {
    test.use({ ownEnv: { RATE_BURST: '1', RATE_PER_MINUTE: '1' } });
    test('ACT-AC28, GRD-AC35: a page says so, and one step back all is there to be sent again', async ({ page, ownApp, allowStatus }) => {
      allowStatus(429);
      await signIn(page);
      const id = await readyForm(page);
      for (const heading of ['Thanks, that came through', 'Too many tries']) {
        await page.goto(`/f/${id}/form`);
        await fillIn(page);
        await press(page).click();
        await expect(page.getByRole('heading', { name: heading })).toBeVisible();
      }
      await page.goBack();
      await stillTyped(page);
      await expect(press(page)).toBeEnabled();
      expect(kept(ownApp, id)).toEqual([typedAs]);
    });
  });

  test('ACT-AC28, GRD-AC35: offline, one step back all that was typed is there, and it can be sent', async ({ page, ownApp, allowTrouble }) => {
    allowTrouble(/ERR_INTERNET_DISCONNECTED/);
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/f/${id}/form`);
    await fillIn(page);
    await page.context().setOffline(true);
    await press(page).click();
    await expect(press(page), 'the browser shows a page of its own').toHaveCount(0);
    await page.context().setOffline(false);
    await page.goBack();
    await stillTyped(page);
    await press(page).click();
    await expect(page.getByText('came through')).toBeVisible();
    await expect(page.getByText(drawn.thanks!), 'the words of the owner are not on this page').toHaveCount(0);
    expect(kept(ownApp, id)).toEqual([typedAs]);
  });
});

test('ACT-AC31: a form in a frame is accessible in every state', async ({ page, allowStatus }) => {
  allowStatus(422);
  await signIn(page);
  const id = await readyForm(page, { ...drawn, colours: 'dark' });
  const holds = async (state: string) => {
    const { violations } = await new AxeBuilder({ page }).setLegacyMode(true).analyze();
    expect(violations.map((v) => `${v.id}: ${v.nodes[0]!.target}`), state).toEqual([]);
  };
  await page.goto(`/f/${id}/form`);
  await holds('empty');
  await press(page).click();
  await expect(page.getByText(isMissing).first()).toBeVisible();
  await holds('with errors');
  await fillIn(page);
  await press(page).click();
  await thanked(page);
  await holds('thanks');
});
