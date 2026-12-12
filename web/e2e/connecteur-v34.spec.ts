import { test, expect, type Page } from '@playwright/test';
import { connectorConfigGroups, familyOf } from '../src/lib/connectorConfigGroups';
import { connectorFigures } from '../src/lib/connectorSummary';
import { connectorSankey, externalName, SANKEY_TOPICS_MAX } from '../src/lib/connectorSankey';
import { act, login } from './helpers';
import { measure } from './measure';
import { openMenu } from './frame-helpers';

// v34 C5.3 and C5.4: the page of one connector, at /c/:cl/connect/:connect/:connector: its band, and the identity of the Summary.
const pageUrl = (cl: string, connect: string, name: string, view?: string) => `/c/${encodeURIComponent(cl)}/connect/${encodeURIComponent(connect)}/${encodeURIComponent(name)}${view ? `?view=${view}` : ''}`;
const task = (id: number, state: string) => ({ id, state });

test.describe('the figures of the band of a connector', () => {
  const sink = { type: 'sink' as const, tasks: [task(0, 'RUNNING'), task(1, 'FAILED'), task(2, 'RUNNING')], task_states: { RUNNING: 2, FAILED: 1 } };
  const by = (c: Parameters<typeof connectorFigures>[0]) => Object.fromEntries(connectorFigures(c).map((f) => [f.id, f]));

  test('a sink has six figures, a source four (no lag, no queue)', () => {
    expect(connectorFigures(sink).map((f) => f.id)).toEqual(['tasks', 'failed', 'rate', 'lag', 'dlq', 'restart']);
    expect(connectorFigures({ ...sink, type: 'source' }).map((f) => f.id)).toEqual(['tasks', 'failed', 'rate', 'restart']);
  });
  test('tasks running over the total, and the failed ones', () => {
    const m = by(sink);
    expect([m.tasks.value, m.tasks.of, m.tasks.niveau, m.failed.value, m.failed.niveau]).toEqual([2, 3, 'warn', 1, 'bad']);
    const calm = by({ ...sink, tasks: [task(0, 'RUNNING')] });
    expect([calm.tasks.niveau, calm.failed.value, calm.failed.niveau]).toEqual(['ok', 0, 'ok']);
    expect(by({ ...sink, tasks: [] }).tasks.niveau).toBe('mute');
  });
  test('what the sheet does not carry is null, never 0', () => {
    const m = by(sink);
    expect([m.rate.value, m.restart.value, m.lag.value, m.dlq.value]).toEqual([null, null, null, null]);
    expect(m.dlq.noQueue).toBe(true);
  });
  test('the lag is read only when the collection read the group; the queue only when counted', () => {
    const read = by({ ...sink, sink: { group: 'g', read: true, at: 1, lag: 12, partitions: [], subjects: [] } });
    expect([read.lag.value, read.lag.niveau]).toEqual([12, 'warn']);
    const unread = by({ ...sink, sink: { group: 'g', read: false, at: 1, lag: 0, partitions: [], subjects: [] } });
    expect(unread.lag.value).toBeNull();
    const dlq = { topic: 'q', read: true, exists: true, in_1h: 0, in_24h: 3, hourly: [], stale: false, shared_with: [] };
    expect([by({ ...sink, dlq }).dlq.value, by({ ...sink, dlq }).dlq.niveau]).toEqual([3, 'warn']);
    expect(by({ ...sink, dlq: { ...dlq, stale: true } }).dlq.value).toBeNull();
    expect(by({ ...sink, dlq: { ...dlq, in_24h: 0 } }).dlq.niveau).toBe('ok');
  });
});

test.describe('the rate and the lag of the band, from the flows', () => {
  const sink = { type: 'sink' as const, tasks: [], task_states: {} };
  const by = (c: Parameters<typeof connectorFigures>[0]) => Object.fromEntries(connectorFigures(c).map((f) => [f.id, f]));
  const flows = [
    { topic: 'a', read: true, rate: 10, sink: { read: true, read_rate: 5, lag: 70, at: 1 } },
    { topic: 'b', read: true, rate: 2.5, sink: { read: true, read_rate: 2, lag: 7, at: 1 } },
    { topic: 'c', read: false },
    { topic: 'd', read: true, rate: 4, sink: { read: false, at: 1 } },
  ];
  test('the rate is the sum of the topics read, the lag the sum of the groups read', () => {
    const m = by({ ...sink, flows });
    expect([m.rate.value, m.rate.niveau, m.lag.value, m.lag.niveau]).toEqual([16.5, 'ok', 77, 'warn']);
    expect(by({ ...sink, type: 'source', flows }).rate.value).toBe(16.5);
  });
  test('no topic read: a null, never a 0', () => {
    for (const f of [undefined, [], [{ topic: 'c', read: false }]]) {
      const m = by({ ...sink, flows: f });
      expect([m.rate.value, m.rate.niveau, m.lag.value]).toEqual([null, 'mute', null]);
    }
  });
});

