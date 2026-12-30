// What is asked before something is sent, and trying a chat address.
// One of the files of the script; base.html loads them in their order, and
// their functions call each other.
'use strict';

  /* — the question ——————————————————————————————————————————————————————
     One box for the whole app, asked before something that can't be undone.
     It listens for the form being sent, not for a click: a button can belong to
     a form from outside it (form=""), and a click elsewhere in a form sends
     nothing. The answer button is named like the one that was pressed. */
  var answered = null; // the form the person has said yes to, while it is sent

  // What counts as nothing where something is needed: the program's own list
  // (IsBlank in internal/sender).
  var BLANK = /^[\t-\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff]*$/;
  function withoutBlankEnds(text) {
    var from = 0, to = text.length;
    while (from < to && BLANK.test(text.charAt(from))) from++;
    while (to > from && BLANK.test(text.charAt(to - 1))) to--;
    return text.slice(from, to);
  }
  // The characters that change the direction of what comes after them.
  var TURNS = /[\u061c\u200e\u200f\u202a-\u202e\u2066-\u2069]/g;

  // words puts a button's name into it as one line. A typed name, which the
  // server sets between two marks, gets an element of its own that can be cut.
  function words(button, name) {
    var line = document.createElement('span');
    line.classList.add('btn-words');
    name.split(/\u2068([^\u2069]*)\u2069/).forEach(function (part, i) {
      if (!part) return;
      var one = document.createElement('span');
      if (i % 2) { one.classList.add('truncate'); one.dir = 'auto'; }
      one.textContent = part;
      line.appendChild(one);
    });
    button.textContent = '';
    button.appendChild(line);
  }

  // breakable puts a text into an element, an address in it free to go on to the
  // next line after its "@", as the pages have it (breakable, in Go).
  function breakable(el, text) {
    el.textContent = '';
    text.split('@').forEach(function (part, i) {
      if (i) el.append('@', document.createElement('wbr'));
      el.append(part);
    });
  }

  // questionOf is what the form asks before it is sent by this button, null where it asks nothing.
  function questionOf(form, by) {
    var text = (by && by.getAttribute('data-confirm')) || form.getAttribute('data-confirm');
    if (!text) return null;
    // A question that names what was typed: the server words it, with {} for it.
    var named = by && by.getAttribute('data-confirm-names');
    var typed = named && form.elements[named] ? form.elements[named].value.replace(TURNS, '').trim() : '';
    if (typed) text = by.getAttribute('data-confirm-named').replace('{}', function () { return typed; });
    return {
      title: (by && by.getAttribute('data-confirm-title')) || form.getAttribute('data-confirm-title') || '',
      text: text,
      // The server can name the yes itself, where the button says more.
      yes: form.getAttribute('data-confirm-yes') || (by ? by.textContent.trim() || by.getAttribute('aria-label') : '') || 'Confirm',
      no: form.getAttribute('data-confirm-no') || 'Cancel',
      rows: $('[data-question-rows]', form)
    };
  }

  // stands is a form and the button that sends it, as the page has them now: one that was drawn
  // anew meanwhile is the one with the same address, and so the same message. It is null where
  // there is none, or nothing is ticked any more.
  function stands(form, by) {
    var now = document.contains(form) ? form : $$('form').filter(function (one) {
      return form.hasAttribute('action') && one.getAttribute('action') === form.getAttribute('action') && one.method === form.method;
    })[0];
    if (!now) return null;
    var press = !by || document.contains(by) ? by : $$('button', now).filter(function (one) {
      return one.name === by.name && one.value === by.value;
    })[0];
    return by && (!press || press.disabled) ? null : { form: now, by: press };
  }

  // askAgain has the open question, if there is one, say what is true of the page as it is now.
  // What brings the page up to date calls it.
  var askAgain = function () {};

  // ask puts the question in the page's own box, and has yes send the form. The answer is taken
  // from the two buttons and from Escape, never from "close": the browser tells of a closing late,
  // when the box may already be asking the next question. Each question replaces the handlers of
  // the one before. A yes counts only for what the box says.
  function ask(box, form, by, yes) {
    var ok = $('[data-question-ok]', box);
    var no = $('[value="cancel"]', box);
    var text = $('p', box);
    var asked = null; // what the box asks, null once there is nothing left to ask
    // The row that it is about, or the first of those that are ticked.
    var row = closest(by || form, '[data-live^="row-"]') ||
      (closest(by, '[data-bulk]') && closest($('[data-bulk-item]:checked'), '[data-live^="row-"]'));
    var id = row ? row.getAttribute('data-live').slice(4) : '';

    function say(question) {
      asked = question;
      var heading = $('h2', box);
      breakable(heading, question ? question.title : '');
      heading.hidden = !question || !question.title;
      breakable(text, question ? question.text : 'What you picked is no longer in the list, so nothing was deleted.');
      var shown = $('[data-question-more]', box);
      if (shown) shown.remove();
      var rows = question && question.rows;
      if (rows) text.after(rows.content.cloneNode(true));
      // The box is announced with the rows while they are there.
      box.setAttribute('aria-labelledby', 'question-title question-text' + (rows ? ' question-rows' : ''));
      ok.hidden = !question;
      if (question) words(ok, question.yes);
      words(no, question ? question.no : 'Close');
      if (!question) no.focus();
    }
    // isTrue says whether the box asked what is so now, and has it say what is.
    function isTrue() {
      var now = stands(form, by);
      var question = now && questionOf(now.form, now.by);
      if (question) { form = now.form; by = now.by; }
      if (question && asked && ['title', 'text', 'yes', 'no'].every(function (part) { return question[part] === asked[part]; })) return true;
      if (question || asked) {
        text.setAttribute('aria-live', 'polite'); // the words that change are read out
        say(question);
      }
      return false;
    }
    function answer(said) {
      ok.onclick = no.onclick = box.oncancel = null;
      askAgain = function () {};
      box.close();
      box.hidden = true;
      if (said) { yes(form, by); return; }
      // The browser gives the focus back to what had it, unless that is gone.
      if (document.activeElement !== document.body && !box.contains(document.activeElement)) return;
      var now = stands(form, by);
      if (now && now.by) now.by.focus();
      else if (!focusRow(id) && $('[data-bulk-all]')) $('[data-bulk-all]').focus();
    }
    text.removeAttribute('aria-live');
    say(questionOf(form, by));
    ok.removeAttribute('title');
    ok.onclick = function (e) { e.preventDefault(); if (isTrue()) answer(true); };
    no.onclick = function (e) { e.preventDefault(); answer(false); };
    box.oncancel = function () { answer(false); };
    askAgain = isTrue;
    box.hidden = false;
    box.showModal();
    // Whoever points at a button with a cut name reads all of it.
    var cut = $$('.truncate', ok).some(function (el) { return el.scrollWidth > el.clientWidth; });
    if (cut) ok.title = ok.textContent;
    no.focus(); // Enter alone does nothing that can't be undone
  }

  function asking() { var box = $('.question:not([aria-modal])'); return !!(box && box.open); }

  // A form that deletes for good names what has to be typed first (data-typed), and its button
  // waits for it. The same letters can be written composed or not, and the server takes a name
  // only as it is kept: so it is compared as one, and sent as kept. Without the script the
  // server refuses anything else.
  function isTyped(form) {
    var one = function (text) { return text.normalize('NFC').split(/\s+/).filter(Boolean).join(' '); };
    return one($('input[type="text"]', form).value) === one(form.getAttribute('data-typed'));
  }
  function awaitTyped(form) { $('button[type="submit"]', form).disabled = !isTyped(form); }
  document.addEventListener('input', function (e) {
    var form = closest(e.target, 'form[data-typed]');
    if (form) awaitTyped(form);
  });
  document.addEventListener('submit', function (e) {
    var form = closest(e.target, 'form[data-typed]');
    if (form && isTyped(form)) $('input[type="text"]', form).value = form.getAttribute('data-typed');
  });

  // A box with a form of its own, which a page or the side panel brings. The
  // server sends it open; here it is made modal, so that the keyboard stays
  // inside, and Escape is its way out, the link that the script closes it by.
  var OVER = '.question[aria-modal]';
  function showOver(box) {
    $$('form[data-typed]', box).forEach(awaitTyped);
    if (!box.showModal) return;
    box.removeAttribute('open');
    box.showModal();
    box.addEventListener('cancel', function (e) {
      e.preventDefault();
      var out = $('[data-drawer-close]', box);
      if (out) out.click();
    });
  }

  document.addEventListener('submit', function (e) {
    var form = e.target;
    var by = e.submitter;
    var question = questionOf(form, by);
    if (!question || answered === form) return;
    // With a needed field of blanks alone nothing will happen: the server says
    // what is missing, and there is nothing to ask.
    var blank = Array.prototype.some.call(form.elements, function (el) { return el.required && BLANK.test(el.value); });
    if (blank) return;
    var box = $('.question:not([aria-modal])');
    // What says that nobody was asked stays out of what is sent after a yes.
    var unasked = function (form, off) { $$('[data-ask]', form).forEach(function (el) { el.disabled = off; }); };
    // Where the page's box can't be shown, or a yes could not send the form
    // again, the browser's own box asks and the first send goes on.
    if (!box || !box.showModal || !form.requestSubmit) {
      if (window.confirm(question.title ? question.title + '\n' + question.text : question.text)) unasked(form, true);
      else e.preventDefault();
      return;
    }
    e.preventDefault();
    ask(box, form, by, function (form, by) {
      answered = form;
      unasked(form, true);
      try {
        if (by) form.requestSubmit(by); else form.requestSubmit();
      } finally {
        unasked(form, false);
        answered = null;
      }
    });
  });
