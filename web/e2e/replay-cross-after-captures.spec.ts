import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { domain, prefs, screen } from './frame-helpers';

// After the captures of v14 (second series), in the setup of replay-cross.spec.ts (web/e2e/serve.sh): `atelier` (open to actions,
// with a Schema Registry, lists no family) replays onto `relais` (no registry, submits the messages). `croise` operates both, `solo`
// operates `atelier` alone and does not list `relais`, `admin` operates both and decides.
//
// Run after approvals.spec.ts, which expects `atelier` to have no request yet (no tab): the name of this file sorts after it.
const source = 'atelier';
const into = 'relais';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

async function as(page: Page, user: string) {
  await page.context().clearCookies();
  await login(page, user);
}

async function make(page: Page, cluster: string, body: Record<string, unknown>) {
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
  expect(r.ok(), await r.text()).toBe(true);
}

/** As `croise`, a replay of a topic of `atelier` onto a topic of `relais`, submitted: gives the number of the request. */
async function ask(page: Page): Promise<number> {
  await as(page, 'croise');
  const from = unique('apres-src');
  const to = unique('apres-dst');
  await make(page, source, { kind: 'topic.create', topic: from, partitions: 1, replication: 3 });
  await make(page, source, { kind: 'message.produce', topic: from, partition: 0, key: 'k', value: 'v' });
  await make(page, into, { kind: 'topic.create', topic: to, partitions: 1, replication: 3 });
  const body = { kind: 'topic.replay', topic: from, target: to, target_cluster: into };
  const plan = await (await actionCall(page, 'plan', body, source)).json();
  const sent = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, source);
  expect(sent.status(), await sent.text()).toBe(202);
  return (await sent.json()).approval.id;
}

test('an operator of the source alone reads the name of the other cluster, not its id, and which cluster has no registry', async ({ page }) => {
  const id = await ask(page);
  await as(page, 'solo');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-detail')).toBeVisible();
  // `relais` is not among the clusters of this account: its name comes with the request.
  await expect(page.getByTestId('approval-required')).toHaveText('Exigée par la famille messages de Relais.');
  await expect(page.getByTestId('approval-own')).toHaveText('Une autre personne opérateur d’Atelier et de Relais doit l’approuver.');
  const asked = page.getByTestId('approval-asked-warning-schema_ids_untranslated');
  // The target has no registry: said of it, with the names, and not "the registry of the other cluster".
  await expect(asked).toContainText('Relais n’a pas de registre de schémas : les messages encodés par celui d’Atelier y seront copiés tels quels, sans pouvoir y être décodés');
  await expect(asked).not.toContainText(/\brelais\b/);
  await expect(asked).not.toContainText('l’autre cluster');

  // In English, the same, with the elision of the language.
  await prefs(page).lang('en');
  try {
    await expect(page.getByTestId('approval-required')).toHaveText('Required by the messages family of Relais.');
    await expect(asked).toContainText('Relais has none: the messages encoded by the registry of Atelier will be copied there as they are');
  } finally {
    await prefs(page).lang('fr');
  }

  // The other side: the source has no registry and the target has one.
  await page.route(`**/api/v1/clusters/${source}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    for (const plan of [d.preview, d.preview_now]) for (const n of plan?.warnings ?? []) if (n.code === 'schema_ids_untranslated') n.side = 'source';
    await route.fulfill({ response, json: d });
  });
  await page.reload();
  await expect(asked).toContainText('Atelier n’a pas de registre de schémas, et Relais en a un');
  await expect(asked).not.toContainText('n’a pas de registre de schémas : les messages encodés');
  await page.unroute(`**/api/v1/clusters/${source}/approvals/${id}`);

  // Leaves nothing pending.
  await as(page, 'admin');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await page.getByTestId('approval-refuse-reason').fill('Test fini');
  await page.getByTestId('approval-refuse').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'refused');
});

test('on a cluster that lists no family, the tab of the requests stays once the request is decided, and the page keeps it', async ({ page }) => {
  const id = await ask(page);
  await as(page, 'admin');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await page.getByTestId('approval-refuse-reason').fill('Test fini');
  await page.getByTestId('approval-refuse').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'refused');
  // Decided, and the tab is still there, active, with no count: the request is reachable.
  await domain(page, 'exploitation');
  const tab = page.getByTestId('tab-approvals');
  await expect(tab).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('tab-approvals-count')).toHaveCount(0);
  await page.goto(`/c/${source}`);
  await domain(page, 'exploitation');
  await screen(page, 'tab-approvals'); // the entries are behind « Écran ▾ » where the page has panes (v34)
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'refused');

  // Whatever the summary says (the requests were purged, say), the page of the requests keeps its tab while one is on it.
  await page.route('**/api/v1/clusters', async (route) => {
    const response = await route.fetch();
    const list = await response.json();
    for (const c of list.items) if (c.id === source) delete c.approval_requests;
    await route.fulfill({ response, json: list });
  });
  await page.goto(`/c/${source}/approvals`);
  await domain(page, 'exploitation');
  await expect(page.getByTestId('tab-approvals')).toHaveAttribute('aria-current', 'page');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('tab-approvals')).toHaveAttribute('aria-current', 'page');
  await page.goto(`/c/${source}`);
  await domain(page, 'exploitation');
  await expect(page.getByTestId('tab-approvals')).toHaveCount(0);
});
