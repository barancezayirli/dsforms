import type { Frame, Page } from '@playwright/test';
import { phone, wide } from './support/expect.ts';
import { showsName, type Row } from './support/made.ts';
import { drawn, drawnFields, fillIn, isMissing, kept, labelled, press, readyForm, setUp, stillTyped, thanked, typed, typedAs } from './support/ready.ts';
import { signIn } from './support/signin.ts';
import { openSite, type Site, type SitePage } from './support/site.ts';
import { expect, inOwnApp as itsOwn, test as base } from './support/test.ts';

// The ready-made form on somebody's website (T39 of phase 4): one line, a script that puts a frame there, and what may
// pass between the two. What is in the frame is in ready-form.spec.ts.

/** Opens a website, which is closed with the test. */
const test = base.extend<{ siteOf(pages: Record<string, SitePage>, policy?: string): Promise<Site> }>({
  siteOf: async ({}, use) => {
    const open: Site[] = [];
    await use(async (pages, policy) => {
      const site = await openSite(pages, policy);
      open.push(site);
      return site;
    });
    open.forEach((site) => site.close());
  },
});
test.use(itsOwn);

/** The line that is pasted. */
const line = (app: { url: string }, id: string) => `<script src="${app.url}/embed.js" data-form="${id}" async></script>`;
const frames = (page: Page) => page.locator('iframe');
const formIn = (page: Page, n = 0) => page.frameLocator('iframe').nth(n);

/** The frame with this form, once it is there and has said its height. */
async function frameOf(page: Page, id: string, n = 0): Promise<Frame> {
  const all = () => page.frames().filter((f) => f.url().endsWith(`/f/${id}/form`));
  await expect.poll(() => all().length, `frames of ${id}`).toBeGreaterThan(n);
  await press(formIn(page, n)).waitFor();
  return all()[n]!;
}

/** How high a frame is, and what of its page has no place in it or leaves it empty. */
const fit = (page: Page, n = 0) => formIn(page, n).locator('body').evaluate((body) => {
  const root = document.scrollingElement!;
  const bottoms = [...body.querySelectorAll('*')].filter((el) => el.checkVisibility({ visibilityProperty: true })).map((el) => el.getBoundingClientRect().bottom);
  return { over: Math.max(0, root.scrollHeight - window.innerHeight), aside: Math.max(0, root.scrollWidth - window.innerWidth), empty: Math.max(0, Math.round(window.innerHeight - Math.max(...bottoms)) - 60) };
});
const height = async (page: Page, n = 0) => (await frames(page).nth(n).boundingBox())!.height;

/** Fails unless the frame comes to fit what is in it, and stays so: its height. */
async function fits(page: Page, when: string): Promise<number> {
  await expect.poll(() => fit(page), `${when}: nothing to scroll, and nothing left empty`).toEqual({ over: 0, aside: 0, empty: 0 });
  const heights = await frames(page).first().evaluate(async (el) => {
    const seen = new Set<number>();
    for (let n = 0; n < 40; n++) {
      await new Promise((next) => requestAnimationFrame(next));
      seen.add(el.getBoundingClientRect().height);
    }
    return [...seen];
  });
  expect(heights, `${when}: it does not go on growing`).toHaveLength(1);
  return heights[0]!;
}

/** A style sheet that breaks whatever form stands in the page. */
const breaking = `* { font-size: 3px !important; letter-spacing: 1em !important; color: yellow !important; box-sizing: content-box !important; text-transform: uppercase !important }
form, input, textarea, button, label { display: none !important; position: fixed !important; left: -9999px !important }
iframe { height: 20px !important; width: 40px !important; max-height: 30px !important; border: 9px dotted red !important; opacity: .2 !important; visibility: hidden !important }`;

