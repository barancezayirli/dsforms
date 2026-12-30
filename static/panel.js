// The side panel: a message beside its list, and the focus.
// One of the files of the script; base.html loads them in their order, and
// their functions call each other.
'use strict';

  /* — reader drawer ————————————————————————————————————————————————————
     A row's link points at the real submission URL. We intercept it, ask the
     same URL for a fragment, and lay it over the list. The URL is pushed to
     history so Back closes the drawer and a copied link still opens the full
     page for someone without JS.

     On the innerHTML below: the fragment is not untrusted input. It comes from
     a same-origin, session-authenticated route we own, rendered by Go's
     html/template, which contextually escapes every interpolation by default.
     Submission fields and spam `match` strings are attacker-controlled *data*
     inside that template, but they arrive here already escaped — which is
     exactly why internal/spam and the quarantine templates must never wrap
     them in template.HTML. If that invariant is ever broken, this line becomes
     the XSS sink; the fix belongs on the server side, not here. innerHTML does
     not execute <script>, but it does run inline event handlers such as
     onerror= — it is not a second line of defence, and the server-side escaping
     is the only one. */
  var lastFocus = null;
  var asked = 0; // the newest asking for a message: an older answer is not shown

  // askPiece asks for the part of a page that shows one message. Only the newest
  // asking is answered: show gets its HTML, and fail is called when it can't be
  // had, with the address the answer led to when it led elsewhere. came, when given, is called for every answer, late ones too. It is
  // never aborted: the server may mark the message as read all the same.
  // sent, when given, is a form that is posted: its body, and the path it may lead to.
  function askPiece(url, show, fail, came, sent) {
    var mine = ++asked;
    var how = { headers: { 'X-Fragment': '1' }, credentials: 'same-origin' };
    if (sent) { how.method = 'POST'; how.body = sent.body; }
    fetch(url, how)
      .then(function (r) {
        if (came) came();
        if (mine !== asked) return null;
        // A redirect is never a piece. fetch follows one, and it may lead to a
        // whole page, such as the sign-in, which must not land inside this one.
        if (r.redirected && !(sent && new URL(r.url).pathname === sent.leadsTo)) { fail(r.url); return null; }
        if (!r.ok) throw r.status;
        return r.text().then(function (html) { if (mine === asked) show(html); });
      })
      .catch(function () { if (mine === asked) fail(); });
  }

  function drawerRoot() {
    var root = $('#drawer-root');
    if (!root) {
      root = document.createElement('div');
      root.id = 'drawer-root';
      document.body.appendChild(root);
    }
    return root;
  }

  // history: 'push' when opening from the list, 'replace' when stepping between
  // submissions inside an already-open drawer, 'none' when responding to a
  // popstate we did not cause.
  //
  // Stepping must replace rather than push. Pushing would give the drawer one
  // history entry per submission viewed, and since closeDrawer navigates back,
  // closing after five steps would land on the fourth drawer — which popstate
  // would faithfully reopen. The drawer occupies exactly one entry, so Back
  // always returns to the list.
  //
  // behind is the address of the list under the panel; step is the way the
  // person went from the message before, "older" or "newer".
  function openDrawer(url, history_, behind, step) {
    var root = drawerRoot();
    root.setAttribute('aria-busy', 'true');
    askPiece(url, function (html) {
      root.innerHTML = html;
      root.removeAttribute('aria-busy');
      shown = rowKeyOf(url);
      var now = rowKeys();
      if (now.indexOf(shown) >= 0) order = now;
      document.body.classList.add('locked');
      var state = { drawer: url, behind: behind };
      if (history_ === 'push') {
        // "Back" from here leaves the list where it is, so that its row can have the focus.
        history.scrollRestoration = 'manual';
        history.pushState(state, '', url);
      }
      else if (history_ === 'replace') history.replaceState(state, '', url);
      var panel = $('.drawer', root);
      var over = $(OVER, root);
      if (over) showOver(over);
      if (panel) {
        var next = step && $('[data-step="' + step + '"]', panel);
        (next || $('button, a[href], input', panel) || panel).focus();
      }
    }, function (led) {
      // Clear the busy state before leaving: if the navigation does not take
      // (a cancelled beforeunload, a response that triggers a download), an
      // empty region left marked aria-busy is announced as loading forever.
      root.removeAttribute('aria-busy');
      // A fragment we cannot load should still take the user somewhere real.
      window.location.href = led || url;
    }, function () { bringUpToDate(behind); });
  }

  // sendFromPanel posts a form of the open message and shows the message again, so that the
  // list and what is ticked in it stay. Where that can't be done the form is sent as without
  // the script.
  function sendFromPanel(form, button) {
    var state = history.state;
    if (!state || !state.drawer) return false;
    var body = new URLSearchParams(new FormData(form));
    if (button && button.name) body.append(button.name, button.value);
    var crosses = $$('button[name="remove"]', form);
    var at = crosses.indexOf(button);
    var sent = body.get('add');
    askPiece(form.getAttribute('action'), function (html) {
      var fresh = document.createElement('div');
      fresh.innerHTML = html;
      var panel = $('#drawer-root .drawer');
      var now = $('.drawer', fresh);
      if (!panel || !now) return;
      var scrolled = $('.drawer-scroll', panel).scrollTop;
      var half = $('input[name="add"]', panel);
      panel.innerHTML = now.innerHTML;
      $('.drawer-scroll', panel).scrollTop = scrolled;
      var left = at >= 0 ? $$('button[name="remove"]', panel) : [];
      var field = $('input[name="add"]', panel);
      // What is half typed stays, also where a cross was pressed or more was typed while it was
      // sent. Only what was added is done with.
      if (half && field && (half.value !== sent || $('.notice-error', panel))) field.value = half.value;
      var next = left[Math.min(at, left.length - 1)] || field;
      if (next && !asking()) focusOn(next, 'nearest');
    }, function () {
      form.removeAttribute('data-stays-in-panel');
      form.requestSubmit(button || undefined);
    }, function () { bringUpToDate(state.behind); }, { body: body, leadsTo: new URL(state.drawer, location.href).pathname });
    return true;
  }

  function closeDrawer(pop) {
    asked++;
    var root = $('#drawer-root');
    if (root) root.removeAttribute('aria-busy');
    if (!root || !root.innerHTML) return;
    root.innerHTML = '';
    document.body.classList.remove('locked');
    if (!pop && history.state && history.state.drawer) history.back();
    var key = shown;
    shown = '';
    if (!focusRow(key) && lastFocus && document.contains(lastFocus)) lastFocus.focus();
    lastFocus = null;
  }

  /* — the rows of a list ——————————————————————————————————————————————————
     A row is known by the id of its message, wherever the list has it now: its key is
     "row-" and the id, which is its data-live. */

  var shown = ''; // the row of the message in the panel
  var order = []; // the rows that the list had, to find the one after a row that is gone

  function rowKeyOf(address) {
    var path = new URL(address, location.href).pathname.split('/');
    return path[path.length - 2] === 'submissions' ? 'row-' + path[path.length - 1] : '';
  }

  function rowOf(key) { return $('[data-live="' + CSS.escape(key) + '"]'); }

  function rowKeys() {
    return $$('[data-live^="row-"]').map(function (row) { return row.getAttribute('data-live'); });
  }

  // focusRow puts the focus on the row of a message, and where that is gone on the next one that
  // the list had, or the one before. With no row left it goes to what the list says in their place.
  // It says whether it found somewhere.
  function focusRow(key) {
    if (!key) return false;
    var at = order.indexOf(key);
    var near = at < 0 ? [] : order.filter(function (_, i) { return i > at; }).concat(order.filter(function (_, i) { return i < at; }).reverse());
    var row = [key].concat(near).map(rowOf).filter(Boolean)[0];
    var link = row && (row.matches('a') ? row : $('[data-drawer]', row));
    if (!link && !rowKeys().length) {
      link = $('[data-live="list"] .empty a') || $('[data-live="list"] .empty h2');
      if (link && !link.matches('a')) link.setAttribute('tabindex', '-1');
    }
    if (link) focusOn(link, 'nearest');
    return !!link;
  }

  /* — what a reload would show ———————————————————————————————————————————
     Opening a message changes what the list behind it says, also when it is no
     longer shown once the answer is there. The server is asked for that page
     again, and each part marked data-live takes what it now holds. What has not
     changed is left alone, so the focus and the ticks stay. */
  var listAsked = 0; // the newest asking for the list, as `asked` for a message

  function bringUpToDate(url) {
    if (!url) return;
    var mine = ++listAsked;
    fetch(url, { credentials: 'same-origin' })
      .then(function (r) { return r.ok && !r.redirected ? r.text() : null; })
      .then(function (html) {
        if (!html || mine !== listAsked) return;
        var fresh = new DOMParser().parseFromString(html, 'text/html');
        var ticked = $$('[data-bulk-item]').filter(function (box) { return box.checked; })
          .map(function (box) { return box.value; });
        var had = document.activeElement;
        var row = closest(had, '[data-live^="row-"]');
        $$('[data-live]').forEach(function (old) {
          var now = $('[data-live="' + old.getAttribute('data-live') + '"]', fresh);
          if (now) bring(old, now);
        });
        // A part that was put there anew is as the server draws it, and exactly the messages that
        // were ticked are ticked.
        $$('[data-bulk-item]').forEach(function (box) { box.checked = ticked.indexOf(box.value) >= 0; });
        forScript();
        $$('[data-bulk]').forEach(refreshBulk);
        showChosen();
        // A row that was moved lost the focus, and one that is gone took it along.
        if (row && document.activeElement !== had) {
          if (document.contains(had)) had.focus({ preventScroll: true });
          else focusRow(row.getAttribute('data-live'));
        }
      })
      .catch(function () { /* the page stays as it was loaded */ });
  }

  function ownWords(el) {
    return Array.prototype.map.call(el.childNodes, function (n) {
      return n.nodeType === 3 ? n.textContent.trim() : '';
    }).join('');
  }

  function bring(old, now) {
    if (old.isEqualNode(now)) return;
    // What the page no longer says of a part is taken from it, so that nothing of before stays.
    Array.prototype.slice.call(old.attributes).forEach(function (a) {
      if (!now.hasAttribute(a.name)) old.removeAttribute(a.name);
    });
    Array.prototype.forEach.call(now.attributes, function (a) {
      if (old.getAttribute(a.name) !== a.value) old.setAttribute(a.name, a.value);
    });
    var a = Array.prototype.slice.call(old.children);
    var b = Array.prototype.slice.call(now.children);
    var named = a.concat(b).some(function (el) { return el.hasAttribute('data-live'); });
    if (ownWords(old) !== ownWords(now) || !named && (!a.length || a.length !== b.length)) {
      if (old.innerHTML !== now.innerHTML) old.innerHTML = now.innerHTML;
      return;
    }
    if (named) match(old, a, b);
    else for (var i = 0; i < a.length; i++) bring(a[i], b[i]);
  }

  // match has an element's children be the new ones, where some have a name, such as the rows of
  // a list. One with a name is kept for the same name alone, and is moved where that stands now.
  // One without is kept for another of its kind, in their order.
  function match(parent, old, now) {
    var kind = function (el) { return el.getAttribute('data-live') || '<' + el.tagName; };
    var keeps = now.map(function (el) {
      for (var i = 0; i < old.length; i++) {
        if (old[i] && kind(old[i]) === kind(el)) {
          var kept = old[i];
          old[i] = null;
          return kept;
        }
      }
      return null;
    });
    old.forEach(function (el) { if (el) parent.removeChild(el); });
    now.forEach(function (el, i) {
      var put = keeps[i] || document.importNode(el, true);
      if (parent.children[i] !== put) parent.insertBefore(put, parent.children[i] || null);
      if (keeps[i]) bring(put, el);
    });
  }

  // showChosen moves a line of tags within itself, so that the chosen one is in sight.
  function showChosen() {
    var chosen = $('.tabs-counted [aria-current]');
    if (!chosen) return;
    var line = chosen.parentNode;
    var out = line.getBoundingClientRect();
    var at = chosen.getBoundingClientRect();
    if (at.left < out.left || at.right > out.right) line.scrollLeft += at.left - out.left - (out.width - at.width) / 2;
    if (at.top < out.top || at.bottom > out.bottom) line.scrollTop += at.top - out.top - (out.height - at.height) / 2;
  }

  /* Keep focus inside what lies over the page, the open drawer or the phone's
     menu, so that tabbing never reaches what is behind it. */
  function trapFocus(e, panel) {
    if (!panel || e.key !== 'Tab') return;
    var items = $$('a[href], button:not([disabled]), input:not([type="hidden"]), select, textarea, [tabindex]:not([tabindex="-1"])', panel)
      .filter(function (el) { return el.getClientRects().length > 0; });
    if (!items.length) return;
    var first = items[0];
    var last = items[items.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }

  /* — the focus ——————————————————————————————————————————————————————————
     Where it goes after something on the page has changed: what takes it is
     brought into sight, clear of the fixed head, unless it already begins in
     the upper third. */
  function focusOn(el, block) {
    var head = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;
    var top = el.getBoundingClientRect().top;
    if (block === 'center' || top < head || top > window.innerHeight / 3) el.scrollIntoView({ block: block || 'start' });
    el.focus({ preventScroll: true });
  }

  /* — the open held message ——————————————————————————————————————————————
     Opening a row of the quarantine swaps the panel beside the list, or shows
     it in place of the list on a phone, and takes the focus there. The row's
     link is the address of the page with that message open, so it works without
     this too. On a phone the message is a step of its own in the history, so
     that "Back" leads to the list; beside the list it is not. */
  function chosen(on) {
    var row = $('.row-held');
    if (row) row.classList.toggle('chosen', on);
  }

  // openRow is the row of the message in the panel.
  function openRow() {
    var card = $('#held-panel [data-name]');
    return (card && card.getAttribute('data-row')) || '';
  }

  // markRows marks the row of the open message. A phone that shows the list
  // marks none: no message is open beside it.
  function markRows() {
    var shown = $('.row-held.chosen') || !isMobile() ? openRow() : '';
    $$('[data-held-row]').forEach(function (row) {
      var open = row.id === shown;
      var name = $('[data-held-link]', row);
      row.classList.toggle('on', open);
      if (open) name.setAttribute('aria-current', 'true');
      else name.removeAttribute('aria-current');
    });
  }

  // showHeld puts the message at an address into the panel.
  function showHeld(address, step) {
    var panel = $('#held-panel');
    if (!panel) return false;
    askPiece(address, function (html) {
      panel.innerHTML = html;
      var card = $('[data-name]', panel);
      if (card) panel.setAttribute('aria-label', card.getAttribute('data-name'));
      chosen(true);
      markRows();
      if (step) step();
      focusOn(panel);
    }, function (led) {
      window.location.href = led || address;
    });
    return true;
  }

  function selectHeld(link) {
    var address = link.getAttribute('href').split('#')[0];
    return showHeld(address, function () {
      if (!isMobile()) { history.replaceState(history.state, '', address); return; }
      listStep(location.href);
      history.pushState({ held: address }, '', address);
    });
  }

  // listStep makes the current step of the history the list. The script says
  // where the page is scrolled to there, not the browser.
  function listStep(address) {
    history.scrollRestoration = 'manual';
    history.replaceState({ list: true, row: openRow() }, '', address);
  }

  function showList(row) {
    asked++;
    chosen(false);
    markRows();
    var link = row && document.getElementById(row);
    if (link) focusOn($('[data-held-link]', link), 'center');
  }

  // A phone that loads the page with a message open, as after an action or from
  // a link, gets the list as the step before it.
  function adoptHeld() {
    var state = history.state;
    if (state && state.list) { showList(state.row); return; }
    var open = $('.row-held.chosen');
    if (!open || !isMobile()) return;
    var back = $('[data-held-back]', open);
    if (!state && back) {
      var address = location.href;
      listStep(back.getAttribute('href').split('#')[0]);
      history.pushState({ held: address }, '', address);
    }
    focusOn($('#held-panel'));
  }

  // backToList is "Back to the list". Without the script the link goes there.
  function backToList() {
    if (!history.state || !history.state.held) return false;
    history.back();
    return true;
  }
