import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, root, run, test } from './support/harness.ts';

// What `test` does to a test whose page has something wrong. The pages are in support/probes/watch.probe.ts.

interface Suite {
  suites?: Suite[];
  specs?: { title: string; tests: { results: { status: string; errors: { message?: string }[] }[] }[] }[];
}
const results = new Map<string, { status: string; says: string }>();

test.describe.configure({ mode: 'default' }); // One run of the probes serves them all.

test.beforeAll(async ({}, info) => {
  test.setTimeout(150_000);
  const file = info.outputPath('probes.json');
  const { output } = await run(
    'npx',
    ['playwright', 'test', '--config=probes.config.ts', '--reporter=json', `--output=${info.outputPath('probes')}`, 'watch.probe'],
    { cwd: join(root, 'e2e'), env: { PLAYWRIGHT_JSON_OUTPUT_FILE: file }, deadlineMs: 120_000 },
  ).ended;
  let report: Suite;
  try {
    report = JSON.parse(readFileSync(file, 'utf8')) as Suite;
  } catch (err) {
    throw new Error(`the probes left no report (${String(err)}):\n${output}`);
  }
  const walk = (s: Suite): void => {
    s.suites?.forEach(walk);
    for (const spec of s.specs ?? []) {
      const [result] = spec.tests[0].results;
      results.set(spec.title, { status: result.status, says: result.errors.map((e) => e.message).join('\n') });
    }
  };
  walk(report);
});

function result(title: string) {
  const r = results.get(title);
  if (!r) throw new Error(`no probe "${title}"; there are: ${[...results.keys()].join(', ')}`);
  return r;
}

// The page, what must be named beside it, and why.
for (const [title, page, names] of [
  ['opens /script-throws', '/script-throws', 'the menu is gone'],
  ['opens /promise-rejects', '/promise-rejects', 'nobody caught this'],
  ['opens /console-error', '/console-error', 'the list is empty by mistake'],
  ['opens /no-style', '/no-style', '/gone.css'],
  ['opens /no-script', '/no-script', '/gone.js'],
  ['opens /no-picture', '/no-picture', '/gone.png'],
  ['opens /no-font', '/no-font', '/gone.woff2'],
  ['opens /broken-line', '/broken-line', '/cut.png'],
  ['opens /no-frame', '/no-frame', '/gone-frame'],
  ['opens /not-found-no-style and allows 404', '/not-found-no-style', '/gone.css'],
  ['opens /not-found', '/not-found', '404'],
  ['opens /server-error', '/server-error', '500'],
  ['opens /server-error and allows 404', '/server-error', '500'],
  ['posts a form into /server-error', '/server-error', '500'],
  ['opens /piece', '/server-error', '500'],
  ['posts a form into /held and moves on', '/held', 'ERR_ABORTED'],
  ['sends to /server-error by itself', '/server-error', 'was answered 500'],
  ['sends to /form by itself, which is the form again', '/form', 'did not look'],
  ['sends to /signed-out by itself, which leads to the sign-in', '/admin/login', 'did not look'],
  ['sends to /signed-out by itself, and is not led on', '/signed-out', 'to /admin/login'],
  ['opens /script-throws in a second tab', '/script-throws', 'the menu is gone'],
  ['opens /script-throws as a second person', '/script-throws', 'the menu is gone'],
  ['opens /script-throws in a page the tests share', '/script-throws', 'the menu is gone'],
  ['opens /script-throws in a page of a worker fixture', '/script-throws', 'the menu is gone'],
  ['comes after /console-error was opened', '/console-error', 'the list is empty by mistake'],
  ['opens /console-error, then a fine page', '/console-error', 'the list is empty by mistake'],
] as const) {
  test(`T2-AC3: a test that ${title} fails, and names the page and ${names}`, () => {
    const { status, says } = result(title);
    expect(status).toBe('failed');
    expect(says).toMatch(new RegExp(`${page}\\b`));
    expect(says).toContain(names);
  });
}

test('T2-AC3: a failure of the test itself does not hide what the page did wrong', () => {
  const { status, says } = result('opens /no-style and fails by itself too');
  expect(status).toBe('failed');
  expect(says).toContain('another title');
  expect(says).toContain('/gone.css');
});

test('T2-AC1: a test that adds to the app other tests share fails, and says what it added and what to use', () => {
  const { status, says } = result('adds to the shared app');
  expect(status).toBe('failed');
  expect(says).toMatch(/forms: \d+ rows, now \d+/);
  expect(says).toContain('ownApp');
});

test('T2-AC1: a test that changes what is in the app other tests share fails, though no row is added', () => {
  const { status, says } = result('changes what is in the shared app');
  expect(status).toBe('failed');
  expect(says).toMatch(/forms: other contents/);
  expect(says).toContain('ownApp');
});

for (const [title, why] of [
  ['opens /fine', 'nothing is wrong with it'],
  ['opens /console-warning', 'a warning is not an error'],
  ['opens /not-found and allows 404', 'the 404 is the page itself, and the test says so'],
  ['opens /no-frame and allows 404', 'the 404 is the page in the frame, and the test says so'],
  ['opens /server-error and allows 500', 'the 500 is the page itself, and the test says so'],
  ['opens /piece and allows 500', 'the 500 is a piece of the page that its script asked for, and the test says so'],
  ['moves on from /slow', 'the picture was dropped by moving on'],
  ['sends to /server-error by itself and looks', 'it knows what it was answered'],
  ['signs in to the shared app and reads what seed made', 'another test sees no difference'],
  ['finds a message new that was opened before in the shared app', 'what the tests share stays unread'],
  ['adds to an app of its own', 'no other test uses it'],
] as const) {
  test(`T2-AC3: a test that ${title} passes: ${why}`, () => {
    expect(result(title)).toEqual({ status: 'passed', says: '' });
  });
}

test('T2-AC3: nothing in e2e/ goes round the watching by taking the test of Playwright itself', () => {
  const e2e = join(root, 'e2e');
  const files = readdirSync(e2e, { recursive: true, encoding: 'utf8' })
    .filter((f) => f.endsWith('.ts') && !/(^|\/)(node_modules|test-results|playwright-report)\//.test(f));
  expect(files).toEqual(expect.arrayContaining(['pages.spec.ts', join('support', 'probes', 'watch.probe.ts')]));
  // The configs need its defineConfig, and support/test.ts is what adds the watching. Types alone run nothing.
  const round = files.filter((f) => !f.endsWith('.config.ts') && f !== join('support', 'test.ts'))
    .filter((f) => /^(import|export)\s(?!type\b)[^;]*['"]@?playwright\/test['"]/m.test(readFileSync(join(e2e, f), 'utf8')));
  expect(round).toEqual([]);
});
