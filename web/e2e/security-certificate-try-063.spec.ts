import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test, expect, type Page } from '@playwright/test';
import { login, putLang } from './helpers';
import { certificatesTryURL, startCertificatesServer, type CertificatesServer } from './certificates-server';

// The panel that tries a certificate (0.63): pasted text, the name each listener gives it and what that name may do. The certificates are made
// when the spec runs (openssl, in a folder of its own, removed after): none is committed. A private key never leaves the browser: no request is
// made after it is pasted, with its header or without. Each state leaves a capture in the output folder of Playwright, never committed.
test.describe.configure({ mode: 'serial' });

const openssl = (cwd: string, ...args: string[]) => execFileSync('openssl', args, { cwd, stdio: 'pipe' });
const sign = (dir: string, out: string, ...when: string[]) => openssl(dir, 'x509', '-req', '-in', 'leaf.csr', '-CA', 'ca.pem', '-CAkey', 'ca.key', '-CAcreateserial', ...when, '-out', out);

function makeCertificates() {
  const dir = mkdtempSync(path.join(tmpdir(), 'koncierge-e2e-try.'));
  openssl(dir, 'req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-keyout', 'ca.key', '-out', 'ca.pem', '-subj', '/CN=AC Partenaires 2026', '-days', '30');
  openssl(dir, 'genpkey', '-algorithm', 'ED25519', '-out', 'leaf.key');
  openssl(dir, 'req', '-new', '-key', 'leaf.key', '-subj', '/C=FR/O=Exemple/OU=Partenaires/CN=partenaire-paiement', '-out', 'leaf.csr');
  sign(dir, 'valid.pem', '-days', '4');
  sign(dir, 'expired.pem', '-not_before', '20200101000000Z', '-not_after', '20200102000000Z');
  // One that signs itself: the broker that keeps it takes it past its dates.
  openssl(dir, 'x509', '-req', '-in', 'leaf.csr', '-signkey', 'leaf.key', '-not_before', '20200101000000Z', '-not_after', '20200102000000Z', '-out', 'self.pem');
  const read = (f: string) => readFileSync(path.join(dir, f), 'utf8');
  const key = read('leaf.key');
  return { dir, valid: read('valid.pem'), expired: read('expired.pem'), self: read('self.pem'), key, keyBody: key.split('\n').filter((l) => l && !l.startsWith('-----')).join('\n') };
}

const tries = (page: Page) => {
  const seen: string[] = [];
  page.on('request', (r) => r.method() === 'POST' && r.url().includes('/security/certificate') && seen.push(r.postData() ?? ''));
  return seen;
};

