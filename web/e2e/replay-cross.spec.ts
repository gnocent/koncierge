import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { domain, view } from './frame-helpers';
import { topicAct } from './donnees-helpers';

// The replay of a range onto a topic of another cluster: from `atelier` (open to actions, with a Schema
// Registry) to `relais` (open to actions, no registry, that submits the messages to a second operator),
// web/e2e/serve.sh. `croise` operates both, `solo` operates `atelier` alone, `admin` operates both and decides.
// Every test makes the topics it works on, under names used once.
const source = 'atelier';
const into = 'relais';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

const confirm = (page: Page) => page.getByTestId('action-confirm');

/** Signs in as another account on the same page: the session goes, the next one opens. */
async function as(page: Page, user: string) {
  await page.context().clearCookies();
  await login(page, user);
}

async function make(page: Page, cluster: string, body: Record<string, unknown>) {
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
  expect(r.ok(), await r.text()).toBe(true);
}

/** A topic of `atelier` with twelve messages, every other one "keep". */
async function newSource(page: Page) {
  const topic = unique('croise-src');
  await make(page, source, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  for (let i = 0; i < 12; i++) await make(page, source, { kind: 'message.produce', topic, partition: i % 3, key: `k${i % 4}`, value: `v${i}-${i % 2 === 0 ? 'keep' : 'drop'}` });
  return topic;
}

async function newTarget(page: Page) {
  const topic = unique('croise-dst');
  await make(page, into, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  return topic;
}

/** How many messages a topic of `relais` holds, partition by partition, counted from the topic itself. */
async function endsOf(page: Page, topic: string): Promise<number[]> {
  return Promise.all(
    [0, 1, 2].map(async (p) => {
      const r = await page.request.get(`/api/v1/clusters/${into}/topics/${topic}/messages?partition=${p}&offset=0&limit=100`);
      return ((await r.json()).items ?? []).length as number;
    }),
  );
}

test('onto another cluster: the target cluster in blocks, the topics of that cluster, the preview says where and what is not translated, the request goes to the second operator, who runs it', async ({ page }) => {
  await login(page, 'croise');
  const from = await newSource(page);
  const to = await newTarget(page);

  await page.goto(`/c/${source}/t/${from}?tab=placement`);
  await topicAct(page, 'topic-replay-action');

  // Blocks: this cluster by default, and the other cluster where the caller operates too, tagged with the approval.
  await expect(page.getByTestId('replay-cluster')).toBeVisible();
  await expect(page.getByTestId(`replay-cluster-${source}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`replay-cluster-${into}`)).toContainText('approbation');
  // Banc and the others are not offered: no role there, or closed to actions.
  await expect(page.locator('[data-testid^="replay-cluster-"]')).toHaveCount(2);
  // The topics of this cluster, then those of the other one, and the choice goes with the cluster.
  await expect(page.getByTestId(`replay-target-${from}`)).toBeVisible();
  await expect(page.getByTestId(`replay-target-${to}`)).toHaveCount(0);
  await page.getByTestId(`replay-cluster-${into}`).click();
  await expect(page.getByTestId(`replay-cluster-${into}`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`replay-target-${to}`)).toBeVisible();
  await expect(page.getByTestId(`replay-target-${from}`)).toHaveCount(0);
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId(`replay-cluster-${source}`).click();
  await expect(page.getByTestId('action-preview-button')).toBeDisabled(); // the topic was of the other cluster
  await page.getByTestId(`replay-cluster-${into}`).click();
  await page.getByTestId(`replay-target-${to}`).click();
  await page.getByTestId('replay-value').fill('KEEP');
  await page.getByTestId('action-preview-button').click();

  // The preview: six messages, to the cluster and the topic, the ids of schema said in words, the approval by the target.
  await expect(page.getByTestId('plan-replay-total')).toContainText('6 messages à rejouer');
  await expect(page.getByTestId('plan-replay-target')).toHaveText(`${into}/${to}`);
  await expect(page.getByTestId('action-warning-schema_ids_untranslated')).toContainText('ne sont pas traduits');
  await expect(page.getByTestId('action-warning-schema_ids_untranslated')).toContainText('Relais');
  await expect(page.getByTestId('approval-note')).toHaveCount(0); // atelier lists no family
  await expect(page.getByTestId('approval-note-target')).toContainText('Sur Relais, les actions de messages demandent l’accord d’un second opérateur.');
  await expect(confirm(page)).toHaveText('Soumettre pour approbation');
  await page.getByTestId('action-typed').fill(to);
  await page.getByTestId('approval-reason').fill('Recette du relais');
  await confirm(page).click();

  // A request, nothing produced; it is listed under the source, which has no family of its own.
  await expect(page.getByTestId('approval-sent')).toContainText('en attente de l’accord d’un second opérateur');
  const link = page.getByTestId('approval-sent-link');
  await expect(link).toHaveAttribute('href', new RegExp(`^/c/${source}/approvals\\?approval=\\d+$`));
  const id = Number(/approval=(\d+)/.exec((await link.getAttribute('href')) ?? '')?.[1]);
  expect(await endsOf(page, to)).toEqual([0, 0, 0]);
  await link.click();
  await expect(page.getByTestId('approval-detail')).toBeVisible();
  await expect(page.getByTestId('approval-approve')).toHaveCount(0); // the author does not decide
  await page.goto(`/c/${source}`);
  await domain(page, 'exploitation');
  // The line of the screens may be folded under « Écran ▾ » at this width (v34): the entry is then there once the menu is open.
  const approvals = page.getByTestId('tab-approvals');
  const folded = page.getByTestId('menu-band').locator('button[aria-haspopup]').first();
  await expect(approvals.or(folded).first()).toBeVisible(); // the band of the domain is drawn after the click
  if (!(await approvals.isVisible())) await folded.click();
  await expect(approvals).toBeVisible();

  // An operator of both decides: the replay starts, and the messages arrive on the topic of the other cluster.
  await as(page, 'admin');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-now').getByTestId('plan-replay-target')).toHaveText(`${into}/${to}`);
  await page.getByTestId('approval-typed').fill(to);
  await page.getByTestId('approval-approve').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'executed');

  // The job is listed under the source, its target said with its cluster, and it runs to its end.
  await page.goto(`/c/${source}/replays`);
  await view(page, 'replays-view-table');
  // v34: with no `job=` no replay is open, the column holds « Que faire ? »: the row is read, its link followed, and the sheet is read in the column.
  await expect(page.getByTestId('replay-job')).toHaveCount(0);
  await expect(page.getByTestId('replays-list')).toContainText(`${into}/${to}`);
  await page.getByTestId('replays-list').getByRole('link').first().click();
  await expect(page).toHaveURL(/job=\d+/);
  await expect(page.getByTestId('replay-target')).toHaveText(`${into}/${to}`);
  await expect(page.getByTestId('replay-job')).toHaveAttribute('data-state', 'done', { timeout: 30_000 });
  await expect(page.getByTestId('replay-messages').locator('b')).toHaveAttribute('data-done', '6');
  await expect.poll(() => endsOf(page, to), { timeout: 15_000 }).toEqual([2, 2, 2]);

  // They read in the Messages tab of the other cluster.
  await page.goto(`/c/${into}/t/${to}?tab=messages&partition=0&offset=0`);
  await page.getByTestId('messages-read').click();
  await expect(page.locator('[data-testid^="message-row-"]').first()).toContainText('keep');
});

test('the request of a replay onto another cluster says which family of which cluster asks for it, and to whom it falls; the warning is in both previews', async ({ page }) => {
  await login(page, 'croise');
  const from = await newSource(page);
  const to = await newTarget(page);
  const body = { kind: 'topic.replay', topic: from, target: to, target_cluster: into };
  const plan = await (await actionCall(page, 'plan', body, source)).json();
  const sent = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, source);
  expect(sent.status(), await sent.text()).toBe(202);
  const id = (await sent.json()).approval.id;

  // The author: both clusters are named in the sentence, and the family that asks for it is the one of the target.
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-required')).toHaveText('Exigée par la famille messages de Relais.');
  await expect(page.getByTestId('approval-own')).toHaveText('Une autre personne opérateur d’Atelier et de Relais doit l’approuver.');
  // The preview kept at the request says that the ids of schema are not translated, without an id of its own.
  const asked = page.getByTestId('approval-asked-warning-schema_ids_untranslated');
  await expect(asked).toContainText('ne sont pas traduits');
  await expect(asked).toContainText('Relais');
  await expect(asked).not.toContainText('100231');
  // `relais` has no registry, `atelier` has one: not "the registries are not the same".
  await expect(asked).toContainText('Un seul des deux clusters a un registre de schémas');

  // The approver reads the warning in the two previews.
  await as(page, 'admin');
  await page.goto(`/c/${source}/approvals?approval=${id}`);
  await expect(page.getByTestId('approval-required')).toHaveText('Exigée par la famille messages de Relais.');
  await expect(page.getByTestId('approval-own')).toHaveCount(0);
  await expect(page.getByTestId('approval-asked-warning-schema_ids_untranslated')).toBeVisible();
  await expect(page.getByTestId('approval-warning-schema_ids_untranslated')).toBeVisible();
  // Two registries that are not the same (no `:one_side` after the cluster): said as such, with the name elided as is due.
  await page.route(`**/api/v1/clusters/${source}/approvals/${id}`, async (route) => {
    const response = await route.fetch();
    const d = await response.json();
    for (const plan of [d.preview, d.preview_now]) for (const n of plan.warnings) if (n.code === 'schema_ids_untranslated') n.detail = into;
    await route.fulfill({ response, json: d });
  });
  await page.reload();
  await expect(page.getByTestId('approval-warning-schema_ids_untranslated')).toContainText('Les registres de schémas des deux clusters ne sont pas les mêmes');
  await expect(page.getByTestId('approval-warning-schema_ids_untranslated')).toContainText(`le registre de ${into} met derrière cet id`);
  await page.unroute(`**/api/v1/clusters/${source}/approvals/${id}`);
  await page.reload();
  const refuse = page.getByTestId('approval-refuse-reason');
  await refuse.fill('Test fini');
  await page.getByTestId('approval-refuse').click();
  await expect(page.getByTestId('approval-detail')).toHaveAttribute('data-state', 'refused');
});

test('an operator of the source alone is not offered the other cluster, and the server refuses it', async ({ page }) => {
  await login(page, 'solo');
  const from = await newSource(page);
  await page.goto(`/c/${source}/t/${from}`);
  await topicAct(page, 'topic-replay-action');
  // Only this cluster: no choice to make, no block.
  await expect(page.getByTestId(`replay-target-${from}`)).toBeVisible();
  await expect(page.getByTestId('replay-cluster')).toHaveCount(0);

  // Asked behind the interface all the same: the cluster is unknown to this account.
  const to = unique('croise-dst');
  const r = await actionCall(page, 'plan', { kind: 'topic.replay', topic: from, target: to, target_cluster: into }, source);
  expect(r.status()).toBe(404);
});

test('a replay that cannot resume says in words which cluster refuses and why', async ({ page }) => {
  await login(page);
  const job = {
    id: 9, cluster: source, actor: 'croise', source: 'orders', target: 'orders.copy', target_cluster: into, spec: { keep_partitions: true },
    state: 'paused', reason: 'restart', created: Date.now() - 60_000, updated: Date.now() - 30_000, partitions: 3, partitions_done: 1,
    messages: 12, bytes: 1200, done_messages: 4, done_bytes: 400, lost: 0,
  };
  await page.route(/\/api\/v1\/clusters\/atelier\/replays(\/\d+)?(\?.*)?$/, (route) => {
    const detail = /replays\/9/.test(route.request().url());
    return route.fulfill({ json: detail ? { job, items: [] } : { items: [job] } });
  });
  await page.route('**/api/v1/clusters/atelier/replays/9/resume', (route) =>
    route.fulfill({ status: 409, json: { code: 'replay_target_cluster', error: `the cluster ${into}, which the replay writes to, is closed to actions` } }),
  );
  await page.goto(`/c/${source}/replays?job=9`);
  // A paused replay is the current one, not a line of the past list: its target and its cluster are drawn, then said in the column.
  await expect(page.getByTestId('replay-draw-target')).toContainText('orders.copy');
  await expect(page.getByTestId('replay-draw-target')).toContainText(into);
  await view(page, 'replays-view-table');
  await expect(page.getByTestId('replay-target')).toHaveText(`${into}/orders.copy`);
  await page.getByTestId('replay-resume').click();
  await expect(page.getByTestId('replay-failure')).toContainText('le cluster relais, sur lequel il écrit, est fermé aux actions');
});
