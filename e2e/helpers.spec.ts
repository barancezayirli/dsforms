import { contrast, tooPale } from './support/drawn.ts';
import { aLetter, brokenWords, cutInside, expectAccessible, expectFitForAFinger, expectNoSidewaysScroll, pushedSideways } from './support/expect.ts';
import { byKeyboard, notInOrderOfThePage } from './support/keyboard.ts';
import { noApp } from './support/harness.ts';
import { ofBilling, ofPaying, ofThePlan } from './support/hosted.ts';
import { addressesIn, ofTheServiceAlone, ofWhoeverRunsIt, quotedOn, speaksOf, wordsOf, wordsOfTheService } from './support/program.ts';
import { notSaid, unknownFields } from './support/said.ts';
import { seed } from './support/seed.ts';
import { notComeTo, notSeen } from './support/seen.ts';
import { signIn } from './support/signin.ts';
import { expect, inOwnApp, test } from './support/test.ts';

// What the other specs lean on (T2, Produces). They are switched on for every page in T16.

test.describe('signIn', () => {
  test('T2-AC1: signs in, and pages that need it open', async ({ page }) => {
    await signIn(page);
    await page.goto('/admin/account');
    expect(new URL(page.url()).pathname).toBe('/admin/account');
  });

  test('T2-AC1: signs in as the person it is given', async ({ page, seeded }) => {
    await signIn(page, seeded.user);
    await page.goto('/admin/account');
    expect(await page.content()).toContain(seeded.user.username);
  });

  test('T2-AC1: a refused sign-in is an error, never a test that goes on signed out', async ({ page }) => {
    await expect(signIn(page, { username: 'nobody-here', password: 'wrong' })).rejects.toThrow(/nobody-here/);
  });
});

test.describe('seed', () => {
  test.use(inOwnApp);
  test('T2-AC1: seed can be called again, and makes a second set beside the first', async ({ page, ownApp }) => {
    const one = await seed(ownApp);
    const two = await seed(ownApp);
    expect(two.form.id).not.toBe(one.form.id);
    await signIn(page);
    await page.goto('/admin/forms');
    const html = await page.content();
    for (const form of [one.form, one.emptyForm, two.form, two.emptyForm]) expect(html).toContain(form.id);
  });
});

test.describe('expectNoSidewaysScroll', () => {
  const wide = (width: number) =>
    `<!doctype html><title>t</title><body style="margin:0"><div id="banner" style="width:${width}px;height:10px"></div>`;
  test.use({ baseURL: noApp, viewport: { width: 390, height: 800 } });

  test('T2-AC1: a page exactly as wide as the window passes', async ({ page }) => {
    await page.setContent(wide(390));
    await expectNoSidewaysScroll(page);
  });

  test('T2-AC1: one pixel wider fails, and says how wide and what sticks out', async ({ page }) => {
    await page.setContent(wide(391));
    await expect(expectNoSidewaysScroll(page)).rejects.toThrow(/391[^]*390|390[^]*391/);
    await expect(expectNoSidewaysScroll(page)).rejects.toThrow(/banner/);
  });

  test('T2-AC1: a wide table that scrolls inside its own box passes', async ({ page }) => {
    await page.setContent(
      '<!doctype html><title>t</title><body style="margin:0"><div style="overflow-x:auto"><div style="width:900px">x</div></div>',
    );
    await expectNoSidewaysScroll(page);
  });
});

test.describe('expectAccessible', () => {
  const doc = (body: string) =>
    `<!doctype html><html lang="en"><head><title>t</title></head><body style="background:#fff;color:#111"><main><h1>Forms</h1>${body}</main></body></html>`;
  test.use({ baseURL: noApp });

  test('T2-AC1: a page with nothing wrong passes', async ({ page }) => {
    await page.setContent(doc('<label>Name <input></label>'));
    await expectAccessible(page);
  });

  for (const [what, body, rule] of [
    ['a field with no label', '<input id="lonely">', /label[^]*lonely|lonely[^]*label/],
    ['words too pale to read', '<p id="pale" style="color:#ddd">Hello</p>', /color-contrast[^]*pale|pale[^]*color-contrast/],
  ] as const) {
    test(`T2-AC1: ${what} fails, and names the rule and the element`, async ({ page }) => {
      await page.setContent(doc(body));
      await expect(expectAccessible(page)).rejects.toThrow(rule);
    });
  }
});

