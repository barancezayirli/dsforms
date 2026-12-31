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

/** The folder of a file, by which another package names what is in it. */
const folder = (file: string) => file.split('/').at(-2) ?? '';

/** What is given to a function whose bracket was just opened, one by one, as it is written. A comma in a text or in brackets divides nothing. */
function givenAt(go: string, at: number): string[] {
  const all = [''];
  let depth = 0;
  for (const [part] of go.slice(at).matchAll(/"(?:\\.|[^"\\])*"|`[^`]*`|'(?:\\.|[^'\\])*'|[^]/g)) {
    if (/^[([{]$/.test(part)) depth++;
    if (/^[)\]}]$/.test(part) && depth-- === 0) return all.map((one) => one.trim()).filter((one) => one !== '');
    if (part === ',' && depth === 0) all.push('');
    else all[all.length - 1] += part;
  }
  return [];
}

/**
 * The addresses that these files register for a method, by handler.Routes, which is the only way (roles_routes_test.go):
 * each is written there, is a constant of the same package or of another one, or stands for one after another in a loop,
 * or is several of these with a + between them. One that is named by anything else is given as unknown, so that no list
 * has it. What is registered by Handle answers every method.
 */
export function addressesIn(files: { of: string; t: string }[], method: 'Get' | 'Post'): string[] {
  const go = files.map(({ of, t }) => ({ of, t: t.replace(/^\s*\/\/.*$/gm, '') }));
  const constants = Object.fromEntries(go.flatMap(({ of, t }) => [...t.matchAll(/^(?:const )?\s*(\w+)\s*=\s*"(\/[^"]*)"[ \t]*(?:\/\/.*)?$/gm)].map((m) => [`${of}.${m[1]}`, m[2]!])));
  return go.flatMap(({ of, t }) => {
    const loops = [...t.matchAll(/^(\s*)for _, (\w+) := range \[\]string\{([^\n]*)\} \{\n[\s\S]*?\n\1\}/gm)].map((m) => ({ each: m[2]!, list: m[3]!.split(/,\s*/).filter(Boolean), from: m.index, to: m.index + m[0].length }));
    /** All that an address can be, or nothing where that can't be read. */
    const read = (address: string, at: number): string[] => {
      if (!/^(?:"[^"]*"|`[^`]*`|[\w.]+)(?:\s*\+\s*(?:"[^"]*"|`[^`]*`|[\w.]+))*$/.test(address)) return [];
      const parts = [...address.matchAll(/["`]([^"`]*)["`]|([\w.]+)/g)].map(([, text, name]) => {
        if (name === undefined) return [text!];
        const loop = loops.find((l) => l.each === name && l.from < at && at < l.to);
        if (loop) return loop.list.flatMap((one) => { const is = read(one, loop.from); return is.length ? is : [`the unknown address ${one}`]; });
        const is = constants[name.includes('.') ? name : `${of}.${name}`];
        return is === undefined ? [] : [is];
      });
      return parts.reduce((all, part) => all.flatMap((begun) => part.map((one) => begun + one)), ['']);
    };
    // A flash and a client of HTTP have a method of this name too, and register nothing; nor does what is only asked for a value.
    return [...t.matchAll(new RegExp(`(?<!\\b(?:flash|client|http))\\.(?:${method}|Handle)\\(`, 'g'))].flatMap((m) => {
      const [address, ...by] = givenAt(t, m.index + m[0].length);
      if (address === undefined || by.length === 0) return [];
      const is = read(address, m.index);
      return is.length ? is : [`the unknown address ${address}`];
    });
  });
}

/** The addresses that the program registers for a method. The line left out is of handler.Routes itself, which is given each. */
export const registered = (method: 'Get' | 'Post') =>
  addressesIn(files('.go').map((file) => ({ of: folder(file), t: text(file).replace('to.on.Handle(pattern, to.asking(h))', '') })), method);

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

/** The names of the fields of a template that can be wrong. Such a field is described by `<name>-error`.
 * `eq .At` asks where a row of tabs is, and of no mistake. */
export const canBeWrong = (file: string) => [...new Set([...template(file).matchAll(/(?<!\beq )\.At "(\w+)"/g)].map((m) => m[1]!))];

/** A line that speaks to no page: a comment, a header by its name, or the log, to which `say` of a Background writes too. */
const saysNothing = /^\s*\/\/|\blog\.Print|\bb\.say\(|\.Header(\(\))?\./;

/**
 * What stands in quotes on a line of Go. The one word by which something is looked up, as in box["Text"], is said to nobody.
 * A key where a map is written down is kept, since a page may show it. The layout by which a date is written, as in
 * Format("January"), is no word either: what a page has in its place is the month. One with a word of its own is kept.
 */
export const quotedOn = (line: string) => [...line.replace(/(?<=\w)\["\w+"\]|(?<=\.Format\()"(?:January|Jan|Monday|Mon|MST|PM|[\d\s.,:/+TZ-])*"/g, '').matchAll(/"([^"]*)"/g)].map((m) => m[1]!);

/**
 * What the pages of these files of internal/hosted say that no template has: all that stands in quotes there and reads as a
 * sentence. A function that gives an email has the words of no page, which the Go tests ask for, nor has a constant for the log.
 */
export function wordsOfTheService(of: (file: string) => boolean): string[] {
  const lines = files('.go').filter((f) => f.startsWith('internal/hosted/') && !f.endsWith('/letters.go') && of(f)).flatMap((f) => {
    const go = text(f).replace(/^func [^\n]*\) email \{\n[\s\S]*?\n\}/gm, '');
    const logged = [...go.matchAll(/\bb\.say\((\w+),/g)].map((m) => m[1]!);
    return go.split('\n').filter((line) => !logged.includes(/^\s*(?:const )?(\w+)\s*=/.exec(line)?.[1] ?? ''));
  });
  const kept = lines.filter((line) => !saysNothing.test(line));
  return wordy(kept.flatMap(quotedOn).filter((s) => /^[A-Z ].*[a-z]/.test(s)).flatMap((s) => s.split('%s')));
}

/** The titles of the pages that are written in internal/hosted, each of a state of its own, with what else stands on their lines. */
export function titlesOfTheService(of: (file: string) => boolean = () => true): string[] {
  const lines = files('.go').filter((f) => f.startsWith('internal/hosted/') && !f.endsWith('/letters.go') && of(f)).flatMap((f) => text(f).split('\n'));
  return wordy(lines.filter((line) => /\bTitle(:| =|, state|\s*\+=)/.test(line) && !line.includes('handler.Question{')).flatMap(quotedOn).filter((s) => /^[A-Z ].*[a-z]/.test(s)));
}

/**
 * What the questions of the service say, each asked on a page too, for a browser without a script: all that stands in
 * quotes from where one is made on, and each sentence that is made elsewhere for it. That is in the function that makes
 * it, in one that gives it a text, however far off, and in a constant.
 */
export function questionsOfTheService(): string[] {
  const go = files('.go').filter((f) => f.startsWith('internal/hosted/')).map(text).join('\n');
  const quoted = (s: string) => s.split('\n').filter((line) => !saysNothing.test(line)).flatMap((line) => [...line.matchAll(/"([^"]*)"/g)].map((m) => m[1]!));
  const functions = [...go.matchAll(/^func (?:\([^)]*\) )?(\w+)\([^\n]*\{\n[\s\S]*?\n\}/gm)].map((m) => ({ name: m[1]!, all: m[0], givesText: /\)[^)]*\bstring\b[^)]*\)? \{$/.test(m[0].split('\n')[0]!) }));
  const consts = [...go.matchAll(/^const (?:\([\s\S]*?\n\)|\w+ = "[^"\n]*")/gm)].map((m) => m[0]).join('\n');
  const constants = [...consts.matchAll(/(\w+)\s*=\s*("[^"\n]*")/g)].map((m) => ({ name: m[1]!, all: m[2]! }));
  const ask = functions.filter((f) => f.all.includes('handler.Question{'));
  const made = new Set<{ name: string; all: string }>(ask);
  for (const one of made) { // it grows while it is gone through
    const bare = one.all.replace(/"[^"\n]*"/g, '""');
    const [called, named] = [new Set(bare.match(/\w+(?=\()/g)), new Set(bare.match(/\w+/g))];
    for (const f of [...functions.filter((f) => f.givesText && called.has(f.name)), ...constants.filter((c) => named.has(c.name))]) made.add(f);
  }
  return wordy([
    ...ask.flatMap((f) => quoted(f.all.slice(f.all.indexOf('handler.Question{')))),
    ...[...made].flatMap((f) => quoted(f.all)).filter((s) => /^[A-Z ].*[a-z]/.test(s)),
  ]);
}

/** The names of all settings that the program reads. */
export const settingNames = [...new Set(files('.go').filter((f) => f.startsWith('internal/config/')).flatMap((f) => [...text(f).matchAll(/"([A-Z][A-Z0-9]*_[A-Z0-9_]*)"/g)].map((m) => m[1]!)))];

/** What an install says nothing of (ORG-R18, PAY-R24): organizations and their people, plans and what leads to a bigger one, prices and payments. */
export const ofTheServiceAlone = /\b(organi[sz]ations?|members?|plans?|upgrad\w*|invit\w*|stripe\w*|prices?(?! list)|payments?|billing|invoices?)\b|[$€£]\s?\d+([.,]\d\d)?\b/gi;

/** What nobody can use who has not set the program up: where it runs, its files, its log and its settings by their names. */
export const ofWhoeverRunsIt = [
  /\b(instances?|self-host\w*|servers?|data file|data folder|the logs?|restart\w*|environment variables?|docker|command line)\b/gi,
  new RegExp(`\\b(${settingNames.join('|')})\\b`, 'g'), // the field "spam_threshold" is not the setting
];

/** Where a text has such words, each with what stands around it. */
export const speaksOf = (what: RegExp | RegExp[], text: string) => [...new Set([what].flat().flatMap((one) => [...text.matchAll(one)]).map((m) => `"${m[0]}" in "${text.slice(Math.max(0, m.index - 50), m.index + m[0].length + 40)}"`))];

/** Every word a page has, whether it is shown or said, asked or hidden. */
export const wordsOn = (page: Page) =>
  page.evaluate(() => {
    const said = [...document.querySelectorAll('*')].flatMap((el) => [...el.attributes].map((a) => a.value));
    return [document.documentElement.textContent, ...said].join(' ').replace(/\s+/g, ' ');
  });
