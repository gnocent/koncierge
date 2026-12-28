import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The login page in OIDC mode: one link to the provider, the rescue account folded below it, and the message of each return code of
// the provider (/login?error=<code>). The session is intercepted (mode oidc, no session) and so is the provider route, which is never
// called: nothing here depends on a provider or on the clock.

const SHORT = 'https://sso.example.org';
const LONG = 'https://identite.groupe-industriel-europe-de-l-ouest.example.org/realms/production-kafka-de-la-zone-nord';

async function open(page: Page, query = '', issuer = SHORT) {
  await page.route('**/api/v1/session', (route) => route.fulfill({ json: { mode: 'oidc', authenticated: false, oidc_issuer: issuer } }));
  await page.goto('/login' + query);
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
}

const button = (page: Page) => page.getByTestId('login-oidc-button');

test('the button is a link to the provider route, named by the provider host', async ({ page }) => {
  await open(page);
  await expect(button(page)).toHaveAttribute('href', '/api/v1/login/oidc');
  await expect(button(page)).toContainText('Se connecter');
  await expect(button(page)).toContainText('avec sso.example.org');
  await expect(page.getByRole('alert')).toHaveCount(0);
});

test('the rescue form is folded, then opens', async ({ page }) => {
  await open(page);
  await expect(page.getByLabel('Utilisateur')).toBeHidden();
  await page.getByText('Compte de secours').click();
  await expect(page.getByLabel('Utilisateur')).toBeVisible();
  await expect(page.getByLabel('Mot de passe')).toBeVisible();
});