test.describe('tooPale', () => {
  const doc = (body: string) =>
    `<!doctype html><html lang="en"><head><title>t</title></head><body style="margin:20px;background:#fff;color:#111;font:16px sans-serif"><main>${body}</main></body></html>`;
  test.use({ baseURL: noApp });

  test('GRD-AC33: the contrast of two colours is counted as WCAG does it', () => {
    expect(contrast([0, 0, 0], [255, 255, 255])).toBeCloseTo(21, 5);
    // #767676 is known as the palest grey that can be read on white, and #949494 as the palest for a border.
    expect(contrast([118, 118, 118], [255, 255, 255])).toBeCloseTo(4.54, 2);
    expect(contrast([255, 255, 255], [148, 148, 148])).toBeCloseTo(3.03, 2);
  });

  const field = (edge: string, hint = '#111') => `<style>input { appearance: none; border: 1px solid ${edge}; background: #fff; padding: 9px 12px; width: 200px } ::placeholder { color: ${hint}; opacity: 1 }</style><input aria-label="Mail" placeholder="you@example.com">`;
  const icon = (colour: string) => `<button aria-label="Close" style="border:0;background:#fff;padding:12px;color:${colour}"><svg class="i" width="20" height="20"><path d="M2 2 18 18" stroke="currentColor"/></svg></button>`;
  const over = (colour: string) => `<p style="background:linear-gradient(90deg, #fff, #ccc);color:${colour}">Over a picture</p>`;
  const large = (colour: string) => `<h1 style="font-size:40px;color:${colour}">Forms</h1>`;
  // Each with the palest that is enough, or near it, and one that is not: by hand, on white.
  for (const [what, make, enough, pale, says] of [
    ['large words', large, '#767676', '#949494', /contrast of 3\.03/],
    ['words over a gradient', over, '#555', '#767676', /text of <p>/],
    ['the edge of a field', field, '#949494', '#bbb', /the edge of <input>/],
    ['the hint in a field', (c: string) => field('#111', c), '#767676', '#949494', /the hint of <input>/],
    ['an icon without a word', icon, '#949494', '#bbb', /the icon of <button>/],
  ] as const) {
    test(`GRD-AC33: ${what}: enough passes, and too pale fails and names it`, async ({ page }) => {
      await page.setContent(doc(make(enough)));
      expect(await tooPale(page)).toEqual([]);
      await page.setContent(doc(make(pale)));
      const wrong = await tooPale(page);
      expect(wrong).toHaveLength(1);
      expect(wrong[0]).toMatch(says);
    });
  }

  test('GRD-AC33: a ring that is too pale fails, and one that can be seen passes', async ({ page }) => {
    for (const [colour, wrong] of [['#767676', 0], ['#ddd', 1]] as const) {
      await page.setContent(doc(`<style>button:focus { outline: 2px solid ${colour}; outline-offset: 2px }</style><button>Save</button>`));
      await page.locator('button').focus();
      expect(await tooPale(page), colour).toHaveLength(wrong);
    }
  });

  // An icon in a field with a ring, 12 px above it: moved by that much, the ring is where the icon was.
  const search = (colour: string) => `<label style="display:flex;align-items:center;width:200px;height:38px;padding:0 14px;box-sizing:border-box;background:#fff;box-shadow:0 0 0 2px #798e99;color:${colour}"><svg class="i" width="16" height="16"><path d="M2 2 14 14" stroke="currentColor"/></svg></label><div style="height:3000px"></div>`;
  // Each moves once, at the worst moment: before the places are read, and between that and the picture.
  const moves = {
    'scrolls after it was brought to its top': `(function (to, once) {
      document.documentElement.scrollTo = (o) => { to(o); if (once) { once = false; setTimeout(() => to({ top: 12, behavior: 'instant' })); } };
    })(document.documentElement.scrollTo.bind(document.documentElement), true);`,
    'moves while it is looked at': `(function look() { document.adoptedStyleSheets.length ? (document.body.style.marginTop = '32px') : requestAnimationFrame(look); })();`,
  };
  for (const [what, script] of Object.entries(moves)) {
    test(`GRD-AC33: a page that ${what} is measured where it stands then`, async ({ page }) => {
      for (const [colour, wrong] of [['#5a707c', []], ['#bbb', [expect.stringMatching(/^the icon of <label>/)]]] as const) {
        await page.setContent(doc(`${search(colour)}<script>${script}</script>`));
        expect(await tooPale(page), colour).toEqual(wrong);
      }
    });
  }

  test('GRD-AC33: a page that never stands still is not said to be right', async ({ page }) => {
    await page.setContent(doc(`${search('#5a707c')}<script>let n = 0; setInterval(() => { document.body.style.marginTop = 20 + n++ + 'px'; }, 5)</script>`));
    await expect(tooPale(page)).rejects.toThrow('does not stand still');
  });

  test('GRD-AC33: what can not be used may be pale', async ({ page }) => {
    await page.setContent(doc('<button disabled style="color:#ccc;background:#fff">Save</button>'));
    expect(await tooPale(page)).toEqual([]);
  });
});

