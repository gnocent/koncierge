import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { measure } from './measure';
import { openMenu } from './frame-helpers';

// The page of one connector, at /c/:cl/connect/:connect/:connector.
const pageUrl = (cl: string, connect: string, name: string, view?: string) => `/c/${encodeURIComponent(cl)}/connect/${encodeURIComponent(connect)}/${encodeURIComponent(name)}${view ? `?view=${view}` : ''}`;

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
    for (const id of ['tasks', 'failures', 'lag', 'rate', 'dlq']) {
      const tile = page.getByTestId(`connector-top-${id}`);
      await expect(tile).toBeVisible();
      await expect(tile).not.toHaveText(/^\s*[\d–]+\s*$/); // never a bare value: a label comes with it
    }
    const total = api.tasks.length;
    const running = api.tasks.filter((x: { state: string }) => x.state === 'RUNNING').length;
    await expect(page.getByTestId('connector-top-tasks')).toContainText(new RegExp(`\\b${running}\\b.*\\b${total}\\b`));
    // While something fails, what the connector is stays folded under its name.
    const unfold = async () => {
      const identity = page.locator('details.identity');
      if ((await identity.count()) && !(await identity.evaluate((d) => (d as HTMLDetailsElement).open))) await identity.locator('summary').click();
    };
    await unfold();
    // The short name of the class is written, the whole of it is said in the help of the value.
    await expect(page.getByTestId('connector-summary-class')).toHaveText(api.class.split('.').at(-1)!);
    await expect(page.getByTestId('connector-summary-class')).toHaveAttribute('aria-description', api.class);
    await expect(page.getByTestId('connector-summary-type')).toBeVisible();
    if (api.worker) await expect(page.getByTestId('connector-summary-worker')).toHaveText(api.worker);
    await expect(page.getByTestId('connector-summary-managed')).toBeVisible();
    // The figures and the identity stay over the other panes.
    await page.getByTestId('connector-tab-flow').click();
    await expect(page.getByTestId('connector-sheet-band')).toBeVisible();
    await unfold();
    await expect(page.getByTestId('connector-summary-class')).toBeVisible();
  });

  test('a connector that does not exist says so in a phrase', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'no-such-connector'));
    await expect(page.getByTestId('connector-gone')).toBeVisible();
  });

  test('the Summary shows what to do, the trace on demand, the tasks and the dead letter queue', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'summary'));
    // The tasks: one block per task of the API, with its state.
    await expect(page.getByTestId('connector-task')).toHaveCount(api.tasks.length);
    for (const tk of api.tasks as { id: number; state: string }[]) {
      await expect(page.locator(`[data-testid="connector-task"][data-task="${tk.id}"]`)).toHaveAttribute('data-state', tk.state);
    }
    // What to do about the failed task, its trace shown on demand.
    await expect(page.getByTestId('connector-side-todo')).toContainText(/\S/);
    await expect(page.getByTestId('connector-sheet-trace')).toHaveCount(0);
    await page.getByTestId('connector-side-trace').click();
    await expect(page.getByTestId('connector-sheet-trace')).toBeVisible();
    // A sink: the figure of its dead letter queue, or that it has none.
    await expect(page.getByTestId('connector-top-dlq')).toBeVisible();
  });

  // Adapted in C5.24b (intended change): the causes offer their gestures from the page now; the old panel's buttons stay absent.
  test('no button of the old panel on the page', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'summary'));
    await expect(page.getByTestId('connector-task').first()).toBeVisible();
    for (const id of ['connector-pause', 'connector-resume', 'connector-restart']) await expect(page.getByTestId(id)).toHaveCount(0);
  });

  // Intended change (C5.25c): the restart of a task is offered from the page, to an operator at the present only.
  test('the restart of a task opens its form, sends nothing but the plan; a reader does not see it', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD' && !r.url().endsWith('/actions/plan')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'summary'));
    await expect(page.getByTestId('connector-task').first()).toBeVisible();
    const first = page.getByTestId('connector-task-restart').first();
    await expect(first).toBeVisible();
    await first.click();
    await expect(first).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-panel')).toHaveCount(1);
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'task.restart');
    expect(writes).toEqual([]);
  });
  test('a reader has no restart of a task', async ({ page }) => {
    await login(page, 'lecteur');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'summary'));
    await expect(page.getByTestId('connector-task').first()).toBeVisible();
    await expect(page.getByTestId('connector-task-restart')).toHaveCount(0);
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
    await expect(page.getByTestId('connector-config-families')).toBeVisible();
    // The two converters are said even when the workers give them: those are not keys of the connector.
    await expect(page.locator('[data-testid="connector-config-entry"]:not(.inherited)')).toHaveCount(keys.length);
    await expect(page.getByTestId('connector-config-raw')).toHaveCount(0);
    await page.getByTestId('connector-config-raw-view').click();
    await expect(page).toHaveURL(/[?&]config=raw/);
    await expect(page.getByTestId('connector-config-families')).toHaveCount(0);
    expect(Object.keys(JSON.parse(await page.getByTestId('connector-config-raw').locator('pre').innerText()))).toHaveLength(keys.length);
    await page.getByTestId('connector-config-readable-view').click();
    await expect(page).not.toHaveURL(/config=raw/);
    await expect(page.getByTestId('connector-config-families')).toBeVisible();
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

