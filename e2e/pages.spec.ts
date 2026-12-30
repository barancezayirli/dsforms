import type { Browser, Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { emptyForAMember, onlyOnTheService } from './support/hosted.ts';
import { openState } from './support/open.ts';
import { everything, pages, templates, type State } from './support/pages.ts';
import { canBeWrong, ofTheServiceAlone, registered, speaksOf, templateFiles, wordsOf, wordsOn } from './support/program.ts';
import { seed } from './support/seed.ts';
import { notSeen, unseenOf } from './support/seen.ts';
import { expect, test, type Allows, type Apps, type Own } from './support/test.ts';

// That support/pages.ts has every page, and each in every state it can be in (GRD-R11). every-page.spec.ts goes over it.

test('T2-AC3: every page the program registers is on the list', () => {
  const all = registered('Get');
  // They answer with a redirect, plain text, a file or an email (freebie.spec.ts), not a page.
  // The address of a form or a waitlist, opened, is a page for visitors (look.spec.ts, visitor_pages_test.go), and so are
  // a ready-made form, whose colours are not the app's, and a link to leave a waitlist: both are among the states. So is an action that waits for a person, which `seed` makes none of.
  const notPages = ['/embed.js', '/f/{formID}/form', '/f/{formID}', '/w/{waitlistID}', '/w/{waitlistID}/leave/{key}', '/', '/healthz', '/f/{formID}/thanks/{key}/file', '/admin/forms/{id}/after/{step}/turn-on', '/admin/forms/{id}/freebie/email', '/admin/forms/{id}/export', '/admin/waitlists/{id}/export', '/admin/backups/export', '/admin/skills/{file}', '/.well-known/oauth-authorization-server',
    '/.well-known/oauth-protected-resource', '/.well-known/oauth-protected-resource/mcp', '/mcp', '/static/*', // for apps and agents, and the files of the pages
    '/admin/plan/*']; // whatever else is below: refused, as an address of paying is
  expect(all, 'the search finds the routes').toEqual(expect.arrayContaining(['/admin/forms/{id}', '/oauth/authorize', '/verify/{secret}']));
  const listed = pages.map((p) => p.route);
  const left = [...notPages, ...onlyOnTheService.pages];
  expect(all.filter((r) => !left.includes(r) && !listed.includes(r))).toEqual([]);
  expect(left.filter((r) => !all.includes(r)), 'left out, and the program has no such page').toEqual([]);
  expect(listed, 'registered by no address at all').toContain('404');
});

/** What a file has only for others, with the pages on which to look for its words: enough of them to have all. */
const shared: Record<string, string[]> = {
  'icons.html': [],
  'icons_hosted.html': [],
  'base.html': ['the frame', 'home, some of it can not be read'],
  'parts.html': ['quarantine, the worst one', 'form settings, a question with a title', 'form connect, with a landing page', 'form connect, with chosen fields', 'waitlist settings', 'form, a page in the middle', 'message, over its list', 'message, hidden instructions', 'form after a submit, ten with one off and one failing', 'form after a submit, one that waits for a person', 'an action, for a tag', 'Twenty, connected', 'form freebie, a file', 'the name before visitors, shown', 'thanks of a form, with our name'],
  'access_fields.html': ['new token', 'new token, with mistakes', 'new token, the forms can not be read', 'tokens, an ended one and an app'],
  'waitlist_fields.html': ['new waitlist'],
  // Only the hosted service has somebody whose role is too small: roles.spec.ts.
  'role_no.html': [],
};
/** Words that no state of an app can show here, each with why. */
const unseen: Record<string, string> = {
  "Who it did not reach can't be read right now.": 'the data has to fail between two questions of one page; the same line as in "new email, what was sent before can not be read"',
  "The code can't be shown right now.": 'the data has to fail between a form that was not saved and its page; a line like the one before',
  'Recent activity per IP address': 'only the hosted service says it; TestTheOverviewSaysNothingOfARestart asks for it there',
  'No recent form submissions.': 'as the one before: an install says "since the last restart"',
  'No address': 'only the hosted service says it, of a form or a waitlist that came back from a copy after its address was given away; TestALostAddressIsInNoList asks for it there',
  "Its address can't be shown right now.": 'as the one before, where the main database can\'t be asked; TestAnAddressThatCanNotBeLookedUpIsNotGuessed',
};

/** What a template says on an install: its words, but for those that only the hosted service has. */
const saysHere = (file: string) => wordsOf(file).filter((one) => !onlyOnTheService.partsOf[file]?.says.includes(one) && !emptyForAMember.some((e) => e.template === file && e.says.includes(one)));

test('GRD-R11: every template is on the list, or is a part of others', () => {
  const listed = new Set([...Object.values(templates), ...everything.map((s) => s.template), ...Object.keys(shared), ...onlyOnTheService.templates]);
  expect(templateFiles.filter((file) => !listed.has(file)), 'a template that no page of the list shows').toEqual([]);
  const names = everything.map((s) => s.name);
  expect(names, 'each state has a name of its own').toEqual([...new Set(names)]);
  expect(Object.values(shared).flat().filter((name) => !names.includes(name))).toEqual([]);
  const said = templateFiles.filter((file) => !onlyOnTheService.templates.includes(file)).flatMap(saysHere);
  expect(Object.keys(unseen).filter((one) => !said.includes(one)), 'on the list of what is not seen, and said nowhere').toEqual([]);
});

/** How many states one test opens: some start an app of their own, and each test has the same time. */
const atATime = 4;

test.describe('GRD-R11: every state a template can be in is on the list', () => {
  for (const file of templateFiles) {
    const looks = everything.filter((s) => (file in shared ? shared[file]!.includes(s.name) : s.template === file));
    if (!looks.length) continue;
    const parts = Array.from({ length: Math.ceil(looks.length / atATime) }, (_, n) => looks.slice(n * atATime, (n + 1) * atATime));
    /** The words of each part, by the tests before the last one, which opens its own and judges all of them. */
    const read: string[] = [];
    type Given = Pick<Apps & Own & Allows, 'emptyApp' | 'app' | 'seeded' | 'full' | 'startOwn' | 'allowStatus'> & { browser: Browser };
    const reads = async (n: number, { browser, emptyApp, app, seeded, full, startOwn, allowStatus }: Given) => {
      const at = async (state: State) => {
        if (state.data === 'full') return full;
        if (state.data === 'seeded') return { app, d: seeded };
        if (state.data === 'empty') return { app: emptyApp, d: seeded };
        const own = await startOwn(state.env);
        return { app: own, d: state.data === 'own' ? await seed(own) : seeded };
      };
      let words = '';
      for (const state of parts[n]!) words += await wordsIn(browser, await at(state), state, allowStatus);
      read[n] = words;
    };
    test.describe(() => {
      test.describe.configure({ mode: 'serial' }); // one after another in one worker, so that the last has what the others read
      for (const n of parts.keys()) {
        if (n === parts.length - 1) break;
        test(`${file}, its states from ${n * atATime + 1} on`, async ({ browser, emptyApp, app, seeded, full, startOwn, allowStatus }) => {
          await reads(n, { browser, emptyApp, app, seeded, full, startOwn, allowStatus });
        });
      }
      test(file, async ({ browser, emptyApp, app, seeded, full, startOwn, allowStatus }) => {
        await reads(parts.length - 1, { browser, emptyApp, app, seeded, full, startOwn, allowStatus });
        expect(Object.keys(read), `this one judges what the tests before it read, so run them all: -g ${file}`).toHaveLength(parts.length);
        const seen = read.join('');
        const [there, words] = [onlyOnTheService.partsOf[file], saysHere(file)];
        expect.soft(speaksOf(ofTheServiceAlone, seen), 'ORG-AC29, PAY-AC42: an install names no organization, member, plan, upgrade or invite, and no price, payment or Stripe').toEqual([]);
        expect(notSeen([{ of: `templates/${file}`, words, seen }], unseenOf(unseen, words)), 'a word that no state on the list shows: add the state to support/pages.ts').toEqual([]);
        const wrong = canBeWrong(file).filter((name) => !seen.includes(`${name}-error`) && !there?.wrong?.includes(name));
        expect(wrong, 'fields that can be wrong, and are in no state on the list').toEqual([]);
      });
    });
  }
});

async function wordsIn(browser: Browser, { app, d }: { app: App; d: unknown }, state: State, allowStatus: (status: number) => void): Promise<string> {
  const context = await browser.newContext({ baseURL: app.url, viewport: { width: state.widths?.[0] ?? 1280, height: 1600 } });
  const page = await context.newPage();
  await openState({ page, app, d: d as never, allowStatus }, state);
  const words = await wordsOn(page);
  await context.close();
  return words;
}