test.describe('brokenWords', () => {
  const row = (name: string, style = '') =>
    `<!doctype html><title>t</title><style>* { overflow-wrap: anywhere } td { width: 300px; display: flex; gap: 8px; font: 14px sans-serif } ${style}</style><main><table><tr><td><span>${name}</span><span class="when">just now</span></td></tr></table></main>`;
  test.use({ baseURL: noApp, viewport: { width: 390, height: 800 } });
  for (const [what, page, words] of [
    ['a short word beside a short name', row('Contact'), []],
    ['a short word that a long name has pressed to nothing', row('w'.repeat(200)), ['just', 'now']],
    ['the same where it keeps its width, and the name, which has to break', row('w'.repeat(200), '.when { white-space: nowrap }'), []],
    ['an address that breaks after its "@"', row(`${'a'.repeat(25)}@${'b'.repeat(20)}.example`, '.when { display: none } .part { display: inline-block }').replace(/a+@/, '<span class="part">$&</span>'), []],
    ['an address that breaks within the part that has room', row(`ada@${'b'.repeat(30)}.example`, '.when { display: none }'), [`${'b'.repeat(30)}.example`]],
    ['an address in a cell that the next one has pressed', row('ada@example.org', 'table { width: 380px; table-layout: fixed } td { display: table-cell; width: auto } td:first-child { width: 40px } .when { display: none }').replace('</tr>', '<td></td></tr>'), ['ada@example.org']],
    ['an address in a narrow box of a cell with room', row('ada@example.org', 'span { max-width: 60px } .when { display: none }'), ['ada@example.org']],
    ['a line that ends after a hyphen', row(`${'a'.repeat(25)}-${'b'.repeat(25)}`, '.when { display: none }'), []],
  ] as const) {
    test(`GRD-AC32: ${what}: ${words.length ? 'named' : 'nothing is wrong'}`, async ({ page: at }) => {
      await at.setContent(page);
      const found = await brokenWords(at.locator('main'));
      expect(found.map((f) => /"(.*?)"/.exec(f)![1])).toEqual(words);
    });
  }
  test('GRD-AC27: a name that breaks at its hyphen though it has room is named where names are looked at', async ({ page: at }) => {
    await at.setContent(row('Anna-Maria', 'span { max-width: 60px } .when { display: none }'));
    expect(await brokenWords(at.locator('main'))).toEqual([]);
    expect((await brokenWords(at.locator('main'), { whole: true })).map((f) => /"(.*?)"/.exec(f)![1])).toEqual(['Anna-Maria']);
  });
});

