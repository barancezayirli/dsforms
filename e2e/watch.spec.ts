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
  ['opens /not-found-no-style', '/not-found-no-style', '/gone.css'],
  ['opens /script-throws in a second tab', '/script-throws', 'the menu is gone'],
  ['opens /script-throws as a second person', '/script-throws', 'the menu is gone'],
  ['opens /script-throws in a page the tests share', '/script-throws', 'the menu is gone'],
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

for (const [title, why] of [
  ['opens /fine', 'nothing is wrong with it'],
  ['opens /console-warning', 'a warning is not an error'],
  ['opens /not-found', 'the 404 is the page itself'],
  ['opens /server-error', 'the 500 is the page itself'],
  ['moves on from /slow', 'the picture was dropped by moving on'],
] as const) {
  test(`T2-AC3: a test that ${title} passes: ${why}`, () => {
    expect(result(title)).toEqual({ status: 'passed', says: '' });
  });
}

test('T2-AC3: no spec goes round the watching by taking the test of Playwright itself', () => {
  const e2e = join(root, 'e2e');
  const specs = readdirSync(e2e).filter((f) => f.endsWith('.spec.ts'));
  expect(specs).toContain('pages.spec.ts');
  const round = specs.filter((f) => /^import (?!type\b)[^;]*['"]@playwright\/test['"]/m.test(readFileSync(join(e2e, f), 'utf8')));
  expect(round).toEqual([]);
});