test.describe("essayer un certificat, dessiné", () => {
  test.use({ baseURL: certificatesTryURL });
  let server: CertificatesServer;
  let made: ReturnType<typeof makeCertificates>;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    made = makeCertificates();
    server = await startCertificatesServer(Number(new URL(certificatesTryURL).port));
  });
  test.afterAll(async () => {
    await server?.stop();
    if (made) rmSync(made.dir, { recursive: true, force: true });
  });

  async function open(page: Page, user: string, lang: 'fr' | 'en', width: number) {
    await page.setViewportSize({ width, height: 1000 });
    await login(page, user);
    if (lang === 'en') {
      await putLang(page, 'en');
      await page.reload();
    }
    await page.goto('/c/certs/security?tab=users');
    await expect(page.getByTestId('account-card').first()).toBeVisible();
    await page.getByTestId('certificate-head-try').click();
    await expect(page.getByTestId('certificate-panel')).toBeVisible();
  }
  /** Nothing sticks out of the panel, on either side. */
  async function fits(page: Page) {
    const panel = await page.getByTestId('certificate-panel').boundingBox();
    const over = await page.getByTestId('certificate-panel').evaluate((el) => el.scrollWidth - el.clientWidth);
    expect(over).toBeLessThanOrEqual(1);
    for (const el of await page.getByTestId('certificate-out').all()) {
      const b = await el.boundingBox();
      expect(b!.x + b!.width).toBeLessThanOrEqual(panel!.x + panel!.width + 1);
    }
    // A sentence of two lines makes its box higher: no box goes over the next one.
    const boxes = await page.getByTestId('certificate-out').evaluateAll((l) => l.map((e) => e.getBoundingClientRect()).map((r) => [r.top, r.bottom]));
    for (let i = 1; i < boxes.length; i++) expect(boxes[i][0]).toBeGreaterThanOrEqual(boxes[i - 1][1]);
  }

  for (const lang of ['fr', 'en'] as const) {
    for (const width of [1280, 1440, 1920]) {
      test(`${lang}, ${width} points : un certificat valable, un périmé, une clé`, async ({ page }, info) => {
        test.setTimeout(180_000);
        await open(page, 'reader', lang, width);
        const sent = tries(page);
        // Whatever is not a reading: a private key must make none.
        const writes: string[] = [];
        page.on('request', (r) => r.method() !== 'GET' && writes.push(`${r.method()} ${r.url()}`));
        const input = page.getByTestId('certificate-input');

        // A valid certificate: the name of each listener, and what that name may do.
        await input.fill(`around-it-before\n${made.valid}around-it-after\n`);
        await page.getByTestId('certificate-try').click();
        await expect(page.getByTestId('certificate-result')).toHaveAttribute('data-state', 'valid');
        await expect(page.getByTestId('certificate-listener')).toHaveCount(2);
        // PROD keeps the whole name, cut in the middle here; PARTENAIRES keeps the CN alone.
        await expect(page.getByTestId('certificate-out').first()).toContainText('CN=partenaire-p');
        await expect(page.getByTestId('certificate-out').last()).toContainText('partenaire-paiement');
        // What each listener says of the name it gives, and the rights of the name: PROD gives the whole name by DEFAULT, PARTENAIRES its rule.
        const listenersBox = page.getByTestId('certificate-listener');
        await expect(listenersBox.first()).toContainText(lang === 'fr' ? 'le nom entier' : 'the whole name');
        await expect(listenersBox.first()).not.toContainText(/règle 1|rule 1/);
        await expect(listenersBox.last()).toContainText(lang === 'fr' ? /règle \d+, le CN seul/ : /rule \d+, the CN alone/);
        await expect(page.getByTestId('certificate-out').first()).toContainText(/sans ACL|no ACL/);
        await expect(page.getByTestId('certificate-out').last()).toContainText(/\d+ ACL/);
        // What comes from « User:* » or from the setting of the brokers is open to everyone: said so, in no word of Kafka.
        await expect(page.getByTestId('certificate-result')).not.toContainText('User:*');
        await expect(page.getByTestId('certificate-settings')).toBeVisible();
        // Four days: its hours count. The one of 2020 below is told by its year.
        const dates = page.getByTestId('certificate-dates');
        await expect(dates).toContainText(/\d\d:\d\d.*\d\d:\d\d/);
        await fits(page);
        await page.screenshot({ path: info.outputPath(`certificate-try-valid-${lang}-${width}.png`) });
        // Changing the text takes the answer away: no rights stay beside another certificate.
        await input.fill(made.valid + '\n');
        await expect(page.getByTestId('certificate-result')).toHaveCount(0);
        await page.getByTestId('certificate-try').click();
        await expect(page.getByTestId('certificate-result')).toHaveAttribute('data-state', 'valid');
        // Only the certificate went: what stood around it did not.
        expect(sent).toHaveLength(2);
        expect(JSON.parse(sent[0]).certificate).toContain('BEGIN CERTIFICATE');
        expect(sent[0]).not.toContain('around-it');

        // An expired one: every listener refuses, no right is said.
        await input.fill(made.expired);
        await page.getByTestId('certificate-try').click();
        await expect(page.getByTestId('certificate-result')).toHaveAttribute('data-state', 'expired');
        await expect(page.getByTestId('certificate-out').first()).toHaveAttribute('data-tint', 'bad');
        await expect(page.getByTestId('certificate-out').last()).toHaveAttribute('data-tint', 'bad');
        await expect(page.getByTestId('certificate-settings')).toHaveCount(0);
        await expect(dates).toContainText('2020');
        await expect(dates).not.toContainText(/\d\d:\d\d/);
        await fits(page);
        await page.screenshot({ path: info.outputPath(`certificate-try-expired-${lang}-${width}.png`) });

        // Past its dates but signed by itself: its rights are said, and why its dates do not count.
        await input.fill(made.self);
        await page.getByTestId('certificate-try').click();
        await expect(page.getByTestId('certificate-self-signed')).toBeVisible();
        await expect(page.getByTestId('certificate-out').first()).not.toHaveAttribute('data-tint', 'bad');
        await fits(page);
        await page.screenshot({ path: info.outputPath(`certificate-try-self-${lang}-${width}.png`) });
        const before = sent.length;
        const writesBefore = writes.length;

        // A private key behind a certificate: the field is emptied, nothing goes. Nor does a key without its header.
        await input.fill(`${made.valid}\n${made.key}`);
        await expect(page.getByTestId('certificate-key')).toBeVisible();
        await expect(input).toHaveValue('');
        await page.screenshot({ path: info.outputPath(`certificate-try-key-${lang}-${width}.png`) });
        await input.fill(made.keyBody);
        await page.getByTestId('certificate-try').click();
        await expect(page.getByTestId('certificate-missing')).toBeVisible();
        // The field of a key is emptied at once: there is nothing left to try.
        await input.fill(made.key);
        await expect(input).toHaveValue('');
        await expect(page.getByTestId('certificate-try')).toBeDisabled();
        await expect(page.getByTestId('certificate-key')).toBeVisible();
        expect(sent).toHaveLength(before);
        // Not one request but readings leaves after a key.
        expect(writes.slice(writesBefore)).toEqual([]);
      });
    }
  }

  // The brokers of the test all have the same rules: the answer of the server is changed into one where they have not.
  for (const lang of ['fr', 'en'] as const) {
    test(`${lang} : quand les brokers ne donnent pas le même nom, la bulle dit ce que chacun en fait`, async ({ page }) => {
      test.setTimeout(120_000);
      let refused = false;
      await page.route('**/security/certificate', async (route) => {
        const res = await route.fetch();
        const body = await res.json();
        for (const l of body.listeners) {
          delete l.access;
          delete l.principal;
          Object.assign(l, refused ? { state: 'refused' } : l.name === 'PROD'
            ? { state: 'unknown', differs: true, why: 'the brokers do not agree', why_code: 'disagree', by_broker: [{ brokers: [0, 1, 2], state: 'named', principal: 'partenaire-paiement' }, { brokers: [3, 5], state: 'refused' }, { brokers: [4], state: 'unknown', why: 'asks for no certificate', why_code: 'no_cert' }] }
            : { state: 'unknown', differs: true, why: 'no certificate was found that gets this name', why_code: 'unproven' });
        }
        await route.fulfill({ response: res, json: body });
      });
      await open(page, 'reader', lang, 1280);
      await page.getByTestId('certificate-input').fill(made.valid);
      await page.getByTestId('certificate-try').click();
      // Settings that differ are no name that differs: each listener says its own.
      await expect(page.locator('[data-testid="certificate-out"][data-listener="PROD"]')).toContainText(lang === 'fr' ? 'les brokers ne donnent pas tous le même nom' : 'the brokers do not all give the same name');
      await expect(page.locator('[data-testid="certificate-out"][data-listener="PARTENAIRES"]')).toContainText(lang === 'fr' ? 'nom non calculable' : 'name cannot be worked out');
      await page.locator('[data-testid="certificate-out"][data-listener="PROD"]').hover();
      await expect(page.locator('#tip-bubble')).toHaveText(
        lang === 'fr'
          ? 'brokers 0-2 : partenaire-paiement\nbrokers 3, 5 : refusé, aucune règle ne couvre ce nom\nbroker 4 : ne demande pas de certificat'
          : 'brokers 0-2: partenaire-paiement\nbrokers 3, 5: refused, no rule covers this name\nbroker 4: asks for no certificate',
        { useInnerText: true },
      );
      await page.locator('[data-testid="certificate-out"][data-listener="PARTENAIRES"]').hover();
      await expect(page.locator('#tip-bubble')).toHaveText(lang === 'fr' ? /^rien ne prouve qu’un certificat reçoive ce nom/ : /^nothing proves that a certificate gets this name/);
      // Refused by the rules of every listener, it has no use for what the brokers open.
      await expect(page.getByTestId('certificate-settings')).toBeVisible();
      refused = true;
      await page.getByTestId('certificate-input').fill(made.valid + '\n');
      await page.getByTestId('certificate-try').click();
      await expect(page.locator('[data-testid="certificate-out"][data-tint="bad"]')).toHaveCount(2);
      await expect(page.getByTestId('certificate-settings')).toHaveCount(0);
    });
  }

  test('le bouton de tête est là pour un lecteur, et le détail d’un compte y mène', async ({ page }) => {
    test.setTimeout(120_000);
    await open(page, 'reader', 'fr', 1280);
    await page.getByTestId('certificate-close').click();
    await expect(page.getByTestId('certificate-panel')).toHaveCount(0);
    await page.getByTestId('account-card').first().click();
    await page.getByTestId('account-try').click();
    await expect(page.getByTestId('certificate-input')).not.toHaveValue('');
    await expect(page.getByTestId('certificate-panel')).toBeVisible();
  });
});