test('GRD-AC31: the tags over an inbox alone may be scrolled sideways, and may not be cut', async ({ page }) => {
  const line = (label: string, overflow: string) =>
    `<!doctype html><html lang="en"><title>t</title><main><nav aria-label="${label}" style="width:200px;height:48px;overflow-x:${overflow}"><a href="/" style="display:block;width:600px">All</a></nav></main></html>`;
  for (const [label, overflow, wrong] of [['Filter by tag', 'auto', 0], ['Filter by tag', 'hidden', 1], ['Sections', 'auto', 1]] as const) {
    await page.setContent(line(label, overflow));
    expect(await pushedSideways(page.locator('main')), `"${label}", ${overflow}`).toHaveLength(wrong);
  }
});

test.describe('expectFitForAFinger', () => {
  const doc = (body: string) => `<!doctype html><title>t</title><style>body { margin: 20px; font: 16px/20px sans-serif } button { border: 0; padding: 0 } a { display: block; width: 120px } p { margin: 0 }</style><main>${body}</main>`;
  test.use({ baseURL: noApp, viewport: { width: 390, height: 800 } });
  for (const [what, body, wrong] of [
    ['a round button of 44 px', '<button style="width:44px;height:44px;border-radius:50%">x</button>', null],
    ['one of 40 px', '<button style="width:40px;height:44px">Narrow</button>', /Narrow.*40 by 44/],
    ['a name with room around it', '<a href="#a" style="padding:12px 0">Name</a>', null],
    ['the same with a line over a part of that room', '<a href="#a" style="padding:12px 0">Name</a><p style="position:relative;margin-top:-12px">name@example.com</p>', /Name.*120 by 44, and in its middle a press hits 3\d/],
    ['the same where the line lets a press through', '<a href="#a" style="padding:12px 0">Name</a><p style="position:relative;margin-top:-12px;pointer-events:none">name@example.com</p>', null],
    ['one far down the page', '<p style="height:3000px"></p><button style="width:60px;height:44px">Far</button>', null],
  ] as const) {
    test(`GRD-AC32: ${what} ${wrong ? 'is too small, by what a press hits' : 'fits'}`, async ({ page }) => {
      await page.setContent(doc(body));
      const check = expectFitForAFinger(page.locator('main'), { atLeast: 1 });
      if (wrong) await expect(check).rejects.toThrow(wrong);
      else await check;
    });
  }
});

test.describe('byKeyboard', () => {
  const doc = (body: string, style = '') => `<!doctype html><title>t</title><style>body { margin: 0; font: 16px/20px sans-serif } :focus-visible { outline: 2px solid #06c; outline-offset: 2px } button { display: block; margin: 20px } .header { position: sticky; top: 0; height: 60px; background: #eee } ${style}</style><div><header class="header">Head</header><main>${body}</main></div>`;
  const many = Array.from({ length: 30 }, (_, i) => `<button>Number ${i}</button>`).join('');
  test.use({ baseURL: noApp, viewport: { width: 800, height: 400 } });
  for (const [what, page, wrong] of [
    ['room for the head and the ring', doc(many, 'html { scroll-padding-top: 64px }'), null],
    ['room for the head alone', doc(many, 'html { scroll-padding-top: 60px }'), /^Shift\+Tab: "Number \d+" is under the head, with its ring, by 4 px$/],
    ['no room for the head', doc(many), /^Shift\+Tab: "Number \d+" /],
    ['a ring beside the words around it', doc('<button>Save</button><p>Saved today</p>'), null],
    ['a ring through the words beside it', doc('<button style="margin-bottom:-6px">Save</button><p style="margin:0 20px">Saved today</p>'), /^(Shift\+)?Tab: "Save" has a ring through "Saved today"$/],
    ['one that shows no ring', doc('<button style="outline:0">Save</button>'), /^(Shift\+)?Tab: "Save" has the focus, and that can not be seen$/],
    ['one that Tab passes by', doc('<div inert><button>Lost</button></div><button>Save</button>'), /^"Lost" is never reached$/],
  ] as const) {
    test(`GRD-R12: ${what}: ${wrong ? 'named' : 'nothing is wrong'}`, async ({ page: at }) => {
      await at.setContent(page);
      const found = await byKeyboard(at, 'main');
      if (!wrong) expect(found).toEqual([]);
      else expect(found.length).toBeGreaterThan(0);
      for (const one of found) expect(one).toMatch(wrong!);
    });
  }
});

