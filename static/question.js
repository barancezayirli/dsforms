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

  // ask puts the question in the page's own box. The answer is taken from the
  // two buttons and from Escape, never from "close": the browser tells of a
  // closing late, when the box may already be asking the next question. Each
  // question replaces the handlers of the one before.
  function ask(box, title, text, name, yes) {
    var ok = $('[data-question-ok]', box);
    var no = $('[value="cancel"]', box);
    function answer(said) {
      ok.onclick = no.onclick = box.oncancel = null;
      box.close();
      box.hidden = true;
      if (said) yes();
    }
    var heading = $('h2', box);
    heading.textContent = title || '';
    heading.hidden = !title;
    $('p', box).textContent = text;
    ok.textContent = name || 'Confirm';
    ok.onclick = function (e) { e.preventDefault(); answer(true); };
    no.onclick = function (e) { e.preventDefault(); answer(false); };
    box.oncancel = function () { answer(false); };
    box.hidden = false;
    box.showModal();
    no.focus(); // Enter alone does nothing that can't be undone
  }

  function asking() { var box = $('.question'); return !!(box && box.open); }

  document.addEventListener('submit', function (e) {
    var form = e.target;
    var by = e.submitter;
    var text = (by && by.getAttribute('data-confirm')) || form.getAttribute('data-confirm');
    if (!text || answered === form) return;
    // With a needed field of blanks alone nothing will happen: the server says
    // what is missing, and there is nothing to ask.
    var blank = Array.prototype.some.call(form.elements, function (el) { return el.required && !el.value.trim(); });
    if (blank) return;
    var title = (by && by.getAttribute('data-confirm-title')) || form.getAttribute('data-confirm-title');
    // A question that names what was typed: the server words it, with {} for it.
    var named = by && by.getAttribute('data-confirm-names');
    var typed = named && form.elements[named] ? form.elements[named].value.trim() : '';
    if (typed) text = by.getAttribute('data-confirm-named').replace('{}', function () { return typed; });
    var box = $('.question');
    // Where the page's box can't be shown, or a yes could not send the form
    // again, the browser's own box asks and the first send goes on.
    if (!box || !box.showModal || !form.requestSubmit) {
      if (!window.confirm(title ? title + '\n' + text : text)) e.preventDefault();
      return;
    }
    e.preventDefault();
    var name = by ? by.textContent.trim() || by.getAttribute('aria-label') : '';
    ask(box, title, text, name, function () {
      answered = form;
      try {
        if (by) form.requestSubmit(by); else form.requestSubmit();
      } finally {
        answered = null;
      }
    });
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