test('a long provider address is cut and keeps the height of the button', async ({ page }) => {
  await open(page);
  const short = (await button(page).boundingBox())!;
  await page.unroute('**/api/v1/session');
  await open(page, '', LONG);
  const long = (await button(page).boundingBox())!;
  expect(long.height).toBe(short.height);
  await expect(button(page)).toHaveAttribute('title', /realms\/production-kafka-de-la-zone-nord/);
  const who = button(page).locator('.who');
  expect(await who.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
});

const CASES: { code: string; message: string; label: string; href: string; rescueOpen: boolean }[] = [
  { code: 'denied', message: 'Votre compte n’a pas accès à Koncierge. Il n’appartient à aucun des groupes autorisés. Demandez l’accès à l’administrateur de la plateforme.', label: 'Se connecter avec un autre compte', href: '/api/v1/login/oidc?other=1', rescueOpen: false },
  { code: 'account', message: 'Ce compte ne peut pas ouvrir de session dans Koncierge. Essayez avec un autre compte, ou demandez à l’administrateur de la plateforme.', label: 'Se connecter avec un autre compte', href: '/api/v1/login/oidc?other=1', rescueOpen: false },
  { code: 'cancelled', message: 'La connexion a été annulée chez le fournisseur d’identité. Rien n’a été ouvert : vous pouvez recommencer quand vous voulez.', label: 'Réessayer avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: false },
  { code: 'provider', message: 'Le fournisseur d’identité ne répond pas. Réessayez dans un instant, ou passez par le compte de secours.', label: 'Réessayer avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: true },
  { code: 'flow', message: 'Cette connexion n’est plus valable. Elle a pris trop de temps, ou une autre a été commencée dans un autre onglet. Recommencez ici.', label: 'Réessayer avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: false },
  { code: 'state', message: 'Cette connexion n’est plus valable. Elle a pris trop de temps, ou une autre a été commencée dans un autre onglet. Recommencez ici.', label: 'Réessayer avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: false },
  { code: 'token', message: 'La réponse du fournisseur d’identité n’a pas pu être vérifiée. Rien n’a été ouvert. Le détail est dans le journal de Koncierge, pour l’administrateur.', label: 'Se connecter avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: true },
  { code: 'failed', message: 'La connexion n’a pas abouti. Réessayez ; si cela continue, passez par le compte de secours ou prévenez l’administrateur de la plateforme.', label: 'Se connecter avec sso.example.org', href: '/api/v1/login/oidc', rescueOpen: true },
];

for (const c of CASES) {
  test(`the return code ${c.code} gives its message and its button`, async ({ page }) => {
    await open(page, `?error=${c.code}`);
    await expect(page.getByRole('alert')).toHaveText(c.message);
    await expect(button(page)).toHaveText(new RegExp(c.label.replace(/\s+/g, '\\s*')));
    await expect(button(page)).toHaveAttribute('href', c.href);
    if (c.rescueOpen) await expect(page.getByLabel('Utilisateur')).toBeVisible();
    else await expect(page.getByLabel('Utilisateur')).toBeHidden();
  });
}

for (const raw of ['inconnu', '<script>', '%3Cscript%3Ealert(1)%3C%2Fscript%3E', 'denied%20x']) {
  test(`an unknown code (${raw}) is shown as the generic failure, never as it is`, async ({ page }) => {
    await open(page, `?error=${raw}`);
    await expect(page.getByRole('alert')).toHaveText(CASES.find((c) => c.code === 'failed')!.message);
    const text = await page.locator('body').innerText();
    expect(text).not.toContain('inconnu');
    expect(text).not.toContain('script');
    expect(text).not.toContain('denied');
  });
}

// The menu of the account when the session comes from the provider: the real session of the e2e server is completed with the fields
// the provider gives. The end of the session is a fixed date, compared with the text of the same function as the interface.

const UNTIL = Date.UTC(2026, 11, 19, 20, 12);

async function openMenu(page: Page, extra: Record<string, unknown> | null) {
  await login(page, 'alice');
  if (extra) {
    await page.route('**/api/v1/session', async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, ...extra } });
    });
    await page.reload();
  }
  await page.locator('summary[aria-label="Compte"]').click();
  await expect(page.getByTestId('menu-who')).toBeVisible();
}

const SSO = { signed_in_by: 'oidc', oidc_issuer: 'https://sso.example.org/realms/prod', role_group: 'kafka-ops', cluster_roles: [{ cluster: 'Demo', role: 'reader', group: 'kafka-readers' }], expires_ms: UNTIL };

test('the account menu says who signed the person in, what gave the role, the clusters that differ and the end of the session', async ({ page }) => {
  await openMenu(page, SSO);
  await expect(page.getByTestId('menu-origin-issuer')).toContainText('Connectée par');
  await expect(page.getByTestId('menu-origin-issuer')).toContainText('sso.example.org');
  await expect(page.getByTestId('menu-origin-issuer').locator('span').last()).toHaveAttribute('title', 'https://sso.example.org/realms/prod');
  await expect(page.getByTestId('menu-origin-group')).toContainText('Rôle donné par le groupe');
  await expect(page.getByTestId('menu-origin-group')).toContainText('kafka-ops');
  await expect(page.getByTestId('menu-origin-cluster')).toHaveCount(1);
  await expect(page.getByTestId('menu-origin-cluster')).toContainText('Sur le cluster Demo');
  await expect(page.getByTestId('menu-origin-cluster')).toContainText('lecteur, par');
  await expect(page.getByTestId('menu-origin-cluster')).toContainText('kafka-readers');
  const text = await page.getByTestId('menu-origin-until').innerText();
  const expected = await page.evaluate((ms) => {
    const d = new Date(ms);
    const date = d.toLocaleDateString('fr-FR', { month: '2-digit', day: '2-digit' });
    const time = d.toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' });
    return `${date} à ${time}`;
  }, UNTIL);
  expect(text.replace(/\s+/g, ' ')).toContain('Session jusqu’au');
  expect(text.replace(/\s+/g, ' ')).toContain(expected);
  await expect(page.getByRole('button', { name: 'Se déconnecter' })).toBeVisible();
});

test('a line whose data is missing is not shown', async ({ page }) => {
  await openMenu(page, { signed_in_by: 'oidc', oidc_issuer: '', role_group: '', cluster_roles: [], expires_ms: 0 });
  await expect(page.getByTestId('menu-origin-issuer')).toHaveCount(0);
  await expect(page.getByTestId('menu-origin-group')).toHaveCount(0);
  await expect(page.getByTestId('menu-origin-cluster')).toHaveCount(0);
  await expect(page.getByTestId('menu-origin-until')).toHaveCount(0);
  const text = await page.locator('.menu').innerText();
  expect(text).not.toContain('undefined');
});

test('past three clusters the menu says "et N autres", and a long group is cut with its whole name in the title', async ({ page }) => {
  const long = 'groupe-des-operateurs-de-la-production-kafka-de-la-zone-nord-et-ouest';
  const roles = ['A', 'B', 'C', 'D', 'E'].map((c) => ({ cluster: c, role: 'operator', group: long }));
  await openMenu(page, { ...SSO, cluster_roles: roles });
  await expect(page.getByTestId('menu-origin-cluster')).toHaveCount(3);
  await expect(page.getByTestId('menu-origin-more')).toHaveText('et 2 autres');
  const cut = page.getByTestId('menu-origin-cluster').first().locator('.cut');
  await expect(cut).toHaveAttribute('title', long);
  expect(await cut.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
});

test('in local mode, and for the rescue account, the menu has none of those lines', async ({ page }) => {
  await openMenu(page, null);
  await expect(page.getByTestId('menu-origin')).toHaveCount(0);
  await page.getByRole('button', { name: 'Se déconnecter' }).waitFor();
  await page.unroute('**/api/v1/session').catch(() => {});
  await page.route('**/api/v1/session', async (route) => {
    const real = await (await route.fetch()).json();
    await route.fulfill({ json: { ...real, mode: 'oidc', signed_in_by: 'rescue', oidc_issuer: 'https://sso.example.org' } });
  });
  await page.reload();
  await page.locator('summary[aria-label="Compte"]').click();
  await expect(page.getByTestId('menu-origin')).toHaveCount(0);
});