test.describe('what every page of the service is held to', () => {
  test.use({ baseURL: noApp, viewport: { width: 800, height: 400 } });
  const doc = (body: string) => `<!doctype html><title>t</title><style>body { margin: 0; font: 16px/20px sans-serif } input, button { display: block; margin: 20px }</style><main>${body}</main>`;
  const [sign, error] = ['<svg width="10" height="10"></svg>', (id: string) => `<span class="field-error" ${id}><svg width="10" height="10"></svg>Too short.</span>`];
  const checks = { notSaid, unknownFields, notInOrderOfThePage, cutInside };
  const frame = (height: number, page: string) => `<iframe title="Preview" style="height:${height}px;border:0" srcdoc="<!doctype html><body style='margin:0'>${page}"></iframe>`;
  const [box, inFrame] = ['width:700px;font:16px/20px sans-serif;padding:0', '<div id=in style=height:200px></div>'];
  const cases: [keyof typeof checks, string, string, RegExp | null][] = [
    ['notSaid', 'an error that its field names', `<input name="a" aria-invalid="true" aria-describedby="e">${error('id="e"')}`, null],
    ['notSaid', 'an error of a group that names it', `<div role="group" aria-describedby="e"><input type="checkbox"></div>${error('id="e"')}`, null],
    ['notSaid', 'an error that no field names', `<input name="a" aria-invalid="true">${error('id="e"')}`, /"Too short\." is at no field that names it/],
    ['notSaid', 'an error that nothing can name', `<div role="group"><input type="checkbox"></div>${error('')}`, /is at no field that names it/],
    ['notSaid', 'a field that does not say that it is wrong', `<input name="a" aria-describedby="e">${error('id="e"')}`, /at "a", which does not say that it is wrong/],
    ['notSaid', 'a field that is wrong and does not say why', '<input name="a" aria-invalid="true">', /^"a" is wrong, and does not say why$/],
    ['notSaid', 'an error with its colour alone', '<input name="a" aria-invalid="true" aria-describedby="e"><span class="field-error" id="e">Too short.</span>', /has no sign beside its colour/],
    ['notSaid', 'a notice that is said', `<div class="notice" role="status">${sign}Sent again.</div>`, null],
    ['notSaid', 'a notice that is not said', `<div class="notice">${sign}Sent again.</div>`, /"Sent again\." is no status, but nothing/],
    ['notSaid', 'an error that is said as if it were none', `<div class="notice notice-error" role="status">${sign}Not sent.</div>`, /is no alert, but status/],
    ['notSaid', 'a notice in another that is told', `<div aria-live="polite"><div class="notice" role="status">${sign}Sent.</div></div>`, /so it is told twice/],
    ['notSaid', 'a notice that is there twice', `<div class="notice" role="status">${sign}Sent.</div>`.repeat(2), /is there twice/],
    ['notSaid', 'a notice with its colour alone', '<div class="notice" role="status">Sent.</div>', /has only its colour: no sign/],
    ['unknownFields', 'a sign-in that is known', '<form><label>Email<input type="email" autocomplete="username"></label><label>Password<input type="password" autocomplete="current-password"></label></form>', null],
    ['unknownFields', 'a password of no kind', '<label>Password<input type="password"></label>', /"Password" is of type password, with autocomplete ""/],
    ['unknownFields', 'a new password that is said to be the old one', '<label>New password<input type="password" autocomplete="current-password"></label>', /"New password"/],
    ['unknownFields', 'an email that is a line of text', '<label>Email<input autocomplete="email"></label>', /"Email" is of type text/],
    ['unknownFields', 'an email that a phone begins with a capital', '<label>Email<input type="email" autocomplete="email" autocapitalize="words"></label>', /begins with a capital/],
    ['notInOrderOfThePage', 'one under the other', '<button>One</button><button>Two</button>', null],
    ['notInOrderOfThePage', 'two columns, each to its end', '<div style="display:flex"><div><button>A</button><button>B</button></div><div><button>C</button><button>D</button></div></div>', null],
    ['notInOrderOfThePage', 'the second drawn over the first', '<div style="display:flex;flex-direction:column-reverse"><button>One</button><button>Two</button></div>', /from "One" up to "Two"/],
    ['notInOrderOfThePage', 'the second drawn before the first', '<div style="display:flex;flex-direction:row-reverse;justify-content:flex-end"><button>One</button><button>Two</button></div>', /from "One" (back )?to "Two"/],
    ['cutInside', 'a box that shows a letter, whatever is typed there', `<label>Text<textarea rows="5" style="${box}">${'one line\n'.repeat(40)}</textarea></label>`, null],
    ['cutInside', 'a box of three lines', `<label>Text<textarea rows="3" style="${box}"></textarea></label>`, /^the box "Text" is 2 lines too low for a letter, 100 px in 60$/],
    ['cutInside', 'a box that is as high as what is in it', `<label>Text<textarea rows="1" style="${box};field-sizing:content"></textarea></label>`, null],
    ['cutInside', 'a box that nobody sees', `<label hidden>Text<textarea rows="1" style="${box}"></textarea></label>`, null],
    ['cutInside', 'a frame as high as its page', frame(200, inFrame), null],
    ['cutInside', 'a frame that is lower than its page', frame(150, inFrame), /^the frame "Preview" is \d+ by 150, and its page \d+ by 200$/],
    ['cutInside', 'a frame that is narrower than its page', frame(200, '<div style=height:100px;width:900px></div>'), /^the frame "Preview" is \d+ by 200, and its page 900 by \d+$/],
    ['cutInside', 'a frame whose page becomes lower a moment later', frame(150, `${inFrame}<script>setTimeout(() => (document.getElementById('in').style.height = '100px'), 300)</script>`), null],
    ['notInOrderOfThePage', 'one that says itself when it comes', '<button>One</button><button tabindex="2">Two</button>', /Two/],
  ];
  for (const [check, what, body, wrong] of cases) {
    test(`ORG-AC33: ${check}: ${what}: ${wrong ? 'named' : 'nothing is wrong'}`, async ({ page }) => {
      await page.setContent(doc(body));
      const found = await checks[check](page.locator('main'));
      if (!wrong) expect(found).toEqual([]);
      else expect(found.join('\n')).toMatch(wrong);
    });
  }

  test('ORG-AC33: cutInside: what is typed in a box is there again, and nobody is told of a change', async ({ page }) => {
    await page.setContent(doc('<textarea name="a">Mine</textarea><textarea name="b"></textarea>'));
    await page.evaluate(() => document.addEventListener('input', () => (document.title = 'typed')));
    expect(await cutInside(page.locator('main'), `${aLetter}\n`.repeat(9))).toHaveLength(2);
    expect(await page.locator('textarea').evaluateAll((all) => all.map((box) => (box as HTMLTextAreaElement).value))).toEqual(['Mine', '']);
    await expect(page).toHaveTitle('t');
  });

  test('ORG-AC29: the words of the service and of whoever runs it are found, and what only looks like them is not', () => {
    for (const said of ['Your organization', 'a member', 'Not in your plan', 'Upgrade', 'Invited by Ada', 'The price', 'Paid with Stripe', 'a payment', '$12']) expect(speaksOf(ofTheServiceAlone, said), said).toHaveLength(1);
    for (const said of ['Remember me', 'As planned', 'An explanation', 'Priceless', 'A price list, a guide or a discount page']) expect(speaksOf(ofTheServiceAlone, said), said).toEqual([]);
    for (const said of ['on this instance', 'a self-hosted Formward', 'the data file', 'the server log', 'Set SPAM_THRESHOLD.', 'Check SMTP_HOST.']) expect(speaksOf(ofWhoeverRunsIt, said), said).not.toEqual([]);
    for (const said of ['spam_threshold', 'The default is 6.', 'Email sending is off just now.']) expect(speaksOf(ofWhoeverRunsIt, said), said).toEqual([]);
  });
});

