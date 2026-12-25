import { existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { alive, checkout, expect, installed, makeE2e, otherCopy, root, run, test, type Seen } from './support/harness.ts';
import { until } from './support/until.ts';

// `make e2e` itself, in a copy of this checkout, over one small probe instead of the specs.

// One after another, in one worker: each has the computer's cores for its own builds, and finds what the one before built.
test.describe.configure({ mode: 'default' });

// Each of these installs, builds and starts a program. The commands inside have their own, shorter deadline.
test.beforeEach(() => test.setTimeout(400_000));

function expectNothingLeft(seen: Seen | undefined): asserts seen is Seen {
  expect(seen, 'the probe ran and wrote down its app').toBeDefined();
  expect(alive(seen!.pid), 'the program still runs').toBe(false);
  expect(existsSync(seen!.folder), 'its folder is still there').toBe(false);
}

test('T2-AC1: on a clean checkout one command builds, starts, tests, stops and removes the folder', async ({ scratch }) => {
  checkout(scratch);
  expect(existsSync(join(scratch, 'e2e/node_modules')), 'nothing is installed yet').toBe(false);
  const e2e = makeE2e(scratch, 'passes');
  const { code, output } = await e2e.ended;
  expect(output).toContain('1 passed');
  expect(code).toBe(0);
  const seen = e2e.record();
  expectNothingLeft(seen);
  expect(seen.folder.startsWith(scratch), 'its folder is outside the checkout').toBe(false);
});

test('T2-AC1: beside another copy, in a shell set up for real data and real mail, it touches none of them', async ({ scratch }) => {
  const dir = installed(join(scratch, 'checkout'));
  const data = join(scratch, 'real.db');
  writeFileSync(data, 'the real data');
  const other = await otherCopy();
  try {
    const at = `127.0.0.1:${other.port}`;
    const e2e = makeE2e(dir, 'passes', {
      DB_PATH: data,
      BACKUP_LOCAL_DIR: join(scratch, 'backups'),
      LISTEN_ADDR: at,
      BASE_URL: `http://${at}`,
      SMTP_HOST: 'mail.real.invalid',
      SMTP_PORT: '25',
      SMTP_FROM: 'real@real.invalid',
      RATE_BURST: 'the program refuses to start with this',
    });
    const { code, output } = await e2e.ended;
    expect(output).toContain('1 passed');
    expect(code).toBe(0);
    const seen = e2e.record();
    expectNothingLeft(seen);

    expect(seen.url).not.toContain(`:${other.port}`);
    expect(other.requests, 'what the tests asked the other copy').toEqual([]);
    expect(await (await fetch(`http://${at}/`)).text(), 'the other copy still answers').toBe('ok');

    expect(readFileSync(data, 'utf8')).toBe('the real data');
    expect(readdirSync(scratch).sort(), 'nothing was written beside it').toEqual(['checkout', 'real.db']);
    // The program says at its start which mail server it will use.
    expect(seen.output).toMatch(/email notifications/);
    expect(seen.output).not.toContain('mail.real.invalid');
  } finally {
    await other.stop();
  }
});

test('T2-AC1: when a browser test fails the command fails, and its program is stopped all the same', async ({ scratch }) => {
  installed(scratch);
  const e2e = makeE2e(scratch, 'fails');
  const { code, output } = await e2e.ended;
  expect(output).toContain('what it should say');
  expect(code).not.toBe(0);
  expectNothingLeft(e2e.record());
});

test('T2-AC1: when the build fails the command says why, and tests no older build', async ({ scratch }) => {
  installed(scratch);
  const good = makeE2e(scratch, 'passes');
  expect((await good.ended).output).toContain('1 passed');

  writeFileSync(join(scratch, 'broken.go'), 'package main\n\nvar broken int = "words where a number goes"\n');
  const record = join(scratch, 'second.json');
  const bad = await run('make', ['e2e', 'E2E_ARGS=--config=probes.config.ts passes'], {
    cwd: scratch,
    env: { E2E_RECORD: record },
  }).ended;
  expect(bad.output).toContain('words where a number goes');
  expect(bad.code).not.toBe(0);
  expect(existsSync(record), 'a test ran').toBe(false);
  expect(bad.output).not.toContain('1 passed');
});

test("T2-AC1: when the program refuses to start the command fails with the program's words, and no test runs", async ({ scratch }) => {
  installed(scratch);
  writeFileSync(join(scratch, 'broken.go'), 'package main\n\nfunc init() { panic("no room at the inn") }\n');
  const e2e = makeE2e(scratch, 'passes');
  const { code, output } = await e2e.ended;
  expect(output).toContain('no room at the inn');
  expect(code).not.toBe(0);
  expect(e2e.record(), 'a test ran').toBeUndefined();
});

test('T2-AC1: two checkouts run it at the same time, each on its own program and data', async ({ scratch }) => {
  const [a, b] = ['a', 'b'].map((name) => {
    const dir = installed(join(scratch, name));
    const page = join(dir, 'templates/login.html');
    writeFileSync(page, readFileSync(page, 'utf8').replace('{{template "bare-end"}}', `<p>build ${name}</p>{{template "bare-end"}}`));
    return dir;
  });
  const runs = [
    makeE2e(a, 'meets', { E2E_OTHER_RECORD: join(b, 'record.json') }),
    makeE2e(b, 'meets', { E2E_OTHER_RECORD: join(a, 'record.json') }),
  ];
  for (const { code, output } of await Promise.all(runs.map((r) => r.ended))) {
    expect(output, 'the second start passed').toContain('1 flaky');
    expect(code).toBe(0);
  }
  const [one, two] = runs.map((r) => r.record());
  expectNothingLeft(one);
  expectNothingLeft(two);
  expect(two.url).not.toBe(one.url);
  expect(two.folder).not.toBe(one.folder);
  expect(one.signInPage).toContain('build a');
  expect(two.signInPage).toContain('build b');
});

test('T2-AC1: stopped with Ctrl-C it fails, and leaves no program and no folder behind', async ({ scratch }) => {
  installed(scratch);
  const e2e = makeE2e(scratch, 'hangs');
  // The command can end first when it is broken; then there is nothing to interrupt.
  await Promise.race([until('the probe to run', e2e.record, 170_000), e2e.ended]);
  expect(e2e.record(), 'the probe ran').toBeDefined();
  e2e.interrupt();
  expect((await e2e.ended).code).not.toBe(0);
  expectNothingLeft(e2e.record());
});

test('T2-AC1: a spec that asks to run alone fails the command, on any computer', async ({ scratch }) => {
  installed(scratch);
  // Written here, so that no file of the project ever holds one.
  writeFileSync(
    join(scratch, 'e2e/support/probes/alone.probe.ts'),
    `import { test } from '../test.ts';\ntest.${'only'}('alone', () => {});\ntest('left out', () => { throw new Error('never seen'); });\n`,
  );
  // GitHub sets CI, a person's computer doesn't.
  const { code, output } = await makeE2e(scratch, 'alone', { CI: '' }).ended;
  expect(output).not.toContain('1 passed');
  expect(output).toContain('alone.probe.ts');
  expect(code).not.toBe(0);
});

test('T2-AC1: every make target is phony, so a file or folder with its name never makes it pass without running', () => {
  const makefile = readFileSync(join(root, 'Makefile'), 'utf8');
  const targets = [...makefile.matchAll(/^([a-z][\w-]*):(?!=)/gm)].map((m) => m[1]);
  const phony = [...makefile.matchAll(/^\.PHONY:(.*)$/gm)].flatMap((m) => m[1].trim().split(/\s+/));
  expect(targets, 'the search finds the targets').toContain('e2e');
  expect(phony.sort()).toEqual(targets.sort());
});
