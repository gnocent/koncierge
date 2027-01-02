import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { certificatesURL, startCertificatesServer, type CertificatesServer } from './certificates-server';

// The drawing of the accounts by certificate (0.63): a box for each listener that asks for one, a name that no listener gives drawn
// dashed, the long names cut with the whole name in the bubble, nothing that overflows. It is played in both languages at 1280 and 1920 points;
// each state leaves a capture in the output folder of Playwright, never committed.
test.describe.configure({ mode: 'serial' });

test.describe('les comptes par certificat, dessinés', () => {
  test.use({ baseURL: certificatesURL });
  let server: CertificatesServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startCertificatesServer();
  });
  test.afterAll(async () => {
    await server?.stop();
  });

  for (const lang of ['fr', 'en'] as const) {
    for (const width of [1280, 1920]) {
      test(`${lang}, ${width} points`, async ({ page }, info) => {
        test.setTimeout(120_000);
        await page.setViewportSize({ width, height: 1000 });
        await login(page);
        if (lang === 'en') {
          await putLang(page, 'en');
          await page.reload();
        }
        await page.goto('/c/certs/security?tab=users');
        const cards = page.getByTestId('account-cards');
        await expect(cards).toBeVisible();
        // The block of the certificates is the one asked for: no SCRAM account on this cluster, so no switch.
        await expect(page.getByTestId('account-card').first()).toBeVisible();
        await expect(page.getByTestId('account-card-iterations')).toHaveCount(0);
        await expect(page.getByTestId('account-listener').first()).toBeVisible();
        // Each account has a box for each listener shown.
        const listeners = await page.getByTestId('account-listener').count();
        expect(listeners).toBeGreaterThan(0);
        expect(listeners).toBeLessThanOrEqual(4);
        await expect(cards).not.toContainText(/itérations|iterations/i);
        // An account whose ACLs are on a consumer group has something in its name, but no topic.
        const [noTopic, nothing] = lang === 'fr' ? ['aucun topic', 'rien à son nom'] : ['no topic', 'nothing in its name'];
        await expect(cards).toContainText(noTopic);
        await expect(cards).not.toContainText(nothing);
        // Nothing sticks out of the card.
        const box = await cards.boundingBox();
        for (const el of await page.getByTestId('account-card').all()) {
          const b = await el.boundingBox();
          expect(b!.x + b!.width).toBeLessThanOrEqual(box!.x + box!.width + 1);
        }
        await page.screenshot({ path: info.outputPath(`certificates-${lang}-${width}.png`), fullPage: false });

        // The sheet of a name that no listener gives: the CN for title, the whole name under it, a box for each listener, and the ACLs to take out.
        await page.locator('[data-testid="account-card"][data-user^="CN=facturation"]').click();
        const sheet = page.getByTestId('account-detail');
        await expect(sheet).toBeVisible();
        await expect(page.getByTestId('security-principal-name')).toHaveText('facturation');
        await expect(sheet).toContainText('CN=facturation, OU=Paiement');
        const boxes = page.getByTestId('account-detail-listener');
        expect(await boxes.count()).toBeGreaterThanOrEqual(2);
        // An operator of a cluster that allows the security actions sees both gestures on a name with ACLs, and the preview of each opens.
        await expect(page.getByTestId('user-remove-acls')).toBeVisible();
        await expect(page.getByTestId('user-copy')).toBeVisible();
        // The copy comes first: it is what the rights of such a name call for.
        expect(await page.locator('[data-testid="user-copy"], [data-testid="user-remove-acls"]').evaluateAll((l) => l.map((e) => e.getAttribute('data-testid')))).toEqual(['user-copy', 'user-remove-acls']);
        await page.getByTestId('user-remove-acls').click();
        await expect(page.getByTestId('action-panel')).toBeVisible();
        await page.getByTestId('action-cancel').click();
        await page.getByTestId('user-copy').click();
        // From the name that no certificate carries, to the whole name that Kafka gives the same certificate.
        await expect(page.getByTestId('acl-copy-from')).toHaveValue(/^User:CN=facturation, OU=Paiement/);
        await expect(page.getByTestId('acl-copy-to')).toHaveValue(/^User:CN=facturation,OU=Paiement/);
        await page.getByTestId('action-cancel').click();
        await expect(page.getByTestId('user-delete')).toHaveCount(0);
        await expect(page.getByTestId('user-password')).toHaveCount(0);
        await expect(page.getByTestId('account-detail-mechanism')).toHaveCount(0);
        expect(await sheet.evaluate((e) => e.scrollWidth <= e.clientWidth + 1)).toBe(true);
        await page.screenshot({ path: info.outputPath(`certificates-sheet-${lang}-${width}.png`), fullPage: false });

        // The same accounts as rows: the marks of the listeners take the place of the iterations.
        await page.getByTestId('security-view-table').click();
        await expect(page.getByTestId('user-row').first()).toBeVisible();
        await expect(page.getByTestId('user-listener').first()).toBeVisible();
        await expect(page.getByTestId('user-iterations')).toHaveCount(0);
        await expect(page.getByTestId('user-ou').first()).toBeVisible();
        // The rows say the same as the drawing.
        await expect(page.getByTestId('user-row').filter({ hasText: noTopic }).first()).toBeVisible();
        await expect(cards).not.toContainText(nothing);
        await page.screenshot({ path: info.outputPath(`certificates-table-${lang}-${width}.png`), fullPage: false });
      });

      // A reader of the security has neither gesture on the same name.
      test(`${lang}, ${width} points, a reader`, async ({ page }) => {
        test.setTimeout(120_000);
        await page.setViewportSize({ width, height: 1000 });
        await login(page, 'reader');
        if (lang === 'en') {
          await putLang(page, 'en');
          await page.reload();
        }
        await page.goto('/c/certs/security?tab=users');
        await page.locator('[data-testid="account-card"][data-user^="CN=facturation"]').click();
        await expect(page.getByTestId('account-detail')).toBeVisible();
        await expect(page.getByTestId('user-remove-acls')).toHaveCount(0);
        await expect(page.getByTestId('user-copy')).toHaveCount(0);
      });

      // More listeners than the cluster of the test has: the names keep their room beside their columns, and a listener says what it is.
      test(`${lang}, ${width} points, six listeners`, async ({ page }, info) => {
        test.setTimeout(120_000);
        await page.route('**/security/users?*', async (route) => {
          const res = await route.fetch();
          const body = await res.json();
          const [first] = body.listeners ?? [];
          if (first) {
            const more = ['INTERNE-PAIEMENT', 'ADMINISTRATION', 'REPLICATION', 'SECOURS'].map((name) => ({ ...first, name, inter: name === 'REPLICATION' }));
            Object.assign(more[1], { state: 'unknown', why: 'the settings of broker 3 are not read', why_code: 'unread', why_n: 3 });
            body.listeners = [...body.listeners, ...more];
          }
          await route.fulfill({ response: res, json: body });
        });
        await login(page);
        if (lang === 'en') {
          await putLang(page, 'en');
          await page.reload();
        }
        for (const across of [width, width === 1280 ? 1440 : 1600]) {
          await page.setViewportSize({ width: across, height: 1000 });
          await page.goto('/c/certs/security?tab=users');
          await expect(page.getByTestId('account-listener')).toHaveCount(4);
          await expect(page.getByTestId('account-listeners-more')).toHaveText('+ 2');
          const said = await page.getByTestId('account-cards').evaluate((card) => {
            const left = Math.min(...[...card.querySelectorAll('[data-testid="account-listener"] text')].map((e) => e.getBoundingClientRect().left));
            return [...card.querySelectorAll('[data-testid="account-card-name"], [data-testid="account-card-ou"]')].map((e) => ({ text: e.textContent ?? '', over: e.getBoundingClientRect().right - left }));
          });
          expect(said.length).toBeGreaterThan(20);
          // Koncierge does not know of the listeners added: their mark is in the legend, which has none of it otherwise.
          await expect(page.getByTestId('account-cards')).toContainText(lang === 'fr' ? 'on ne sait pas' : 'not known');
          expect(said.filter((x) => x.over > 0 || (x.text.includes('…') && x.text.length < 6)), `at ${across}`).toEqual([]);
          await page.screenshot({ path: info.outputPath(`certificates-listeners-${lang}-${across}.png`), fullPage: false });
        }
        await page.locator('[data-testid="account-listener"][data-listener="ADMINISTRATION"]').hover();
        await expect(page.locator('#tip-bubble')).toContainText(lang === 'fr' ? 'ne peut pas calculer tous les noms qu’il donne : réglages du broker 3 non lus.' : 'cannot work out all the names it gives: settings of broker 3 not read.');
      });

      // More accounts than a name each: the page is the one the server calculated, its accounts repeated under other names.
      test(`${lang}, ${width} points, a crowd`, async ({ page }, info) => {
        test.setTimeout(120_000);
        await page.setViewportSize({ width, height: 1000 });
        await page.route('**/security/users?*', async (route) => {
          const res = await route.fetch();
          const body = await res.json();
          if (body.items?.length) {
            const copies = [1, 2, 3].flatMap((k) => body.items.map((u: { name: string; cn?: string }) => ({ ...u, name: `${u.name}${k}`, ...(u.cn && { cn: `${u.cn}${k}` }) })));
            body.items = [...body.items, ...copies];
            body.total = body.items.length;
          }
          await route.fulfill({ response: res, json: body });
        });
        await login(page);
        if (lang === 'en') {
          await putLang(page, 'en');
          await page.reload();
        }
        await page.goto('/c/certs/security?tab=users');
        await expect(page.getByTestId('account-cards')).toBeVisible();
        await expect(page.getByTestId('account-zone').first()).toBeVisible();
        await expect(page.getByTestId('account-card').nth(40)).toBeVisible();
        await expect(page.getByTestId('account-card-name')).toHaveCount(0);
        // A name to review stands by its CN, in its own box.
        await expect(page.locator('[data-testid="account-card"][data-user^="CN=facturation"] text').first()).toHaveText(/facturation/);
        await page.screenshot({ path: info.outputPath(`certificates-crowd-${lang}-${width}.png`), fullPage: false });
      });
    }
  }
});