test.describe('the positions of a sink, in the Summary', () => {
  test('one bar per partition read, which says its position, its end and its lag', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'summary'));
    await expect(page.getByTestId('connector-summary')).toBeVisible();
    const parts = api.sink?.read ? api.sink.partitions.length : 0;
    if (parts > 0) {
      await expect(page.getByTestId('connector-offsets-bar')).toHaveCount(parts);
      await expect(page.getByTestId('connector-offsets-bar').first()).toHaveAttribute('aria-label', /position.*(sur|of).*(retard|lag)/);
    } else {
      await expect(page.getByTestId('connector-offsets-bar')).toHaveCount(0);
      await expect(page.getByTestId('connector-offsets-unread').or(page.getByTestId('connector-offsets-none'))).toBeVisible();
    }
  });
});

test.describe('the Activity pane of a connector', () => {
  test('opens on the drawing, the table is the other view and is held in the address', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'frise');
    await expect(page.getByTestId('connector-activity')).toBeVisible();
    await expect(page.getByTestId('connector-journal')).toHaveCount(0);
    await page.getByTestId('connector-activity-journal-view').click();
    await expect(page).toHaveURL(/[?&]form=table/);
    await expect(page.getByTestId('connector-journal')).toBeVisible();
    await expect(page.getByTestId('connector-activity')).toHaveCount(0);
    await page.getByTestId('connector-activity-frise-view').click();
    await expect(page).not.toHaveURL(/form=table/);
    await expect(page.getByTestId('connector-activity')).toBeVisible();
  });
  test('the period is told, and what waits for a sink shares the axis of its tasks', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    // The period is that of the foot; the drawing ends on the present.
    await expect(page.getByTestId('time-band')).toBeVisible();
    await expect(page.getByTestId('connector-activity')).toContainText('maintenant');
    await expect(page.getByTestId('connector-activity-lag')).toBeVisible();
  });
});

test.describe('the Flow pane of a connector', () => {
  test('opens on the drawing, a node for the topic of the API and its sheet, then the table, in the address', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    expect(api.flows.length).toBeGreaterThan(0);
    const flow = page.getByTestId('connector-flow');
    await expect(flow.getByTestId('connector-flow-node')).toHaveCount(Math.min(api.flows.length, 12));
    await expect(page.getByTestId('connector-topics')).toHaveCount(0);
    // Each topic of the API is a node; a sink whose own group was read has its first topic on the right without a click.
    for (const f of api.flows.slice(0, 12) as { topic: string }[]) await expect(flow.getByRole('button', { name: f.topic, exact: true })).toBeVisible();
    const own = (api.flows as { readers?: { own?: boolean }[] }[]).some((f) => f.readers?.some((r) => r.own));
    if (own) await expect(page.getByTestId('connector-node-sheet')).toHaveAttribute('data-node', /.+/);
    else await expect(page.getByTestId('connector-node-sheet')).toHaveCount(0);
    await page.getByTestId('connector-flow-table-view').click();
    await expect(page).toHaveURL(/[?&]flow=table/);
    await expect(page.getByTestId('connector-flow-node')).toHaveCount(0);
    for (const t of api.all_topics as string[]) await expect(flow.locator('tbody')).toContainText(t);
    await page.getByTestId('connector-flow-sankey-view').click();
    await expect(page).not.toHaveURL(/flow=/);
    await expect(flow.getByTestId('connector-flow-node').first()).toBeVisible();
  });

  test('a click on a topic opens its sheet on the right, in the address, with the shortcuts', async ({ page }) => {
    await login(page);
    const api = await read(page, '/api/v1/clusters/pilote/connect/main/audit-sink');
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    const name: string = api.flows[0].topic;
    const node = page.getByTestId('connector-flow').getByRole('button', { name, exact: true });
    await node.click();
    await expect(page).toHaveURL(/[?&]node=/);
    await expect(node).toHaveAttribute('aria-pressed', 'true');
    const sheet = page.getByTestId('connector-node-sheet');
    await expect(sheet).toHaveAttribute('data-node', name);
    await expect(page.getByTestId('connector-node-rate')).toContainText(/\S/);
    // The ways out are links of the column, no menu.
    await expect(sheet.locator('[role="menu"]')).toHaveCount(0);
    await expect(sheet.getByTestId('connector-node-topic')).toHaveAttribute('href', new RegExp(`/t/${encodeURIComponent(name).replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`));
    await expect(sheet.getByTestId('connector-node-messages')).toHaveAttribute('href', /\/messages\?.*topic=/);
    // The group of the connector is said by the box at the foot of the column, not by the sheet of a topic.
    if (api.group) await expect(page.getByTestId('connector-side-group')).toHaveAttribute('href', /\/g\//);
    else await expect(page.getByTestId('connector-side-group')).toHaveCount(0); // a group the cluster does not have gets no link (ddd6e7bf)
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/node=/);
  });
});