test('ACT-AC28: on a site with a style sheet that breaks forms, and a policy without inline styles, it looks the same and arrives', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const id = await readyForm(page);
  const stands = `<h1>The shop</h1><div id="before"></div>${line(ownApp, id)}<div id="after"></div>`;
  const plain = await siteOf({ '/': stands });
  const hostile = await siteOf({ '/': `<link rel="stylesheet" href="/broken.css">${stands}`, '/broken.css': breaking },
    `default-src 'none'; script-src ${ownApp.url}; frame-src ${ownApp.url}; style-src 'self'; img-src data:`);
  const looks: unknown[] = [];
  for (const site of [plain, hostile]) {
    await page.goto(site.url);
    await frameOf(page, id);
    await fits(page, site === plain ? 'on a plain site' : 'on the other');
    looks.push(await formIn(page).locator('body').evaluate((body) => [...body.querySelectorAll('*')].filter((el) => el.checkVisibility()).map((el) => {
      const [box, style] = [el.getBoundingClientRect(), getComputedStyle(el)];
      return [el.tagName, box.x, box.y, box.width, box.height, style.color, style.fontSize, style.letterSpacing, style.backgroundColor].join(' ');
    })));
    await expect(frames(page)).toBeVisible();
    const at = await page.evaluate(() => {
      const [frame, line, after] = [document.querySelector('iframe')!, document.querySelector('script')!, document.querySelector('#after')!];
      const style = getComputedStyle(frame);
      return { afterTheLine: !!(line.compareDocumentPosition(frame) & 4), beforeTheRest: !!(frame.compareDocumentPosition(after) & 4), border: style.borderTopWidth, opacity: style.opacity, across: frame.getBoundingClientRect().width / document.body.getBoundingClientRect().width };
    });
    expect(at, 'it stands where the line does').toEqual({ afterTheLine: true, beforeTheRest: true, border: '0px', opacity: '1', across: 1 });
  }
  expect(looks[1]).toEqual(looks[0]);
  await fillIn(formIn(page));
  await press(formIn(page)).click();
  await thanked(formIn(page));
  expect(new URL(page.url()).origin, 'the site stays').toBe(hostile.url);
  expect(kept(ownApp, id)).toEqual([typedAs]);
  await page.goto(`${ownApp.url}/admin/forms/${id}`);
  await expect(page.getByRole('main')).toContainText('Kenji Sato');
});

test('ACT-AC28: one that is held, and one of a robot, get the same thank-you as one that is let in', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const id = await readyForm(page);
  expect((await page.request.post('/admin/rules', { form: { kind: 'block', type: 'domain', value: 'spam.example' }, maxRedirects: 0 })).status()).toBe(303);
  const site = await siteOf({ '/': line(ownApp, id) });
  const seen: string[] = [];
  for (const [message, email, trap] of [['I need boxes.', 'kenji@example.com', ''], ['Buy from us.', 'sales@spam.example', ''], ['I am a robot.', 'robot@example.com', 'filled in']] as const) {
    await page.goto(site.url);
    const frame = await frameOf(page, id);
    await fillIn(formIn(page), { ...typed, Email: email, Message: message });
    await frame.evaluate((trap) => ((document.querySelector('[name=_honeypot]') as HTMLInputElement).value = trap), trap);
    await press(formIn(page)).click();
    await thanked(formIn(page));
    seen.push(`${await formIn(page).locator('body').innerText()} ${await fits(page, message)}`);
  }
  expect(seen).toEqual([seen[0], seen[0], seen[0]]);
  expect([kept(ownApp, id).length, kept(ownApp, id, true).length], 'one let in, one held, and none of the robot').toEqual([1, 1]);
});

