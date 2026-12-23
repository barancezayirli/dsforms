import type { Page } from '@playwright/test';
import { expect, navigations, notAsked, ofOrganizations, passphrase, test as ofTheService, type Holds, type Hosted } from './support/hosted.ts';
import { expectAccessible, expectNoSidewaysScroll, narrow, phone, wide } from './support/expect.ts';
import { keptMail, type KeptMail } from './support/mailserver.ts';
import { menuButton } from './support/menu.ts';
import { withoutMarks } from './support/naming.ts';
import { main, rows, switcher } from './support/parts.ts';
import { wordsOf, wordsOfTheService, wordsOn } from './support/program.ts';
import { focused, tabInto } from './support/read.ts';
import { looksRight } from './support/state.ts';

// The organizations of the hosted service and their people in a browser (ORG-R5, ORG-R6): each state as it is drawn
// (org.create, org.switch, org.settings, org.members, org.invite, org.accept, org.leave), and the ways through them
// without a script and with the keyboard alone. What each page does is tested in hosted_*_test.go.

const [ada, ben, mia, jon, ivy] = ['ada@example.com', 'ben@example.com', 'mia@example.com', 'jon@example.com', 'ivy@example.com'];
const chosen = 'a passphrase of hers';
const long = 'Konstantinopoulou-Fitzgerald Architects and Partners';
const nameIt = 'Name your organization';

const team: Holds = {
  organizations: [
    { name: 'Acme', members: [{ email: ada, role: 'owner' }, { email: mia, role: 'admin' }], forms: [{ id: 'acme-form', name: 'Acme quotes', messages: ['First of Acme'] }] },
    { name: 'Boxworks', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'admin' }] },
  ],
  alone: [jon],
};

const test = ofTheService.extend<{ mail: KeptMail; as(email: string): Promise<Page> }>({
  mail: async ({}, use) => {
    const mail = await keptMail();
    await use(mail);
    await mail.stop();
  },
  holds: team,
  hostedOptions: async ({ mail }, use) => use({ mail }),
  as: async ({ browserOf, javaScriptEnabled }, use) => use(async (email) => (await browserOf(email, { javaScriptEnabled })).newPage()),
});

const heading = (page: Page, name: string | RegExp) => expect(main(page).getByRole('heading', { name })).toBeVisible();
const button = (page: Page, name: string | RegExp) => main(page).getByRole('button', { name, exact: typeof name === 'string' });
const field = (page: Page, name: string) => main(page).getByLabel(name, { exact: true });
/** Waits for words on the page, however a name in them is set apart. */
const says = (page: Page, words: string) =>
  expect.poll(async () => withoutMarks(await main(page).innerText()).replace(/\s+/g, ' '), 'what the page says').toContain(words);
const rowOf = (page: Page, email: string) => rows(page).filter({ hasText: email });
const inMenu = (page: Page, name: string | RegExp) => switcher(page).getByRole('link', { name });

/** Lets a form be sent with what a browser would stop by itself, so that the service answers it. */
const sentAsItIs = (page: Page) =>
  main(page).evaluate((el) => {
    for (const form of el.querySelectorAll('form')) form.noValidate = true;
  });

/** Sends an invite from the page for it. */
async function invites(page: Page, hosted: Hosted, email: string, role = 'Member', organization = 'Acme') {
  await page.goto(hosted.at(organization, '/admin/members/invite'));
  await field(page, 'Email').fill(email);
  await main(page).getByText(role, { exact: true }).click();
  await button(page, 'Send invite').click();
}

/** The address of the link in the nth email to somebody, on this service. */
async function linkTo(mail: KeptMail, hosted: Hosted, to: string, n = 1): Promise<string> {
  const { text } = await mail.letter(to, n);
  const link = text.split(/\s+/).find((word) => word.startsWith(hosted.url));
  if (!link) throw new Error(`no link to ${hosted.url} in ${JSON.stringify(text)}`);
  return link;
}

/** Says yes to the question over the page. */
const saysYes = (page: Page, name: RegExp) => page.getByRole('dialog').getByRole('button', { name }).click();

