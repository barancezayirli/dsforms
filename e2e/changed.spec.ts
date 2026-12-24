import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { checkout, expect, installed, run, test } from './support/harness.ts';

// `make e2e-changed`, in a copy of this checkout with one change: which browser tests it runs. Two of these let Playwright
// list them. The others stop at the command that `make` would give it: that needs nothing installed, and what a command
// lists is the same each time.

// Those that ask Playwright start it twice. The commands inside have their own, shorter deadline.
test.beforeEach(() => test.setTimeout(400_000));

/** Runs `make e2e-changed` in `dir`, a copy of the checkout, after `change`. `flags` are those of make. */
async function after(dir: string, change: string[], { base = 'HEAD', flags = [] as string[] } = {}) {
  const git = async (...args: string[]) => {
    const { code, output } = await run('git', args, { cwd: dir }).ended;
    expect(code, output).toBe(0);
  };
  await git('init', '-q');
  await git('add', '-A');
  // Without its upkeep, which git leaves running behind the commit: it would write in a folder that is being removed.
  await git('-c', 'maintenance.auto=false', '-c', 'user.name=t', '-c', 'user.email=t@example.invalid', 'commit', '-qm', 'before', '--no-verify');
  for (const f of change) writeFileSync(join(dir, f), `${readFileSync(join(dir, f), 'utf8')}\n`);
  const { code, output } = await run('make', [...flags, 'e2e-changed', `BASE=${base}`, 'E2E_ARGS=--list'], { cwd: dir }).ended;
  return {
    code,
    output,
    /** What `make` gives to Playwright, each time it calls it. */
    asked: [...output.matchAll(/npx playwright test(.*)$/gm)].map((m) => m[1]!.trim().split(/\s+/)),
    /** The specs that Playwright lists. */
    listed: [...new Set(output.match(/[\w-]+\.spec\.ts(?=:\d)/g) ?? [])].sort(),
  };
}

/** No spec is named, so it is every one. */
const EVERY = [['--list']];

test('T2-AC1: the short run runs every browser test when a page changed', async ({ scratch }) => {
  installed(scratch);
  const { code, asked, listed, output } = await after(scratch, ['templates/base.html']);
  // It names the file a test is written in: a spec whose tests all come from support/ is not in the list by its name.
  const specs = readdirSync(join(scratch, 'e2e')).filter((f) => f.endsWith('.spec.ts') && /\btest\(/.test(readFileSync(join(scratch, 'e2e', f), 'utf8')));
  expect(listed, output).toEqual(specs.sort());
  expect(listed, 'the search finds the specs').toContain('every-page.spec.ts');
  expect(asked).toEqual(EVERY);
  expect(code).toBe(0);
});

for (const shared of [
  'e2e/support/pages.ts',
  'e2e/support/signin.ts',
  'e2e/support/probes/watch.probe.ts',
  'e2e/playwright.config.ts',
  'e2e/probes.config.ts',
  'e2e/package-lock.json',
  'Makefile',
  '.github/workflows/test.yml',
  'internal/store/store.go',
  'internal/screen/screen.go',
]) {
  test(`T2-AC1: the short run asks for every browser test when only ${shared} changed`, async ({ scratch }) => {
    checkout(scratch);
    // -n says what it would run, and runs only what it needs to know that.
    const { code, asked, output } = await after(scratch, [shared], { flags: ['-n'] });
    expect(asked, output).toEqual(EVERY);
    expect(code).toBe(0);
  });
}

test('T2-AC1: the short run runs one spec when only that one changed', async ({ scratch }) => {
  installed(scratch);
  const { code, listed, output } = await after(scratch, ['e2e/pages.spec.ts']);
  expect(listed, output).toEqual(['pages.spec.ts']);
  expect(code).toBe(0);
});

test('T2-AC1: the short run runs none, and passes, when nothing a page is made from changed', async ({ scratch }) => {
  checkout(scratch);
  const { code, asked, listed, output } = await after(scratch, ['README.md']);
  expect(code, output).toBe(0);
  expect(output).toContain('no browser test');
  expect([asked, listed]).toEqual([[], []]);
});

test('T2-AC1: the short run fails when it can not tell what changed', async ({ scratch }) => {
  checkout(scratch);
  const { code, output } = await after(scratch, [], { base: 'no-such-commit' });
  expect(output).toContain('no-such-commit');
  expect(output).toMatch(/needs a commit/);
  expect(code).not.toBe(0);
});