test.describe('ACT-AC28, E52: where the line stands', () => {
  const said = (page: Page) => {
    const all: string[] = [];
    page.on('console', (m) => all.push(`${m.type()}: ${m.text()}`));
    return all;
  };

  test('twice for two forms, and twice for one: a frame for each line, and each is sent by itself', async ({ page, ownApp, siteOf }) => {
    await signIn(page);
    const [one, two] = [await readyForm(page), await readyForm(page, { title: 'The other' })];
    const site = await siteOf({ '/': [one, two, one].map((id) => line(ownApp, id)).join('<hr>') });
    await page.goto(site.url);
    await expect(frames(page)).toHaveCount(3);
    for (const [n, title] of ['Ask for a quote', 'The other', 'Ask for a quote'].entries()) await expect(formIn(page, n).getByRole('heading')).toHaveText(title);
    await fillIn(formIn(page, 2));
    await press(formIn(page, 2)).click();
    await thanked(formIn(page, 2));
    await expect(press(formIn(page, 0)), 'the first is as it was').toBeEnabled();
    await expect(labelled(formIn(page, 0), 'Name')).toHaveValue('');
    await fillIn(formIn(page, 1));
    await press(formIn(page, 1)).click();
    await thanked(formIn(page, 1), 'Thanks, that came through');
    expect([kept(ownApp, one).length, kept(ownApp, two).length]).toEqual([1, 1]);
  });

  test('put in after the page has loaded, and run again on a page that is shown from memory: never two for one', async ({ page, ownApp, siteOf }) => {
    await signIn(page);
    const id = await readyForm(page);
    const site = await siteOf({ '/': '<h1>The shop</h1><div id="here"></div>' });
    await page.goto(site.url);
    await page.evaluate(({ src, id }) => {
      const line = Object.assign(document.createElement('script'), { src });
      line.dataset.form = id;
      document.querySelector('#here')!.append(line);
    }, { src: `${ownApp.url}/embed.js`, id });
    await frameOf(page, id);
    await fits(page, 'put in late');
    for (let n = 0; n < 2; n++) {
      // As a site does that changes its pages by itself: what stood there is put back as text, and its scripts run anew.
      await page.evaluate(() => {
        const kept = document.body.innerHTML;
        document.body.innerHTML = '';
        document.body.innerHTML = kept;
        for (const old of document.querySelectorAll('script')) {
          const anew = document.createElement('script');
          for (const { name, value } of old.attributes) anew.setAttribute(name, value);
          old.replaceWith(anew);
        }
      });
      await frameOf(page, id);
      await fits(page, 'run again');
      await expect(frames(page)).toHaveCount(1);
    }
    await fillIn(formIn(page));
    await press(formIn(page)).click();
    await thanked(formIn(page));
    expect(kept(ownApp, id)).toHaveLength(1);
  });

  test('in the head, or without the id of a form: nothing shows, and the console says why', async ({ page, ownApp, siteOf }) => {
    await signIn(page);
    const id = await readyForm(page);
    const whole = (head: string, body: string): SitePage => (_req, res) => {
      res.setHeader('Content-Type', 'text/html');
      res.end(`<!DOCTYPE html><html lang="en"><head><title>shop</title><link rel="icon" href="data:,">${head}</head><body><h1>The shop</h1>${body}</body></html>`);
    };
    const site = await siteOf({
      '/head': whole(line(ownApp, id), ''), '/none': whole('', line(ownApp, id).replace(/ data-form="[^"]*"/, '')), '/empty': whole('', line(ownApp, '')), '/both': whole(line(ownApp, id), line(ownApp, id)),
    });
    for (const [path, says, many] of [['/head', /head/i, 0], ['/none', /data-form/, 0], ['/empty', /data-form/, 0], ['/both', /head/i, 1]] as const) {
      const all = said(page);
      await page.goto(site.url + path);
      await expect.poll(() => all.filter((one) => one.startsWith('warning: ') && says.test(one)).length, `${path}: the console says why`).toBe(1);
      if (many) await frameOf(page, id);
      await expect(frames(page), path).toHaveCount(many);
      page.removeAllListeners('console');
    }
  });

  test('an id that is no id stays one: the frame shows a form that is closed, and no other page of the app', async ({ page, ownApp, siteOf, allowStatus }) => {
    allowStatus(404);
    const site = await siteOf({ '/': line(ownApp, '../../admin/login?x=') });
    await page.goto(site.url);
    await expect(formIn(page).getByRole('heading', { name: 'This form is closed' })).toBeVisible();
    expect(page.frames()[1]!.url()).toMatch(/\/f\/[^/]+\/form$/);
    await expect(formIn(page).getByText('It does not accept messages right now.')).toBeVisible();
  });
});

test('ACT-AC28: the frame grows and shrinks with what is in it, without a bar to scroll and without an end to growing', async ({ page, ownApp, siteOf, allowStatus }) => {
  allowStatus(422);
  await signIn(page);
  const id = await readyForm(page, { ...drawn, thanks: 'Thanks.' });
  const site = await siteOf({ '/': `<h1>The shop</h1><div style="width:280px">${line(ownApp, id)}</div>` });
  await page.goto(site.url);
  const frame = await frameOf(page, id);
  const first = await fits(page, 'in a column 280 wide');
  await press(formIn(page)).click();
  await expect(formIn(page).getByText(isMissing).first()).toBeVisible();
  const errors = await fits(page, 'with its errors');
  expect(errors).toBeGreaterThan(first);
  await labelled(formIn(page), 'Message').evaluate((el) => (el.style.height = '700px')); // as pulling its corner does
  const pulled = await fits(page, 'with the text field pulled larger');
  expect(pulled).toBeGreaterThan(errors + 400);
  await labelled(formIn(page), 'Message').evaluate((el) => (el.style.height = ''));
  expect(await fits(page, 'and small again')).toBe(errors);
  await frame.evaluate(() => { // as a browser does whose letters alone are made larger
    const all = [...document.querySelectorAll<HTMLElement>('body, body *')].map((el) => [el, parseFloat(getComputedStyle(el).fontSize)] as const);
    for (const [el, size] of all) el.style.fontSize = `${size * 2}px`;
  });
  expect(await fits(page, 'with letters twice as large')).toBeGreaterThan(errors);
  await page.setViewportSize({ width: 320, height: 256 }); // 1280 by 1024 at 400%
  await page.goto(site.url);
  await frameOf(page, id);
  await fits(page, 'at 400%');
  await fillIn(formIn(page));
  await press(formIn(page)).click();
  await thanked(formIn(page), 'Thanks.');
  expect(await fits(page, 'with a short thank-you')).toBeLessThan(first / 2);
});

test('ACT-AC28: until it has said its height, or where it can\'t, the frame is 480 high and can be scrolled', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const id = await readyForm(page);
  await page.route(`**/f/${id}/form`, async (route) => {
    const answer = await route.fetch();
    await route.fulfill({ response: answer, body: (await answer.text()).replace(/<script\b[\s\S]*?<\/script>/g, '') });
  });
  const site = await siteOf({ '/': `<div style="width:280px">${line(ownApp, id)}</div>` });
  await page.goto(site.url);
  await expect(press(formIn(page))).toBeVisible();
  expect(await height(page)).toBe(480);
  await press(formIn(page)).scrollIntoViewIfNeeded();
  const { over } = await fit(page);
  expect(over, 'there is more than fits').toBeGreaterThan(0);
  await expect(frames(page)).not.toHaveAttribute('scrolling', 'no');
  expect(await formIn(page).locator('html').evaluate((el) => [getComputedStyle(el).overflowY, getComputedStyle(document.body).overflowY])).not.toContain('hidden');
});