test('ORG-AC8, ORG-AC35: the first organization, each state of it as it is drawn', async ({ as }) => {
  test.slow(); // each of its states is looked at four times
  const page = await as(jon);
  await page.goto('/admin');
  await heading(page, nameIt);
  await expect(main(page)).toContainText('Your company, your client or just your name. You can change it later.');
  await expect(page.getByRole('navigation'), 'there is nothing to go to yet').toHaveCount(0);
  await looksRight(page, 'org.create.first');

  await sentAsItIs(page);
  await button(page, 'Create organization').click();
  await says(page, 'Type a name to go on.');
  await expect(field(page, 'Name')).toBeFocused();
  await looksRight(page, 'org.create.first-error');
  await field(page, 'Name').fill('evil.example');
  await button(page, 'Create organization').click();
  await says(page, "A name can't be a web address. Leave the dot out.");
  await expect(field(page, 'Name')).toHaveValue('evil.example');

  await field(page, 'Name').fill('Harbour');
  await button(page, 'Create organization').click();
  await expect(page).toHaveURL(/\/o\/[^/]+\/admin$/);
  await expect(switcher(page).locator('summary')).toContainText('Harbour');

  // A second free one: the reason stands in place of the form.
  await switcher(page).locator('summary').click();
  await inMenu(page, 'New organization').click();
  await says(page, 'You have a free organization already.');
  await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toHaveAttribute('href', /^mailto:hello@forms\.example/);
  await expect(main(page).getByRole('textbox')).toHaveCount(0);
  await looksRight(page, 'org.create.another, with a free one already');
});

test('ORG-AC35: another organization, as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(ada);
  await page.goto(hosted.at('Acme', '/admin/organizations/new'));
  await heading(page, 'New organization');
  await expect(main(page)).toContainText('Its forms and people are kept apart from your other ones.');
  await looksRight(page, 'org.create.another');
  await field(page, 'Name').fill('North Studio');
  await button(page, 'Create organization').click();
  await expect(switcher(page).locator('summary')).toContainText('North Studio');
  await expect(page).not.toHaveURL(new RegExp(hosted.at('Acme')));
});

