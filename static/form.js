/* The ready-made form, inside its page: sends it without leaving, and tells the page that it stands
   on how high it is. It decides nothing and writes no words of its own: the server says what
   became of a message, and the page has every sentence.

   A field may have any name its owner likes, "attributes" and "submit" too, and a form gives its
   fields in place of what it has of its own: so nothing here reads anything off the form. What the
   form is asked is asked of the kind of element it is (Element.prototype), and its fields are
   found from the box around it, never by their names in it. */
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
  var asked = 0; // fields that came in since the page was opened, for ids of their own
  // The fields as they stand now, in their order.
  function inputs() { return Array.prototype.slice.call(box.querySelectorAll('.field input, .field textarea')); }
  function of(element, name) { return Element.prototype.getAttribute.call(element, name); }
  var sending = null; // the one under way
  // Its own errors stand at its fields, in place of the browser's.
  Element.prototype.setAttribute.call(form, 'novalidate', '');

  function errorOf(input) { return document.getElementById(input.id + '-error'); }

  function clear() {
    failed.hidden = true;
    said.textContent = '';
    inputs().forEach(function (input) {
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
    // Trying again at a closed form does nothing, so the button doesn't offer it.
    button.textContent = which === 'closed' ? label : button.getAttribute('data-again');
  }

  // What the browser can tell by itself, a needed field that is empty and an address that is
  // none, is said at once and nothing is sent. What the server refuses is said the same way,
  // and it is the server that decides.
  function lacks() {
    var why = {};
    var none = true;
    inputs().forEach(function (input) {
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
    inputs().forEach(function (input) {
      if (input.type === 'email') Object.defineProperty(why, input.name, { value: failed.getAttribute('data-address'), enumerable: true });
    });
    refused({ fields: why });
  }

  function refused(answer) {
    var has = function (name) { return Object.prototype.hasOwnProperty.call(answer.fields, name); };
    var placed = {};
    var first = null;
    inputs().forEach(function (input) {
      if (!has(input.name)) return;
      placed['=' + input.name] = true;
      input.setAttribute('aria-invalid', 'true');
      input.setAttribute('aria-describedby', input.id + '-error');
      errorOf(input).querySelector('[data-why]').textContent = answer.fields[input.name];
      errorOf(input).hidden = false;
      first = first || input;
    });
    // A field that was chosen since the page was opened, and could not be brought into it.
    var others = Object.keys(answer.fields).filter(function (name) { return !placed['=' + name]; }).map(function (name) {
      // By own property alone: a field may be called anything.
      var labelled = answer.labels && Object.prototype.hasOwnProperty.call(answer.labels, name);
      return ' ' + ((labelled && answer.labels[name]) || name) + ': ' + answer.fields[name];
    });
    if (others.length) {
      said.textContent = failed.getAttribute('data-refused') + others.join('');
      failed.hidden = false;
    }
    if (first) first.focus();
  }

  // Brings in, from this page as it is now, the fields that are named and are not here: each
  // before the next one of the new page that is here, so that they stand in the owner's order.
  // What is here stays as it is.
  function bringIn(names, signal) {
    var here = {};
    inputs().forEach(function (input) { here['=' + input.name] = input; });
    if (names.every(function (name) { return here['=' + name]; })) return Promise.resolve();
    return fetch(window.location.href, { signal: signal }).then(function (response) {
      return response.text();
    }).then(function (text) {
      var now = new DOMParser().parseFromString(text, 'text/html');
      var after = null; // the field of this page that the ones at hand come before
      Array.prototype.slice.call(now.querySelectorAll('[data-ready] .field input, [data-ready] .field textarea')).reverse().forEach(function (input) {
        var name = input.name;
        if (here['=' + name]) {
          after = here['=' + name].closest('.field');
        } else if (names.indexOf(name) >= 0) {
          var field = document.importNode(input.closest('.field'), true);
          var one = field.querySelector('input, textarea');
          one.id = 'new' + (asked += 1);
          field.querySelector('label').htmlFor = one.id;
          field.querySelector('.field-error').id = one.id + '-error';
          var last = inputs().pop();
          if (after) after.parentNode.insertBefore(field, after);
          else last.closest('.field').parentNode.insertBefore(field, last.closest('.field').nextSibling);
          after = field;
        }
      });
    }).catch(function (e) {
      // The answer is still said, above the form.
      console.warn('Formward: the form as it is now could not be read', e);
    });
  }

  // A freebie of the form stands under the thank-you, as its page of thanks has it. The answer
  // names that page, which for whoever gets nothing has no freebie. It comes after the focus is
  // there, so whoever hears the page is told of it, by its name.
  function give(address) {
    if (typeof address !== 'string' || !/^https?:\/\//i.test(address)) return;
    fetch(new URL(address).pathname, { credentials: 'omit' }).then(function (answer) {
      return answer.ok ? answer.text() : '';
    }).then(function (page) {
      var given = new DOMParser().parseFromString(page, 'text/html').querySelector('[data-gift]');
      if (!given) return;
      thanks.appendChild(document.importNode(given, true));
      status.textContent = given.querySelector('strong').textContent;
    }).catch(function (e) {
      // The message is taken all the same, and the email has the freebie.
      console.warn('Formward: the freebie could not be read', e);
    });
  }

  function thank(next, page) {
    give(page);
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
    if (status === 200 && read.success === true) return thank(header('Formward-Next'), read.thanks);
    if (status === 422 && read.fields) return refused(read);
    if (why === 'too-long') return fail('long');
    if (why === 'empty') return fail('empty');
    if (why === 'address') return noAddress();
    if (status === 429) return fail('many');
    if (status === 503) return fail('busy');
    if (status === 403 || (status === 404 && read.error)) return fail('closed');
    fail('other');
  }

  var waited;

  // Ends the sending that is under way, and says whether it still was.
  function done(mine) {
    if (sending !== mine) return false;
    clearTimeout(waited);
    rest();
    return true;
  }

  // Something in this page itself broke: whatever it was, it is not left sending.
  function broke(e) {
    console.warn('Formward: the page could not send', e);
    clearTimeout(waited);
    rest();
    fail('other');
  }

  function send() {
    var lacking = lacks();
    if (lacking) {
      clear();
      refused({ fields: lacking });
      return;
    }
    var words = new URLSearchParams(new FormData(form));
    var mine = new AbortController();
    var address = of(box.querySelector('form'), 'action');
    clear();
    sending = mine;
    waited = setTimeout(function () { mine.abort(); }, 30000);
    button.disabled = true;
    button.textContent = status.textContent = button.getAttribute('data-sending');
    var answeredAtAll = false;
    fetch(address, {
      method: 'POST', body: words, signal: mine.signal,
      headers: { Accept: 'application/json', 'Formward-Form': '1' },
    }).then(function (response) {
      return response.text().then(function (text) {
        answeredAtAll = true;
        var answer = null;
        try { answer = JSON.parse(text); } catch (e) { console.warn('Formward: not our answer', e); }
        var header = function (name) { return response.headers.get(name); };
        var named = response.status === 422 && answer && answer.fields ? Object.keys(answer.fields) : [];
        return bringIn(named, mine.signal).then(function () {
          if (done(mine)) answered(response.status, header, answer);
        });
      });
    }).catch(function (e) {
      if (answeredAtAll) return broke(e);
      console.warn('Formward: no answer', e);
      if (done(mine)) fail('offline');
    });
  }

  box.addEventListener('submit', function (event) {
    event.preventDefault();
    if (sending) return;
    try { send(); } catch (e) { broke(e); }
  });

  // A browser that held the page while it was left shows it as it was: never stuck at sending.
  window.addEventListener('pageshow', function (event) {
    if (!event.persisted || !sending) return;
    sending.abort();
    rest();
  });
})();
