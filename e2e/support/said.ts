// What a page tells whoever hears it, and whoever does not see its colours; and what a password manager reads of it.
import type { Locator } from '@playwright/test';

/**
 * What a part of the page shows and does not tell a screen reader, or tells by a colour alone: an error at a field that
 * the field does not name, a field that is wrong and does not say why, a notice that is no `alert` (an error) or `status`
 * (the rest), is told twice, or has neither a sign nor words.
 */
export const notSaid = (part: Locator) =>
  part.first().evaluate((el) => {
    const seen = (e: Element) => e.checkVisibility({ opacityProperty: true, visibilityProperty: true });
    const words = (e: Element | null | undefined) => (e?.textContent ?? '').replace(/\s+/g, ' ').trim();
    const signs = (e: Element) => [...e.querySelectorAll('svg')].some((svg) => seen(svg) && svg.getBoundingClientRect().width > 0);
    const wrong: string[] = [];
    const told = (e: Element) => (e.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(Boolean);
    const named = (e: Element) => `"${e.getAttribute('name') ?? e.getAttribute('aria-label') ?? e.id}"`;

    // A group of choices has no way to say that it is wrong; the error it names says so.
    for (const error of [...el.querySelectorAll('.field-error')].filter(seen)) {
      const says = `the error "${words(error)}"`;
      const of = error.id ? [...document.querySelectorAll('[aria-describedby]')].filter((c) => told(c).includes(error.id)) : [];
      if (!of.length) wrong.push(`${says} is at no field that names it (aria-describedby)`);
      else if (!of.some((c) => c.getAttribute('aria-invalid') === 'true' || c.matches('fieldset, [role="group"]'))) wrong.push(`${says} is at ${named(of[0]!)}, which does not say that it is wrong (aria-invalid)`);
      if (!words(error)) wrong.push('an error at a field has no words');
      else if (!signs(error)) wrong.push(`${says} has no sign beside its colour`);
    }
    for (const field of [...el.querySelectorAll('[aria-invalid="true"]')].filter(seen)) {
      if (!told(field).some((id) => words(document.getElementById(id)))) wrong.push(`${named(field)} is wrong, and does not say why`);
    }

    const before: string[] = [];
    for (const notice of [...el.querySelectorAll('.notice')].filter(seen)) {
      const says = `the notice "${words(notice).slice(0, 80)}"`;
      const role = notice.getAttribute('role');
      const want = notice.classList.contains('notice-error') ? 'alert' : 'status';
      if (role !== want) wrong.push(`${says} is no ${want}, but ${role ?? 'nothing'}`);
      if (notice.parentElement!.closest('[role="status"], [role="alert"], [aria-live]:not([aria-live="off"])') || notice.querySelector('[role="status"], [role="alert"], [aria-live]')) wrong.push(`${says} stands in another that is told, so it is told twice`);
      if (before.includes(words(notice))) wrong.push(`${says} is there twice`);
      before.push(words(notice));
      if (!words(notice) || !signs(notice)) wrong.push(`${says} has only its colour: no ${words(notice) ? 'sign' : 'words'}`);
    }
    return wrong;
  });

/**
 * The fields of a part of the page that a password manager can't tell apart: a password that is not said to be the one there
 * is, a new one or a code that works once, and an email that is not said to be one or is begun with a capital by a phone. What is
 * shown and can't be typed counts where a password goes with it.
 */
export const unknownFields = (part: Locator) =>
  part.first().evaluate((el) =>
    [...el.querySelectorAll<HTMLInputElement>('input')].filter((i) => i.checkVisibility() && !['hidden', 'radio', 'checkbox', 'file'].includes(i.type)).flatMap((i) => {
      const label = (i.labels?.[0]?.textContent ?? i.getAttribute('aria-label') ?? i.name).trim();
      const known = i.autocomplete.split(/\s+/);
      const says = `"${label}" is of type ${i.type}, with autocomplete "${i.autocomplete}"`;
      if (i.type === 'password' && !known.some((k) => ['current-password', 'new-password', 'one-time-code'].includes(k))) return [says];
      if (i.type === 'password' && (/^new|again/i.test(label) && !known.includes('new-password') || /^current/i.test(label) && !known.includes('current-password'))) return [says];
      if (label !== 'Email' || i.readOnly && !i.form?.querySelector('[type=password]')) return [];
      const capital = /^(on|words|sentences|characters)$/i.test(i.getAttribute('autocapitalize') ?? '');
      return i.type !== 'email' || !known.some((k) => ['email', 'username', 'off'].includes(k)) || capital ? [says + (capital ? ' and begins with a capital' : '')] : [];
    }));
