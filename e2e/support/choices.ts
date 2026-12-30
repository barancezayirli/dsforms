// The boxes of a page that belong to one of its choices: they are there to be filled in only while that is chosen. What
// is typed beside another choice is dropped as the page is saved, without a word (F1 of the check of phase 5).
import type { Page } from '@playwright/test';

/** By the name of the choice and the value that asks for the boxes: what they are, in the same form. */
export const boxesOf: Record<string, Record<string, string>> = {
  accept: { list: '[name^="name-"], [name^="kind-"], [name^="required-"], [name="do"]' },
  give: { file: '[name="file"]', link: '[name="link"], [name="link_name"]' },
  run_for: { tag: '[name="tag"]' },
  show: { own: '[name="target"]' },
};

/** The choices that no box belongs to, with why. */
export const withoutABox: Record<string, string> = {
  colours: 'the colours of the ready-made form',
  reach: 'a form that is ticked limits the token, whichever is chosen, and the page says so',
  role: 'of whom an owner invites',
  spam_threshold: 'how strict the filter is',
  start: 'where a new form leads to',
  type: 'the value beside it is of each kind of a rule',
};

/** The boxes, drawn or not, that belong to a choice which is not chosen, each with why it is not to be there. */
export const ofChoicesNotMade = (page: Page) =>
  page.evaluateHandle((boxesOf) =>
    [...document.querySelectorAll<HTMLInputElement>('input[type="radio"]:not(:checked)')].flatMap((radio) => {
      const boxes = boxesOf[radio.name]?.[radio.value];
      return !boxes || !radio.form || !radio.checkVisibility() ? [] : [...radio.form.querySelectorAll<HTMLInputElement>(boxes)]
        .filter((box) => box.form === radio.form)
        .map((box) => ({ box, why: `${box.name} is there, and ${radio.name} is not "${radio.value}"` }));
    }), boxesOf);

/** Those of them in sight. */
export const ofAnotherChoice = async (page: Page) =>
  (await ofChoicesNotMade(page)).evaluate((all) => all.filter(({ box }) => box.checkVisibility()).map(({ why }) => why));