test.describe('ACT-AC28: what passes between the frame and the site', () => {
  type Sent = { data: unknown; origin: string };
  /** Notes all that comes to the site's window. */
  const listens = (page: Page) => page.addInitScript(() => {
    if (window !== window.top) return;
    const all: { data: unknown; origin: string }[] = ((window as unknown as { came: unknown[] }).came = []) as never;
    window.addEventListener('message', (e) => all.push({ data: e.data, origin: e.origin }));
  });
  const came = async (page: Page, app: { url: string }) => (await page.evaluate(() => (window as unknown as { came: Sent[] }).came)).filter((m) => m.origin === app.url);

  /** The like of what a frame sent, with every number, address and id in it put in place of its own. */
  const like = (data: unknown, change: (value: unknown) => unknown): unknown => {
    if (typeof data === 'string') {
      try {
        const read: unknown = JSON.parse(data);
        if (read && typeof read === 'object') return JSON.stringify(like(read, change));
      } catch { /* a word */ }
    }
    if (Array.isArray(data)) return data.map((one) => like(one, change));
    if (data && typeof data === 'object') return Object.fromEntries(Object.entries(data).map(([name, value]) => [name, like(value, change)]));
    return change(data);
  };
  /** Sends messages from a window to another, the site's or that of the first form, and returns when all have been given out there. */
  const sends = async (page: Page, from: Frame, messages: unknown[], to: Frame = page.mainFrame()) => {
    const end = `the end of ${messages.length} at ${Date.now()}`;
    await to.evaluate((end) => {
      (window as unknown as { ended: Promise<void> }).ended = new Promise((done) => window.addEventListener('message', (e) => e.data === end && done()));
    }, end);
    await from.evaluate(({ all, up }) => {
      const target = up ? window.top! : document.querySelector('iframe')!.contentWindow!;
      for (const one of all) target.postMessage(one, '*');
    }, { all: [...messages, end], up: to === page.mainFrame() });
    await to.evaluate(() => (window as unknown as { ended: Promise<void> }).ended);
    await page.evaluate(() => new Promise((next) => requestAnimationFrame(() => requestAnimationFrame(next)))); // what they changed is drawn
  };

  test('only its own frame is believed, and only a height and an address of http', async ({ page, ownApp, siteOf }) => {
    await listens(page);
    await signIn(page);
    const site = await siteOf({ '/other': '<p>something else</p>', '/stays': (_req, res) => void res.writeHead(204).end() });
    const [a, b] = [await readyForm(page, drawn, undefined, { redirect: `${site.url}/stays` }), await readyForm(page, { title: 'The other' })];
    site.pages['/'] = `<h1>The shop</h1>${line(ownApp, a)}<hr>${line(ownApp, b)}<iframe src="/other" title="other"></iframe>`;
    await page.goto(site.url);
    const frameA = await frameOf(page, a);
    await expect(press(formIn(page, 1))).toBeVisible();
    await fits(page, 'before anything is sent');
    const heights = async () => [await height(page, 0), await height(page, 1)];
    const before = await heights();
    const first = await came(page, ownApp);
    expect(first.length, 'the frames say their height').toBeGreaterThanOrEqual(2);

    // What it says when it is sent, and a page of its owner follows. That page does not come, and the thank-you stays.
    // A number that no height, port or id has in it by chance.
    const words = { ...typed, 'How many (optional)': '7304040404' };
    await fillIn(formIn(page), words);
    await press(formIn(page)).click();
    await thanked(formIn(page));
    await expect.poll(async () => JSON.stringify(await came(page, ownApp)), 'the next address is told').toContain(`${site.url}/stays`);
    await fits(page, 'sent');
    await thanked(formIn(page));
    expect(page.url(), 'moving on failed').toBe(`${site.url}/`);
    const all = await came(page, ownApp);
    for (const { data } of all) {
      const said = JSON.stringify(data);
      for (const secret of [...Object.values(words), 'boxes', 'Kenji', '_honeypot', 'Ask for a quote']) expect(said, 'never what was typed').not.toContain(secret);
      expect(said.length, said).toBeLessThan(400);
    }

    const other = page.frames().find((f) => f.url().endsWith('/other'))!;
    const now = await heights();
    const forged = all.flatMap(({ data }) => [
      ...[999, 1_000_000_000, -5, 0.5, '777px', null].map((n) => like(data, (v) => (typeof v === 'number' ? n : v))),
      ...['javascript:document.title="taken"', `${site.url}/taken`, 'data:text/html,taken', '//localhost/taken'].map((to) => like(data, (v) => (typeof v === 'string' && /^https?:/.test(v) ? to : v))),
    ]);
    for (const [who, from] of [['the site itself', page.mainFrame()], ['another frame', other]] as const) {
      await sends(page, from, forged);
      expect(await heights(), `heights after what ${who} sent`).toEqual(now);
      expect([page.url(), await page.title()], `where the site is after what ${who} sent`).toEqual([`${site.url}/`, 'shop']);
    }
    // And its own frame, as if somebody had got into it: of the other form, with a height that is none, or a script.
    const [told, led] = [all.filter(({ data }) => !JSON.stringify(data).includes('/stays')), all.filter(({ data }) => JSON.stringify(data).includes('/stays'))];
    await sends(page, frameA, told.flatMap(({ data }) => [
      like(data, (v) => (v === a ? b : typeof v === 'number' ? 999 : v)),
      ...[1_000_000_000, -5, null, '1e9'].map((n) => like(data, (v) => (typeof v === 'number' ? n : v))),
    ]));
    await sends(page, frameA, led.flatMap(({ data }) => [
      ...['javascript:document.title="taken"', 'data:text/html,taken', 'vbscript:x', ' javascript:document.title="taken"', 'JaVaScRiPt:document.title="taken"', 'blob:x', 'file:///etc'].map((to) => like(data, (v) => (typeof v === 'string' && /^https?:/.test(v) ? to : v))),
    ]));
    expect(await height(page, 1), 'the height of the other form').toBe(now[1]);
    expect(await height(page, 0), 'a height of a billion').toBeLessThan(20_000);
    expect([page.url(), await page.title()]).toEqual([`${site.url}/`, 'shop']);
    expect(before[1]).toBe(now[1]);

    // And what stands in its own frame once that shows a page of somebody else.
    await page.locator('iframe').first().evaluate((frame: HTMLIFrameElement) => { frame.src = '/other'; });
    await expect(page.frameLocator('iframe').first().getByText('something else')).toBeVisible();
    const last = await heights();
    await sends(page, page.frames().find((f) => f !== other && f.url().endsWith('/other'))!, forged);
    expect(await heights(), 'heights after what another page in its frame sent').toEqual(last);
    expect([page.url(), await page.title()], 'where the site is after that').toEqual([`${site.url}/`, 'shop']);
  });

  test('S1: the preview in the settings is made as high as its frame says, and nothing that it says leads the settings away', async ({ page, ownApp, siteOf }) => {
    await listens(page);
    await signIn(page);
    const site = await siteOf({ '/taken': '<p>taken</p>' });
    const id = await readyForm(page);
    const at = `${ownApp.url}/admin/forms/${id}/ready`;
    await page.goto(at);
    await fits(page, 'as it comes');
    const left: string[] = [];
    page.on('request', (r) => r.isNavigationRequest() && r.frame() === page.mainFrame() && left.push(r.url()));
    const frame = page.frames().find((f) => f.url().includes(`/f/${id}/form`))!;
    const real = (await came(page, ownApp)).map((m) => m.data);
    expect(real.length, 'it says its height').toBeGreaterThan(0);

    await sends(page, frame, [`${site.url}/taken`, `${ownApp.url}/admin/forms`, '/admin/forms', 'javascript:document.title="taken"'].flatMap((to) => [
      { formward: 'next', to }, { formward: 'next', to, height: 700 },
    ]));
    await sends(page, frame, real.map((data) => like(data, (v) => (typeof v === 'number' ? 777 : v))));
    expect(await height(page), 'it is still heard').toBe(777);
    await sends(page, frame, real.flatMap((data) => [1_000_000_000, -5, 0.5, null, '900px'].map((n) => like(data, (v) => (typeof v === 'number' ? n : v)))));
    expect(await height(page), 'after heights that are none').toBe(777);
    expect([left, page.url()], 'where the settings are').toEqual([[], at]);
  });

  // The policy of the settings lets no page of another origin into the frame. Without it, what is left is who is heard.
  test.describe('without the policy of the page', () => {
    test.use({ bypassCSP: true });
    test('S1: of a page of somebody else in the frame of the preview nothing is heard, nor of any other window', async ({ page, ownApp, siteOf }) => {
      await signIn(page);
      const site = await siteOf({ '/other': '<p>something else</p>', '/taken': '<p>taken</p>' });
      const id = await readyForm(page);
      const at = `${ownApp.url}/admin/forms/${id}/ready`;
      await page.goto(at);
      await fits(page, 'as it comes');
      const now = await height(page);
      const forged = [{ formward: 'height', height: 999 }, { formward: 'next', to: `${site.url}/taken` }];
      const nothing = async (who: string) => expect([await height(page), page.url()], `after what ${who} sent`).toEqual([now, at]);
      await sends(page, page.mainFrame(), forged);
      await nothing('the settings themselves');
      await page.evaluate((src) => document.body.append(Object.assign(document.createElement('iframe'), { src })), `${ownApp.url}/f/${id}/form`);
      await expect.poll(() => page.frames().filter((f) => f.url().includes(`/f/${id}/form`)).length).toBe(2);
      await expect(press(formIn(page, 1))).toBeVisible();
      await sends(page, page.frames().filter((f) => f.url().includes(`/f/${id}/form`))[1]!, forged);
      await nothing('the same form in another frame');
      await frames(page).first().evaluate((el: HTMLIFrameElement, src) => { el.src = src; }, `${site.url}/other`);
      await expect(formIn(page).getByText('something else')).toBeVisible();
      await sends(page, page.frames().find((f) => f.url().endsWith('/other'))!, forged);
      await nothing('a page of somebody else in its frame');
    });
  });

  test('the frame obeys no message at all', async ({ page, ownApp, siteOf }) => {
    await listens(page);
    await signIn(page);
    const id = await readyForm(page);
    const site = await siteOf({ '/': line(ownApp, id) });
    await page.goto(site.url);
    const frame = await frameOf(page, id);
    await fits(page, 'before');
    await fillIn(formIn(page));
    const is = () => frame.evaluate(() => JSON.stringify([location.href, document.body.innerHTML, [...document.querySelectorAll('input, textarea')].map((el) => (el as HTMLInputElement).value), document.documentElement.className]));
    const before = await is();
    const real = (await came(page, ownApp)).map((m) => m.data);
    const orders = ['submit', 'send', 'reset', 'clear', 'height', 'resize', 'next', 'redirect', 'theme', 'colours', 'title', 'fill', 'values'];
    await sends(page, page.mainFrame(), [
      ...real, ...real.map((data) => like(data, (v) => (typeof v === 'number' ? 5 : `${site.url}/taken`))),
      ...orders.flatMap((order) => [order, { type: order, value: `${site.url}/taken` }, { action: order }, { [order]: 'taken' }, JSON.stringify({ type: order })]),
    ], frame);
    expect(await is()).toBe(before);
    await stillTyped(formIn(page));
    expect(kept(ownApp, id)).toEqual([]);
    await fits(page, 'after');
  });
});

