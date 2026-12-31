// The listeners, the drop zone, and what is done once the page is there.
// One of the files of the script; base.html loads them in their order, and
// their functions call each other.
'use strict';

  // opensElsewhere says of a click that the browser has its own thing to do with it: a new tab,
  // a download.
  function opensElsewhere(e) {
    return e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0;
  }

  // What only the script can do is shown, and what only a page without it
  // needs is put away.
  function forScript() {
    $$('[data-js]').forEach(function (el) { el.hidden = false; });
    $$('[data-no-js]').forEach(function (el) { el.hidden = true; });
  }

  // A tag that the keyboard reaches is brought into its line whole, with its ring: the browser
  // leaves one that is partly in sight where it is. A click is left alone, as it would move from
  // under the pointer.
  document.addEventListener('focusin', function (e) {
    var el = e.target;
    if (el.matches('.tabs-counted a:focus-visible')) el.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  });

  document.addEventListener('submit', function (e) {
    var form = e.target;
    if (!e.defaultPrevented && form.hasAttribute('data-stays-in-panel') && closest(form, '#drawer-root') &&
        sendFromPanel(form, e.submitter)) e.preventDefault();
  });

  /* — wiring ————————————————————————————————————————————————————————————— */
  document.addEventListener('click', function (e) {
    var el;

    if (closest(e.target, '[data-menu-toggle]')) { e.preventDefault(); toggleMenu(); return; }
    // Closed by the script, unless the address opened it (#menu), which only
    // following the link can undo.
    if (closest(e.target, '[data-menu-close]') && menuOpen()) { e.preventDefault(); setMenu(false); return; }

    if ((el = closest(e.target, '[data-copy], [data-copy-text], [data-copy-file]'))) { e.preventDefault(); copyFrom(el); return; }

    if ((el = closest(e.target, '[data-drawer]'))) {
      // Let modified clicks (new tab, download) behave normally.
      if (opensElsewhere(e)) return;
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
      if (!$('#drawer-root .drawer, #drawer-root .question')) return;
      e.preventDefault(); closeDrawer(false); return;
    }

    if ((el = closest(e.target, '[data-held-link]'))) {
      if (opensElsewhere(e)) return;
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

  // The menu of organizations lies over what is below it, so it closes when something
  // else is pressed or gets the focus.
  function closeSwitchBeside(e) {
    var open = $('details[data-switch][open]');
    if (open && !open.contains(e.target)) open.open = false;
  }
  document.addEventListener('click', closeSwitchBeside);
  document.addEventListener('focusin', closeSwitchBeside);

  // The button that saves a choice is there once another one is picked. Sending on
  // the choice itself would act on every step of the arrow keys.
  function offerSave(select) {
    var button = $('button', select.form);
    if (!button) return;
    var same = !Array.prototype.some.call(select.options, function (o) { return o.selected !== o.defaultSelected; });
    button.hidden = same;
  }
  $$('[data-shows-save]').forEach(offerSave);
  document.addEventListener('change', function (e) {
    if (e.target.matches && e.target.matches('[data-shows-save]')) offerSave(e.target);
  });
  // "Back" can show a choice that was never saved, and the button belongs to it.
  window.addEventListener('pageshow', function () { $$('[data-shows-save]').forEach(offerSave); });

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
      // The menu of organizations, before the whole menu: it stands in it.
      var switcher = $('details[data-switch][open]');
      if (switcher) { switcher.open = false; $('summary', switcher).focus(); return; }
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
    else {
      closeDrawer(true);
      history.scrollRestoration = 'auto';
    }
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
     Backups restore. The file field is in the zone, so a click and the keyboard
     need no script. The script takes drops, shows what was chosen, and
     shuts the button until there is something to send. */
  $$('[data-dropzone]').forEach(function (zone) {
    var input = $('input[type=file]', zone);
    if (!input) return;
    var label = $('[data-dropzone-name]', zone);
    var size = $('[data-dropzone-size]', zone);
    var was = [label && label.textContent, size && size.textContent];
    var toPress = zone.getAttribute('data-dropzone-submit');
    var submit = toPress ? $(toPress) : null;
    // A file over the zone's limit is said before anything is sent, in the words of the page.
    var most = Number(zone.getAttribute('data-dropzone-max'));
    var error = $('[data-dropzone-error]', zone.parentNode);

    var described = input.getAttribute('aria-describedby');
    var invalid = input.getAttribute('aria-invalid');
    function mark(name, value) { if (value) input.setAttribute(name, value); else input.removeAttribute(name); }
    function chosen() {
      var file = input.files[0];
      // A zone that was put away, as something is kept, comes back once a file is chosen.
      if (file) zone.hidden = false;
      var over = '';
      if (error) {
        // Where the choice has put the file away, as for a link, none is sent with it.
        input.disabled = !zone.parentNode.getClientRects().length;
        // Rounded up, so that it never says that the limit itself is too much.
        over = file && file.size > most && zone.getClientRects().length
          ? zone.getAttribute('data-dropzone-over').replace('{size}', Math.ceil(file.size * 10 / 1048576) / 10).replace('{name}', function () { return file.name; })
          : '';
        mark('aria-invalid', over ? 'true' : invalid);
        mark('aria-describedby', over ? error.id : described);
        error.classList.toggle('field-error', !!over);
        error.hidden = !over;
        $('span', error).textContent = over;
      }
      // One that is refused is named there, and the zone stays as it was.
      if (label) label.textContent = file && !over ? file.name : was[0];
      if (size) size.textContent = file && !over ? Math.ceil(file.size / 1024) + ' KB' : was[1];
      if (!submit) return;
      submit.disabled = !file;
      // With a file there it is the thing to do here, and says what it does.
      submit.classList.toggle('btn-primary', !!file);
      submit.classList.toggle('btn-danger', !file);
      var verb = $('[data-dropzone-verb]', submit);
      if (verb) verb.textContent = file ? verb.getAttribute('data-dropzone-verb') : idle;
    }
    var idle = ($('[data-dropzone-verb]', submit || zone) || {}).textContent;
    zone.classList.add('dropzone-live');
    chosen();
    input.addEventListener('change', chosen);
    // After Back the browser has the choice as it was left, only once the page shows.
    window.addEventListener('pageshow', chosen);
    // What else is chosen on the form can put the zone away, and bring it back.
    // Held back here, with the reason already at the zone: the browser's own refusal would
    // move to the field and open a bubble over it.
    if (error) {
      input.form.addEventListener('change', chosen);
      input.form.addEventListener('submit', function (e) {
        if (!error.hidden && !input.disabled) e.preventDefault();
      });
      // The file goes last, so that the words are there also where it breaks off.
      input.form.addEventListener('formdata', function (e) {
        var files = e.formData.getAll(input.name);
        e.formData.delete(input.name);
        files.forEach(function (file) { e.formData.append(input.name, file, file.name); });
      });
    }
    ['dragenter', 'dragover'].forEach(function (t) {
      zone.addEventListener(t, function (e) { e.preventDefault(); zone.classList.add('over'); });
    });
    ['dragleave', 'drop'].forEach(function (t) {
      zone.addEventListener(t, function (e) { e.preventDefault(); zone.classList.remove('over'); });
    });
    zone.addEventListener('drop', function (e) {
      if (!e.dataTransfer.files.length) return;
      input.files = e.dataTransfer.files;
      chosen();
    });
  });

  // A file let go of beside a drop zone would be opened by the browser, in place
  // of the page.
  if ($('[data-dropzone]')) {
    ['dragover', 'drop'].forEach(function (type) {
      document.addEventListener(type, function (e) {
        if (e.dataTransfer && Array.prototype.indexOf.call(e.dataTransfer.types, 'Files') >= 0) e.preventDefault();
      });
    });
  }

  // A token that was just made is dropped when its page is left. A page that the
  // browser kept for "Back" is then loaded anew, and says that it is over.
  window.addEventListener('pagehide', function () {
    var box = $('#new-token');
    if (box) box.textContent = '';
  });
  window.addEventListener('pageshow', function (e) {
    if (e.persisted && $('#new-token')) window.location.reload();
  });

  // A page that waits for something says after how many seconds to look again.
  // The server is asked for the page, and it is loaded anew only where what it
  // says has changed: else whoever is at it keeps their place. An open question
  // and what is typed are waited out. Without the script whoever waits loads it
  // anew.
  var again = $('[data-again]');
  if (again) {
    // What is said once, after something was pressed, is no change when it is gone.
    var says = function (page) {
      var main = page.querySelector('main');
      if (!main) return '';
      main = main.cloneNode(true);
      $$('[data-once]', main).forEach(function (el) { el.parentNode.removeChild(el); });
      return main.textContent.replace(/\s+/g, ' ').trim();
    };
    var busy = function () {
      return !!$('dialog[open]') || $$('main input, main textarea').some(function (el) {
        return el.value !== el.defaultValue || el.checked !== el.defaultChecked;
      });
    };
    var said = says(document);
    var lookAgain = function () {
      window.setTimeout(function () {
        // The header says that this only looks: what is said once is left for the
        // page that is loaded anew.
        fetch(location.href, { credentials: 'same-origin', cache: 'no-store', headers: { 'X-Formward-Look': '1' } })
          // A refusal, as where the organization is gone or the person was taken
          // out, is what is so now: the page is loaded anew, and says it. Only
          // where there is no answer, or the server is in trouble, it asks again.
          .then(function (r) {
            if (r.status >= 400 && r.status < 500) return false;
            return r.ok ? r.text() : null;
          })
          .then(function (html) {
            if (html === false || html && !busy() && says(new DOMParser().parseFromString(html, 'text/html')) !== said) window.location.reload();
            else lookAgain();
          })
          .catch(lookAgain);
      }, again.getAttribute('data-again') * 1000);
    };
    lookAgain();
  }

  // The reason at the first field that is wrong is brought into sight, only as far as needed.
  // The browser has moved to the field by then, and may leave what stands below it outside.
  function showWrong(root) {
    var field = $$('[aria-invalid="true"]', root).filter(function (el) { return el.getClientRects().length; })[0];
    if (!field) return;
    var reason = (field.getAttribute('aria-describedby') || '').split(/\s+/)
      .map(function (id) { return document.getElementById(id); })
      .filter(function (el) { return el && el.getClientRects().length && el.textContent.trim(); })[0];
    // The field first: a reason that stands above it would else leave it outside at the bottom.
    if (reason) [field, reason].forEach(function (el) { el.scrollIntoView({ block: 'nearest', behavior: 'instant' }); });
  }
  // After the page's own autofocus, which is done before the first frame that follows. Whoever
  // has moved on by themselves by then, as on a slow connection, stays where they are.
  var movedOn = false;
  ['wheel', 'touchmove', 'keydown', 'pointerdown'].forEach(function (what) {
    window.addEventListener(what, function () { movedOn = true; }, { once: true, passive: true });
  });
  window.addEventListener('load', function () {
    window.requestAnimationFrame(function () { if (!movedOn) showWrong(document); });
  });

  forScript();

  // Initial pass so a server-rendered page with pre-checked rows is consistent.
  $$('[data-bulk]').forEach(refreshBulk);
  showChosen();
  adoptHeld();
  markRows();
  $$(OVER).forEach(showOver);