test.describe('the configuration of a connector by families', () => {
  const config = {
    'connector.class': 'io.x.JdbcSinkConnector',
    'tasks.max': '2',
    'connection.url': 'jdbc:postgresql://db:5432/app',
    'connection.password': 'hunter2',
    'db.token': '********',
    'vault.secret': '${vault:secret/db:pass}',
    'key.converter': 'org.apache.kafka.connect.storage.StringConverter',
    'value.converter.schema.registry.url': 'http://sr:8081',
    'errors.tolerance': 'all',
    'errors.deadletterqueue.topic.name': 'dlq',
    transforms: 'mask',
    'transforms.mask.type': 'x.Mask',
    'batch.size': '100',
  };
  const groups = connectorConfigGroups(config);
  const keys = (f: string) => groups.find((g) => g.family === f)?.entries.map((e) => e.key);
  test('the families come in order, the keys sorted inside each', () => {
    expect(groups.map((g) => g.family)).toEqual(['connection', 'conversion', 'errors', 'transforms', 'other']);
    expect(keys('connection')).toEqual(['connection.password', 'connection.url', 'db.token', 'vault.secret']);
    expect(keys('conversion')).toEqual(['key.converter', 'value.converter.schema.registry.url']);
    expect(keys('errors')).toEqual(['errors.deadletterqueue.topic.name', 'errors.tolerance']);
    expect(keys('transforms')).toEqual(['transforms', 'transforms.mask.type']);
    expect(keys('other')).toEqual(['batch.size', 'connector.class', 'tasks.max']);
  });
  test('a secret is masked whatever the sheet says, a reference to a provider is shown as it is', () => {
    const by = Object.fromEntries(groups.flatMap((g) => g.entries).map((e) => [e.key, e]));
    expect([by['connection.password'].shown, by['connection.password'].secret]).toEqual(['********', true]);
    expect(by['db.token'].shown).toBe('********');
    expect([by['vault.secret'].shown, by['vault.secret'].secret, by['vault.secret'].reference]).toEqual(['${vault:secret/db:pass}', false, true]);
    expect(JSON.stringify(groups)).not.toContain('hunter2');
  });
  test('empty families are left out, no setting no family', () => {
    expect(connectorConfigGroups({ name: 'x' }).map((g) => g.family)).toEqual(['other']);
    expect(connectorConfigGroups(undefined)).toEqual([]);
    expect(familyOf('errors.log.enable')).toBe('errors');
  });
});

test.describe('the sankey of a connector, as data', () => {
  const base = { name: 'c', class: 'io.x.ElasticsearchSinkConnector' };
  test('a source writes topics at an estimated rate; the topic without series is not measured', () => {
    const sk = connectorSankey({ ...base, type: 'source', class: 'io.x.PostgresConnector', flows: [{ topic: 'b', read: false }, { topic: 'a', read: true, rate: 4 }, { topic: 'o', read: true, rate: 10 }] });
    expect(sk.approx).toBe(true);
    expect(sk.external).toBe('Postgres');
    expect(sk.topics.map((x) => [x.name, x.rate, x.measured])).toEqual([['o', 10, true], ['a', 4, true], ['b', undefined, false]]);
    expect(sk.connector.rate).toBe(14);
  });
  test('a sink reads topics at the rate of its group, a lag is a warn, no lag read is no lag', () => {
    const sk = connectorSankey({ ...base, type: 'sink', flows: [
      { topic: 'a', read: true, rate: 10, sink: { read: true, read_rate: 5, lag: 77, at: 1 } },
      { topic: 'b', read: true, rate: 3, sink: { read: false, at: 1 } },
      { topic: 'c', read: true, rate: 2, sink: { read: true, read_rate: 2, lag: 0, at: 1 } },
    ] });
    expect(sk.approx).toBe(false);
    expect(sk.external).toBe('Elasticsearch');
    expect(sk.topics.map((x) => [x.name, x.rate, x.lag, x.state])).toEqual([['a', 5, 77, 'warn'], ['c', 2, 0, 'ok'], ['b', undefined, undefined, 'ok']]);
  });
  test('no topic: nothing drawn, no rate; many topics: the first are drawn, the others named', () => {
    const none = connectorSankey({ ...base, type: 'sink', flows: [] });
    expect([none.topics.length, none.rest.length, none.connector.rate]).toEqual([0, 0, undefined]);
    expect(connectorSankey({ ...base, type: 'sink' }).topics).toEqual([]);
    const flows = Array.from({ length: SANKEY_TOPICS_MAX + 3 }, (_, i) => ({ topic: `t${String(i).padStart(2, '0')}`, read: false }));
    const many = connectorSankey({ ...base, type: 'source', flows });
    expect([many.topics.length, many.rest]).toEqual([SANKEY_TOPICS_MAX, ['t12', 't13', 't14']]);
  });
  test('the system outside is named by the class', () => {
    expect([externalName('a.b.JdbcSourceConnector'), externalName('S3SinkConnector'), externalName('')]).toEqual(['Jdbc', 'S3', '']);
  });
});

async function read(page: Page, path: string) {
  const r = await page.request.get(path);
  expect(r.ok()).toBe(true);
  return r.json();
}