for (const javaScriptEnabled of [true, false]) {
  test.describe(`the menu, with JavaScript ${javaScriptEnabled ? 'on' : 'off'}`, () => {
    test.use({
      javaScriptEnabled,
      holds: {
        organizations: [
          ...team.organizations,
          { name: long, members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
          { name: 'שלום <b>Harbour</b>!', members: [{ email: ben, role: 'owner' }, { email: mia, role: 'member' }] },
        ],
      },
    });

    test('ORG-AC9, ORG-AC10, org.switch: every organization of a person, with the open one marked', async ({ as, hosted }) => {
      test.slow();
      const page = await as(mia);
      await page.goto(hosted.at('Acme', '/admin/forms'));
      const [menu, opens] = [switcher(page), switcher(page).locator('summary')];
      await expect(opens).toContainText('Acme');
      await expect(inMenu(page, 'Boxworks'), 'closed').toBeHidden();
      await opens.click();
      for (const name of ['Acme', 'Boxworks', long, 'שלום <b>Harbour</b>!']) {
        await expect(menu.getByRole('link').filter({ hasText: name })).toBeVisible();
      }
      await expect(menu.locator('b'), 'a name is words, and never a tag').toHaveCount(0);
      await expect(menu.locator('[aria-current]')).toHaveText(/Acme/);

      if (javaScriptEnabled) {
        for (const colorScheme of ['light', 'dark'] as const) {
          await page.emulateMedia({ colorScheme });
          await expectAccessible(page);
        }
        await expectNoSidewaysScroll(page);
        // A name that is cut can be read whole.
        const last = menu.getByRole('link').filter({ hasText: long });
        const cut = await last.evaluate((el) => [el, ...el.querySelectorAll('*')].some((one) => one.scrollWidth > one.clientWidth + 1));
        if (cut) await expect(last.locator('xpath=descendant-or-self::*[@title]').first()).toHaveAttribute('title', long);
        const { width } = (await menu.boundingBox())!;
        expect(width, 'the menu keeps to its place').toBeLessThan(400);
      }
      await inMenu(page, 'Boxworks').click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
      await expect(opens).toContainText('Boxworks');
    });

    test('ORG-AC10, org.switch: the menu is there on a phone', async ({ as, hosted }) => {
      const page = await as(mia);
      await page.setViewportSize(javaScriptEnabled ? narrow : phone);
      await page.goto(hosted.at('Acme', '/admin/forms'));
      if (!(await switcher(page).locator('summary').isVisible())) await menuButton(page).click();
      await switcher(page).locator('summary').click();
      await expect(inMenu(page, 'Boxworks')).toBeInViewport();
      if (javaScriptEnabled) {
        await expectNoSidewaysScroll(page);
        await expectAccessible(page);
      }
      await inMenu(page, 'Boxworks').click();
      await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
    });
  });
}

test('ORG-AC10, org.switch: the menu by the keyboard alone, and Escape closes it', async ({ as, hosted }) => {
  const page = await as(mia);
  await page.goto(hosted.at('Acme', '/admin/forms'));
  await tabInto(page, switcher(page).locator('summary'));
  await page.keyboard.press('Enter');
  await expect(inMenu(page, 'Boxworks')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(inMenu(page, 'Boxworks')).toBeHidden();
  await expect(switcher(page).locator('summary'), 'the focus is where the menu opens').toBeFocused();
  expect((await focused(page)).shown).toBe(true);
  await page.keyboard.press('Enter');
  await tabInto(page, inMenu(page, 'Boxworks'));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
});

test('ORG-AC11, org.switch.invite, org.accept.in: an invite waits in the menu of whom it is for', async ({ as, hosted }) => {
  test.slow();
  await invites(await as(ada), hosted, ben);
  const page = await as(ben);
  await page.goto(hosted.at('Boxworks'));
  await switcher(page).locator('summary').click();
  await expect(inMenu(page, /Acme.*invite/i)).toBeVisible();
  await expectAccessible(page);
  await inMenu(page, /Acme/).click();
  await expect(main(page).getByRole('heading', { level: 1 })).toContainText('Join');
  await says(page, 'Join Acme?');
  await says(page, `You are signed in as ${ben}.`);
  await looksRight(page, 'org.accept.in');
  await button(page, 'Join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
});

test('ORG-AC12, org.settings: the organization for an owner, an admin and a member', async ({ as, hosted }) => {
  test.slow();
  const page = await as(mia);
  for (const [role, words] of [['owner', 'You are an owner.'], ['admin', 'You are an admin.'], ['member', 'You are a member.']] as const) {
    hosted.becomes(mia, 'Acme', role);
    await page.goto(hosted.at('Acme', '/admin/organization'));
    await says(page, words);
    await expect(button(page, 'Save changes')).toHaveCount(role === 'member' ? 0 : 1);
    await looksRight(page, `org.settings.${role}`);
  }
  hosted.becomes(mia, 'Acme', 'admin');
  await page.reload();
  await field(page, 'Name').fill('www.harbour');
  await button(page, 'Save changes').click();
  await says(page, "A name can't be a web address. Leave the dot out.");
  await expect(field(page, 'Name')).toBeFocused();
  await looksRight(page, 'org.settings, with a name that is an address');
  await field(page, 'Name').fill('Acme and Daughters');
  await button(page, 'Save changes').click();
  await expect(switcher(page).locator('summary')).toContainText('Acme and Daughters');

  const owner = await as(ada);
  await owner.goto(hosted.at('Acme', '/admin/organization'));
  await says(owner, 'You are the only owner. To leave, make someone else an owner first.');
  await looksRight(owner, 'org.leave.owner');
  await main(owner).getByRole('link', { name: 'Open members' }).click();
  await expect(owner).toHaveURL(new RegExp(hosted.at('Acme', '/admin/members')));
});

test('ORG-AC11, ORG-AC13, org.members: the people, each state of it as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(ada);
  await page.goto(hosted.at('Acme', '/admin/members'));
  await heading(page, 'Members');
  await expect(rows(page)).toHaveCount(2);
  await expect(rowOf(page, ada).getByRole('button', { name: /remove/i }), 'one leaves by the page of the organization').toHaveCount(0);
  await looksRight(page, 'org.members, two of them');

  await page.goto(hosted.at('Acme', '/admin/members/invite'));
  await expect(main(page)).toContainText('They get an email with a link that works for 7 days.');
  await looksRight(page, 'org.invite.empty');
  await field(page, 'Email').fill(mia);
  await button(page, 'Send invite').click();
  await says(page, `${mia} is a member already.`);
  await expect(field(page, 'Email')).toHaveValue(mia);
  await expect(field(page, 'Email')).toBeFocused();
  await looksRight(page, 'org.invite.errors');

  await invites(page, hosted, ivy, 'Admin');
  await says(page, `Invite sent to ${ivy}.`);
  await says(page, 'Admin, invited today');
  await looksRight(page, 'org.invite.sent');

  // Without a script the choice is sent by its button; with one the button may go.
  const row = rowOf(page, mia);
  await row.getByRole('combobox').selectOption({ label: 'Member' });
  const save = row.getByRole('button', { name: /save|change/i });
  if (await save.isVisible()) await save.click();
  await says(page, `${mia} is now a member.`);
  await looksRight(page, 'org.members.changed');

  await rowOf(page, mia).getByRole('button', { name: /remove/i }).click();
  const question = page.getByRole('dialog');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain(`Remove ${mia}?`);
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('They lose access to Acme at once, and their tokens and connected apps for it end. Its forms and messages stay.');
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page);
    await expectAccessible(page);
  }
  await saysYes(page, /^Remove/);
  await says(page, `${mia} was removed.`);
  await expect(rows(page)).toHaveCount(1);
  await looksRight(page, 'org.members, after somebody was removed');

  await button(page, 'Take back').click();
  await says(page, `The invite to ${ivy} was taken back.`);
  await says(page, 'Invite someone to read and mark messages with you.');
  await looksRight(page, 'org.members.only');
});

