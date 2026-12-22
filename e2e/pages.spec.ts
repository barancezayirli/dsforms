import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { open } from './support/open.ts';
import { pages } from './support/pages.ts';
import { expect, test } from './support/test.ts';

// No test here asks for an error check: `test` watches every page by itself (watch.spec.ts proves that).

test.describe('T2-AC3: every page of a new install opens with no error and no missing file', () => {
  test.use({ baseURL: async ({ emptyApp }, use) => use(emptyApp.url) });
  for (const entry of pages.filter((p) => p.data === 'empty')) {
    test(entry.name, async ({ page, allowStatus }) => open(page, allowStatus, entry));
  }
});

test.describe('T2-AC3: every page of an app in use opens with no error and no missing file', () => {
  for (const entry of pages.filter((p) => p.data === 'seeded')) {
    test(entry.name, async ({ page, allowStatus, seeded }) => open(page, allowStatus, entry, seeded));
  }
});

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
  expect(registered, 'the search finds the routes').toContain('/admin/forms/{id}');
  const listed = pages.map((p) => p.route);
  expect(registered.filter((r) => !notPages.includes(r) && !listed.includes(r))).toEqual([]);
  // Registered by a constant, and by no address at all.
  expect(listed).toEqual(expect.arrayContaining(['/oauth/authorize', '404']));
});