test.describe('addressesIn', () => {
  const [paths, twoLines] = ['const (\n\tpathOne = "/one" // the first\n\tpathTwo   = "/two/"\n\thalf = "/half" + pathOne\n)\n', 'open.Get(\n\t"/one",\n\th.page)'];
  for (const [what, go, seen] of [
    ['written there', 'may(roles.Read).Get("/one", h.page)', ['/one']],
    ['on a line of its own', twoLines, ['/one']],
    ['a constant', 'open.Get(pathOne, h.page)', ['/one']],
    ['a constant of another package', 'open.Get(other.Path, h.page)', ['/other']],
    ['a constant with more behind it', 'open.Get(pathTwo+"{key}", h.page)', ['/two/{key}']],
    ['a constant behind another one', 'open.Get(pathOne + other.Path, h.page)', ['/one/other']],
    ['a text before a constant', 'open.Get("/a"+pathOne, h.page)', ['/a/one']],
    ['for every method', 'handler.Open(r, "why, (so)").Handle(pathOne, h)', ['/one']],
    ['one after another', '\tfor _, at := range []string{"/a", pathOne} {\n\t\topen.Get(at, h.page)\n\t\topen.Handle(at+"/b", h)\n\t}', ['/a', '/one', '/a/b', '/one/b']],
    ['made by a function', 'open.Get(under("/one", 2), h.page)', ['the unknown address under("/one", 2)']],
    ['a constant that is put together', 'open.Get(half, h.page)', ['the unknown address half']],
    ['a name that is no constant', 'open.Get("/a"+at, h.page)', ['the unknown address "/a"+at']],
    ['a value that is asked for', 'q.Get("one"), q.Get(pathOne), flash.Get(r, w, key)', []],
    ['only told of', '\t// open.Get("/one", h.page)', []],
    ['for another method', 'open.Post("/one", h.do)\nopen.Options("/one", h.do)', []],
  ] as const) {
    test(`T2-AC3: an address that is ${what}`, () => expect(addressesIn([{ of: 'here', t: `${paths}${go}\n` }, { of: 'other', t: 'const Path = "/other"\n' }], 'Get')).toEqual(seen));
  }
});

