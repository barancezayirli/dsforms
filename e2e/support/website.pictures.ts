// The pictures of the app on the website, taken from the built program with made-up messages, each in light and in dark,
// into static/web/. Run it again when the pages that they show look different:
//
//	cd e2e && npx playwright test -c pictures.config.ts
//
// No price, no limit and nobody's real name or address may stand in one.
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import type { Browser, Page } from '@playwright/test';
import { startHosted, type Hosted } from './hosted.ts';
import { root } from './harness.ts';
import { expect, test } from './test.ts';

const out = join(root, 'static/web');
const owner = 'al@b.example';

/** The newest last. The first words of a message are what a list shows of it. */
const asked: Record<string, string>[] = [
  ...[
    ['Jonas Weber', 'Which sizes do you keep in stock?'], ['Mina Park', 'Could you print our logo on tape as well?'],
    ['Hannah Lee', '2,000 labels for hot sauce bottles, please. The bottles are 5 cm wide.'], ['Lucas Moreau', 'Do you also make small orders for shops?'],
    ['Priya Nair', 'Paper bags with our logo, 5,000 a month from April.'], ['Elif Demir', 'Soap labels in three colours, on recycled paper if you can.'],
    ['Omar Haddad', 'Gift boxes for a bakery, about 300 to begin with.'], ['Ada Lind', 'Can you send a sample before the first order?'],
    ['Kenji Watanabe', 'Tea boxes with a small window, about 1,000. How long does printing take?'],
  ].map(([name, message]) => ({ name: name!, email: `${name!.split(' ')[0]!.toLowerCase()}@example.com`, company: `${name!.split(' ')[1]} Studio`, quantity: '500', message: message! })),
  { name: 'Amara Osei', email: 'amara@example.com', company: 'Osei Foods', quantity: '1,000', message: 'Soap labels in three colours. Could we start with 200 of each?' },
  { name: 'Mehmet Yılmaz', email: 'mehmet@example.net', company: 'Yılmaz Ambalaj', quantity: '400', message: 'We need about 400 printed boxes by the end of March. Can you send a price for two sizes?' },
];
const spam = { name: 'Casino Bonus', email: 'play@promo.example', message: 'casino [url=http://spin.example]click[/url]' };

/** A time so many hours ago, as the database writes one. */
const ago = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString().slice(0, 19).replace('T', ' ');

function fill(hosted: Hosted): { amara: string; held: string } {
  const db = new DatabaseSync(join(hosted.folder, 'hosted', 'orgs', `${hosted.id('Boxworks')}.db`), { timeout: 5_000 });
  try {
    const idOf = (email: string, held: number) => String(db.prepare("SELECT id FROM submissions WHERE json_extract(data, '$.email') = ? AND is_held = ?").get(email, held)!.id);
    asked.forEach((one, n) => {
      const hours = (asked.length - n) * 5 - 3;
      db.prepare('UPDATE submissions SET created_at = ?, read = ? WHERE id = ?').run(ago(hours), Number(n < 6), idOf(one.email!, 0));
    });
    db.prepare('UPDATE submissions SET created_at = ?, held_at = ? WHERE is_held = 1').run(ago(1), ago(1));
    db.prepare("INSERT INTO connections (kind, address, api_key, since) VALUES ('twenty', 'https://twenty.boxworks.example', 'made-up', ?)").run(ago(500));
    const fields = JSON.stringify({ rows: ['name', 'email', 'company'].map((from) => ({ from, to: from })).concat({ from: 'message', to: 'note' }) });
    const steps: [id: string, kind: string, target: string, fields: string, tag: string][] = [
      ['email', 'email', 'sales@boxworks.example', '{}', ''], ['twenty', 'twenty', '', fields, ''],
      ['slack', 'slack', 'https://hooks.slack.com/services/T0000/B0000/madeupd7q4k', '{}', 'sales lead'], ['page', 'page', 'https://boxworks.example/thanks', '{}', ''],
    ];
    db.prepare('DELETE FROM steps').run();
    db.prepare('DELETE FROM runs').run();
    steps.forEach(([id, kind, target, fields, tag], place) =>
      db.prepare('INSERT INTO steps (id, form_id, place, kind, is_on, target, fields, only_tag, on_for_tag) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)')
        .run(`step-${id}`, 'quote-request', place + 1, kind, Number(!tag), target, fields, tag, Number(!!tag)));
    const amara = idOf('amara@example.com', 0);
    for (const one of asked.slice(-4)) {
      db.prepare('INSERT INTO tags (submission_id, form_id, key, name, by_agent, tagged_at) VALUES (?, ?, ?, ?, 1, ?)').run(idOf(one.email!, 0), 'quote-request', 'sales lead', 'sales lead', ago(2));
    }
    steps.slice(0, 3).forEach(([id, kind], place) =>
      db.prepare("INSERT INTO runs (id, submission_id, step_id, kind, place, state, tries, said, ended_at) VALUES (?, ?, ?, ?, ?, 'done', 1, 'Sent', ?)")
        .run(`run-${id}`, amara, `step-${id}`, kind, place + 1, ago(7)));
    return { amara, held: idOf(spam.email, 1) };
  } finally {
    db.close();
  }
}

/** The same picture in a smaller kind of file, made by the browser itself, on an empty page: a page of the program loads no picture from a text. */
const encoded = async (page: Page, png: Buffer, type: 'image/webp' | 'image/jpeg', quality: number) =>
  Buffer.from(await page.evaluate(async ({ png, type, quality }) => {
    const image = new Image();
    image.src = `data:image/png;base64,${png}`;
    await image.decode();
    const canvas = Object.assign(document.createElement('canvas'), { width: image.width, height: image.height });
    canvas.getContext('2d')!.drawImage(image, 0, 0);
    return canvas.toDataURL(type, quality).split(',')[1]!;
  }, { png: png.toString('base64'), type, quality }), 'base64');

