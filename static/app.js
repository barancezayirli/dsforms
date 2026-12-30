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
    if (btn.hasAttribute('data-copy-file')) return copyFile(btn);
    var text = btn.getAttribute('data-copy-text');
    if (!text) {
      var target = $(btn.getAttribute('data-copy'));
      if (!target) return;
      text = target.innerText || target.textContent || '';
    }
    var done = function () { sayCopied(btn); };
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

  function sayCopied(btn) {
    sayOnButton(btn, 'Copied', 1500, '#ph-check');
    btn.setAttribute('aria-label', 'Copied');
  }

  // copyFile copies what the address in data-copy-file gives, to the last byte. The write is
  // asked for within the press, with the text still to come, or a browser may refuse it. A
  // sign-in page that answers in place of the file is redirected to, and is not copied.
  function copyFile(btn) {
    var cant = function (err) {
      console.warn('Formward: the file was not copied', err);
      sayOnButton(btn, "Can't copy here. Use Download.", 4000);
    };
    if (!navigator.clipboard || !navigator.clipboard.write || !window.ClipboardItem) return cant('no clipboard');
    var text = fetch(btn.getAttribute('data-copy-file'), { credentials: 'same-origin', cache: 'no-store' })
      .then(function (answer) {
        if (!answer.ok || answer.redirected) throw new Error('the file could not be had');
        return answer.blob();
      })
      .then(function (file) { return file.slice(0, file.size, 'text/plain'); });
    navigator.clipboard.write([new ClipboardItem({ 'text/plain': text })]).then(function () { sayCopied(btn); }, cant);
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
    sayOnButton(btn, 'Press ' + (navigator.platform.indexOf('Mac') === 0 ? '⌘C' : 'Ctrl+C'), 2500);
  }

  // sayOnButton has a copy button say something else for a moment, with an icon of its own where
  // one is given, and then what it said before. Pressed again meanwhile, the moment begins anew.
  function sayOnButton(btn, words, ms, icon) {
    var label = $('[data-copy-label], .copy-label', btn) || btn;
    var use = $('use', btn);
    var was = btn.said || (btn.said = { words: label.textContent, icon: use && use.getAttribute('href') });
    clearTimeout(was.timer);
    btn.removeAttribute('aria-label');
    label.textContent = words;
    if (use) use.setAttribute('href', icon || was.icon);
    was.timer = setTimeout(function () {
      btn.said = null;
      btn.removeAttribute('aria-label');
      label.textContent = was.words;
      if (use) use.setAttribute('href', was.icon);
    }, ms);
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
        // And where the link of one of them stops working with it.
        var linked = checked.some(function (box) { return box.hasAttribute('data-linked'); });
        b.setAttribute('data-confirm', (checked.length === 1
          ? b.getAttribute('data-confirm-one')
          : many.replace('{n}', checked.length))
          + (linked ? b.getAttribute('data-confirm-linked') : ''));
      }
    });
  }

  /* — password strength ————————————————————————————————————————————————
     Four segments. Advisory only; the server enforces the real minimum.

     The length thresholds come from the field's data-strength-min, which the
     template renders from access.MinPasswordLength — they used to be the literal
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

  /* — an address that is not named as the address ————————————————————————
     Each row of the fields has the words, hidden. They show where its kind is Email, another row
     of that kind stands before it and no row has the name that data-not-theirs gives, as the
     server draws them. A screen reader is told when they come at a field, and not again while
     they stay. */

  // Where it is told. It is on the page from the start, since a status that is new says
  // nothing, and outside what the page is of, so that the words stand there once.
  var hintStatus = null;
  if ($('[data-not-theirs]')) {
    hintStatus = document.createElement('p');
    hintStatus.classList.add('unseen');
    hintStatus.setAttribute('role', 'status');
    document.body.appendChild(hintStatus);
  }

  // judgeAddresses shows and takes away the words of a form's rows, as they now stand.
  function judgeAddresses(form) {
    var notes = form ? $$('[data-not-theirs]', form) : [];
    if (!notes.length) return;
    var named = $$('.line-name input', form).some(function (box) {
      return withoutBlankEnds(box.value).toLowerCase() === notes[0].getAttribute('data-not-theirs');
    });
    var come = null;
    var first = true; // of the kind Email, which is whoever wrote where no row has the name
    notes.forEach(function (note) {
      var kind = $('select', note.parentNode);
      var another = kind.value === 'email' && !first;
      if (kind.value === 'email') first = false;
      var was = note.hidden;
      note.hidden = named || !another;
      if (was && !note.hidden) come = note;
      if (note.hidden) kind.removeAttribute('aria-describedby');
      else kind.setAttribute('aria-describedby', note.id);
    });
    if (come) hintStatus.textContent = come.textContent;
    else if (notes.every(function (note) { return note.hidden; })) hintStatus.textContent = '';
  }

  document.addEventListener('input', function (e) { judgeAddresses(closest(e.target, 'form')); });
