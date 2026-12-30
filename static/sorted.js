// A list that is put in order by its handles, and what was typed and not saved.
// One of the files of the script; base.html loads them in their order, and
// their functions call each other.
'use strict';

  /* — a list that is put in order ——————————————————————————————————————
     The rows of [data-sorted-rows] are moved by their handle. Their order on the
     page is the order in which the form sends them, so nothing else is told. The
     buttons of a row do the same without this. In a list marked data-sorted-saves
     a drop is sent at once, by the form of the row that has [data-sorted-place];
     a row marked data-sorted-fixed stays where it is. */
  var moving = null; // the row in the hand
  var from = 0; // where it was taken

  function rows(list) {
    return Array.prototype.filter.call(list.children, function (row) { return !row.hasAttribute('data-sorted-fixed'); });
  }

  document.addEventListener('pointerdown', function (e) {
    var handle = closest(e.target, '[data-sorted-handle]');
    if (!handle || e.button !== 0) return;
    e.preventDefault(); // no text is picked up on the way
    moving = handle.parentNode;
    from = rows(moving.parentNode).indexOf(moving);
    moving.classList.add('line-moving');
  });

  document.addEventListener('pointermove', function (e) {
    if (!moving) return;
    var list = moving.parentNode;
    var before = null; // the first of the others whose middle is under the pointer
    rows(list).some(function (row) {
      if (row === moving) return false;
      var box = row.getBoundingClientRect();
      if (e.clientY >= box.top + box.height / 2) return false;
      before = row;
      return true;
    });
    if (before !== moving.nextElementSibling) {
      list.insertBefore(moving, before);
      var form = closest(list, '[data-unsaved]');
      if (form) form.setAttribute('data-unsaved', 'changed');
    }
  });

  function putDown() {
    var row = moving;
    moving = null;
    if (!row) return;
    row.classList.remove('line-moving');
    judgeAddresses(closest(row, 'form')); // another row can be the first of its kind now
    var list = row.parentNode;
    var to = rows(list).indexOf(row);
    if (!list.hasAttribute('data-sorted-saves') || to === from) return;
    var place = $('[data-sorted-place]', row);
    place.value = to + 1;
    place.form.requestSubmit();
  }
  document.addEventListener('pointerup', putDown);
  // A drag that the browser took away sends nothing.
  document.addEventListener('pointercancel', function () {
    if (moving) {
      moving.classList.remove('line-moving');
      judgeAddresses(closest(moving, 'form'));
    }
    moving = null;
  });

  /* — what was typed and not saved ——————————————————————————————————————
     The browser asks before it is lost. A form marked data-unsaved says "changed"
     when the server already shows what is not saved; else each field is compared
     with what it came with. Sending that form, or one that was asked about, asks
     nothing: once, since a send can be stopped and what was typed is still there. */
  var sending = false;

  function typedIn(field) {
    if (field.tagName === 'BUTTON') return false;
    if (field.type === 'checkbox' || field.type === 'radio') return field.checked !== field.defaultChecked;
    if (field.options) {
      var picked = Array.prototype.some.call(field.options, function (o) { return o.defaultSelected; });
      return Array.prototype.some.call(field.options, function (o, i) {
        return o.selected !== (picked ? o.defaultSelected : i === 0);
      });
    }
    return field.value !== field.defaultValue;
  }

  window.addEventListener('beforeunload', function (e) {
    if (sending) { sending = false; return; }
    var changed = $$('form[data-unsaved]').some(function (form) {
      return form.getAttribute('data-unsaved') === 'changed' || Array.prototype.some.call(form.elements, typedIn);
    });
    if (!changed) return;
    e.preventDefault();
    e.returnValue = '';
  });

  // On the window, so that whatever stops a send has had its say.
  window.addEventListener('submit', function (e) {
    if (!e.defaultPrevented && e.target.matches('[data-unsaved], [data-confirm]')) sending = true;
  });
  window.addEventListener('pageshow', function () { sending = false; });