test.describe('quotedOn', () => {
  for (const [what, line, words] of [
    ['what is looked up by a word', 'box["Text"] = strings.TrimSuffix(freeOne, ".") + ": "', ['.', ': ']],
    ['a sentence that is put there', 'box["Text"] = "You have one already."', ['You have one already.']],
    ['a sentence that is looked up', 'said["You have one already."]', ['You have one already.']],
    ['a list of one word', 'all := []string{"Owner"}', ['Owner']],
    ['the layout of a date', 'says := "for " + missed.Format("January") + " it was charged."', ['for ', ' it was charged.']],
    ['the layout of a day', 'says := "on " + at.Format("Mon, Jan 2, 2006")', ['on ']],
    ['a sentence with a date in it', 'says := at.Format("Paid until January 2")', ['Paid until January 2']],
    ['a sentence that something else puts in form', 'says := letter.Format("Your plan has changed.")', ['Your plan has changed.']],
    ['a map that is written down', 'return map[string]string{"Owner": "Can do all."}', ['Owner', 'Can do all.']],
  ] as const) {
    test(`GRD-R11: ${what}: only the word of a lookup and the layout of a date are left out`, () => expect(quotedOn(line)).toEqual(words));
  }
});

test.describe('notSeen', () => {
  const page = { of: 'a page', words: ['Your plan', 'It has ended.'], seen: 'Your plan goes on.' };
  for (const [what, unseen, found] of [
    ['a word that was not seen, and is not on the list', {}, ['a page: "It has ended." was not seen']],
    ['one that is on the list', { 'It has ended.': 'why' }, []],
    ['one on the list that was seen', { 'It has ended.': 'why', 'Your plan': 'why' }, ['on the list of what is not seen: "Your plan" was seen']],
    ['one on the list that nobody has any more', { 'It has ended.': 'why', 'It is over.': 'why' }, ['on the list of what is not seen: "It is over." is said nowhere']],
    ['one on the list that was seen and that nobody has', { 'It has ended.': 'why', 'goes on': 'why' }, ['on the list of what is not seen: "goes on" is said nowhere']],
  ] as const) {
    test(`GRD-R11: ${what}: ${found.length ? 'named' : 'nothing is wrong'}`, () => expect(notSeen([page], unseen)).toEqual(found));
  }

  test('GRD-R11: what one page has and another was read on is not seen, and can be on the list', () => {
    const both = [page, { of: 'another page', words: ['It has ended.'], seen: 'It has ended.' }];
    expect(notSeen(both, {})).toEqual(['a page: "It has ended." was not seen']);
    expect(notSeen(both, { 'It has ended.': 'why' })).toEqual([]);
  });
});