// v34 C5.21 to C5.23: the Activity pane. The history of `histoire` is produced by the seed (failures, gestures, a worker that changed).
const activity = (name: string, extra = '', win = '15d') => `/c/histoire/connect/main/${name}?view=history&win=${win}${extra}`;

test.describe('the Activity pane of a connector', () => {
  test('the recurrences are an axis of the pane, over 13 weeks', async ({ page }) => {
    await login(page);
    await page.goto(activity('audit-sink'));
    await expect(page.getByTestId('connector-activity-habit')).toContainText('13');
    await page.getByTestId('connector-activity-habit').click();
    await expect(page).toHaveURL(/[?&]by=habit/);
    await expect(page.getByTestId('connector-habit')).toBeVisible();
  });

  test('a click on a gesture of the drawing opens its detail on the right and stays on the drawing; a click in the table does the same', async ({ page }) => {
    await login(page);
    await page.goto(activity('orders-source'));
    await page.getByTestId('connector-activity-gesture').first().click();
    await expect(page).toHaveURL(/[?&]event=/);
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'frise');
    const sheet = page.getByTestId('connector-event-sheet');
    await expect(sheet).toBeVisible();
    await expect(page.getByTestId('connector-event-when')).toContainText(/\S/);
    await page.getByTestId('connector-event-close').click();
    await expect(sheet).toHaveCount(0);
    await expect(page).not.toHaveURL(/event=/);
    await page.getByTestId('connector-activity-journal-view').click();
    await page.getByTestId('journal-line').first().click();
    await expect(sheet).toBeVisible();
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-view', 'journal');
    // The event is read in the address: a reload shows the same sheet.
    const key = await sheet.getAttribute('data-event');
    await page.reload();
    await expect(page.getByTestId('connector-event-sheet')).toHaveAttribute('data-event', key as string);
  });

  test('the detail of a failure folds its trace, and names its task with the shortcuts', async ({ page }) => {
    await login(page);
    await page.goto(activity('audit-sink', '&form=table'));
    await page.locator('[data-testid="journal-line"][data-type="connector.failed"]').first().click();
    const trace = page.getByTestId('connector-event-trace');
    await expect(trace).toBeVisible();
    await expect(trace).not.toHaveAttribute('open', '');
    await expect(page.getByTestId('connector-event-task-id')).toBeVisible();
    await openMenu(page.getByTestId('connector-event-sheet'));
    await expect(page.getByTestId('connector-event-task-icon')).toBeVisible();
    await expect(page.getByTestId('connector-event-task')).toHaveAttribute('href', /\/connect\/main\/audit-sink/);
  });

  test('the drawing follows the date and the period of the address, with no real clock', async ({ page }) => {
    await login(page);
    const at = 1_765_000_000_000;
    await page.goto(activity('audit-sink', `&at=${at}`, '24h'));
    const timeline = page.getByTestId('connector-history');
    await expect(timeline).toHaveAttribute('data-to', String(at));
    await expect(timeline).toHaveAttribute('data-from', String(at - 86_400_000));
    await page.goto(activity('audit-sink', `&at=${at}`, '7d'));
    await expect(page.getByTestId('connector-history')).toHaveAttribute('data-from', String(at - 7 * 86_400_000));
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
    // The positions are offered for a source only: a sink has its consumer group.
    expect(all).not.toContain('connector-action-offsets');
    expect(all).toContain('connector-action-delete');
    expect(all.filter((i) => i === 'connector-action-pause' || i === 'connector-action-resume')).toHaveLength(1);
    expect(all).toHaveLength(5);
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
  test('a stopped sink has no form of offsets, and says where they are: the group', async ({ page }) => {
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/warehouse-sink', stopped('warehouse-sink'));
    await login(page);
    await page.goto(warehouse());
    await expect(page.getByTestId('connector-name')).toHaveAttribute('data-state', 'STOPPED');
    await expect(page.getByTestId('connector-action-offsets')).toHaveCount(0);
    await expect(page.getByTestId('connector-side-group')).toHaveAttribute('href', /\/g\/connect-warehouse-sink/);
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
      await expect(page.locator(`[data-testid="connect-row"][data-connector="${name}"]`)).toHaveCount(0);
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
  test('four panes, Activity first, each one reached by its tab and held in the address', async ({ page }) => {
    await login(page);
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    const tabs = page.locator('[data-testid^="connector-tab-"]');
    await expect(tabs).toHaveCount(4);
    await expect(page.getByTestId('connector-pane-history')).toBeVisible();
    for (const [id, view] of [['summary', 'summary'], ['flow', 'flow'], ['config', 'config'], ['history', null]] as const) {
      await page.getByTestId(`connector-tab-${id}`).click();
      await expect(page.getByTestId(`connector-pane-${id}`)).toBeVisible();
      await expect.poll(() => new URL(page.url()).searchParams.get('view')).toBe(view);
    }
  });

  test('S-6: a source and a sink each draw their topics, and neither is empty', async ({ page }) => {
    await login(page);
    for (const [name, type] of [['orders-source', 'source'], ['audit-sink', 'sink']] as const) {
      const api = await read(page, `/api/v1/clusters/pilote/connect/main/${name}`);
      expect(api.type).toBe(type);
      await page.goto(pageUrl('pilote', 'main', name, 'flow'));
      const flow = page.getByTestId('connector-flow');
      await expect(flow.getByRole('button', { name: api.flows[0].topic, exact: true })).toBeVisible();
      await expect(flow).toContainText(name);
      await expect(page.getByTestId('connector-no-topics')).toHaveCount(0);
    }
  });

  test('1440 x 900: the first screen has its figures and its tasks, and 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
    const t0 = Date.now();
    await page.goto(pageUrl('pilote', 'main', 'audit-sink'));
    await expect(page.getByTestId('connector-sheet-band')).toBeVisible();
    await expect(page.getByTestId('connector-activity-lane').first()).toBeVisible();
    measure('connector sheet first screen', Date.now() - t0, 10_000);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="connector-flow"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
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

  test('a connector with no topic draws nothing but says so, and the page holds', async ({ page }) => {
    await login(page);
    await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/audit-sink', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, flows: [], all_topics: [], topics: [] } });
    });
    await page.goto(pageUrl('pilote', 'main', 'audit-sink', 'flow'));
    await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
    await expect(page.getByTestId('connector-flow-node')).toHaveCount(0);
    await expect(page.getByTestId('connector-no-topics')).toBeVisible();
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
    await expect(page.getByTestId('connector-pane-history')).toHaveAttribute('data-ready', 'silent');
  });

  test('a past date: the four panes still open, and the page sends no request that writes', async ({ page }) => {
    await login(page);
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.method() !== 'HEAD') writes.push(`${r.method()} ${r.url()}`);
    });
    for (const view of ['', 'summary', 'flow', 'config']) {
      await page.goto(`${pageUrl('pilote', 'main', 'audit-sink', view || undefined)}${view ? '&' : '?'}at=1765000000000`);
      await expect(page.getByTestId('connector-name')).toContainText('audit-sink');
      await expect(page.getByTestId('actions-past')).toBeVisible();
    }
    expect(writes).toEqual([]);
  });

  test('the list shows the summary on the right: a click puts peek= in the address, the list stays, the link opens the sheet', async ({ page }) => {
    await login(page);
    await page.goto('/c/pilote/connect?as=table');
    const row = page.locator('[data-testid="connect-row"][data-connector="audit-sink"]');
    await row.click();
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
    const row = page.locator('[data-testid="connect-row"][data-connector="audit-sink"]');
    await row.click();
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
      // The sentence of the state is the verdict of the figures; the pill carries a short word.
      expect((await page.getByTestId('state-pill').innerText()).length).toBeLessThan(30);
      await expect(page.getByTestId('connector-sheet-band')).toBeVisible();
    });
  }
});