interface Shot {
  name: string;
  width: number;
  height: number;
  scale: number;
  /** Opens what is to be seen, and takes it. */
  take(page: Page, at: (path: string) => string, ids: { amara: string; held: string }): Promise<Buffer>;
}

const settled = (page: Page) => page.evaluate(async () => {
  await document.fonts.ready;
  (document.activeElement as HTMLElement | null)?.blur();
  // A program that was built for this has no version to say.
  document.querySelector('.sidebar-top .nav-badge')?.remove();
});

/** The message, open beside the list on a computer and over it on a phone. */
const message: Shot['take'] = async (page, at, { amara }) => {
  await page.goto(at('/admin/forms/quote-request'));
  await page.locator(`a[href$="${amara}"]`).first().click();
  await expect(page.getByRole('heading', { name: 'What happened next' })).toBeVisible();
  await settled(page);
  return page.screenshot({ animations: 'disabled' });
};

/** The card of the steps, so many pixels wide. */
const actions = async (page: Page, at: (path: string) => string, wide: number) => {
  await page.goto(at('/admin/forms/quote-request/after'));
  const card = page.locator('.card').filter({ has: page.getByText('What happens after a submit', { exact: true }) }).last();
  await card.evaluate((el, wide) => Object.assign(el.style, { width: `${wide}px`, maxWidth: 'none' }), wide);
  await settled(page);
  return card.screenshot({ animations: 'disabled' });
};

const shots: Shot[] = [
  { name: 'message', width: 1440, height: 900, scale: 1.5, take: message },
  // Tall enough for the three rows of what happened next.
  { name: 'message-phone', width: 390, height: 920, scale: 2, take: message },
  {
    name: 'actions', width: 1100, height: 900, scale: 2,
    // As wide as it is drawn, so that its words stay large enough where it stands on the website.
    take: (page, at) => actions(page, at, 680),
  },
  // The same card as a phone shows it, so that its words can be read on one.
  { name: 'actions-phone', width: 390, height: 900, scale: 3, take: (page, at) => actions(page, at, 354) },
  {
    // Sharp where it stands across a tablet.
    name: 'held', width: 1440, height: 1100, scale: 4,
    take: async (page, at, { held }) => {
      await page.goto(at(`/admin/quarantine?sel=${held}`));
      const panel = page.locator('#held-panel, .side-panel').filter({ visible: true }).first();
      await panel.evaluate((el) => Object.assign(el.style, { width: '393px', flex: 'none' }));
      await settled(page);
      const box = (await panel.boundingBox())!;
      return page.screenshot({ animations: 'disabled', fullPage: true, clip: { x: box.x, y: box.y, width: 393, height: 531 } });
    },
  },
];

async function signedIn(browser: Browser, hosted: Hosted, colorScheme: 'light' | 'dark', { width, height, scale }: Shot) {
  const context = await browser.newContext({ baseURL: hosted.url, colorScheme, viewport: { width, height }, deviceScaleFactor: scale, reducedMotion: 'reduce', timezoneId: 'UTC' });
  await context.addCookies([{ name: 'formward_session', value: hosted.session(owner), url: hosted.url, httpOnly: true, sameSite: 'Lax' }]);
  return context;
}

test('the pictures of the website', async ({ browser }) => {
  test.setTimeout(180_000);
  const hosted = await startHosted({
    organizations: [{
      name: 'Boxworks', members: [{ email: owner, role: 'owner' }],
      forms: [{ id: 'quote-request', name: 'Quote request' }, { id: 'contact', name: 'Contact' }, { id: 'open-day', name: 'Open day' }, { id: 'price-list', name: 'Price list' }],
      waitlists: [{ id: 'spring-boxes', name: 'Spring box collection', people: ['one@example.com', 'two@example.com', 'three@example.com'] }],
    }],
  });
  mkdirSync(out, { recursive: true });
  try {
    const visitor = await browser.newContext({ baseURL: hosted.url });
    for (const [n, fields] of [...asked, spam].entries()) {
      const sent = await visitor.request.post('/f/quote-request', { form: fields, headers: { 'x-forwarded-for': `203.0.113.${n + 10}` }, maxRedirects: 0 });
      expect(sent.status(), `the message of ${fields.name}`).toBe(302);
    }
    await visitor.close();
    const ids = fill(hosted);
    const at = (path: string) => hosted.at('Boxworks', path);
    const empty = await browser.newPage();
    for (const colorScheme of ['light', 'dark'] as const) {
      for (const shot of shots) {
        const context = await signedIn(browser, hosted, colorScheme, shot);
        const page = await context.newPage();
        const png = await shot.take(page, at, ids);
        writeFileSync(join(out, `${shot.name}-${colorScheme}.webp`), await encoded(empty, png, 'image/webp', 0.82));
        await context.close();
      }
    }
    // What a shared link shows: a picture that every program reads, as large as they ask for.
    const share = { name: 'share', width: 1200, height: 630, scale: 1, take: message };
    const context = await signedIn(browser, hosted, 'light', share);
    const page = await context.newPage();
    writeFileSync(join(out, 'share.jpg'), await encoded(empty, await share.take(page, at, ids), 'image/jpeg', 0.82));
    await context.close();
    await empty.close();
  } finally {
    await hosted.stop();
  }
});