test('ACT-AC28: a page of the owner follows, and one step back leads to the site; one without a host is ours', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const site = await siteOf({ '/thanks': '<h1>The shop thanks you</h1>' });
  const theirs = await readyForm(page, drawn, undefined, { redirect: `${site.url}/thanks?from=form` });
  const ours = await readyForm(page, drawn, undefined, { redirect: '/success?of=ours' });
  site.pages['/'] = `<h1>The shop</h1>${line(ownApp, theirs)}`;
  site.pages['/ours'] = `<h1>The shop</h1>${line(ownApp, ours)}`;
  for (const [id, from, to] of [[theirs, '/', `${site.url}/thanks?from=form`], [ours, '/ours', `${ownApp.url}/success?of=ours`]] as const) {
    await page.goto('about:blank');
    await page.goto(site.url + from);
    await frameOf(page, id);
    await fillIn(formIn(page));
    await press(formIn(page)).click();
    await expect.poll(() => page.url(), 'the page that holds the line goes there').toBe(to);
    await page.goBack();
    expect(page.url(), 'one step back').toBe(site.url + from);
    await frameOf(page, id);
    await expect(press(formIn(page))).toBeEnabled();
  }
  expect([kept(ownApp, theirs).length, kept(ownApp, ours).length]).toEqual([1, 1]);
});

