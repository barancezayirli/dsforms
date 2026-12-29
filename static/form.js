/* The ready-made form, inside its page: sends it without leaving, and tells the page that it stands
   on how high it is. It decides nothing and writes no words of its own: the server says what
   became of a message, and the page has every sentence.

   A field may have any name its owner likes, "submit" and "elements" too, and a form gives its
   fields in place of what it has of its own: so nothing here asks the form for anything. */
(function () {
  'use strict';
  var box = document.querySelector('[data-ready]');
  if (!box) return;
  var framed = window.parent !== window;

  // A height and an address, never what was typed, nor which form: who hears it knows the frame.
  function tell(message) { window.parent.postMessage(message, '*'); }
  var main = document.querySelector('main');
  if (framed && window.ResizeObserver) {
    new ResizeObserver(function () {
      tell({ formward: 'height', height: Math.ceil(main.getBoundingClientRect().height) });
    }).observe(main);
  }

  var form = box.querySelector('form');
  if (!form) return;
  var button = box.querySelector('form button');
  var label = button.textContent;
  var failed = box.querySelector('[data-ready-failed]');
  var said = failed.querySelector('.notice span');
  var status = box.querySelector('[data-ready-status]');
  var asks = box.querySelector('[data-ready-asks]');
  var thanks = box.querySelector('[data-ready-thanks]');
  var inputs = Array.prototype.slice.call(box.querySelectorAll('.field input, .field textarea'));
  var sending = null; // the one under way
  // Its own errors stand at its fields, in place of the browser's.
  Element.prototype.setAttribute.call(form, 'novalidate', '');

  function errorOf(input) { return document.getElementById(input.id + '-error'); }

  function clear() {
    failed.hidden = true;
    said.textContent = '';
    inputs.forEach(function (input) {
      input.removeAttribute('aria-invalid');
      input.removeAttribute('aria-describedby');
      errorOf(input).hidden = true;
      errorOf(input).querySelector('[data-why]').textContent = '';
    });
  }

  function rest() {
    sending = null;
    button.disabled = false;
    button.textContent = label;
    status.textContent = '';
  }

  function fail(which, more) {
    said.textContent = failed.getAttribute('data-' + which) + (more || '');
    failed.hidden = false;
    button.textContent = button.getAttribute('data-again');
  }

  // What the browser can tell by itself, a needed field that is empty and an address that is
  // none, is said at once and nothing is sent. What the server refuses is said the same way,
  // and it is the server that decides.
  function lacks() {
    var why = {};
    var none = true;
    inputs.forEach(function (input) {
      var which = input.required && input.value.trim() === '' ? 'data-needed'
        : input.type === 'email' && !input.validity.valid ? 'data-address' : null;
      if (!which) return;
      Object.defineProperty(why, input.name, { value: failed.getAttribute(which), enumerable: true });
      none = false;
    });
    return none ? null : why;
  }

  function noAddress() {
    var why = {};
    inputs.forEach(function (input) {
      if (input.type === 'email') Object.defineProperty(why, input.name, { value: failed.getAttribute('data-address'), enumerable: true });
    });
    refused({ fields: why });
  }

  function refused(answer, labels) {
    var has = function (name) { return Object.prototype.hasOwnProperty.call(answer.fields, name); };
    var placed = {};
    var first = null;
    inputs.forEach(function (input) {
      if (!has(input.name)) return;
      placed['=' + input.name] = true;
      input.setAttribute('aria-invalid', 'true');
      input.setAttribute('aria-describedby', input.id + '-error');
      errorOf(input).querySelector('[data-why]').textContent = answer.fields[input.name];
      errorOf(input).hidden = false;
      first = first || input;
    });
    // A field that was chosen since the page was opened has no place here.
    var others = Object.keys(answer.fields).filter(function (name) { return !placed['=' + name]; }).map(function (name) {
      return ' ' + ((labels && labels.get(name)) || name) + ': ' + answer.fields[name];
    });
    if (others.length) {
      said.textContent = failed.getAttribute('data-refused') + others.join('');
      failed.hidden = false;
    }
    if (first) first.focus();
  }

  function thank(next) {
    asks.hidden = true;
    thanks.hidden = false;
    thanks.focus();
    if (typeof next !== 'string' || !/^https?:\/\//i.test(next)) return;
    if (framed) tell({ formward: 'next', to: next });
    else window.location.assign(next);
  }

  function answered(status, header, answer) {
    var why = header('Formward-Refused');
    var read = answer && typeof answer === 'object' && !Array.isArray(answer) ? answer : {};
    if (status === 200 && read.success === true) return thank(header('Formward-Next'));
    if (status === 422 && read.fields) return refused(read, new URLSearchParams(header('Formward-Labels') || ''));
    if (why === 'too-long') return fail('long');
    if (why === 'empty') return fail('empty');
    if (why === 'address') return noAddress();
    if (status === 429) return fail('many');
    if (status === 503) return fail('busy');
    if (status === 404 && read.error) return fail('closed');
    fail('other');
  }

  box.addEventListener('submit', function (event) {
    event.preventDefault();
    if (sending) return;
    var lacking = lacks();
    if (lacking) {
      clear();
      refused({ fields: lacking });
      return;
    }
    var words = new URLSearchParams(new FormData(form));
    var mine = sending = new AbortController();
    var waited = setTimeout(function () { mine.abort(); }, 30000);
    clear();
    button.disabled = true;
    button.textContent = status.textContent = button.getAttribute('data-sending');
    function done() {
      clearTimeout(waited);
      var still = sending === mine;
      if (still) rest();
      return still;
    }
    fetch(box.querySelector('form[action]').attributes.action.value, {
      method: 'POST', body: words, signal: mine.signal,
      headers: { Accept: 'application/json', 'Formward-Form': '1' },
    }).then(function (response) {
      return response.text().then(function (text) {
        var answer = null;
        try { answer = JSON.parse(text); } catch (e) { console.warn('Formward: not our answer', e); }
        if (done()) answered(response.status, function (name) { return response.headers.get(name); }, answer);
      });
    }).catch(function (e) {
      console.warn('Formward: no answer', e);
      if (done()) fail('offline');
    });
  });

  // A browser that held the page while it was left shows it as it was: never stuck at sending.
  window.addEventListener('pageshow', function (event) {
    if (!event.persisted || !sending) return;
    sending.abort();
    rest();
  });
})();
