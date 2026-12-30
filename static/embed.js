/* The line that puts a Formward form on a page of any website:
     <script src="https://…/embed.js" data-form="ID" async></script>
   A frame appears where the line stands. The frame may say two things, how high it is and where
   to go next; nothing else is heard, from nobody else, and nothing is told to it.

   The preview in the settings has its frame in the page already, right after a line that says
   data-preview. That frame is only made as high as it says: it takes its page nowhere. */
(function () {
  'use strict';
  var line = document.currentScript;
  if (!line) return;
  function warn(why) { console.warn('Formward: ' + why); }
  var home = new URL(line.src).origin;
  // hear listens to the frame that found gives at that moment, and to nobody else.
  function hear(found, leads) {
    window.addEventListener('message', function (event) {
      var frame = found();
      if (!frame || event.origin !== home || event.source !== frame.contentWindow) return;
      var said = event.data;
      if (!said || typeof said !== 'object') return;
      if (said.formward === 'height' && typeof said.height === 'number' && said.height >= 1 && said.height <= 20000) {
        frame.style.setProperty('height', Math.ceil(said.height) + 'px', 'important');
      } else if (leads && said.formward === 'next' && typeof said.to === 'string' && /^https?:\/\//i.test(said.to)) {
        window.location.assign(said.to);
      }
    });
  }
  // The line stands before its frame, so that nothing the frame says is missed.
  if (line.hasAttribute('data-preview')) return hear(function () { return line.nextElementSibling; }, false);
  if (document.head && document.head.contains(line)) {
    return warn('the line stands in the head of the page. Paste it in the body, where the form should be.');
  }
  var id = (line.getAttribute('data-form') || '').trim();
  if (!id || id === '.' || id === '..') return warn('the line has no data-form, which is the id of your form.');

  // Run again, as a site does that changes its pages by itself: never two for one line.
  var old = line.nextElementSibling;
  if (old && old.tagName === 'IFRAME' && old.getAttribute('data-formward') === id) old.remove();

  var frame = document.createElement('iframe');
  frame.setAttribute('data-formward', id);
  frame.title = 'Form';
  frame.src = line.src.replace(/\/embed\.js.*$/, '') + '/f/' + encodeURIComponent(id) + '/form';
  // Set one by one and as important: the site's own style sheet does not reach it, and a policy
  // without inline styles allows it.
  function set(name, value) { frame.style.setProperty(name, value, 'important'); }
  var looks = {
    display: 'block', position: 'static', float: 'none', width: '100%', 'min-width': '100%', 'max-width': '100%',
    height: '480px', 'min-height': '0', 'max-height': 'none', margin: '0', padding: '0', border: '0',
    opacity: '1', visibility: 'visible', transform: 'none', filter: 'none', 'color-scheme': 'normal',
  };
  Object.keys(looks).forEach(function (name) { set(name, looks[name]); });

  hear(function () { return frame; }, true);
  // A site that forbids the frame shows nothing, and no hole where it would stand.
  document.addEventListener('securitypolicyviolation', function (event) {
    var directive = event.effectiveDirective || event.violatedDirective || '';
    if (/^(frame|child)-src/.test(directive) && event.blockedURI.indexOf(home) === 0) frame.remove();
  });

  line.parentNode.insertBefore(frame, line.nextSibling);
})();
