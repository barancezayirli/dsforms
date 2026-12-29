import { readdirSync, readFileSync } from 'node:fs';
import { actions, hooks, notFromAPage, readyHooks } from './support/actions.ts';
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

/** The scripts of the ready-made form, which run on a website of somebody else, and their page. */
const ofTheReadyForm = ['embed.js', 'form.js'];
const code = (file: string) => readFileSync(`${root}${file}`, 'utf8').replace(/\/\*[^]*?\*\/|^\s*\/\/.*$/gm, '');
const words = (text: string, by: RegExp) => [...text.matchAll(by)].map((m) => m[1]!);
/** Where a script asks for a hook in a way that the search for its name does not see. */
const unseen = (text: string) => words(text, /(\bdataset\b|['"`[]data-['"`$])/g);

test('GRD-AC35: all that a script does to a page is on the list, with how it is done without the script', () => {
  const scripts = readdirSync(`${root}static/`).filter((f) => f.endsWith('.js') && !ofTheReadyForm.includes(f)).map((f) => code(`static/${f}`)).join('\n');
  const used = new Set(words(scripts, /(?:\[|Attribute\(\s*['"])data-([a-z-]+)/g));
  expect(used.size, 'the search finds what the scripts look for').toBeGreaterThan(25);
  expect(unseen(scripts), 'its name is not written out, so nothing holds it to the list').toEqual([]);
  expect([...used].filter((name) => !(name in hooks)), 'not in support/actions.ts').toEqual([]);
  expect(Object.keys(hooks).filter((name) => !used.has(name)), 'in support/actions.ts, and no script looks for it').toEqual([]);
});

test('GRD-AC35, ACT-AC28: all that the scripts of a ready-made form look for is on its list, with what a visitor has without them', () => {
  const scripts = ofTheReadyForm.map((f) => code(`static/${f}`)).join('\n');
  // form.js puts the names of its failures together, fail('many'), so they are read there and in the page that has the words.
  const used = new Set([...words(scripts, /\bdata-([a-z][a-z-]*)/g), ...words(scripts, /\bfail\(\s*['"`]([a-z-]+)/g), ...words(code('templates/public_form.html'), /\sdata-([a-z][a-z-]*)/g)]);
  expect(used.size, 'the search finds what the scripts look for').toBeGreaterThan(15);
  expect(unseen(scripts), 'its name is not written out, but for the one in fail()').toEqual(["'data-'"]);
  expect([...used].filter((name) => !(name in readyHooks)), 'not in support/actions.ts').toEqual([]);
  expect(Object.keys(readyHooks).filter((name) => !used.has(name)), 'in support/actions.ts, and neither script looks for it').toEqual([]);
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