test.describe('with every place taken', () => {
  test.use({ holds: { ...team, limits: { users: 2 } } });
  test('ORG-AC35, org.members.limit: the reason stands in place of what would invite', async ({ as, hosted }) => {
    test.slow();
    const page = await as(ada);
    await page.goto(hosted.at('Acme', '/admin/members'));
    await says(page, 'You use 2 of 2 users');
    await expect(main(page).getByRole('link', { name: 'Ask us for more' })).toBeVisible();
    await expect(main(page).getByRole('link', { name: /^Invite/ })).toHaveCount(0);
    await looksRight(page, 'org.members.limit');
    await page.goto(hosted.at('Acme', '/admin/members/invite'));
    await says(page, 'You use 2 of 2 users');
    await expect(button(page, 'Send invite')).toHaveCount(0);
    await looksRight(page, 'org.invite, with every place taken');
  });
});

test.describe('with one place left', () => {
  test.use({ holds: { ...team, limits: { users: 3 } } });
  test('ORG-AC11, org.accept.full: the last place was taken meanwhile, and the link can be opened again', async ({ as, hosted, mail }) => {
    test.slow();
    await invites(await as(ada), hosted, jon);
    const link = await linkTo(mail, hosted, jon);
    const page = await as(jon);
    await page.goto(link);
    await says(page, 'Join Acme?');
    hosted.fills('Acme', ben);
    await button(page, 'Join').click();
    await says(page, 'Acme has no free place');
    await says(page, `All its places for people are taken. Ask ${ada}, who invited you.`);
    await looksRight(page, 'org.accept.full', { atLeast: 0 });
  });
});

