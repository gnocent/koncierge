import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';
import { problems } from './physique-helpers';

// The cards of "what is wrong" (v28, lot 6 bis, T18.21 to T18.23): a partial reading lists each error it counts in words, a full
// disk says where the history is kept, how much room is left and since when, a partition without leader says what it costs.
// The problems are forced into the answer of the cluster `demo`, as the server gives them (see home_test.go for the server's side).
test.beforeEach(async ({ page }) => {
  await login(page);
});

const issue = (page: Page, kind: string) => page.getByTestId(`issue-${kind}`);
const base = { focus: {}, counts: {} };

/** Opens the list of problems and takes one: its facts are said under it; returns the list. */
async function taken(page: Page, kind: string) {
  await problems(page, kind);
  await issue(page, kind).click();
  return page.getByTestId('issues-panel');
}

async function force(page: Page, items: object[]) {
  await page.route('**/api/v1/clusters/demo/issues*', async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    // Ten minutes ago, never before midnight: a card says the hour of a start of the same day, the date of an older one.
    const midnight = new Date(body.at).setHours(0, 0, 0, 0);
    await route.fulfill({ response: res, json: { ...body, items: items.map((i) => ({ ...i, since: Math.max(body.at - 600_000, midnight) })) } });
  });
}

test('a partial reading is said in words, the text of the broker in the bubble', async ({ page }) => {
  // The text that `dense` gives while a machine is down (internal/sim/read.go:58), forced: the simulator gives it only from 2 to 7
  // minutes after the server starts (internal/sim/presets.go:288), which a long suite never sees.
  const raw = ['broker 41 (kafka-b3:9092) is not available', 'broker 42 (kafka-b3:9093) is not available'];
  await force(page, [{ ...base, id: 'collection_partial', kind: 'collection_partial', severity: 'info', subject: raw[0], items: raw.map((name) => ({ name })), total: raw.length }]);
  await page.goto('/c/demo?focus=collection_partial');
  await expect(issue(page, 'collection_partial')).toContainText('Lecture partielle');
  const lines = page.getByTestId('issue-partial-line');
  await expect(lines).toHaveCount(2);
  // Nothing of what the broker says is left in English: no line is a raw text, which is in the bubble of the line.
  for (const shown of await lines.allTextContents()) expect(raw).not.toContain(shown);
  await lines.first().hover();
  await expect(page.getByRole('tooltip')).toHaveText(raw[0]);
});

test('the other texts of a partial reading are said too (the messages of the readings, copied exactly)', async ({ page }) => {
  // Not given by a simulated cluster: the exact texts of internal/sim/read.go and internal/source/kafka.go, forced.
  const errors = [
    'broker 41 (kafka-b3:9092) is not available',
    '7 partitions without a leader',
    'log dirs of broker 3: context deadline exceeded',
    'end offsets: NOT_LEADER_OR_FOLLOWER',
    'topic configs: 40 refused: not authorized',
    'commits: 3 groups: coordinator not available',
  ];
  await force(page, [{ ...base, id: 'collection_partial', kind: 'collection_partial', severity: 'info', subject: errors[0], items: errors.map((name) => ({ name })), total: errors.length }]);
  await page.goto('/c/demo?focus=collection_partial');
  // Five objects are shown, the others are one click away.
  await page.getByTestId('issue-more').click();
  await expect(page.getByTestId('issue-partial-line')).toHaveText([
    'Broker 41 (kafka-b3:9092) injoignable',
    '7 partitions sans leader : début et fin de log non lus',
    'Occupation des disques du broker 3 non lue',
    'Fins de log non lues',
    'Configurations des topics non lues (40)',
    'Positions des consumer groups non lues (3)',
  ]);
});

test('a reading that failed on time is said in words, the text of the error in the bubble', async ({ page }) => {
  // The error of the cycle as the server gives it on a cluster that does not answer (the `closed` cluster of the catalogue).
  const raw = 'metadata: context deadline exceeded';
  await force(page, [{ ...base, id: 'collection_failed', kind: 'collection_failed', severity: 'severe', subject: raw, total: 0 }]);
  await page.goto('/c/demo');
  const card = await taken(page, 'collection_failed');
  await expect(card).toContainText('Le cluster n’a pas répondu à temps');
  await expect(card).not.toContainText('context deadline');
  await card.getByText('Le cluster n’a pas répondu à temps').hover();
  await expect(page.getByRole('tooltip')).toHaveText(raw);
});

test('a reading that failed altogether says so by its cause, never as a partial reading', async ({ page }) => {
  // The errors of the cycle as the server gives them (all begin with `metadata: `, internal/source/kafka.go), forced.
  const failures: [string, string][] = [
    ['metadata: SASL_AUTHENTICATION_FAILED: SASL Authentication failed.', 'Authentification refusée par le cluster'],
    ['metadata: unable to dial: tls: failed to verify certificate: x509: certificate signed by unknown authority', 'Connexion TLS refusée'],
    ['metadata: unable to dial: dial tcp 10.0.0.9:9092: connect: connection refused', 'Connexion refusée par le serveur'],
    ['metadata: unable to dial: dial tcp: lookup kafka-x: no such host', 'Adresse du cluster inconnue'],
    ['metadata: something nobody foresaw', 'Lecture du cluster impossible'],
  ];
  for (const [raw, said] of failures) {
    await page.unroute('**/api/v1/clusters/demo/issues*');
    await force(page, [{ ...base, id: 'collection_failed', kind: 'collection_failed', severity: 'severe', subject: raw, total: 0 }]);
    await page.goto('/c/demo');
    const card = await taken(page, 'collection_failed');
    await expect(card, raw).toContainText(said);
    // An authentication that fails is not « Topics non vérifiés »: the whole reading failed, and the card says it.
    await expect(card).not.toContainText('non vérifiés');
    await expect(card).not.toContainText('metadata');
    await card.getByText(said).hover();
    await expect(page.getByRole('tooltip')).toHaveText(raw);
  }
});

test('a full disk says where the history is kept, what is left and since when', async ({ page }) => {
  await force(page, [
    { ...base, id: 'storage_failed', kind: 'storage_failed', severity: 'severe', subject: 'put series: database or disk is full (13)', cause: 'disk_full', disk: { path: '/var/lib/koncierge', free: 1_572_864 }, total: 0 },
  ]);
  await page.goto('/c/demo');
  const card = await taken(page, 'storage_failed');
  await expect(card).toContainText('disque plein');
  await expect(card).toContainText('dans /var/lib/koncierge : 1,5 Mio libres');
  await expect(card).toContainText(/depuis \d\d:\d\d/);
  await expect(card).not.toContainText('database or disk');
});

test('a reader is told the room left on the data disk and no path', async ({ page }) => {
  // What the server gives a reader: no path (internal/clusters/home_test.go).
  await force(page, [{ ...base, id: 'storage_failed', kind: 'storage_failed', severity: 'severe', subject: 'put series: database or disk is full (13)', cause: 'disk_full', disk: { free: 1_572_864 }, total: 0 }]);
  await page.goto('/c/demo');
  const card = await taken(page, 'storage_failed');
  await expect(card).toContainText('disque plein');
  await expect(card).toContainText('disque de données : 1,5 Mio libres');
  await expect(card).not.toContainText(' dans ');
});

test('an offline partition says in its card what it costs (kafka4, as the simulator has it)', async ({ page }) => {
  await page.goto('/c/kafka4');
  await expect(await taken(page, 'partitions_offline')).toContainText('Plus aucun leader : ni lecture ni écriture');
});
