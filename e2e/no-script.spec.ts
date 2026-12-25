import { readdirSync, readFileSync } from 'node:fs';
import { actions, hooks, notFromAPage } from './support/actions.ts';
import { phone } from './support/expect.ts';
import { onlyOnTheService } from './support/hosted.ts';
import { registered } from './support/program.ts';
import { seed } from './support/seed.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// All that a person can do in the app is done with a script and without one, and comes to the same (GRD-AC35). The
// list is support/actions.ts, and the first tests here hold it to the program and to its scripts.

const root = new URL('..', import.meta.url).pathname;
const all = Object.values(actions).flat();

test('GRD-AC35: every address that takes something is on the written list of actions', () => {
  const taking = registered('Post');
  expect(taking.length, 'the search finds the routes').toBeGreaterThan(25);
  const listed = [...all.flatMap((a) => a.post ?? []), ...Object.keys(notFromAPage), ...onlyOnTheService.posts];
  // What ends in /* takes nothing: it refuses whatever else is below.
  expect(taking.filter((path) => !listed.includes(path) && !path.endsWith('/*')), 'not in support/actions.ts').toEqual([]);
  expect(listed.filter((path) => !taking.includes(path)), 'in support/actions.ts, and the program has no such address').toEqual([]);
});

test('GRD-AC35: all that a script does to a page is on the list, with how it is done without the script', () => {
  const folder = `${root}static/`;
  const scripts = readdirSync(folder).filter((f) => f.endsWith('.js')).map((f) => readFileSync(`${folder}${f}`, 'utf8')).join('\n');
  const used = new Set([...scripts.matchAll(/(?:\[|Attribute\(\s*['"])data-([a-z-]+)/g)].map((m) => m[1]!));
  expect(used.size, 'the search finds what the scripts look for').toBeGreaterThan(25);
  expect([...used].filter((name) => !(name in hooks)), 'not in support/actions.ts').toEqual([]);
  expect(Object.keys(hooks).filter((name) => !used.has(name)), 'in support/actions.ts, and no script looks for it').toEqual([]);
});

for (const scripts of [true, false]) {
  test.describe(scripts ? 'with a script' : 'without a script, on a phone', () => {
    test.use({ ...inOwnApp, javaScriptEnabled: scripts, ...(!scripts && { viewport: phone }) });
    for (const [group, list] of Object.entries(actions)) {
      for (const { name, run } of list) {
        test(`GRD-AC35: ${group}: ${name}`, async ({ page, ownApp, allowStatus }) => {
          allowStatus(404); // what was deleted is asked for again
          const d = await seed(ownApp);
          await signIn(page);
          await run({
            page, app: ownApp, d, scripts,
            sure: async (button) => {
              const name = (await button.innerText()).trim();
              await button.click();
              if (!scripts) return;
              const question = page.getByRole('dialog').or(page.getByRole('alertdialog')).filter({ has: page.locator('[data-question-ok]') });
              await expect(question, `"${name}" asks first`).toBeVisible();
              await question.locator('[data-question-ok]').click();
            },
          });
        });
      }
    }
  });
}