test.describe('the page of a connector', () => {
  test('opens at its address with its band and its identity', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
    const band = page.getByTestId('connector-sheet-band');
    await expect(band).toBeVisible();
    for (const id of ['tasks', 'failed', 'rate', 'lag', 'dlq', 'restart']) {
      const tile = page.getByTestId(`connector-sheet-ind-${id}`);
      await expect(tile).toBeVisible();
      await expect(tile).not.toHaveText(/^\s*[\d–]+\s*$/); // never a bare value: a label comes with it
    }
    const total = api.tasks.length;
    const running = api.tasks.filter((x: { state: string }) => x.state === 'RUNNING').length;
    await expect(page.getByTestId('connector-sheet-ind-tasks')).toContainText(`${running} / ${total}`);
    await expect(page.getByTestId('connector-summary-class')).toHaveText(api.class);
    await expect(page.getByTestId('connector-summary-type')).toBeVisible();
    if (api.worker) await expect(page.getByTestId('connector-summary-worker')).toHaveText(api.worker);
    await expect(page.getByTestId('connector-summary-managed')).toBeVisible();
    // The band stays over the other panes, the identity is the Summary's.
    await page.getByTestId('connector-tab-flow').click();
    await expect(page.getByTestId('connector-sheet-band')).toBeVisible();
    await expect(page.getByTestId('connector-summary-identity')).toHaveCount(0);
  });

  test('a connector that does not exist says so in a phrase', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'no-such-connector'));
    await expect(page.getByTestId('connector-gone')).toBeVisible();
  });

  test('the Summary shows the causes, the traces folded, the tasks as bars and the sink', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    // The tasks: one bar per task of the API, the state in a word.
    const bars = page.getByTestId('connector-sheet-task-bar');
    await expect(bars).toHaveCount(api.tasks.length);
    for (const tk of api.tasks as { id: number; state: string }[]) {
      const bar = page.locator(`[data-testid="connector-sheet-task-bar"][data-task="${tk.id}"]`);
      await expect(bar).toHaveAttribute('data-state', tk.state);
      await expect(bar.getByTestId('connector-sheet-task-state')).not.toHaveText(/^\s*[●✕❚▲]*\s*$/);
    }
    // The causes of the failed task, its trace folded.
    await expect(page.getByTestId('connector-causes')).toBeVisible();
    await expect(page.getByTestId('cause-target').first()).toBeVisible();
    const trace = page.getByTestId('connector-sheet-trace').first();
    await expect(trace).toBeVisible();
    expect(await trace.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(false);
    // A sink: its block, or the phrase.
    const sinkBlocks = page.getByTestId('connector-dlq').or(page.getByTestId('connector-sheet-nosink'));
    await expect(sinkBlocks.first()).toBeVisible();
  });

  test('the tasks switch to the table and back, in the address', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-task-bars')).toBeVisible();
    await page.getByTestId('connector-sheet-tasks-table').click();
    await expect(page).toHaveURL(/[?&]tasks=table/);
    await expect(page.getByTestId('connector-task-table')).toBeVisible();
    await expect(page.getByTestId('connector-sheet-task-bars')).toHaveCount(0);
    await page.getByTestId('connector-sheet-tasks-bars').click();
    await expect(page).not.toHaveURL(/tasks=/);
    await expect(page.getByTestId('connector-sheet-task-bars')).toBeVisible();
  });

  // Adapted in C5.24b (intended change): the causes offer their gestures from the page now; the old panel's buttons stay absent.
  test('no button of the old panel on the page', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-task-bars')).toBeVisible();
    for (const id of ['connector-pause', 'connector-resume', 'connector-restart']) await expect(page.getByTestId(id)).toHaveCount(0);
  });

  // Intended change (C5.25c): the restart of a task is offered from the page, to an operator at the present only.
  test('the restart of a task opens its form, sends nothing but the plan; a reader does not see it', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD' && !r.url().endsWith('/actions/plan')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-task-bars')).toBeVisible();
    const first = page.getByTestId('task-restart').first();
    await expect(first).toBeVisible();
    await first.click();
    await expect(first).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'task.restart');
    expect(writes).toEqual([]);
  });
  test('a reader has no restart of a task', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-task-bars')).toBeVisible();
    await expect(page.getByTestId('task-restart')).toHaveCount(0);
  });
});

test.describe('the Configuration pane of a connector', () => {
  test('opens readable, by families, then raw, in the address', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    const keys = Object.keys(api.config);
    expect(keys.length).toBeGreaterThan(0);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await page.getByTestId('connector-tab-config').click();
    await expect(page).toHaveURL(/[?&]view=config/);
    await expect(page.getByTestId('connector-config-readable')).toBeVisible();
    await expect(page.getByTestId('connector-config-readable-value')).toHaveCount(keys.length);
    await expect(page.getByTestId('connector-config')).toHaveCount(0);
    await page.getByTestId('connector-config-raw-view').click();
    await expect(page).toHaveURL(/[?&]config=raw/);
    await expect(page.getByTestId('connector-config-readable')).toHaveCount(0);
    await expect(page.locator('[data-testid="connector-config"] tr')).toHaveCount(keys.length);
    await page.getByTestId('connector-config-readable-view').click();
    await expect(page).not.toHaveURL(/config=raw/);
    await expect(page.getByTestId('connector-config-readable')).toBeVisible();
  });
  test('the foot of the settings names the version of Connect, who manages it and when it was read', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'config'));
    await expect(page.getByTestId('connector-config-foot')).toBeVisible();
    await expect(page.getByTestId('connector-config-foot-managed')).not.toBeEmpty();
    await expect(page.getByTestId('connector-config-foot-read')).not.toHaveText('non connu');
    await expect(page.getByTestId('connector-config-foot-version')).not.toBeEmpty();
  });
});

