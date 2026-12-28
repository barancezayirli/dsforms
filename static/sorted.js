// A list that is put in order by its handles, and what was typed and not saved.
// One of the files of the script; base.html loads them in their order, and
// their functions call each other.
'use strict';

  /* — a list that is put in order ——————————————————————————————————————
     The rows of [data-sorted-rows] are moved by their handle. Their order on the
     page is the order in which the form sends them, so nothing else is told. The
     buttons of a row do the same without this. */
  var moving = null; // the row in the hand

  document.addEventListener('pointerdown', function (e) {
    var handle = closest(e.target, '[data-sorted-handle]');
    if (!handle || e.button !== 0) return;
    e.preventDefault(); // no text is picked up on the way
    moving = handle.parentNode;
    moving.classList.add('line-moving');
  });

  document.addEventListener('pointermove', function (e) {
    if (!moving) return;
    var list = moving.parentNode;
    var before = null; // the first of the others whose middle is under the pointer
    Array.prototype.some.call(list.children, function (row) {
      if (row === moving) return false;
      var box = row.getBoundingClientRect();
      if (e.clientY >= box.top + box.height / 2) return false;
      before = row;
      return true;
    });
    if (before !== moving.nextElementSibling) {
      list.insertBefore(moving, before);
      changedAgain();
      var form = closest(list, '[data-unsaved]');
      if (form) form.setAttribute('data-unsaved', 'changed');
    }
  });

  function putDown() {
    if (moving) moving.classList.remove('line-moving');
    moving = null;
  }
  document.addEventListener('pointerup', putDown);
  document.addEventListener('pointercancel', putDown);

  /* — what was typed and not saved ——————————————————————————————————————
     The browser asks before it is lost. A form marked data-unsaved says "changed"
     when the server already shows what is not saved; else each field is compared
     with what it came with. Sending that form, or one that was asked about, asks
     nothing, until something is changed again: a send can be stopped. */
  var sending = false;
  function changedAgain() { sending = false; }
  document.addEventListener('input', changedAgain);
  document.addEventListener('change', changedAgain);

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
    if (sending) return;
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