test.describe('notComeTo', () => {
  // All that this part has, as a spec would have come to it.
  const asked = [...ofPaying.pages.map((path) => ({ method: 'GET', path })), ...ofPaying.posts.map((path) => ({ method: 'POST', path }))];
  const says = [...ofPaying.templates.flatMap(wordsOf), ...Object.values(ofPaying.partsOf).flatMap((part) => part.says), ...wordsOfTheService(ofPaying.sentences)];
  const all = { asked, seen: says.join(' ') };

  test('GRD-R11: a spec that came to all of its part has nothing left', () => expect(notComeTo(ofPaying, all)).toEqual([]));

  test('GRD-R11: a page that nobody opened, a form that nobody sent and a word that nobody read are named', () => {
    const [page, form] = [ofPaying.pages[0]!, ofPaying.posts[0]!];
    expect(notComeTo(ofPaying, { ...all, asked: asked.filter((one) => one.path !== page) })).toEqual([`${page}: nobody opened it`]);
    expect(notComeTo(ofPaying, { ...all, asked: asked.filter((one) => one.method !== 'POST') })).toEqual([`${form}: nobody sent a form there`]);
    expect(notComeTo(ofPaying, { ...all, seen: all.seen.replaceAll('See plans', '') })).toEqual(['templates/plan.html: "See plans" was not seen']);
  });

  test('GRD-R11: a field that can be wrong and never was is named', () => {
    const part = { ...ofPaying, partsOf: { 'plan.html': { says: ['See plans'], wrong: ['name'] } } };
    expect(notComeTo(part, all)).toEqual(['templates/plan.html: the field "name" was never wrong']);
    expect(notComeTo(part, { ...all, seen: `${all.seen} name-error` })).toEqual([]);
  });

  test('GRD-R11: what is read by its template counts for that one, and a sentence of the code wherever it was read', () => {
    const [chosen, paid] = ofPaying.templates as [string, string];
    const apart = { [chosen]: wordsOf(chosen).join(' '), [paid]: wordsOf(paid).join(' '), ...Object.fromEntries(Object.entries(ofPaying.partsOf).map(([file, { says }]) => [file, says.join(' ')])), other: wordsOfTheService(ofPaying.sentences).join(' ') };
    expect(notComeTo(ofPaying, { asked, seen: apart })).toEqual([]);
    const elsewhere = { ...apart, 'plan.html': '', other: all.seen };
    expect(notComeTo(ofPaying, { asked, seen: elsewhere })).toEqual(ofPaying.partsOf['plan.html']!.says.map((one) => `templates/plan.html: "${one}" was not seen`));
  });

  test('GRD-R11: what a part with a spec of its own says in a template of this one is left to that spec', () => {
    const [billing] = ofBilling.partsOf['plan.html']!.says;
    const besides = (parts: (typeof ofBilling)[]) => notComeTo(ofThePlan, { asked: [], seen: '', besides: parts }).filter((one) => one === `templates/plan.html: "${billing}" was not seen`);
    expect(besides([])).toHaveLength(1);
    expect(besides([ofBilling])).toEqual([]);
  });

  test('GRD-R11: a template in which the search finds no word is named', () => {
    expect(notComeTo({ ...ofPaying, templates: [...ofPaying.templates, 'icons.html'] }, all)).toEqual(['templates/icons.html: 0 words were found in it']);
    expect(notComeTo({ ...ofPaying, templates: [...ofPaying.templates, 'icons_hosted.html'] }, all)).toEqual([]);
  });
});