test.describe('the positions of a connector, in the Configuration pane', () => {
  test('a sink: one bar per partition read, and the table in the address', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'config'));
    await expect(page.getByTestId('connector-positions')).toBeVisible();
    const parts = api.sink?.read ? api.sink.partitions.length : 0;
    if (parts > 0) {
      await expect(page.getByTestId('connector-offsets-bar')).toHaveCount(parts);
      // never a bare value: each bar says its partition, its position, its end and its lag
      await expect(page.getByTestId('connector-offsets-bar').first()).toHaveAttribute('aria-label', /position.*(sur|of).*(retard|lag)/);
      await page.getByTestId('connector-offsets-table-view').click();
      await expect(page).toHaveURL(/[?&]offsets=table/);
      await expect(page.getByTestId('connector-offsets-row')).toHaveCount(parts);
      await page.getByTestId('connector-offsets-bars-view').click();
      await expect(page).not.toHaveURL(/offsets=table/);
    } else {
      await expect(page.getByTestId('connector-offsets-bar')).toHaveCount(0);
      await expect(page.getByTestId('connector-offsets').locator('p')).not.toHaveCount(0);
    }
    // the positions sit above the foot of the settings
    const [pos, foot] = [await page.getByTestId('connector-positions').boundingBox(), await page.getByTestId('connector-config-foot').boundingBox()];
    expect(pos!.y).toBeLessThan(foot!.y);
  });
});

test.describe('the Activity pane of a connector', () => {
  test('opens on the frise, the journal is the last view and is held in the address', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'history'));
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'frise');
    await expect(page.getByTestId('connector-timeline')).toBeVisible();
    await expect(page.getByTestId('connector-journal')).toHaveCount(0);
    const views = page.getByTestId('connector-history').locator('[data-testid^="connector-activity-"][data-testid$="-view"]');
    await expect(views).toHaveCount(2);
    await expect(views.last()).toHaveAttribute('data-testid', 'connector-activity-journal-view');
    await page.getByTestId('connector-activity-journal-view').click();
    await expect(page).toHaveURL(/[?&]activity=journal/);
    await expect(page.getByTestId('connector-journal')).toBeVisible();
    await expect(page.getByTestId('connector-timeline')).toHaveCount(0);
    await page.getByTestId('connector-activity-frise-view').click();
    await expect(page).not.toHaveURL(/activity=journal/);
    await expect(page.getByTestId('connector-timeline')).toBeVisible();
  });
  test('the period is told, and the curve of the states sits under the frise', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'history'));
    await expect(page.getByTestId('history-window')).toBeVisible();
    // a sink with a group has the curve of its lag; a connector with none says why instead of drawing nothing
    await expect(page.getByTestId('connector-timeline').locator('[data-testid^="curve"], [data-testid="connector-curve-none"]').first()).toBeVisible();
  });
});

test.describe('the Flow pane of a connector', () => {
  test('opens on the sankey, one node per topic of the API, then the table, in the address', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    const drawn = Math.min(api.flows.length, 12);
    expect(api.flows.length).toBeGreaterThan(0);
    await expect(page.getByTestId('connector-sankey')).toHaveAttribute('data-type', api.type);
    await expect(page.getByTestId('connector-sankey-topic')).toHaveCount(drawn);
    await expect(page.getByTestId('connector-sankey-connector')).toContainText('audit-sink');
    await expect(page.getByTestId('connector-topics')).toHaveCount(0);
    // A topic without series is dashed and said, never a bare dash.
    for (const f of api.flows.slice(0, drawn) as { topic: string; read: boolean }[]) {
      const node = page.locator(`[data-testid="connector-sankey-topic"][data-node="${f.topic}"]`);
      await expect(node).toHaveAttribute('data-measured', String(f.read));
      if (!f.read) await expect(node).toContainText(/\S/);
    }
    await page.getByTestId('connector-flow-table-view').click();
    await expect(page).toHaveURL(/[?&]flow=table/);
    await expect(page.getByTestId('connector-sankey')).toHaveCount(0);
    await expect(page.getByTestId('connector-topic')).toHaveCount(api.all_topics.length);
    await page.getByTestId('connector-flow-sankey-view').click();
    await expect(page).not.toHaveURL(/flow=/);
    await expect(page.getByTestId('connector-sankey')).toBeVisible();
  });

  test('a click on a topic opens its sheet on the right, in the address, with the shortcuts', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    const first = page.getByTestId('connector-sankey-topic').first();
    const name = (await first.getAttribute('data-node')) as string;
    await first.getByTestId('connector-sankey-pick').click();
    await expect(page).toHaveURL(/[?&]node=/);
    const sheet = page.getByTestId('connector-node-sheet');
    await expect(sheet).toHaveAttribute('data-node', name);
    await expect(page.getByTestId('connector-node-rate')).toContainText(/\S/);
    await openMenu(sheet);
    await expect(page.getByTestId('connector-node-topic')).toHaveAttribute('href', new RegExp(`/t/${encodeURIComponent(name).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`));
    await expect(page.getByTestId('connector-node-messages')).toHaveAttribute('href', /\/messages\?.*topic=/);
    await expect(page.getByTestId('connector-node-topic-icon')).toBeVisible();
    if (api.group) await expect(page.getByTestId('connector-node-group')).toHaveAttribute('href', /\/g\//);
    else await expect(page.getByTestId('connector-node-group')).toHaveCount(0); // a group the cluster does not have gets no link (ddd6e7bf)
    await first.getByTestId('connector-sankey-pick').click();
    await expect(sheet).toHaveCount(0);
    await expect(page).not.toHaveURL(/node=/);
  });

  test('the menu of the detail of a topic is closed by default and holds its entries once opened', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    await page.getByTestId('connector-sankey-topic').first().getByTestId('connector-sankey-pick').click();
    const sheet = page.getByTestId('connector-node-sheet');
    await expect(sheet).toBeVisible();
    await expect(sheet.locator('[role="menu"]')).toBeHidden();
    await expect(sheet.getByTestId('connector-node-topic')).toBeHidden();
    await openMenu(sheet);
    await expect(sheet.locator('[role="menu"]').getByTestId('connector-node-topic')).toBeVisible();
  });
});