test('ORG-AC11, org.accept.new: somebody new chooses a password and is in, each state as it is drawn', async ({ as, page, hosted, mail }) => {
  test.slow();
  await invites(await as(ada), hosted, ivy);
  const link = await linkTo(mail, hosted, ivy);
  await page.goto(link);
  expect(page.url(), 'the address has no secret in it').not.toContain(link.split('/').at(-1));
  await says(page, 'First, choose a password.');
  await expect(field(page, 'Email')).toHaveValue(ivy);
  await expect(field(page, 'Email')).not.toBeEditable();
  await looksRight(page, 'org.accept.new');
  await sentAsItIs(page);
  await field(page, 'Password').fill('short');
  await button(page, 'Create account and join').click();
  for (const wrong of ['Too short. Use at least 12 characters.', 'Accept the terms to go on.']) await says(page, wrong);
  await looksRight(page, 'org.accept.new, with mistakes');
  await field(page, 'Password').fill(chosen);
  await main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } }); // on its words, before the links in them
  await button(page, 'Create account and join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
  await page.goto(link);
  await heading(page, 'This invite no longer works');
  await expect(main(page)).toContainText('An invite works once and for 7 days. Ask whoever invited you for a new one.');
  await looksRight(page, 'org.accept.old', { atLeast: 0 });
});

test('ORG-AC11, org.accept.other: an invite for another account, and who is in it already', async ({ as, hosted, mail }) => {
  test.slow();
  const owner = await as(ada);
  await invites(owner, hosted, jon);
  const link = await linkTo(mail, hosted, jon);
  const page = await as(ben);
  await page.goto(link);
  await heading(page, 'This invite is for someone else');
  await says(page, `It was sent to ${jon}. You are signed in as ${ben}.`);
  await looksRight(page, 'org.accept.other');
  await button(page, 'Sign out and use the other account').click();
  await says(page, jon);
  await looksRight(page, 'org.accept, signed out');
  if (!(await button(page, 'Log in').isVisible())) await main(page).getByRole('link', { name: 'Sign in' }).click();
  await field(page, 'Email').fill(jon);
  await field(page, 'Password').fill(passphrase);
  await button(page, 'Log in').click();
  await says(page, 'Join Acme?');
  await button(page, 'Join').click();
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Acme')}$`));
});

test('ORG-AC14, org.leave: leaving, each state of it as it is drawn', async ({ as, hosted }) => {
  test.slow();
  const page = await as(mia);
  await page.goto(hosted.at('Acme', '/admin/organization'));
  await button(page, /^Leave/).click();
  const question = page.getByRole('dialog');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('Leave Acme?');
  await expect.poll(async () => withoutMarks(await question.innerText())).toContain('You lose access at once, and your tokens and connected apps for it end. Invites you sent that still wait end too. Its forms and messages stay.');
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size);
    await expectNoSidewaysScroll(page);
    await expectAccessible(page);
  }
  await page.keyboard.press('Escape');
  await expect(question).toBeHidden();
  await button(page, /^Leave/).click();
  await saysYes(page, /^Leave/);
  await says(page, 'You left Acme.');
  await expect(page).toHaveURL(new RegExp(`${hosted.at('Boxworks')}$`));
  await looksRight(page, 'org.leave.done');

  await page.goto(hosted.at('Boxworks', '/admin/organization'));
  await button(page, /^Leave/).click();
  await saysYes(page, /^Leave/);
  await heading(page, nameIt);
  await says(page, 'You left Boxworks.');
  await looksRight(page, 'org.leave.done, with no other one');
});