test('ACT-AC28: without our script beside it, the thank-you stays in the frame', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const site = await siteOf({ '/thanks': '<h1>The shop thanks you</h1>' });
  const id = await readyForm(page, drawn, undefined, { redirect: `${site.url}/thanks` });
  site.pages['/'] = `<h1>The shop</h1><iframe title="form" src="${ownApp.url}/f/${id}/form" width="500" height="700"></iframe>`;
  await page.goto(site.url);
  await frameOf(page, id);
  await fillIn(formIn(page));
  await press(formIn(page)).click();
  await thanked(formIn(page));
  await page.evaluate(() => new Promise((next) => setTimeout(next, 1_000))); // longer than any page waits for a script that is there
  await thanked(formIn(page));
  await expect(page.getByRole('heading', { name: 'The shop', exact: true })).toBeVisible();
});

test.describe('ACT-AC28, E36: a site that forbids it', () => {
  for (const [what, policy] of [['our script', "script-src 'self'"], ['our frame', "frame-src 'none'"]] as const) {
    test(`${what}: nothing shows`, async ({ page, ownApp, siteOf, allowTrouble }) => {
      allowTrouble(/Content.Security.Policy|ERR_BLOCKED_BY_CSP|csp/i);
      await signIn(page);
      const id = await readyForm(page);
      const site = await siteOf({ '/': `<h1>The shop</h1>${line(ownApp, id)}<p>the end</p>` }, policy);
      const refused = page.waitForEvent('console', { predicate: (m) => /Content Security Policy/.test(m.text()) });
      await page.goto(site.url);
      await refused;
      await expect(frames(page).filter({ visible: true })).toHaveCount(0);
      const [head, end] = [(await page.getByRole('heading').boundingBox())!, (await page.getByText('the end').boundingBox())!];
      expect(end.y - head.y - head.height, 'no hole where it would stand').toBeLessThan(60);
    });
  }
  test.describe('without scripts', () => {
    test.use({ javaScriptEnabled: false });
    test('nothing shows', async ({ page, ownApp, siteOf }) => {
      await signIn(page);
      const id = await readyForm(page);
      const site = await siteOf({ '/': `<h1>The shop</h1>${line(ownApp, id)}` });
      await page.goto(site.url);
      await expect(page.getByRole('heading', { name: 'The shop' })).toBeVisible();
      await expect(frames(page)).toHaveCount(0);
    });
  });
});

