import { expect, test } from './support/hosted.ts';

// The page after a deletion leads on with the name of another organization, which may be 60 letters and no blank (T29).
const [jon, ada] = ['jon@example.com', 'ada@example.com'];
const long = 'Donaudampf'.repeat(6);
test.use({ holds: { organizations: [
  { name: 'Acme', members: [{ email: jon, role: 'owner' }], forms: [], waitlists: [] },
  { name: long, members: [{ email: ada, role: 'owner' }, { email: jon, role: 'member' }], forms: [], waitlists: [] },
] } });

test('GRD-AC31: a long name breaks inside the button that leads on', async ({ browserOf, hosted }) => {
  const page = await (await browserOf(jon)).newPage();
  await page.goto(hosted.at('Acme', '/admin/organization/delete'));
  await page.getByRole('textbox').fill('Acme');
  await page.getByRole('button', { name: 'Delete everything' }).click();
  const on = page.getByRole('link', { name: `Go to ${long}` });
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 800 });
    await expect(on).toBeVisible();
    expect(await on.evaluate((el) => el.scrollWidth - el.clientWidth), `words beside the button at ${width}`).toBe(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), `sideways at ${width}`).toBeLessThanOrEqual(0);
  }
});