test.describe('with names of many kinds', () => {
  const names = ['200 letters'.padEnd(60, 'OW'), 'שלום Harbour!', '<img src=x onerror=alert(1)>'];
  test.use({ holds: { organizations: names.map((name, n) => ({ name, members: [{ email: ada, role: 'owner' as const }, { email: `${'w'.repeat(50)}${n}@example.com`, role: 'admin' as const }] })), alone: [jon] } });
  test('ORG-AC8: a long name, one from right to left and one with HTML in it stand on every page as they were typed', async ({ as, hosted }) => {
    test.slow();
    const page = await as(ada);
    for (const name of names) {
      for (const path of ['/admin', '/admin/organization', '/admin/members', '/admin/members/invite', '/admin/organizations/new']) {
        await page.goto(hosted.at(name, path));
        expect(withoutMarks(await switcher(page).locator('summary').innerText()), path).toContain(name);
        await expect(page.locator('img[src="x"]'), path).toHaveCount(0);
        for (const size of [narrow, wide]) {
          await page.setViewportSize(size);
          await expectNoSidewaysScroll(page);
        }
        await expectAccessible(page);
      }
    }
  });
});

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false });
  test('ORG-AC8, ORG-AC11, ORG-AC13: one is made, somebody is invited, joins, gets a role, and leaves', async ({ as, page, hosted, mail }) => {
    const owner = await as(jon);
    await owner.goto('/admin');
    await field(owner, 'Name').fill('Harbour');
    await button(owner, 'Create organization').click();
    await owner.getByRole('link', { name: 'Members' }).first().click();
    await main(owner).getByRole('link', { name: /^Invite/ }).first().click();
    await field(owner, 'Email').fill(ivy);
    await button(owner, 'Send invite').click();
    await says(owner, `Invite sent to ${ivy}.`);

    await page.goto(await linkTo(mail, hosted, ivy));
    await field(page, 'Password').fill(chosen);
    await main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } });
    await button(page, 'Create account and join').click();
    await expect(switcher(page).locator('summary')).toContainText('Harbour');

    await owner.reload();
    await rowOf(owner, ivy).getByRole('combobox').selectOption({ label: 'Admin' });
    await rowOf(owner, ivy).getByRole('button', { name: /save|change/i }).click();
    await says(owner, `${ivy} is now an admin.`);

    await page.getByRole('link', { name: 'Organization', exact: true }).first().click();
    await button(page, /^Leave/).click();
    if (!(await main(page).getByRole('heading', { name: nameIt }).isVisible())) await button(page, /^Leave/).click(); // a page that asks first
    await says(page, 'You left Harbour.');
  });
});

/** Sentences of these pages that no browser comes to, each with why. */
const unseen: Record<string, string> = Object.fromEntries(Object.entries({
  'a state that another test here draws, or that the Go tests of the pages come to': [
    'Your role', 'An owner or an admin can change the settings.', 'You lose access to its messages at once.',
    'Its forms and people are kept apart from your other ones.', 'Work on this together', 'Invite someone to read and mark messages with you.',
    'Sign out and use the other account', 'No, thanks', 'Sign in', 'You are signed in as', 'This invite is for someone else', 'It was sent to', 'Sign in as', 'to join.',
    'This invite no longer works', 'An invite works once and for 7 days. Ask whoever invited you for a new one.',
    'has no free place', 'All its places for people are taken. Ask', 'You are in', 'already', 'Go to Home',
    'You use', 'No place is free for another one. Nothing changes for you.', 'You have a free organization already.',
  ],
  'a refusal, or a change that could not be made: the Go tests of the pages ask for each': [
    'Accept the terms to go on.', 'Choose a role.', 'Only an owner can do this. Ask', 'Nobody was invited.', 'is a member already.',
    'No place is free for another one.', 'Nothing was changed.', 'Type a name to go on.', 'A name has at most 60 letters.',
    "A name can't be a web address. Leave the dot out.", 'A name has no line breaks and no hidden signs.',
    'The email to', 'could not be sent.', 'days ago', 'Your changes were not saved. Try again.',
  ],
  'of the forms that write to whoever is out, which nothing here does': [
    'Their', 'address is taken off', 'address could not be taken off', 'yet. Change it on each form.', 'address was taken off',
    'You lose access at once, and your tokens and connected apps for it end. Invites you sent that still wait end too. Its forms and messages stay.',
  ],
  'no sentence of a page as it is written here: a date as Go names it, and what an error page is given where it can not be made': [
    'Jan 2, 2006', 'January 2', 'Page not found', 'Something went wrong',
  ],
}).flatMap(([why, all]) => all.map((words) => [words, why])));

