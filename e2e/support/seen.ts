// Whether a spec came to all that is its own to come to: every page, every form and every word, but for those on its list
// of what no browser sees. Such a list is held to the program as well: what it has is said there, and is not seen.
import { notAsked, type OnlyThere } from './hosted.ts';
import { canBeWrong, wordsOf, wordsOfTheService } from './program.ts';

/** The words that somebody has, and all that was read where they stand. */
export interface Words {
  of: string;
  words: string[];
  seen: string;
}

/** Words that no browser sees, each with why. */
export type Unseen = Record<string, string>;

/** The words that were not seen and are not on the list, and what is on the list, and is seen or said nowhere. */
export function notSeen(all: Words[], unseen: Unseen): string[] {
  const missing = all.map(({ of, words, seen }) => ({ of, words: words.filter((one) => !seen.includes(one)) }));
  const listed = Object.keys(unseen).filter((one) => !missing.some(({ words }) => words.includes(one)));
  return [
    ...missing.flatMap(({ of, words }) => words.filter((one) => !Object.hasOwn(unseen, one)).map((one) => `${of}: "${one}" was not seen`)),
    ...listed.map((one) => `on the list of what is not seen: "${one}" ${all.some(({ words }) => words.includes(one)) ? 'was seen' : 'is said nowhere'}`),
  ];
}

/** The part of a list that is of these words, for a test that reads one template of several. */
export const unseenOf = (unseen: Unseen, words: string[]): Unseen => Object.fromEntries(Object.entries(unseen).filter(([one]) => words.includes(one)));

/** Templates with no word of their own: the icons, and the page that asks what the code gives it. */
const wordless = ['icons_hosted.html', 'ask.html'];

interface Came {
  /** What the browsers asked for (navigations). */
  asked: { method: string; path: string }[];
  /** All that was read. By its template, where the spec keeps them apart: then each has its own words itself. */
  seen: string | Record<string, string>;
  unseen?: Unseen;
  /** Parts of the service with specs of their own: what they say in a template of this one is theirs. */
  besides?: OnlyThere[];
}

/** What of a part of the service nobody came to: its pages, its forms, its words, and the fields of it that can be wrong. */
export function notComeTo(part: OnlyThere, { asked, seen, unseen = {}, besides = [] }: Came): string[] {
  const paths = (method: string) => asked.filter((one) => one.method === method).map((one) => one.path);
  const readIn = (file: string) => (typeof seen === 'string' ? seen : (seen[file] ?? ''));
  const theirs = (file: string) => besides.flatMap((other) => other.partsOf[file]?.says ?? []);
  const files = [
    ...part.templates.map((file) => ({ file, words: wordsOf(file).filter((one) => !theirs(file).includes(one)), wrong: canBeWrong(file) })),
    ...Object.entries(part.partsOf).map(([file, { says, wrong = [] }]) => ({ file, words: says, wrong })),
  ];
  const all: Words[] = [
    ...files.map(({ file, words }) => ({ of: `templates/${file}`, words, seen: readIn(file) })),
    { of: 'internal/hosted', words: wordsOfTheService(part.sentences), seen: typeof seen === 'string' ? seen : Object.values(seen).join(' ') },
  ];
  return [
    ...notAsked(part.pages, paths('GET')).map((route) => `${route}: nobody opened it`),
    ...notAsked(part.posts, paths('POST')).map((route) => `${route}: nobody sent a form there`),
    ...all.filter(({ of, words }) => !words.length !== wordless.some((file) => of === `templates/${file}`)).map(({ of, words }) => `${of}: ${words.length} words were found in it`),
    ...files.flatMap(({ file, wrong }) => wrong.filter((name) => !readIn(file).includes(`${name}-error`)).map((name) => `templates/${file}: the field "${name}" was never wrong`)),
    ...notSeen(all, unseen),
  ];
}
