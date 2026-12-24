// What the program itself says of its pages, read in its source: the addresses it registers and the words it has. The
// lists of the tests are held to it, so that none is forgotten.
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';

const root = new URL('../..', import.meta.url).pathname;

/** The files of the program that end so, by their path from its root. No test is one. */
const files = (ending: string) =>
  execFileSync('git', ['ls-files', '-co', '--exclude-standard', `*${ending}`], { cwd: root, encoding: 'utf8' })
    .split('\n')
    .filter((f) => f && !f.endsWith('_test.go') && !f.startsWith('.claude/'));
const text = (file: string) => readFileSync(`${root}${file}`, 'utf8');

/** The addresses that are registered for a method: written there, by a constant of oauth, or one after another in a loop. */
export function registered(method: 'Get' | 'Post'): string[] {
  const go = files('.go').map(text);
  const constants = Object.fromEntries(go.flatMap((t) => [...t.matchAll(/^\s*(Path\w+)\s*=\s*"([^"]+)"/gm)].map((m) => [m[1]!, m[2]!])));
  return go.flatMap((t) => [
    ...[...t.matchAll(new RegExp(`\\.${method}\\("(/[^"]*)"`, 'g'))].map((m) => m[1]!),
    ...[...t.matchAll(new RegExp(`\\.${method}\\(oauth\\.(Path\\w+)`, 'g'))].map((m) => constants[m[1]!] ?? `the unknown address ${m[1]}`),
    ...[...t.matchAll(/^(\s*)for _, (\w+) := range \[\]string\{([^\n]*)\} \{\n([\s\S]*?)\n\1\}/gm)]
      .filter(([, , name, , body]) => body!.includes(`.${method}(${name},`))
      .flatMap(([, , , list]) => [...list!.matchAll(/"([^"]*)"/g)].map((m) => m[1]!)),
  ]);
}

export const templateFiles = files('.html').filter((f) => f.startsWith('templates/')).map((f) => f.slice('templates/'.length));
const template = (file: string) => text(`templates/${file}`);

const tidy = (s: string) => s.replace(/&(\w+|#x?[0-9a-f]+);/gi, (all, name: string) => ({ amp: '&', lt: '<', gt: '>', quot: '"', rarr: '→', middot: '·', ndash: '–' })[name] ?? all).replace(/\s+/g, ' ').trim();
const wordy = (all: string[]) => [...new Set(all.map(tidy).filter((s) => /[a-z]{2}/i.test(s)))];

/** Every word a template has by itself, in whichever branch: its texts, and what it gives to a part. */
export function wordsOf(file: string): string[] {
  const html = template(file).replace(/\{\{\/\*[\s\S]*?\*\/\}\}|<!--[\s\S]*?-->|<(script|style)[\s\S]*?<\/\1>/g, '');
  const given = [...html.matchAll(/\{\{(?:"[^"]*"|[^"}])*\}\}/g)].flatMap(([action]) => [...action.matchAll(/"(?:Title|Text|LinkText|Label|Hint|Sub|Placeholder|After|Wide|Copy)" (?:\(print )?"([^"]*)"/g)].map((m) => m[1]!));
  const texts = html.replace(/\{\{(?:"[^"]*"|[^"}])*\}\}/g, '\u0001').split(/<[^>]*>/).flatMap((s) => s.split('\u0001'));
  return wordy([...given, ...texts]);
}

/** The names of the fields of a template that can be wrong. Such a field is described by `<name>-error`. */
export const canBeWrong = (file: string) => [...new Set([...template(file).matchAll(/\.At "(\w+)"/g)].map((m) => m[1]!))];

/** What the pages of these files of internal/hosted say that no template has: all that stands in quotes there and reads as a sentence. */
export function wordsOfTheService(of: (file: string) => boolean): string[] {
  const lines = files('.go').filter((f) => f.startsWith('internal/hosted/') && !f.endsWith('/letters.go') && of(f)).flatMap((f) => text(f).split('\n'));
  const kept = lines.filter((line) => !/^\s*\/\/|log\.Print|\.Header\(\)/.test(line));
  return wordy(kept.flatMap((line) => [...line.matchAll(/"([^"]*)"/g)].map((m) => m[1]!)).filter((s) => /^[A-Z ].*[a-z]/.test(s)).flatMap((s) => s.split('%s')));
}

/** Every word a page has, whether it is shown or said, asked or hidden. */
export const wordsOn = (page: Page) =>
  page.evaluate(() => {
    const said = [...document.querySelectorAll('*')].flatMap((el) => [...el.attributes].map((a) => a.value));
    return [document.documentElement.textContent, ...said].join(' ').replace(/\s+/g, ' ');
  });