// v34 C5.21 to C5.23: the Activity pane. The history of `histoire` is produced by the seed (failures, gestures, a worker that changed).
const activity = (name: string, extra = '', win = '15d') => `/c/histoire/connect/main/${name}?view=history&win=${win}${extra}`;

test.describe('the Activity pane of a connector', () => {
  test('the map of recurrences is a block of the pane, and says that it keeps its 13 weeks', async ({ page }) => {
    await login(page);
    await page.goto(activity('audit-sink'));
    await expect(page.getByTestId('connector-recurrence')).toBeVisible();
    await expect(page.getByTestId('recurrence-fixed')).toBeVisible();
    await page.getByTestId('connector-activity-journal-view').click();
    await expect(page.getByTestId('connector-recurrence')).toBeVisible();
  });

  test('a click on a mark of the frise opens its detail on the right and stays on the frise; a click in the journal does the same', async ({ page }) => {
    await login(page);
    await page.goto(activity('orders-source'));
    await page.getByTestId('timeline-mark').first().click();
    await expect(page).toHaveURL(/[?&]event=/);
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'frise');
    const sheet = page.getByTestId('connector-event-sheet');
    await expect(sheet).toBeVisible();
    await expect(page.getByTestId('connector-event-when')).toContainText(/\S/);
    await page.getByTestId('connector-event-close').click();
    await expect(sheet).toHaveCount(0);
    await expect(page).not.toHaveURL(/event=/);
    await page.getByTestId('connector-activity-journal-view').click();
    await page.getByTestId('journal-open').first().click();
    await expect(sheet).toBeVisible();
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'journal');
    // The event is read in the address: a reload shows the same sheet.
    const key = await sheet.getAttribute('data-event');
    await page.reload();
    await expect(page.getByTestId('connector-event-sheet')).toHaveAttribute('data-event', key as string);
  });

  test('the detail of a failure folds its trace, and names its task with the shortcuts', async ({ page }) => {
    await login(page);
    await page.goto(activity('audit-sink', '&activity=journal'));
    const failed = page.locator('[data-testid="journal-line"][data-type="connector.failed"]').first();
    await failed.getByTestId('journal-open').click();
    const trace = page.getByTestId('connector-event-trace');
    await expect(trace).toBeVisible();
    await expect(trace).not.toHaveAttribute('open', '');
    await expect(page.getByTestId('connector-event-task-id')).toBeVisible();
    await openMenu(page.getByTestId('connector-event-sheet'));
    await expect(page.getByTestId('connector-event-task-icon')).toBeVisible();
    await expect(page.getByTestId('connector-event-task')).toHaveAttribute('href', /\/connect\/main\/audit-sink/);
  });

  test('the frise follows the date and the period of the address, with no real clock', async ({ page }) => {
    await login(page);
    const at = 1_765_000_000_000;
    await page.goto(activity('audit-sink', `&at=${at}`, '24h'));
    const timeline = page.getByTestId('connector-timeline');
    await expect(timeline).toHaveAttribute('data-to', String(at));
    await expect(timeline).toHaveAttribute('data-from', String(at - 86_400_000));
    await page.goto(activity('audit-sink', `&at=${at}`, '7d'));
    await expect(page.getByTestId('connector-timeline')).toHaveAttribute('data-from', String(at - 7 * 86_400_000));
  });
});

// v34 C5.24a: the buttons of the page, and the cases that close them. A click sends nothing yet (the forms come with C5.24b).
test.describe('the actions of a connector', () => {
  const buttons = (page: Page) => page.locator('[data-testid^="connector-action-"]');
  const ids = async (page: Page) => (await buttons(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-testid'))));
  const warehouse = (cl = 'pilote') => pageUrl(cl, 'main', 'warehouse-sink');

  test('an operator on a cluster open to actions has the buttons, and a click sends no request that writes', async ({ page }) => {
    await login(page);
    await page.goto(warehouse());
    await expect(page.getByTestId('connector-name')).toBeVisible();
    const all = await ids(page);
    expect(all).toContain('connector-action-restart');
    expect(all).toContain('connector-action-stop');
    expect(all).toContain('connector-action-edit');
    expect(all).toContain('connector-action-offsets');
    expect(all).toContain('connector-action-delete');
    expect(all.filter((i) => i === 'connector-action-pause' || i === 'connector-action-resume')).toHaveLength(1);
    expect(all).toHaveLength(6);
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
    await expect(page.getByTestId('connect-readonly')).toHaveCount(0);
    const writes: string[] = [];
    page.on('request', (r) => {
      // Adapted in C5.24b (intended change): a click opens the form, which asks its plan (POST /actions/plan, no writing).
      if (r.method() !== 'GET' && r.method() !== 'HEAD' && !r.url().endsWith('/actions/plan')) writes.push(`${r.method()} ${r.url()}`);
    });
    for (const id of ['restart', 'edit', 'delete']) {
      await page.getByTestId(`connector-action-${id}`).click();
      await expect(page.getByTestId(`connector-action-${id}`)).toHaveAttribute('aria-pressed', 'true');
    }
    expect(writes).toEqual([]);
  });

  test('a reader has no button', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(warehouse());
    await expect(page.getByTestId('connector-name')).toBeVisible();
    await expect(buttons(page)).toHaveCount(0);
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
  });

  test('a past date says that actions apply to the present, and offers no gesture', async ({ page }) => {
    await login(page);
    await page.goto(`${warehouse()}?at=1765000000000`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(buttons(page)).toHaveCount(0);
  });

  test('a cluster closed to actions says so, and offers no gesture', async ({ page }) => {
    await login(page);
    await page.goto(warehouse('retard'));
    await expect(page.getByTestId('connect-readonly')).toBeVisible();
    await expect(buttons(page)).toHaveCount(0);
  });

  test('a Connect too old for it greys the stop and says why, in the bubble and in the accessible text', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect', async (route) => {
      const body = await (await route.fetch()).json();
      body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, version: '3.4.1', version_gates: { stop: false, offsets_read: false, offsets_write: false } }));
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    });
    await login(page);
    await page.goto(warehouse());
    const stop = page.getByTestId('connector-action-stop');
    await expect(stop).toHaveAttribute('aria-disabled', 'true');
    await expect(stop).toHaveAttribute('aria-description', /Connect 3\.4\.1 n’a pas ce geste/);
    await stop.hover();
    await expect(page.getByRole('tooltip')).toContainText('Connect 3.4.1 n’a pas ce geste');
    await stop.click({ force: true });
    await expect(stop).not.toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connector-action-restart')).not.toHaveAttribute('aria-disabled', 'true');
  });
});

