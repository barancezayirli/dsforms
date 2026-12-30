import { desk, narrow, phone } from './support/expect.ts';
import { expect, test } from './support/hosted.ts';

// The legal pages of the hosted service (T63 of phase 6: LCH-AC3), as somebody goes through them who is not signed in. How
// each looks at every width, in light and dark, by axe and with the keyboard is in every-service-page.spec.ts; what they
// say and which places lead to them in hosted_legal_test.go. The words are those of web.legal in planning/design/batch-6.

const four = [['/terms', 'Terms'], ['/privacy', 'Privacy'], ['/acceptable-use', 'Acceptable use'], ['/data', 'Who is responsible for the data']] as const;

test.describe('without a script', () => {
  test.use({ javaScriptEnabled: false, viewport: phone });
  test('LCH-AC3: from signing up to the terms, and from each of the pages to the next', async ({ page }) => {
    await page.goto('/signup');
    await expect(page.getByRole('main').locator('a[href="/privacy"]'), 'E20: beside the box').toHaveCount(1);
    await expect(page.getByRole('main').locator('label a[href="/privacy"]'), 'E20: and nothing that one agrees to').toHaveCount(0);
    await page.goto((await page.getByRole('main').getByRole('link', { name: 'terms', exact: true }).getAttribute('href'))!);
    const list = page.getByRole('navigation', { name: 'Legal pages' });
    for (const [n, [path, title]] of four.entries()) {
      await expect(page).toHaveURL(path);
      await expect(page.getByRole('heading', { level: 1, name: title, exact: true })).toBeVisible();
      await expect(list.locator('[aria-current=page]')).toHaveText(title);
      if (four[n + 1]) await list.getByRole('link', { name: four[n + 1]![1], exact: true }).click();
    }
  });
});

test('LCH-AC3: the list of the four stands left of the text on a computer, and above it on a phone', async ({ page }) => {
  for (const [path] of four) {
    for (const size of [desk, phone, narrow]) {
      await page.setViewportSize(size);
      await page.goto(path);
      const list = (await page.getByRole('navigation', { name: 'Legal pages' }).boundingBox())!;
      const text = (await page.getByRole('article').boundingBox())!;
      const where = `${path} at ${size.width} px`;
      if (size === desk) {
        expect(list.x + list.width, where).toBeLessThanOrEqual(text.x);
        expect(Math.abs(list.y - text.y), `${where}: both begin at the top`).toBeLessThan(40);
        // A line of a long text is read best where the eye finds the next one.
        expect(text.width, `${where}: the lines`).toBeLessThanOrEqual(800);
      } else {
        expect(list.y + list.height, where).toBeLessThanOrEqual(text.y);
        expect(text.width, `${where}: the lines`).toBeGreaterThan(size.width * 0.8);
      }
    }
  }
});