// An install shows none of this, so its lists leave it out (pages.spec.ts, no-script.spec.ts): this comes to all of it.
test('GRD-R11, ORG-AC34: every page and every form of the organizations is come to', async ({ browserOf, page, hosted, mail, allowStatus }) => {
  test.slow();
  allowStatus(429);
  let seen = '';
  const browser = await browserOf(ada);
  const [owner, asked, others] = [await browser.newPage(), navigations(browser), navigations(page.context())];
  const look = async (on = owner) => void (seen += await wordsOn(on));

  await owner.goto(hosted.at('Acme', '/admin/organization'));
  await look();
  await field(owner, 'Name').fill('Acme Two');
  await button(owner, 'Save changes').click();
  await look();
  await invites(owner, hosted, ivy, 'Member');
  await look();
  await button(owner, 'Send again').click();
  await says(owner, `Invite sent to ${ivy}.`);
  await button(owner, 'Take back').click();
  await look();
  await rowOf(owner, mia).getByRole('combobox').selectOption({ label: 'Owner' });
  const save = rowOf(owner, mia).getByRole('button', { name: /save|change/i });
  if (await save.isVisible()) await save.click();
  await says(owner, `${mia} is now an owner.`);
  await look();
  await rowOf(owner, mia).getByRole('combobox').selectOption({ label: 'Admin' });
  if (await save.isVisible()) await save.click();
  await says(owner, `${mia} is now an admin.`);
  // One address too often: what was typed stays, beside the reason.
  const tooMany = main(owner).getByText('Too many invites were sent.');
  for (let n = 0; n < 20 && !(await tooMany.isVisible()); n++) {
    await invites(owner, hosted, 'eve@example.com');
    await owner.waitForLoadState();
  }
  await expect(tooMany).toBeVisible();
  await expect(field(owner, 'Email')).toHaveValue('eve@example.com');
  await look();
  await removes(owner, hosted, mia);
  await look();
  await owner.goto(hosted.at('Acme', '/admin/organizations/new'));
  await field(owner, 'Name').fill('Second');
  await button(owner, 'Create organization').click();
  await look();

  await page.goto(await linkTo(mail, hosted, 'eve@example.com', 3));
  await look(page);
  await field(page, 'Password').fill(chosen);
  await main(page).getByText('I accept the').click({ position: { x: 4, y: 6 } });
  await button(page, 'Create account and join').click();
  await page.goto(hosted.at('Acme', '/admin/organization'));
  await button(page, /^Leave/).click();
  await saysYes(page, /^Leave/);
  await heading(page, nameIt);
  await look(page);

  const paths = (method: string) => [...asked, ...others].filter((a) => a.method === method).map((a) => a.path);
  expect(notAsked(ofOrganizations.pages, paths('GET')), 'pages that nobody opened').toEqual([]);
  expect(notAsked(ofOrganizations.posts, paths('POST')), 'forms that nobody sent').toEqual([]);
  expect(ofOrganizations.templates.length, 'the templates of these pages are on the list in support/hosted.ts').toBeGreaterThan(0);
  const words = [...ofOrganizations.templates.map((file) => [file, wordsOf(file)] as const), ...Object.entries(ofOrganizations.partsOf).map(([file, { says }]) => [file, says] as const)];
  for (const [file, all] of words) {
    expect(all.filter((words) => !seen.includes(words) && !(words in unseen)), `words of templates/${file} that were not seen`).toEqual([]);
  }
  expect(wordsOfTheService(ofOrganizations.sentences).filter((words) => !seen.includes(words) && !(words in unseen)), 'sentences of internal/hosted that were not seen').toEqual([]);
});

async function removes(page: Page, hosted: Hosted, email: string) {
  await page.goto(hosted.at('Acme', '/admin/members'));
  await rowOf(page, email).getByRole('button', { name: /remove/i }).click();
  await saysYes(page, /^Remove/);
  await says(page, `${email} was removed.`);
}