// v34 C5.24b: the forms of the gestures are in the content, closed at the start, and a gesture is sent once, at the click that confirms it.
test.describe('the gestures of a connector, from its page', () => {
  const warehouse = (cl = 'pilote', query = '') => `${pageUrl(cl, 'main', 'warehouse-sink')}${query}`;

  test('the forms are closed at the start, and the edit opens its form: nothing is sent before it is confirmed', async ({ page }) => {
    await login(page);
    await page.goto(warehouse());
    await expect(page.getByTestId('connector-name')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    const sent: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD') sent.push(`${r.method()} ${r.url()}`);
    });
    await page.getByTestId('connector-action-edit').click();
    await expect(page.getByTestId('connector-action-edit')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connector-config-json')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    expect(sent).toEqual([]);
    await page.getByTestId('action-cancel').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  // Adapted in C5.25c (intended change): the offsets are offered for a stopped source, as the old panel did; never for a sink.
  const stopped = (name: string) =>
    async (route: import('@playwright/test').Route) => {
      const body = await (await route.fetch()).json();
      body.state = 'STOPPED';
      body.offsets = { at: 1, items: [{ partition: { file: 'a' }, offset: { position: 3 } }] };
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    };
  test('the offsets of a stopped source open their form', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/orders-source', stopped('orders-source'));
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'orders-source'));
    await page.getByTestId('connector-action-offsets').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await page.getByTestId('connect-offsets-way-edit').click();
    await expect(page.getByTestId('offsets-edit-json').first()).toHaveValue('{"position":3}');
  });
  test('the offsets of a stopped sink are greyed, and say where they go: the group', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/warehouse-sink', stopped('warehouse-sink'));
    await login(page);
    await page.goto(warehouse());
    const off = page.getByTestId('connector-action-offsets');
    await expect(off).toHaveAttribute('aria-disabled', 'true');
    await off.click({ force: true });
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await off.hover();
    await expect(page.getByRole('tooltip')).toContainText('positions de son consumer group');
  });

  test('a reader has no form, even with an address that asks for a gesture', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(warehouse('pilote', '?gesture=restart_failed'));
    await expect(page.getByTestId('connector-name')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a past date has no form, even with an address that asks for a gesture', async ({ page }) => {
    await login(page);
    await page.goto(warehouse('pilote', '?at=1765000000000&gesture=restart_failed'));
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('connector-copy')).toHaveCount(0);
  });

  test('an address that asks for the restart of the failed tasks opens it in that mode, and sends nothing before the confirmation', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD' && !r.url().endsWith('/actions/plan')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto(warehouse('pilote', '?gesture=restart_failed'));
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('connect-mode-failed')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.restart');
    await expect(page).not.toHaveURL(/gesture=/);
    expect(writes).toEqual([]);
  });

  // C5.27: the address of an alert (the list, the connector, the gesture) leads to the sheet with the gesture open.
  test('the address of an alert leads to the sheet, with the restart of the failed tasks open, and sends nothing but the plan', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD' && !r.url().endsWith('/actions/plan')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main&connector=warehouse-sink&gesture=restart_failed');
    await expect(page).toHaveURL(/\/c\/pilote\/connect\/main\/warehouse-sink/);
    await expect(page.getByTestId('connector-name')).toBeVisible();
    await expect(page.getByTestId('connect-mode-failed')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.restart');
    await expect(page).not.toHaveURL(/gesture=/);
    expect(writes).toEqual([]);
  });

  // C5.25c: a form hidden by the past does not come back, and the address forgets the gesture it asked for.
  test('back to the present from a past date, no form is open', async ({ page }) => {
    await login(page);
    await page.goto(warehouse('pilote', '?at=1765000000000&gesture=restart_failed'));
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page).not.toHaveURL(/gesture=/);
    await page.goto(warehouse());
    await expect(page.getByTestId('connector-name')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
  });

  test('a confirmed gesture sends one request, to the connector of the address', async ({ page }) => {
    // The write is refused by the test: the Connect of the suite is left as it was.
    await page.route('**/actions/execute', (route) => route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'refused for the test' }) }));
    await login(page);
    await page.goto(warehouse());
    const executed: { url: string; body: Record<string, unknown> }[] = [];
    page.on('request', (r) => {
      if (r.method() === 'POST' && r.url().endsWith('/actions/execute')) executed.push({ url: r.url(), body: r.postDataJSON() });
    });
    await page.getByTestId('connector-action-restart').click();
    await page.getByTestId('connect-mode-alone').click();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'connector.restart');
    expect(executed).toHaveLength(0);
    await page.getByTestId('action-confirm').click();
    await expect.poll(() => executed.length).toBe(1);
    expect(executed[0].url).toContain('/clusters/pilote/actions/execute');
    expect(executed[0].body).toMatchObject({ kind: 'connector.restart', connect: 'main', connector: 'warehouse-sink' });
  });
});

