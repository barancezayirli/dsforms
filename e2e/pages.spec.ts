import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import type { Browser, Page } from '@playwright/test';
import type { App } from './support/app.ts';
import { openState } from './support/open.ts';
import { everything, pages, templates, type State } from './support/pages.ts';
import { seed } from './support/seed.ts';
import { expect, test } from './support/test.ts';

// That support/pages.ts has every page, and each in every state it can be in (GRD-R11). every-page.spec.ts goes over it.

test('T2-AC3: every page the program registers is on the list', () => {
  const root = new URL('..', import.meta.url).pathname;
  const go = execFileSync('git', ['ls-files', '-co', '--exclude-standard', '*.go'], { cwd: root, encoding: 'utf8' })
    .split('\n')
    .filter((f) => f && !f.endsWith('_test.go') && !f.startsWith('.claude/'));
  const registered = go.flatMap((f) =>
    [...readFileSync(`${root}${f}`, 'utf8').matchAll(/\.Get\("(\/[^"]*)"/g)].map((m) => m[1]),
  );
  // They answer with a redirect, plain text or a file, not a page.
  // The address of a form or a waitlist, opened, is a page for visitors (look.spec.ts, visitor_pages_test.go).
  const notPages = ['/f/{formID}', '/w/{waitlistID}', '/', '/healthz', '/admin/forms/{id}/export', '/admin/waitlists/{id}/export', '/admin/backups/export'];
  // Only the hosted service has these, and accounts.spec.ts looks at them.
  notPages.push('/signup', '/forgot', '/verify', '/verify/done', '/reset/done', '/address/done');
  expect(registered, 'the search finds the routes').toContain('/admin/forms/{id}');
  const listed = pages.map((p) => p.route);
  expect(registered.filter((r) => !notPages.includes(r) && !listed.includes(r))).toEqual([]);
  // Registered by a constant, and by no address at all.
  expect(listed).toEqual(expect.arrayContaining(['/oauth/authorize', '404']));
});

const folder = new URL('../templates/', import.meta.url).pathname;
const read = (file: string) => readFileSync(`${folder}${file}`, 'utf8');
const files = execFileSync('git', ['ls-files', '-co', '--exclude-standard', '*.html'], { cwd: folder, encoding: 'utf8' }).split('\n').filter(Boolean);
/** What a file has only for others, with the pages on which to look for its words: enough of them to have all. */
const shared: Record<string, string[]> = {
  'icons.html': [],
  'base.html': ['the frame', 'home, some of it can not be read'],
  'parts.html': ['quarantine, the worst one', 'form settings, a question with a title', 'waitlist settings', 'form, a page in the middle', 'message, over its list', 'message, hidden instructions'],
  'access_fields.html': ['new token', 'new token, with mistakes', 'new token, the forms can not be read'],
  'waitlist_fields.html': ['new waitlist'],
};
/** The pages that only the hosted service has: accounts.spec.ts looks at each of their states. */
const ofTheService = ['signup.html', 'forgot.html', 'reset.html', 'account_state.html', 'icons_hosted.html'];
const onlyThere = 'only the hosted service says it; accounts.spec.ts looks at it';
/** Words that no state of an app can show here, each with why. */
const unseen: Record<string, string> = {
  "Who it did not reach can't be read right now.": 'the data has to fail between two questions of one page; the same line as in "new email, what was sent before can not be read"',
  "The code can't be shown right now.": 'the data has to fail between a form that was not saved and its page; a line like the one before',
  'Recent activity per IP address': 'only the hosted service says it; TestTheOverviewSaysNothingOfARestart asks for it there',
  'No recent form submissions.': 'as the one before: an install says "since the last restart"',
  Email: onlyThere,
  'Forgot your password?': onlyThere,
  'Create an account': onlyThere,
  'We send a link to the new address first.': onlyThere,
  'Change email': onlyThere,
};

const tidy = (s: string) => s.replace(/&(\w+|#x?[0-9a-f]+);/gi, (all, name: string) => ({ amp: '&', lt: '<', gt: '>', quot: '"', rarr: '→', middot: '·', ndash: '–' })[name] ?? all).replace(/\s+/g, ' ').trim();

/** Every word a template has by itself, in whichever branch: its texts, and what it gives to a part. */
function wordsOf(template: string): string[] {
  const html = template.replace(/\{\{\/\*[\s\S]*?\*\/\}\}|<!--[\s\S]*?-->|<(script|style)[\s\S]*?<\/\1>/g, '');
  const given = [...html.matchAll(/\{\{(?:"[^"]*"|[^"}])*\}\}/g)].flatMap(([action]) => [...action.matchAll(/"(?:Title|Text|LinkText|Label|Hint|Sub|Placeholder|After|Wide|Copy)" (?:\(print )?"([^"]*)"/g)].map((m) => m[1]!));
  const texts = html.replace(/\{\{(?:"[^"]*"|[^"}])*\}\}/g, '\u0001').split(/<[^>]*>/).flatMap((s) => s.split('\u0001'));
  return [...new Set([...given, ...texts].map(tidy).filter((s) => /[a-z]{2}/i.test(s)))];
}

/** Every word a page has, whether it is shown or said, asked or hidden. */
const wordsOn = (page: Page) =>
  page.evaluate(() => {
    const said = [...document.querySelectorAll('*')].flatMap((el) => [...el.attributes].map((a) => a.value));
    return [document.documentElement.textContent, ...said].join(' ').replace(/\s+/g, ' ');
  });

test('GRD-R11: every template is on the list, or is a part of others', () => {
  const listed = new Set([...Object.values(templates), ...everything.map((s) => s.template), ...Object.keys(shared), ...ofTheService]);
  expect(files.filter((file) => !listed.has(file)), 'a template that no page of the list shows').toEqual([]);
  const names = everything.map((s) => s.name);
  expect(names, 'each state has a name of its own').toEqual([...new Set(names)]);
  expect(Object.values(shared).flat().filter((name) => !names.includes(name))).toEqual([]);
});

test.describe('GRD-R11: every state a template can be in is on the list', () => {
  for (const file of files) {
    const looks = everything.filter((s) => (file in shared ? shared[file]!.includes(s.name) : s.template === file));
    if (!looks.length) continue;
    test(file, async ({ browser, emptyApp, app, seeded, full, startOwn, allowStatus }) => {
      const at = async (state: State) => {
        if (state.data === 'full') return full;
        if (state.data === 'seeded') return { app, d: seeded };
        if (state.data === 'empty') return { app: emptyApp, d: seeded };
        const own = await startOwn(state.env);
        return { app: own, d: state.data === 'own' ? await seed(own) : seeded };
      };
      let seen = '';
      for (const state of looks) seen += await wordsIn(browser, await at(state), state, allowStatus);
      const missing = wordsOf(read(file)).filter((words) => !seen.includes(words) && !(words in unseen));
      expect(missing, `words of templates/${file} that no state on the list shows: add the state to support/pages.ts`).toEqual([]);
      const wrong = [...read(file).matchAll(/\(\.At "(\w+)"\)/g)].map((m) => `${m[1]}-error`)
        // The fields of the card for another email are the hosted service's alone.
        .filter((id) => !['email-error', 'email_password-error'].includes(id));
      expect(wrong.filter((id) => !seen.includes(id)), 'fields that can be wrong, and are in no state on the list').toEqual([]);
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