test('ACT-AC31: loading it never takes the focus from the site, the frame has a name, and Tab goes in and out', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const id = await readyForm(page);
  const site = await siteOf({ '/': '<label>Search <input id="search"></label><div id="here"></div><a href="#x">After</a>' });
  await page.goto(site.url);
  await page.getByLabel('Search').focus();
  await page.evaluate(({ src, id }) => {
    const line = Object.assign(document.createElement('script'), { src });
    line.dataset.form = id;
    document.querySelector('#here')!.append(line);
  }, { src: `${ownApp.url}/embed.js`, id });
  await frameOf(page, id);
  await fits(page, 'loaded');
  await expect(page.getByLabel('Search')).toBeFocused();
  expect((await frames(page).getAttribute('title'))!.trim(), 'what a screen reader calls the frame').not.toBe('');
  await page.keyboard.press('Tab');
  await expect(labelled(formIn(page), 'Name')).toBeFocused();
  for (let n = 0; n < 5; n++) await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'After' }), 'four fields and a button later').toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(press(formIn(page))).toBeFocused();
});

test('ACT-AC29: its colours follow the visitor in a frame too', async ({ page, ownApp, siteOf }) => {
  await signIn(page);
  const id = await readyForm(page, { ...drawn, colours: 'visitor' });
  const site = await siteOf({ '/': line(ownApp, id) });
  await page.goto(site.url);
  await frameOf(page, id);
  const ground = () => formIn(page).locator('body').evaluate((el) => getComputedStyle(el).backgroundColor);
  for (const [colorScheme, is] of [['dark', 'rgb(18, 35, 46)'], ['light', 'rgb(255, 255, 255)']] as const) {
    await page.emulateMedia({ colorScheme });
    await expect.poll(ground, `with ${colorScheme} colours`).toBe(is);
  }
});

