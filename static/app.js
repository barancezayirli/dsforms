/* ==========================================================================
   Formward — admin interactions
   --------------------------------------------------------------------------
   Vanilla JS, no framework, no build step. Everything here is an enhancement
   over markup that already works without it: the reader drawer intercepts a
   link that otherwise navigates to a real page, bulk bars decorate real form
   posts, and the quarantine panel swaps a fragment of a page that renders
   server-side anyway. Turning JS off costs you the overlay, not the feature.

   Written as delegated listeners on document so it keeps working after a
   fragment swap replaces part of the DOM.
   ========================================================================== */
(function () {
  'use strict';

  // base.html reads the same key before first paint.
  var MENU_KEY = 'formward.menu';

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }
  function closest(el, sel) { return el && el.closest ? el.closest(sel) : null; }

  /* — menu ———————————————————————————————————————————————————————————————
     Two behaviours behind one button. Above 640px it makes the menu narrow or
     wide again, and the choice persists. Below that the menu lies over the
     page and the button opens it; that is not persisted, because a menu that
     reopens itself on every page would be a bug. Without this script the
     button is a link to #menu, which the stylesheet opens. */
  function isMobile() { return window.matchMedia('(max-width: 640px)').matches; }

  function toggleMenu() {
    if (isMobile()) {
      setMenu(!menuOpen());
      return;
    }
    // Narrow now, whether the person or the width of the window made it so.
    var railed = !narrow();
    document.body.classList.toggle('rail', railed);
    // rail-manual tells the stylesheet the person has chosen, so the width no
    // longer decides.
    document.body.classList.add('rail-manual');
    try { localStorage.setItem(MENU_KEY, railed ? '1' : '0'); } catch (e) { /* private mode */ }
    tellMenu();
  }

  function narrow() {
    var menu = $('.sidebar');
    return !!menu && getComputedStyle(menu).getPropertyValue('--side-text').trim() === 'none';
  }

  function menuOpen() { return document.body.classList.contains('nav-open'); }

  // With the script the menu is worked by a real button, which takes the place
  // of the link that does it without.
  function makeButton(link) {
    if (!link) return;
    var focused = document.activeElement === link;
    var button = document.createElement('button');
    button.type = 'button';
    $$('svg', link).forEach(function (icon) { button.appendChild(icon); });
    ['class', 'title', 'aria-label', 'aria-controls', 'data-menu-toggle'].forEach(function (name) {
      button.setAttribute(name, link.getAttribute(name));
    });
    link.parentNode.replaceChild(button, link);
    if (focused) button.focus();
  }

  // A menu opened by its link before this script loaded is opened again the
  // script's way, so that its button and Escape know of it. Moving to "#" lets
  // go of the address's hold on the menu, which replaceState alone does not.
  function adoptMenu() {
    if (!isMobile() || location.hash !== '#menu') return;
    location.replace('#');
    history.replaceState(history.state, '', location.pathname + location.search);
    setMenu(true);
  }

  // tellMenu says on the button whether the menu is open: on a phone, whether it
  // lies over the page; on a wider screen, whether it is whole.
  function tellMenu() {
    var open = isMobile() ? menuOpen() : !narrow();
    $$('[data-menu-toggle]').forEach(function (b) { b.setAttribute('aria-expanded', open ? 'true' : 'false'); });
  }

  function showMenu(open) {
    document.body.classList.toggle('nav-open', open);
    tellMenu();
  }

  // setMenu opens or closes the phone's menu, and takes the focus along.
  function setMenu(open) {
    showMenu(open);
    var target = open ? $('.menu-close') : $('[data-menu-toggle]');
    if (!target) return;
    target.focus();
    // The page may have been scrolled away from the button while it was open.
    if (!open) target.scrollIntoView({ block: 'nearest' });
  }

  /* — clipboard ————————————————————————————————————————————————————————
     One helper for every copy button. Previously this logic lived inline in an
     onclick attribute in form_edit.html and reached for previousElementSibling,
     which only worked for one specific DOM shape. Now a button names its source
     explicitly with data-copy="#selector" (or data-copy-text="literal"). */
  function copyFrom(btn) {
    var text = btn.getAttribute('data-copy-text');
    if (!text) {
      var target = $(btn.getAttribute('data-copy'));
      if (!target) return;
      text = target.innerText || target.textContent || '';
    }
    var done = function () {
      var label = $('[data-copy-label], .copy-label', btn) || btn;
      var original = label.textContent;
      label.textContent = 'Copied';
      btn.setAttribute('aria-label', 'Copied');
      setTimeout(function () {
        label.textContent = original;
        btn.setAttribute('aria-label', 'Copy');
      }, 1500);
    };
    // navigator.clipboard is undefined on any non-secure origin except
    // localhost, and this project explicitly supports plain-http deployments.
    // Swallowing that left a button labelled "Copy" doing literally nothing —
    // no label change, no error — so the user pastes whatever they had before.
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text.trim()).then(done, function (err) {
        console.warn('Formward: clipboard write refused', err);
        selectInstead(btn, text);
      });
      return;
    }
    selectInstead(btn, text);
  }

  // selectInstead selects the source text and tells the user to copy it
  // themselves — the honest fallback when the clipboard API is unavailable.
  function selectInstead(btn, text) {
    var target = btn.getAttribute('data-copy') && $(btn.getAttribute('data-copy'));
    if (target && window.getSelection) {
      var range = document.createRange();
      range.selectNodeContents(target);
      var sel = window.getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
    }
    var label = $('[data-copy-label], .copy-label', btn) || btn;
    var original = label.textContent;
    label.textContent = 'Press ' + (navigator.platform.indexOf('Mac') === 0 ? '⌘C' : 'Ctrl+C');
    setTimeout(function () { label.textContent = original; }, 2500);
  }

  /* — bulk selection ————————————————————————————————————————————————————
     The checkboxes live inside a table beside each row's own delete form, so
     they target a standalone <form> by id via the HTML form="" attribute. That
     structure is load-bearing; this only maintains the count, the select-all
     tri-state and the disabled state of the actions. */
  function bulkScope(el) { return closest(el, '[data-bulk]'); }

  function refreshBulk(scope) {
    if (!scope) return;
    var boxes = $$('[data-bulk-item]', scope);
    var checked = boxes.filter(function (b) { return b.checked; });
    var all = $('[data-bulk-all]', scope);

    if (all) {
      all.checked = checked.length > 0 && checked.length === boxes.length;
      all.indeterminate = checked.length > 0 && checked.length < boxes.length;
    }
    $$('[data-bulk-count]', scope).forEach(function (n) {
      n.textContent = checked.length + ' selected';
    });
    $$('[data-bulk-action]', scope).forEach(function (b) {
      b.disabled = checked.length === 0;
      // The question says how many, in the words the button came with.
      var many = b.getAttribute('data-confirm-many');
      if (many) {
        b.setAttribute('data-confirm', checked.length === 1
          ? b.getAttribute('data-confirm-one')
          : many.replace('{n}', checked.length));
      }
    });
  }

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
  function askPiece(url, show, fail, came) {
    var mine = ++asked;
    fetch(url, { headers: { 'X-Fragment': '1' }, credentials: 'same-origin' })
      .then(function (r) {
        if (came) came();
        if (mine !== asked) return null;
        // A redirect is never a piece. fetch follows one, and it may lead to a
        // whole page, such as the sign-in, which must not land inside this one.
        if (r.redirected) { fail(r.url); return null; }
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
      document.body.classList.add('locked');
      var state = { drawer: url, behind: behind };
      if (history_ === 'push') history.pushState(state, '', url);
      else if (history_ === 'replace') history.replaceState(state, '', url);
      var panel = $('.drawer', root);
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

  function closeDrawer(pop) {
    asked++;
    var root = $('#drawer-root');
    if (root) root.removeAttribute('aria-busy');
    if (!root || !root.innerHTML) return;
    root.innerHTML = '';
    document.body.classList.remove('locked');
    if (!pop && history.state && history.state.drawer) history.back();
    if (lastFocus && document.contains(lastFocus)) lastFocus.focus();
    lastFocus = null;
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
        $$('[data-live]').forEach(function (old) {
          var now = $('[data-live="' + old.getAttribute('data-live') + '"]', fresh);
          if (now) bring(old, now);
        });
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
    Array.prototype.forEach.call(now.attributes, function (a) {
      if (old.getAttribute(a.name) !== a.value) old.setAttribute(a.name, a.value);
    });
    var a = old.children;
    var b = now.children;
    if (!a.length || a.length !== b.length || ownWords(old) !== ownWords(now)) {
      if (old.innerHTML !== now.innerHTML) old.innerHTML = now.innerHTML;
      return;
    }
    for (var i = 0; i < a.length; i++) bring(a[i], b[i]);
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

  /* — password strength ————————————————————————————————————————————————
     Four segments. Advisory only; the server enforces the real minimum.

     The length thresholds come from the field's data-strength-min, which the
     template renders from store.MinPasswordLength — they used to be the literal
     12, written to match the note beside the field. That note is now generated
     from the constant, so a hardcoded 12 here would be the third copy of a
     number this page has already been wrong about once: the markup claimed a
     minimum the server did not enforce. A missing attribute falls back to 12,
     which only affects how many bars light up. */
  function scorePassword(v, min) {
    if (!v) return 0;
    var score = 0;
    if (v.length >= min) score++;
    if (v.length >= min + 4) score++;
    if (/[a-z]/.test(v) && /[A-Z]/.test(v)) score++;
    if (/[0-9]/.test(v) || /[^A-Za-z0-9]/.test(v)) score++;
    return Math.min(score, 4);
  }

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
    var title = (by && by.getAttribute('data-confirm-title')) || form.getAttribute('data-confirm-title');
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

  /* — wiring ————————————————————————————————————————————————————————————— */
  document.addEventListener('click', function (e) {
    var el;

    if (closest(e.target, '[data-menu-toggle]')) { e.preventDefault(); toggleMenu(); return; }
    // Closed by the script, unless the address opened it (#menu), which only
    // following the link can undo.
    if (closest(e.target, '[data-menu-close]') && menuOpen()) { e.preventDefault(); setMenu(false); return; }

    if ((el = closest(e.target, '[data-copy], [data-copy-text]'))) { e.preventDefault(); copyFrom(el); return; }

    if ((el = closest(e.target, '[data-drawer]'))) {
      // Let modified clicks (new tab, download) behave normally.
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      e.preventDefault();
      // Stepping from inside the drawer replaces its single history entry;
      // opening from the list pushes a new one.
      var stepping = !!closest(el, '#drawer-root');
      if (!stepping) lastFocus = document.activeElement;
      openDrawer(el.getAttribute('href'), stepping ? 'replace' : 'push',
                 stepping ? history.state && history.state.behind : location.href,
                 el.getAttribute('data-step'));
      return;
    }

    if (closest(e.target, '[data-drawer-close]') || closest(e.target, '#drawer-root .backdrop')) {
      // Only swallow the click when there is actually a drawer to close.
      // These controls live in templates that render both as an overlay and as
      // an ordinary page, so the same Close or Cancel link is on screen with no
      // drawer open — and preventDefault there left a link that did nothing at
      // all. Falling through to the href makes it navigate, which is what it
      // says it does.
      if (!$('#drawer-root .drawer')) return;
      e.preventDefault(); closeDrawer(false); return;
    }

    if ((el = closest(e.target, '[data-held-link]'))) {
      if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return;
      if (selectHeld(el)) e.preventDefault();
      return;
    }

    if ((el = closest(e.target, '[data-held-back]'))) {
      if (backToList()) e.preventDefault();
      return;
    }

    // A click anywhere on a submission row opens it, except on a control that
    // has its own job (a checkbox, one of the row's action buttons).
    if ((el = closest(e.target, '[data-row-open]'))) {
      if (closest(e.target, 'a, button, input, label')) return;
      var link = $('[data-drawer]', el);
      if (link) { lastFocus = link; openDrawer(link.getAttribute('href'), 'push', location.href); }
      else if ((link = $('[data-held-link]', el))) selectHeld(link);
    }
  });

  document.addEventListener('change', function (e) {
    var el = e.target;

    if (el.matches && el.matches('[data-bulk-all]')) {
      var scope = bulkScope(el);
      $$('[data-bulk-item]', scope).forEach(function (b) { b.checked = el.checked; });
      refreshBulk(scope);
      return;
    }
    if (el.matches && el.matches('[data-bulk-item]')) { refreshBulk(bulkScope(el)); return; }

    // Segmented controls and rows-per-page selects submit their own form, so a
    // range or page-size change is a normal server round trip.
    if (el.matches && el.matches('[data-autosubmit]')) {
      var form = el.form || closest(el, 'form');
      if (form) form.submit();
    }
  });

  document.addEventListener('input', function (e) {
    if (!e.target.matches || !e.target.matches('[data-strength]')) return;
    var meter = $(e.target.getAttribute('data-strength'));
    if (!meter) return;
    var min = parseInt(e.target.getAttribute('data-strength-min'), 10);
    if (!(min > 0)) min = 12;
    var n = scorePassword(e.target.value, min);
    $$('span', meter).forEach(function (seg, i) { seg.classList.toggle('on', i < n); });
  });

  document.addEventListener('keydown', function (e) {
    if (asking()) return; // the box closes itself, and keeps the focus
    // ⌘K / Ctrl-K focuses search, matching the hint chip in the header.
    if ((e.metaKey || e.ctrlKey) && (e.key === 'k' || e.key === 'K')) {
      var search = $('[data-search]');
      if (search) { e.preventDefault(); search.focus(); search.select(); }
      return;
    }
    if (e.key === 'Escape') {
      if ($('#drawer-root .drawer')) { closeDrawer(false); return; }
      if (menuOpen()) setMenu(false);
      return;
    }
    trapFocus(e, $('#drawer-root .drawer') || (menuOpen() ? $('.sidebar') : null));
  });

  window.addEventListener('popstate', function (e) {
    var state = e.state || {};
    if (state.drawer) openDrawer(state.drawer, 'none', state.behind);
    else if (state.held) showHeld(state.held);
    else if (state.list) showList(state.row);
    else closeDrawer(true);
  });

  // Leaving a phone's width with the menu open would otherwise strand the
  // backdrop over a menu that is already in place.
  window.addEventListener('resize', function () {
    if (!isMobile()) document.body.classList.remove('nav-open');
    tellMenu();
    markRows();
  });

  // "Back" can show a page as it was left, with the menu still open over it, and
  // with ticks and a number of rows that are no longer true.
  window.addEventListener('pageshow', function (e) {
    if (e.persisted) {
      showMenu(false);
      $$('[data-bulk-item]').forEach(function (box) { box.checked = false; });
    }
    $$('select[data-autosubmit]').forEach(function (select) {
      Array.prototype.forEach.call(select.options, function (o) { o.selected = o.defaultSelected; });
    });
    $$('[data-bulk]').forEach(refreshBulk);
  });

  makeButton($('a[data-menu-toggle]'));
  adoptMenu();
  tellMenu();

  /* — drop zone ——————————————————————————————————————————————————————————
     Backups restore. The button stays disabled until a file is actually
     chosen, because a restore replaces every form, submission and user. */
  $$('[data-dropzone]').forEach(function (zone) {
    var input = $('input[type=file]', zone) || $(zone.getAttribute('data-dropzone'));
    if (!input) return;
    var label = $('[data-dropzone-name]', zone);
    var submit = $(zone.getAttribute('data-dropzone-submit') || '');

    function chosen(name) {
      if (label) label.textContent = name;
      if (submit) submit.disabled = !name;
    }
    zone.addEventListener('click', function (e) { if (e.target !== input) input.click(); });
    input.addEventListener('change', function () { chosen(input.files.length ? input.files[0].name : ''); });
    ['dragenter', 'dragover'].forEach(function (t) {
      zone.addEventListener(t, function (e) { e.preventDefault(); zone.classList.add('over'); });
    });
    ['dragleave', 'drop'].forEach(function (t) {
      zone.addEventListener(t, function (e) { e.preventDefault(); zone.classList.remove('over'); });
    });
    zone.addEventListener('drop', function (e) {
      if (!e.dataTransfer.files.length) return;
      input.files = e.dataTransfer.files;
      chosen(e.dataTransfer.files[0].name);
    });
  });

  // What only the script can do is shown, and what only a page without it
  // needs is put away.
  $$('[data-js]').forEach(function (el) { el.hidden = false; });
  $$('[data-no-js]').forEach(function (el) { el.hidden = true; });

  // Initial pass so a server-rendered page with pre-checked rows is consistent.
  $$('[data-bulk]').forEach(refreshBulk);
  adoptHeld();
  markRows();
})();