// v34 C5.25: a connector that a repository drives says so, and the removal of a connector brings back to the list.
test.describe('the connector page: who drives it, and its removal', () => {
  test('a connector that a repository drives has its banner, and the form of a gesture carries the warning', async ({ page }) => {
    // `pilote-depot` of the suite declares a Connect that a repository drives (managed: repository): no route is faked.
    await login(page);
    await page.goto(pageUrl('pilote-depot', 'main', 'clickstream-archive'));
    await expect(page.getByTestId('connector-managed')).toBeVisible();
    await expect(page.getByTestId('connector-managed-copy')).toBeVisible();
    // As connect-pilot-v31 does from the old panel: the warning comes with the plan of a gesture (Arrêter).
    await page.getByTestId('connector-action-stop').click();
    await expect(page.getByTestId('action-warning-managed_elsewhere')).toContainText('piloté par un dépôt');
  });

  test('after a confirmed removal, the address is the list of the connectors and the tile is gone', async ({ page }) => {
    // `atelier` declares the simulated Connect where the specs create and delete their own e2e-* connectors (connect-write.spec.ts).
    const name = 'e2e-v34-removal';
    const body = { kind: 'connector.create', connect: 'main', connector: name, plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-v34-removal.txt' } };
    await login(page);
    try {
      await act(page, body);
      await page.goto(`${pageUrl('atelier', 'main', name)}?win=7d`);
      await page.getByTestId('connector-action-delete').click();
      await page.getByTestId('action-typed').fill(name);
      await page.getByTestId('action-confirm').click();
      await expect.poll(() => new URL(page.url()).pathname).toBe('/c/atelier/connect');
      await expect.poll(() => new URL(page.url()).searchParams.get('win')).toBe('7d');
      await expect(page.locator(`[data-testid="connector-row"][data-connector="${name}"]`)).toHaveCount(0);
      expect((await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).status()).toBe(404);
    } finally {
      if ((await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).ok()) {
        await act(page, { kind: 'connector.delete', connect: 'main', connector: name });
      }
    }
  });
});

// v34 C5.34: the criteria of the sheet: the four panes, S-6 for a source and a sink, the first screen at 1440 x 900, the cases that bend it, the summary on the list.
test.describe('the criteria of the sheet of a connector (C5)', () => {
  test('four panes, Summary first, each one reached by its tab and held in the address', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    const tabs = page.locator('[data-testid^="connector-tab-"]');
    await expect(tabs).toHaveCount(4);
    await expect(page.getByTestId('connector-pane-summary')).toBeVisible();
    for (const [id, view] of [['flow', 'flow'], ['config', 'config'], ['history', 'history']] as const) {
      await page.getByTestId(`connector-tab-${id}`).click();
      await expect(page.getByTestId(`connector-pane-${id}`)).toBeVisible();
      await expect.poll(() => new URL(page.url()).searchParams.get('view')).toBe(view);
    }
  });

  test('S-6: a source draws connector then topics, a sink topics then connector, and neither is empty', async ({ page }) => {
    await login(page);
    for (const [name, type] of [['orders-source', 'source'], ['audit-sink', 'sink']] as const) {
      const api = await read(page, `/api/v1/clusters/pilote/connect/main/${name}`);
      expect(api.type).toBe(type);
      await page.goto(pageUrl('pilote', 'main', name, 'flow'));
      const sk = page.getByTestId('connector-sankey');
      await expect(sk).toHaveAttribute('data-type', type);
      await expect(page.getByTestId('connector-sankey-connector')).toContainText(name);
      await expect(page.getByTestId('connector-sankey-topic').first()).toBeVisible();
      await expect(page.getByTestId('connector-sankey-link').first()).toBeAttached();
      await expect(page.getByTestId('connector-sankey-empty')).toHaveCount(0);
    }
  });

  test('1440 x 900: the first screen has its band and its tasks, and 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    const t0 = Date.now();
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-band')).toBeVisible();
    await expect(page.getByTestId('connector-sheet-task-bar').first()).toBeVisible();
    measure('connector sheet first screen', Date.now() - t0, 10_000);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="connector-sankey"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('a very long name stays inside the page: no sideways scroll, the name is whole in the document', async ({ page }) => {
    const name = `e2e-v34-${'long-name-'.repeat(8)}end`;
    const body = { kind: 'connector.create', connect: 'main', connector: name, plugin: 'org.apache.kafka.connect.file.FileStreamSourceConnector', settings: { topic: 'orders', file: '/tmp/e2e-v34-long.txt' } };
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    try {
      await act(page, body);
      await page.goto(pageUrl('atelier', 'main', name));
      // The title may be cut with an ellipsis on the screen: the whole name stays in its accessible description.
      await expect(page.getByTestId('connector-name')).toHaveAttribute('aria-description', name);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    } finally {
      if ((await page.request.get(`/api/v1/clusters/atelier/connect/main/${name}`)).ok()) await act(page, { kind: 'connector.delete', connect: 'main', connector: name });
    }
  });

  test('a connector with no topic draws no sankey but says so, and the page holds', async ({ page }) => {
    await login(page);
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/audit-sink', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, flows: [], all_topics: [], topics: [] } });
    });
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
    await expect(page.getByTestId('connector-sankey-topic')).toHaveCount(0);
    await expect(page.getByTestId('connector-sankey-empty')).toBeVisible();
  });

  test('a Connect that does not answer says so, and the sheet shows the last reading', async ({ page }) => {
    await login(page);
    await page.route(/\/api\/v1\/clusters\/pilote\/connect(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, reachable: false, reason: 'unreachable', at: 1_700_000_000_000 }));
      await route.fulfill({ response: res, json: body });
    });
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connect-down')).toHaveAttribute('data-reason', 'unreachable');
    await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
    await expect(page.getByTestId('connector-pane-summary')).toHaveAttribute('data-ready', 'silent');
  });

  test('a past date: the four panes still open, and the page sends no request that writes', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD') writes.push(`${r.method()} ${r.url()}`);
    });
    for (const view of ['', 'flow', 'config', 'history']) {
      await page.goto(`${pageUrl('pilote', 'main', 'audit-sink', view || undefined)}${view ? '&' : '?'}at=1765000000000`);
      await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
      await expect(page.getByTestId('actions-past')).toBeVisible();
    }
    expect(writes).toEqual([]);
  });

  test('the list shows the summary on the right: a click puts peek= in the address, the list stays, the link opens the sheet', async ({ page }) => {
    await login(page);
    await page.goto('/c/pilote/connect?as=table');
    const row = page.locator('[data-testid="connector-row"][data-connector="audit-sink"]');
    await row.getByTestId('connector-open').click();
    await expect.poll(() => new URL(page.url()).searchParams.get('peek')).toBe('audit-sink');
    await expect(page.getByTestId('connector-side-name')).toHaveText('audit-sink');
    await expect(row).toBeVisible();
    expect(new URL(page.url()).pathname).toBe('/c/pilote/connect');
    await page.getByTestId('connector-side-open').click();
    await expect(page.getByTestId('connector-name')).toHaveText('audit-sink');
    expect(new URL(page.url()).pathname).toBe('/c/pilote/connect/main/audit-sink');
  });

  test('peek= of a connector that is not in the list says so instead of loading for ever', async ({ page }) => {
    await login(page);
    await page.goto('/c/pilote/connect?peek=no-such-connector');
    await expect(page.getByTestId('connector-gone')).toBeVisible();
    await expect(page.getByTestId('connector-side-open')).toHaveCount(0);
  });

  test('a connector gone from Connect keeps in the summary the way to its history', async ({ page }) => {
    await login(page);
    await page.goto('/c/pilote/connect?connect=main&peek=no-such-connector');
    await expect(page.getByTestId('connector-gone')).toBeVisible();
    await page.getByTestId('connector-side-open').click();
    await expect.poll(() => new URL(page.url()).pathname).toBe('/c/pilote/connect/main/no-such-connector');
    expect(new URL(page.url()).searchParams.get('view')).toBe('history');
  });

  test('the summary links keep the date and the window of the address', async ({ page }) => {
    await login(page);
    await page.goto('/c/pilote/connect?as=table&win=7d');
    const row = page.locator('[data-testid="connector-row"][data-connector="audit-sink"]');
    await row.getByTestId('connector-open').click();
    await expect.poll(() => new URL(page.url()).searchParams.get('peek')).toBe('audit-sink');
    expect(new URL(page.url()).searchParams.get('win')).toBe('7d');
    expect(new URL(page.url()).searchParams.get('as')).toBe('table');
  });
});