test.describe('ACT-AC27: the preview in the settings', () => {
  test('it is the form as it is saved, a message sent in it is a real one, and the settings do not move away', async ({ page, ownApp }) => {
    await signIn(page);
    const id = await readyForm(page, drawn, undefined, { redirect: '/success?of=ours' });
    const at = `/admin/forms/${id}/ready`;
    await page.goto(at);
    const preview = page.frameLocator('iframe[title=Preview]');
    await expect(preview.getByRole('heading', { name: 'Ask for a quote' })).toBeVisible();
    await page.getByLabel('Title', { exact: true }).fill('Another title');
    await page.getByRole('main').getByText('Dark', { exact: true }).click();
    await expect(preview.getByRole('heading', { name: 'Ask for a quote' }), 'what is typed is not in it yet').toBeVisible();
    await page.getByRole('button', { name: 'Save changes' }).click();
    await expect(preview.getByRole('heading', { name: 'Another title' }), 'and is, once it is saved').toBeVisible();
    expect(await preview.locator('body').evaluate((el) => getComputedStyle(el).backgroundColor)).toBe('rgb(18, 35, 46)');
    await fillIn(preview);
    await press(preview).click();
    await thanked(preview);
    expect(new URL(page.url()).pathname).toBe(at);
    await expect(page.getByLabel('Title', { exact: true })).toHaveValue('Another title');
    expect(kept(ownApp, id)).toEqual([typedAs]);
  });

  /** A form of so many fields, the last of them for a long text. */
  const fieldsOf = (n: number): Row[] => Array.from({ length: n }, (_, i): Row => [`field ${i + 1}`, i + 1 === n ? 'long' : 'text', false]);
  const preview = (page: Page) => page.frameLocator('iframe[title=Preview]');

  for (const named of [false, true]) {
    test(`S1: it shows the whole form, ${named ? 'with our name' : 'without our name'}, of 1 to 20 fields, at every width and once it is sent`, async ({ page }) => {
      await signIn(page);
      await showsName(page, named);
      for (const n of [1, 4, 20]) {
        const id = await readyForm(page, drawn, n === 4 ? drawnFields : fieldsOf(n));
        await page.setViewportSize(wide);
        await page.goto(`/admin/forms/${id}/ready`);
        await expect(preview(page).getByText('Made with Formward')).toHaveCount(named ? 1 : 0);
        await fits(page, `${n} fields at ${wide.width}`);
        await page.setViewportSize(phone);
        await fits(page, `${n} fields at ${phone.width}`);
      }
      await labelled(preview(page), 'Field 1 (optional)').fill('Hello');
      await press(preview(page)).click();
      await thanked(preview(page));
      await fits(page, 'once it is sent');
    });
  }

  test.describe('without scripts', () => {
    test.use({ javaScriptEnabled: false });
    test('S1: it is high enough for the form of the pictures with our name, and a longer one can be scrolled to its end', async ({ page }) => {
      await signIn(page);
      await showsName(page, true);
      const usual = await readyForm(page);
      const long = await readyForm(page, drawn, fieldsOf(20));
      for (const size of [wide, phone]) {
        await page.setViewportSize(size);
        await page.goto(`/admin/forms/${usual}/ready`);
        await expect(preview(page).getByText('Made with Formward')).toBeVisible();
        expect(await fit(page), `at ${size.width}`).toMatchObject({ over: 0, aside: 0 });
        await page.goto(`/admin/forms/${long}/ready`);
        await press(preview(page)).scrollIntoViewIfNeeded();
        await expect(press(preview(page)), `at ${size.width}`).toBeInViewport({ ratio: 1 });
      }
    });
  });

  test('it changes with the device where it is as the visitor has it', async ({ page }) => {
    await signIn(page);
    const id = await readyForm(page);
    await setUp(page, id, { ...drawn, colours: 'visitor' });
    await page.goto(`/admin/forms/${id}/ready`);
    const ground = () => page.frameLocator('iframe[title=Preview]').locator('body').evaluate((el) => getComputedStyle(el).backgroundColor);
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect.poll(ground).toBe('rgb(18, 35, 46)');
  });
});

test.describe('ACT-AC27, form.embed.copied: "Copy the code"', () => {
  test('copies the line whole, says so, and the line works where it is pasted', async ({ page, context, ownApp, siteOf }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: ownApp.url });
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/admin/forms/${id}/ready`);
    await page.evaluate(() => navigator.clipboard.writeText(''));
    await page.getByRole('button', { name: 'Copy the code', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Copied', exact: true })).toBeVisible();
    const pasted = (await page.evaluate(() => navigator.clipboard.readText())).trim();
    expect(pasted).toBe(line(ownApp, id));
    const site = await siteOf({ '/': pasted });
    await page.goto(site.url);
    await frameOf(page, id);
    await expect(formIn(page).getByRole('heading', { name: 'Ask for a quote' })).toBeVisible();
  });

  test('S8: the button stands beside the code where there is room, and under it on a phone', async ({ page }) => {
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/admin/forms/${id}/ready`);
    for (const [size, beside] of [[wide, true], [phone, false]] as const) {
      await page.setViewportSize(size);
      const [code, press] = [(await page.locator('#embed-line').boundingBox())!, (await page.getByRole('button', { name: 'Copy the code', exact: true }).boundingBox())!];
      const where = `at ${size.width} the code is at ${JSON.stringify(code)} and the button at ${JSON.stringify(press)}`;
      if (beside) expect([press.x >= code.x + code.width, press.y < code.y + code.height], where).toEqual([true, true]);
      else expect(press.y >= code.y + code.height, where).toBe(true);
    }
  });

  test('on plain http, where a browser lets no page copy, it is selected and says what to press', async ({ page, ownApp }) => {
    await page.addInitScript(() => Object.defineProperty(Navigator.prototype, 'clipboard', { value: undefined })); // as it is there
    await signIn(page);
    const id = await readyForm(page);
    await page.goto(`/admin/forms/${id}/ready`);
    await page.getByRole('button', { name: 'Copy the code', exact: true }).click();
    await expect(page.getByRole('button', { name: /^Press (Ctrl\+C|⌘C)$/ })).toBeVisible();
    expect((await page.evaluate(() => String(getSelection()))).trim()).toBe(line(ownApp, id));
  });
});
