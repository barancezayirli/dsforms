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

  // ask puts the question in the page's own box. The answer is taken from the
  // two buttons and from Escape, never from "close": the browser tells of a
  // closing late, when the box may already be asking the next question. Each
  // question replaces the handlers of the one before.
  function ask(box, title, text, name, other, yes, rows) {
    var ok = $('[data-question-ok]', box);
    var no = $('[value="cancel"]', box);
    function answer(said) {
      ok.onclick = no.onclick = box.oncancel = null;
      box.close();
      box.hidden = true;
      if (said) yes();
    }
    var heading = $('h2', box);
    breakable(heading, title || '');
    heading.hidden = !title;
    breakable($('p', box), text);
    var shown = $('[data-question-more]', box);
    if (shown) shown.remove();
    if (rows) $('p', box).after(rows.content.cloneNode(true));
    // The box is announced with the rows while they are there.
    box.setAttribute('aria-labelledby', 'question-title question-text' + (rows ? ' question-rows' : ''));
    words(ok, name || 'Confirm');
    words(no, other || 'Cancel');
    ok.removeAttribute('title');
    ok.onclick = function (e) { e.preventDefault(); answer(true); };
    no.onclick = function (e) { e.preventDefault(); answer(false); };
    box.oncancel = function () { answer(false); };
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
    var text = (by && by.getAttribute('data-confirm')) || form.getAttribute('data-confirm');
    if (!text || answered === form) return;
    // With a needed field of blanks alone nothing will happen: the server says
    // what is missing, and there is nothing to ask.
    var blank = Array.prototype.some.call(form.elements, function (el) { return el.required && BLANK.test(el.value); });
    if (blank) return;
    var title = (by && by.getAttribute('data-confirm-title')) || form.getAttribute('data-confirm-title');
    // A question that names what was typed: the server words it, with {} for it.
    var named = by && by.getAttribute('data-confirm-names');
    var typed = named && form.elements[named] ? form.elements[named].value.replace(TURNS, '').trim() : '';
    if (typed) text = by.getAttribute('data-confirm-named').replace('{}', function () { return typed; });
    var box = $('.question:not([aria-modal])');
    // What says that nobody was asked stays out of what is sent after a yes.
    var unasked = function (off) { $$('[data-ask]', form).forEach(function (el) { el.disabled = off; }); };
    // Where the page's box can't be shown, or a yes could not send the form
    // again, the browser's own box asks and the first send goes on.
    if (!box || !box.showModal || !form.requestSubmit) {
      if (window.confirm(title ? title + '\n' + text : text)) unasked(true);
      else e.preventDefault();
      return;
    }
    e.preventDefault();
    // The server can name the yes itself, where the button says more.
    var name = form.getAttribute('data-confirm-yes') || (by ? by.textContent.trim() || by.getAttribute('aria-label') : '');
    ask(box, title, text, name, form.getAttribute('data-confirm-no'), function () {
      answered = form;
      unasked(true);
      try {
        if (by) form.requestSubmit(by); else form.requestSubmit();
      } finally {
        unasked(false);
        answered = null;
      }
    }, $('[data-question-rows]', form));
  });

  /* — trying a chat address —————————————————————————————————————————————
     Without the script the form is sent and the answer is a page; with it the
     result is said beside the button. The server words the result. The button
     tries the saved address, so it goes while the field shows another. */
  // The page came with the saved address in the field. A browser can put another
  // one there without an "input": on Back, or a reload.
  function matchSaved() {
    var form = $('[data-test-webhook]');
    var field = $('#webhook_url');
    if (!form || !field) return;
    var other = field.value !== field.defaultValue;
    if (other && !form.hidden) $('[data-test-result]').textContent = '';
    form.hidden = other;
  }
  document.addEventListener('input', function (e) { if (e.target.id === 'webhook_url') matchSaved(); });
  window.addEventListener('pageshow', matchSaved);

  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!form.matches || !form.matches('[data-test-webhook]')) return;
    e.preventDefault();
    var button = $('button', form);
    var out = $('[data-test-result]');
    button.disabled = true;
    out.textContent = 'Sending…';
    fetch(form.getAttribute('action'), { method: 'POST', credentials: 'same-origin' })
      .then(function (r) {
        // Sent to another page: the sign-in has ended.
        if (r.redirected) { window.location.assign(r.url); return; }
        return r.json().then(function (d) {
          out.textContent = d.success ? d.message : 'Failed: ' + (d.error || 'unknown error');
        });
      })
      .catch(function (err) { out.textContent = 'Failed: ' + err.message; })
      .finally(function () { button.disabled = false; });
  });