// C5d.12a: the header of the sheet gives its width to the title first; the zoom, the title, the pill and the bar never overlap.
test.describe('the header of the sheet of a connector', () => {
  for (const width of [1500, 1280]) {
    test(`at ${width} px the title of audit-sink is whole and the boxes of the header do not overlap`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await login(page);
      await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
      await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
      await expect(page.getByTestId('state-pill')).toBeVisible();
      const m = await page.evaluate(() => {
        const box = (el: Element | null) => {
          const r = el!.getBoundingClientRect();
          return { left: r.left, right: r.right, width: r.width };
        };
        const h1 = document.querySelector('[data-testid="connector-name"]') as HTMLElement;
        const head = document.querySelector('[data-testid="screen"] .entete')!;
        return {
          title: { scroll: h1.scrollWidth, client: h1.clientWidth },
          boxes: {
            zoom: box(head.querySelector('.fil .up')),
            title: box(h1),
            pill: box(head.querySelector('[data-testid="state-pill"]')),
            bar: box(head.querySelector('.actions')),
          },
        };
      });
      expect(m.title.scroll).toBeLessThanOrEqual(m.title.client);
      const order = [m.boxes.zoom, m.boxes.title, m.boxes.pill, m.boxes.bar];
      for (let i = 0; i + 1 < order.length; i++) expect(order[i].right, `box ${i} against box ${i + 1}`).toBeLessThanOrEqual(order[i + 1].left + 0.5);
      // The sentence of the state is the Summary's; the pill carries a short word.
      expect((await page.getByTestId('state-pill').innerText()).length).toBeLessThan(30);
      await expect(page.getByTestId('summary-state')).toBeVisible();
    });
  }
});
