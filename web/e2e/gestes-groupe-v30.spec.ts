import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { crossingUrl, openRemoval } from './conso-helpers';
import { view } from './frame-helpers';

// The gestures on a group, the rest (lot B2b of the v30), as a person sees them, on the preset gestes (see gestes-groupe-v29.spec.ts).
// Nothing here confirms an action unless it says so: the specs read the preview, which writes nothing.
const base = '/c/gestes';

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** What a form sends to ask for its preview: the next request to /actions/plan. */
async function planSent(page: Page, ask: () => Promise<void>): Promise<Record<string, unknown>> {
  const sent = page.waitForRequest((r) => r.url().includes('/clusters/gestes/actions/plan') && r.method() === 'POST');
  await ask();
  return (await sent).postDataJSON() as Record<string, unknown>;
}

/** orders-archive (stopped, behind on the 24 partitions of orders), reset by a step back of `back` messages, its plan shown. */
async function relativePlan(page: Page, back = '100') {
  await page.goto(`${base}/g/orders-archive?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-relative').click();
  await page.getByTestId('offsets-rel-n').fill(back);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-table')).toBeVisible();
}

/** A personal token, to call the tools of the assistant as a client of MCP does. */
async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', { data: { name: `gestes v30 ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  return (await r.json()).token;
}
/** What a tool of the assistant prepares: the path (with its ?plan=) that its link points to. */
async function assistantPlan(page: Page, bearer: string, name: string, args: Record<string, unknown>) {
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'gestes', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const url = new URL(JSON.parse(res.content[0].text).link);
  return url.pathname + url.search;
}

test.describe('export', () => {
  test('the plan is saved as the CSV of the tools: one line topic,partition,offset for each partition of its topics, as the preview says', async ({ page }) => {
    await relativePlan(page);
    await page.getByTestId('plan-table-more').click();
    const rows = await page.getByTestId('plan-table-row').evaluateAll((els) => els.map((e) => [e.getAttribute('data-topic'), e.getAttribute('data-partition'), e.getAttribute('data-new')].join(',')));
    expect(rows).toHaveLength(24);
    const download = page.waitForEvent('download');
    await page.getByTestId('plan-export-button').click();
    const file = await download;
    expect(file.suggestedFilename()).toBe('orders-archive-plan.csv');
    const text = readFileSync((await file.path())!, 'utf8');
    expect(text.trim().split('\n')).toEqual(rows);
    expect(text.endsWith('\n')).toBe(true);
    expect(text).not.toMatch(/topic,partition/);
  });

  test('a position typed by hand goes in the file in place of the one proposed', async ({ page }) => {
    await relativePlan(page);
    const input = page.getByTestId('plan-table-input').first();
    await input.fill('12345');
    const download = page.waitForEvent('download');
    await page.getByTestId('plan-export-button').click();
    const text = readFileSync((await (await download).path())!, 'utf8');
    expect(text.split('\n')[0]).toMatch(/^orders,\d+,12345$/);
  });

  test('a plan cut to its first rows is not exported, and the screen says why', async ({ page }) => {
    await page.route('**/clusters/gestes/actions/plan', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      if (body.kind === 'offsets.reset') body.changes_total = (body.changes?.length ?? 0) + 976;
      await route.fulfill({ response: r, json: body });
    });
    await relativePlan(page);
    await expect(page.getByTestId('plan-export-button')).toBeDisabled();
    await expect(page.getByTestId('plan-export-refused')).toHaveAttribute('data-why', 'cut');
    await expect(page.getByTestId('plan-export-refused')).toContainText('coupé à 1 000 lignes');
  });

  test('a plan that erases positions is not exported', async ({ page }) => {
    await page.route('**/clusters/gestes/actions/plan', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      if (body.kind === 'offsets.reset' && body.changes?.length) body.changes[0].new = -1;
      await route.fulfill({ response: r, json: body });
    });
    await relativePlan(page);
    await expect(page.getByTestId('plan-export-button')).toBeDisabled();
    await expect(page.getByTestId('plan-export-refused')).toHaveAttribute('data-why', 'erases');
  });

  test('the panel of a jump offers the file of its plan', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'tiles'));
    await expect(page.getByTestId('group-advice-blocked')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('group-advice-blocked-skip').click();
    await expect(page.getByTestId('skip-export')).toBeVisible();
    const download = page.waitForEvent('download');
    await page.getByTestId('plan-export-button').click();
    const text = readFileSync((await (await download).path())!, 'utf8');
    // One format everywhere (what the streams tool wants too): a line for every partition of the topic, the plan's position for the one it
    // moves, and the position the group holds for the 23 others.
    const held = (await commits(page, 'billing-sink')) ?? {};
    const lines = text.trim().split('\n').map((l) => l.split(','));
    expect(lines).toHaveLength(24);
    expect(lines.map((l) => Number(l[1]))).toEqual(Array.from({ length: 24 }, (_, i) => i));
    for (const [topic, partition, offset] of lines) {
      if (partition === '19') expect(Number(offset)).toBeGreaterThan(held[`orders/19`]);
      else expect(Number(offset), `${topic}/${partition}`).toBeLessThanOrEqual(held[`${topic}/${partition}`]); // read before, the group reads on
    }
  });
});

test.describe('import', () => {
  const FILE = ['topic,partition,offset', 'orders,0,1000', 'orders,1,2000', 'orders,2,abc', 'orders,3,-5', 'orders,31,1500', 'orders,1,3000', 'other,0,5', 'orders,4'].join('\n') + '\n';

  async function open(page: Page, text = FILE) {
    await page.goto(`${base}/g/orders-archive?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('offsets-import-open').click();
    await page.getByTestId('plan-import-file').setInputFiles({ name: 'plan-rejeu.csv', mimeType: 'text/csv', buffer: Buffer.from(text) });
    await expect(page.getByTestId('plan-import-report')).toBeVisible();
  }

  test('each line says what becomes of it: kept, or set aside with its reason, and nothing is corrected in silence', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('plan-import-summary')).toContainText('2 lignes retenues');
    await expect(page.getByTestId('plan-import-summary')).toContainText('6 ignorées');
    await expect(page.getByTestId('plan-import-summary')).toContainText('22 partitions sans ligne, inchangées');
    await expect(page.getByTestId('plan-import-summary')).toContainText('en-tête reconnue');
    const why = async (line: number) => page.locator(`[data-testid="plan-import-ignored"][data-line="${line}"]`).getAttribute('data-why');
    expect(await why(4)).toBe('unreadable');
    expect(await why(5)).toBe('negative');
    expect(await why(6)).toBe('unknown_partition');
    expect(await why(7)).toBe('duplicate');
    expect(await why(8)).toBe('unknown_topic');
    expect(await why(9)).toBe('unreadable');
    await expect(page.locator('[data-testid="plan-import-ignored"][data-line="6"]')).toContainText('24 partitions');
    await expect(page.locator('[data-testid="plan-import-ignored"][data-line="7"]')).toContainText('ligne 3');
    await expect(page.getByTestId('plan-import-without')).toContainText('orders');
  });

  test('a file with many lines set aside tells the first 20, then counts the others', async ({ page }) => {
    const bad = Array.from({ length: 27 }, (_, i) => `orders,${100 + i},5`); // partitions that the topic does not have
    await open(page, ['orders,0,1000', ...bad].join('\n') + '\n');
    await expect(page.getByTestId('plan-import-summary')).toContainText('27 ignorées');
    await expect(page.getByTestId('plan-import-ignored')).toHaveCount(20);
    await expect(page.getByTestId('plan-import-ignored-more')).toContainText('et 7 autres lignes ignorées');
  });

  test('the lines kept fill the plan as positions, to be previewed: only those partitions move', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('plan-import-fill')).toContainText('Remplir le plan avec ces 2 lignes');
    await page.getByTestId('plan-import-fill').click();
    await expect(page.getByTestId('plan-import')).toHaveCount(0);
    await expect(page.getByTestId('offsets-typed-only')).toContainText('2');
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent).toMatchObject({ kind: 'offsets.reset', group: 'orders-archive', to: 'positions', positions: [{ topic: 'orders', partition: 0, offset: 1000 }, { topic: 'orders', partition: 1, offset: 2000 }] });
    await expect(page.getByTestId('action-preview')).toBeVisible();
  });

  test('a file without header is read the same, and a file with nothing usable fills nothing', async ({ page }) => {
    await open(page, 'orders,5,42\norders,6,43\n');
    await expect(page.getByTestId('plan-import-summary')).toContainText('2 lignes retenues');
    await expect(page.getByTestId('plan-import-summary')).not.toContainText('en-tête');
    await page.getByTestId('plan-import-file').setInputFiles({ name: 'rien.csv', mimeType: 'text/csv', buffer: Buffer.from('rien,du,tout\n') });
    await expect(page.getByTestId('plan-import-summary')).toContainText('0 ligne retenue');
    await expect(page.getByTestId('plan-import-fill')).toBeDisabled();
  });
});

test.describe('portée', () => {
  test('the partitions of a machine: the plan holds exactly those that the dated assignment gives it, topics mixed', async ({ page }) => {
    await page.goto(`${base}/g/billing-sink?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await expect(page.getByTestId('scope-picker')).toBeVisible();
    await expect(page.getByTestId('scope-assignment')).toContainText('Affectation en vigueur');
    // The assignment as the API gives it: the squares follow it, one for each partition.
    const members = await page.evaluate(async () => {
      const r = await fetch('/api/v1/clusters/gestes/groups/billing-sink/assignment');
      return (await r.json()) as { hosts: { host: string; parts: { topic: string; partitions: number[] }[] }[] };
    });
    expect(members.hosts.length).toBeGreaterThan(1);
    await page.getByTestId('scope-all').click();
    const total = members.hosts.flatMap((h) => h.parts.flatMap((p) => p.partitions)).length;
    await expect(page.getByTestId('scope-square')).toHaveCount(total);

    await page.getByTestId('scope-machine').click();
    const host = members.hosts[members.hosts.length - 1];
    await page.locator(`[data-testid="scope-host"][data-host="${host.host}"]`).click();
    const mine = host.parts.flatMap((p) => p.partitions.map((id) => `${p.topic}/${id}`));
    await expect(page.getByTestId('scope-square')).toHaveCount(mine.length);
    await expect(page.getByTestId('scope-machine-say')).toContainText(`Les ${total - mine.length} autres partitions du consumer group ne bougent pas`);
    await page.getByTestId('offsets-to-relative').click();
    await page.getByTestId('offsets-rel-n').fill('100');
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent).toMatchObject({ kind: 'offsets.reset', group: 'billing-sink', to: 'shift:-100', force: true });
    const asked = (sent.parts as { topic: string; partitions: number[] }[]).flatMap((p) => p.partitions.map((id) => `${p.topic}/${id}`)).sort();
    expect(asked).toEqual([...mine].sort());
    await expect(page.getByTestId('action-preview')).toBeVisible();
    // The plan has those rows and no others.
    await page.getByTestId('plan-table-more').click().catch(() => {});
    await expect(page.getByTestId('plan-table-summary')).toContainText(`${mine.length} partition`);
  });

  test('a group never seen with members has no scope by machine: the block is off, with its reason', async ({ page }) => {
    await page.goto(`${base}/g/legacy-reporting?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await expect(page.getByTestId('scope-picker')).toBeVisible();
    await expect(page.getByTestId('scope-machine')).toBeDisabled();
    await expect(page.getByTestId('scope-unknown')).toBeVisible();
    await expect(page.getByTestId('scope-unknown')).toContainText(/quelle machine|affectation des partitions/);
  });
});

test.describe('groupe neuf', () => {
  async function open(page: Page, group = 'orders-archive') {
    await page.goto(`${base}/g/${group}?view=messages`);
    await page.getByTestId('group-action-fresh').click();
    await expect(page.getByTestId('fresh-name')).toBeVisible();
  }

  test('like the group now: the positions are shown before the preview, and the preview is the request with them, the source as a label', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    await expect(page.getByTestId('fresh-positions')).toContainText('24 positions écrites');
    await expect(page.getByTestId('fresh-positions')).toContainText('orders-archive n’est pas modifié');
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    await page.getByTestId('fresh-name').fill('orders-archive-test');
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent).toMatchObject({ kind: 'offsets.reset', group: 'orders-archive-test', fresh: true, topics: ['orders'], to: 'positions', source: 'orders-archive' });
    expect((sent.positions as unknown[]).length).toBe(24);
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(page.getByTestId('action-blocker-group_exists')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toContainText('Créer orders-archive-test');
  });

  test('the start and the end of the log are those of the last reading, dated, and the end says what it leaves out', async ({ page }) => {
    await open(page);
    await page.getByTestId('fresh-start-start').click();
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    await expect(page.getByTestId('fresh-read-at')).toBeVisible();
    await expect(page.getByTestId('fresh-bound-say')).toContainText('début de son log');
    await page.getByTestId('fresh-start-end').click();
    await expect(page.getByTestId('fresh-end-say')).toContainText('arrivés depuis cette lecture');
    await page.getByTestId('fresh-name').fill('orders-archive-fin');
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent.to).toBe('positions');
    expect(sent.source).toBeUndefined();
  });

  test('a date: the screen says the limit of 1 000 rows, a first preview works the positions out, and what is asked is positions, never the date', async ({ page }) => {
    await open(page);
    await page.getByTestId('fresh-start-date').click();
    await expect(page.getByTestId('fresh-date-limit')).toContainText('1 000 lignes');
    await expect(page.getByTestId('fresh-date-resolve')).toBeDisabled();
    const at = new Date(Date.now() - 5 * 60_000);
    const local = new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
    await page.getByTestId('fresh-date').fill(local);
    await page.getByTestId('fresh-name').fill('orders-archive-hier');
    const first = await planSent(page, () => page.getByTestId('fresh-date-resolve').click());
    expect(first).toMatchObject({ kind: 'offsets.reset', fresh: true, topics: ['orders'] });
    expect(String(first.to)).toMatch(/^date:\d+$/);
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    const sent = await planSent(page, () => page.getByTestId('action-preview-button').click());
    expect(sent.to).toBe('positions');
    expect(sent.fresh).toBe(true);
  });

  test('a date: the positions are worked out again when the date or the name changes, and a partition without a position blocks, named, instead of being left out', async ({ page }) => {
    await open(page);
    await page.getByTestId('fresh-start-date').click();
    const at = new Date(Date.now() - 5 * 60_000);
    const local = new Date(at.getTime() - at.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
    // Without a click: the date alone asks for the positions, and the name or a new date asks again.
    const first = await planSent(page, () => page.getByTestId('fresh-date').fill(local));
    expect(String(first.to)).toMatch(/^date:\d+$/);
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    const named = await planSent(page, () => page.getByTestId('fresh-name').fill('orders-archive-dated'));
    expect(named.group).toBe('orders-archive-dated');
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    const later = new Date(at.getTime() + 60_000);
    const localLater = new Date(later.getTime() - later.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
    const again = await planSent(page, () => page.getByTestId('fresh-date').fill(localLater));
    expect(String(again.to)).not.toBe(String(first.to));
    await expect(page.getByTestId('fresh-positions')).toHaveAttribute('data-count', '24');
    // The preview of the date comes back with a partition that the cluster gave no position for: nothing is shown as positions.
    await page.route('**/clusters/gestes/actions/plan', async (route) => {
      const real = await route.fetch();
      const plan = await real.json();
      plan.changes = plan.changes.slice(1);
      plan.changes_total = plan.changes.length;
      plan.blockers = [...plan.blockers, { code: 'fresh_date_unresolved', detail: 'orders/0' }];
      await route.fulfill({ response: real, json: plan });
    });
    await page.getByTestId('fresh-date-resolve').click();
    await expect(page.getByTestId('fresh-error')).toContainText('orders/0');
    await expect(page.getByTestId('fresh-positions')).toHaveCount(0);
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  });

  test('a name that is taken is refused at the preview, and a source that reads is warned of', async ({ page }) => {
    await open(page, 'billing-sink');
    await page.getByTestId('fresh-name').fill('orders-archive');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-group_exists')).toBeVisible();
    await expect(page.getByTestId('action-blocker-group_exists')).toContainText('existe déjà');
    await page.getByTestId('fresh-name').fill('billing-sink-copie');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('action-blocker-group_exists')).toHaveCount(0);
    await expect(page.getByTestId('action-warning-fresh_source_active')).toContainText('billing-sink lit encore');
  });
});

/** The positions of a group as the API reads them: `topic/partition` and the commit. */
async function commits(page: Page, group: string): Promise<Record<string, number> | null> {
  return page.evaluate(async (g) => {
    const r = await fetch(`/api/v1/clusters/gestes/groups/${g}?limit=5000`);
    if (r.status === 404) return null;
    const d = (await r.json()) as { positions?: { topic: string; partition: number; commit?: number }[] };
    return Object.fromEntries((d.positions ?? []).filter((p) => p.commit !== undefined).map((p) => [`${p.topic}/${p.partition}`, p.commit as number]));
  }, group);
}

// Deleting a group and making it again from the journal: one story, so one serial block (the group of the preset that is deleted is
// legacy-reporting, empty, whose last commit is old).
test.describe.serial('supprimer et restaurer', () => {
  let before: Record<string, number> | null = null;

  test('the preview says what is erased and what an application meets, the name is retyped (or copied) with the gap said, and the group goes', async ({ page }) => {
    before = await commits(page, 'legacy-reporting');
    expect(Object.keys(before ?? {}).length).toBeGreaterThan(0);
    await page.goto(`${base}/g/legacy-reporting?view=messages`);
    await openRemoval(page);
    await page.getByTestId('group-action-group-delete').click();
    await expect(page.getByTestId('group-delete-preview')).toBeVisible();
    await expect(page.getByTestId('group-delete-preview')).toHaveAttribute('data-positions', String(Object.keys(before ?? {}).length));
    await expect(page.getByTestId('group-delete-card')).toContainText('0 membre');
    await expect(page.getByTestId('group-delete-state')).toHaveText('Vide');
    await expect(page.getByTestId('group-delete-warning')).toContainText('pas les messages');
    await expect(page.getByTestId('group-delete-earliest')).toContainText('relus');
    await expect(page.getByTestId('group-delete-latest')).toContainText('sautés');
    await expect(page.getByTestId('group-delete-none')).toContainText('partitions sans position');
    await expect(page.getByTestId('group-delete-sum')).toContainText('aucun message de topic touché');
    await expect(page.getByTestId('action-warning-auto_reset_unknown')).toBeVisible();
    await expect(page.getByTestId('group-delete-keep-end')).toBeVisible();
    // The name: the button stays off, and the screen says exactly what differs.
    const go = page.getByTestId('action-confirm');
    await expect(go).toBeDisabled();
    await page.getByTestId('action-typed').fill('legacy-reportin');
    await expect(page.getByTestId('action-retype-gap')).toContainText('Il manque 1 caractère');
    await expect(page.getByTestId('action-retype-gap')).toContainText('…cy-reportin au lieu de …cy-reporting');
    await expect(go).toBeDisabled();
    await page.getByTestId('action-typed').fill('legacy-reportingg');
    await expect(page.getByTestId('action-retype-gap')).toContainText('1 caractère de trop');
    await expect(page.getByTestId('action-copy-name')).toBeVisible();
    await page.getByTestId('action-typed').fill('legacy-reporting');
    await expect(page.getByTestId('action-retype-gap')).toHaveCount(0);
    await expect(go).toBeEnabled();
    await go.click();
    await expect(page.getByTestId('action-done')).toContainText('Consumer group legacy-reporting supprimé');
    await expect(page.getByTestId('action-done')).toContainText('Voir au journal');
    expect(await commits(page, 'legacy-reporting')).toBeNull();
  });

  test('the journal keeps the deletion with its positions, and restoring makes the group again at those positions, without the check of going back', async ({ page }) => {
    await page.goto(`${base}/journal`);
    await view(page, 'audit-view-table');
    const entry = page.locator('[data-testid="journal-entry"][data-action="action.group.delete"]').first();
    await expect(entry).toBeVisible();
    await expect(entry).toContainText('Suppression de consumer group');
    await expect(entry).toContainText('legacy-reporting');
    await entry.getByTestId(/journal-restore-/).click();
    await expect(page.getByTestId('action-preview')).toBeVisible();
    await expect(page.getByTestId('action-help')).toContainText('recréé');
    await expect(page.getByTestId('action-help')).toContainText('le recul est voulu');
    await expect(page.getByTestId('action-blocker-offsets_backward')).toHaveCount(0);
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-done')).toBeVisible();
    // Preview equals result: the positions of the group made again are those of the journal.
    expect(await commits(page, 'legacy-reporting')).toEqual(before);
  });
});

test.describe('supprimer, avec approbation', () => {
  test('on a cluster that asks for a second operator for offsets, deleting a group is submitted, not run', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'auteur');
    await page.goto('/c/gestes-accord/g/legacy-reporting?view=messages');
    await openRemoval(page);
    await page.getByTestId('group-action-group-delete').click();
    await expect(page.getByTestId('group-delete-preview')).toBeVisible();
    await page.getByTestId('action-typed').fill('legacy-reporting');
    await expect(page.getByTestId('approval-note')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toContainText('Soumettre pour approbation');
  });
});

// A static member removed: invoices-static is a classic group with two members, one of them static (preset gestes).
test.describe.serial('retirer un membre statique', () => {
  const group = 'invoices-static';
  type Detail = { group: { members: { id: string; instance_id?: string; assigned?: Record<string, number[]> }[] } };
  const members = (page: Page) =>
    page.evaluate(async (g) => ((await (await fetch(`/api/v1/clusters/gestes/groups/${g}`)).json()) as { group: { members: { id: string; instance_id?: string; assigned?: Record<string, number[]> }[] } }).group.members, group);

  test('the guide of an active group offers the removal of its static member, which opens the panel', async ({ page }) => {
    await page.goto(`${base}/g/${group}?view=messages`);
    await page.getByTestId('group-action-reset').click();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('active-guide')).toBeVisible();
    await page.getByTestId('active-remove').click();
    await expect(page.getByTestId('member-remove-preview')).toBeVisible();
    await expect(page).not.toHaveURL(/remove=/);
  });

  test('a removal prepared by the assistant opens its panel even when the members arrive after the plan', async ({ page }) => {
    const bearer = await token(page);
    const mine = (await members(page)).find((m) => m.instance_id);
    expect(mine).toBeTruthy();
    const path = await assistantPlan(page, bearer, 'plan_group_remove_member', { group, instance_id: mine!.instance_id });
    // The reading of the group is slow: the plan of the assistant is there first, and is offered again once the members are.
    await page.route(new RegExp(`/clusters/gestes/groups/${group}(\\?|$)`), async (route) => {
      await new Promise((r) => setTimeout(r, 1500));
      await route.continue();
    });
    await page.goto(path);
    await expect(page.getByTestId('member-remove-preview')).toHaveAttribute('data-instance', mine!.instance_id!, { timeout: 30_000 });
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'group.remove_member');
    await expect(page).not.toHaveURL(/plan=/);
    expect((await members(page)).some((m) => m.instance_id === mine!.instance_id)).toBe(true); // nothing ran
  });

  test('when the stream saw that its partitions no longer advance, the preview says since when, never a countdown nor an absence', async ({ page }) => {
    // The plan is the server's; only the date that the stream of commits gives (the sim of this cluster keeps its members committing) is set.
    await page.route('**/clusters/gestes/actions/plan', async (route) => {
      const real = await route.fetch();
      const plan = await real.json();
      if (plan.kind === 'group.remove_member' && plan.after) plan.after.stalled_since = Date.now() - (2 * 3600 + 41 * 60) * 1000;
      await route.fulfill({ response: real, json: plan });
    });
    await page.goto(`${base}/g/${group}?view=members&sub=balance`);
    const mine = (await members(page)).find((m) => m.instance_id)!;
    await page.getByTestId('balance-member').and(page.locator(`[data-member="${mine.id}"]`)).click(); // the removal is on the sheet of the member
    const removal = page.getByTestId('group-member-remove-link');
    await expect(removal).toHaveAttribute('href', new RegExp(`remove=${encodeURIComponent(mine.instance_id!)}`));
    await removal.click();
    await expect(page.getByTestId('member-remove-stalled')).toContainText('Ses partitions n’avancent plus depuis 2 h 41');
    await expect(page.getByTestId('member-remove-preview')).not.toContainText('absent depuis');
    await expect(page.getByTestId('member-remove-preview')).not.toContainText('expire dans');
  });

  test('the preview names the member, the partitions it frees and the session timeout as a fact; running it leaves the others with the partitions and the positions untouched', async ({ page }) => {
    const all = await members(page);
    const mine = all.find((m) => m.instance_id);
    expect(mine).toBeTruthy();
    expect(all.length).toBeGreaterThan(1);
    const held = Object.entries(all.reduce<Record<string, number[]>>((acc, m) => (Object.entries(m.assigned ?? {}).forEach(([t, ids]) => (acc[t] = [...(acc[t] ?? []), ...ids])), acc), {}));
    const positions = await commits(page, group);
    await page.goto(`${base}/g/${group}?view=members&sub=balance`);
    await page.getByTestId('balance-member').and(page.locator(`[data-member="${mine!.id}"]`)).click(); // the removal is on the sheet of the member
    await expect(page.getByTestId('group-member-static').first()).toContainText(mine!.instance_id!);
    const removal = page.getByTestId('group-member-remove-link');
    await expect(removal).toHaveAttribute('href', new RegExp(`remove=${encodeURIComponent(mine!.instance_id!)}`));
    const sent = await planSent(page, () => removal.click());
    expect(sent).toMatchObject({ kind: 'group.remove_member', group, member: mine!.id, instance: mine!.instance_id });
    await expect(page.getByTestId('member-remove-preview')).toHaveAttribute('data-instance', mine!.instance_id!);
    const freed = Number(await page.getByTestId('member-remove-preview').getAttribute('data-partitions'));
    expect(freed).toBe(Object.values(mine!.assigned ?? {}).flat().length);
    await expect(page.getByTestId('member-remove-stays')).toContainText('membre');
    await expect(page.getByTestId('action-warning-group_rebalances')).toBeVisible();
    await expect(page.getByTestId('member-remove-sum')).toContainText('aucune position ni aucun message touché');
    // No countdown, no "absent since": a declared timeout is a fact, or nothing.
    await expect(page.getByTestId('member-remove-preview')).not.toContainText('expire dans');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-done')).toContainText(`Membre ${mine!.instance_id} retiré`);
    // Preview equals result: the member is gone, the partitions it freed are held by those who stay, the positions have not moved.
    const after = await members(page);
    expect(after.find((m) => m.instance_id === mine!.instance_id)).toBeUndefined();
    const nowHeld = Object.entries(after.reduce<Record<string, number[]>>((acc, m) => (Object.entries(m.assigned ?? {}).forEach(([t, ids]) => (acc[t] = [...(acc[t] ?? []), ...ids])), acc), {}));
    expect(nowHeld.map(([t, ids]) => [t, [...ids].sort((a, b) => a - b)])).toEqual(held.map(([t, ids]) => [t, [...ids].sort((a, b) => a - b)]));
    // The group still reads (its other member): its positions have moved on by its own commits, never back.
    const now = (await commits(page, group)) ?? {};
    for (const [k, v] of Object.entries(positions ?? {})) expect(now[k]).toBeGreaterThanOrEqual(v);
  });
});

test.describe('200 partitions', () => {
  const crossingPath = crossingUrl('gestes', 'history-sink', 'orders.history', 'tiles');

  test('the crossing of 200 partitions has its summary at the top, a square for each, and its table folded on the few that matter', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingPath);
    // So many partitions are drawn as one drawing, not one line each.
    await expect(page.getByTestId('group-lag-crowd')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByRole('group', { name: 'Verdict' })).toContainText('200 partitions sur 200');
    // The two partitions that stand still are said at the top.
    const advice = page.getByTestId('group-advice-blocked');
    await expect(advice).toBeVisible({ timeout: 90_000 });
    await expect(advice).toContainText(/partition (41|133) /);
    await expect(advice).toContainText(/La partition p(41|133) est figée aussi/);
    await expect(page.getByTestId('group-lag-row')).toHaveCount(0);
    // The table is the other view, folded on the first partitions of one value; the two that stand still head it.
    await page.goto(`${base}/g/history-sink?view=topics&form=table&by=topic&q=orders.history`);
    await expect(page.getByTestId('group-lag-row')).toHaveCount(20, { timeout: 90_000 });
    await expect(page.getByTestId('lag-table-more')).toContainText('180');
    await expect(page.locator('[data-testid="group-lag-row"][data-stuck="true"]')).toHaveCount(2);
    for (const p of ['41', '133']) await expect(page.locator(`[data-testid="group-lag-row"][data-partition="${p}"]`)).toHaveAttribute('data-stuck', 'true');
    await expect(page.getByTestId('group-lag-crowd')).toHaveCount(0);
  });

  test('a crossing of few partitions has its squares in the tiles, and none in the table', async ({ page }) => {
    await page.goto(crossingUrl('gestes', 'billing-sink', 'orders', 'tiles'));
    await expect(page.getByTestId('group-lag-line')).toHaveCount(24, { timeout: 30_000 });
    await page.getByRole('group', { name: 'Vues' }).getByRole('button', { name: 'Tableau' }).click();
    await expect(page.getByTestId('group-lag-row')).toHaveCount(24);
    await expect(page.getByTestId('group-lag-line')).toHaveCount(0);
  });
});

test.describe('saut groupé', () => {
  const crossingPath = crossingUrl('gestes', 'history-sink', 'orders.history', 'tiles');

  test('one gesture jumps the blocking message of the two partitions: one preview, one line each, the total', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingPath);
    await expect(page.getByTestId('group-advice-blocked-skip')).toContainText('Sauter les 2 messages bloquants', { timeout: 90_000 });
    const sent = await planSent(page, () => page.getByTestId('group-advice-blocked-skip').click());
    expect(sent).toMatchObject({ kind: 'offsets.skip', group: 'history-sink', parts: [{ topic: 'orders.history', partitions: [41, 133] }], to: 'shift:+1' });
    await expect(page.getByTestId('skipmany-partitions')).toHaveText('41, 133');
    await expect(page.getByTestId('skipmany-table')).toBeVisible();
    await expect(page.getByTestId('skipmany-row')).toHaveCount(2);
    for (const row of await page.getByTestId('skipmany-row').all()) expect(Number(await row.getAttribute('data-new')) - Number(await row.getAttribute('data-old'))).toBe(1);
    await expect(page.getByTestId('skipmany-sum')).toContainText('2 messages sautés');
    await expect(page.getByTestId('skipmany-offsets-note')).toContainText('N compte des offsets');
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 2 messages sur 2 partitions');
    // The file of the plan is offered, one line a partition.
    await expect(page.getByTestId('plan-export-button')).toBeEnabled();
  });

  test('a partition whose position the retention passed is refused, named, and taken out of the gesture by a click', async ({ page }) => {
    test.setTimeout(150_000);
    await page.route('**/clusters/gestes/actions/plan', async (route) => {
      const sent = route.request().postDataJSON() as { parts?: { partitions: number[] }[] };
      const r = await route.fetch();
      const body = await r.json();
      if (body.kind === 'offsets.skip' && sent.parts?.[0]?.partitions.includes(133)) {
        body.blockers = [...(body.blockers ?? []), { code: 'offsets_refused', detail: 'position_below_start', reason: 'position_below_start', names: ['orders.history/133 100 < 200'] }];
        body.changes = [];
      }
      await route.fulfill({ response: r, json: body });
    });
    await page.goto(crossingPath);
    await expect(page.getByTestId('group-advice-blocked-skip')).toContainText('Sauter les 2 messages bloquants', { timeout: 90_000 });
    await page.getByTestId('group-advice-blocked-skip').click();
    await expect(page.getByTestId('skipmany-refused-row')).toHaveAttribute('data-partition', '133');
    await expect(page.getByTestId('skipmany-refused-row')).toContainText('début du log 200');
    const sent = await planSent(page, () => page.getByTestId('skipmany-take-out').click());
    expect(sent).toMatchObject({ parts: [{ topic: 'orders.history', partitions: [41] }] });
    await expect(page.getByTestId('skipmany-refused')).toHaveCount(0);
    await expect(page.getByTestId('skipmany-partitions')).toHaveText('41');
  });

  test('?skip=41,133 opens the panel on both, and the banner of the group names the other partition that stands still', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(`${base}/g/history-sink`);
    // What stands still is said in « Que faire ? », with its gesture.
    const advice = page.getByTestId('group-advice-blocked');
    await expect(advice).toBeVisible({ timeout: 90_000 });
    await expect(advice).toContainText('est figée aussi');
    await expect(page.getByTestId('group-advice-blocked-skip')).toContainText('Sauter les 2 messages bloquants');
    await page.getByTestId('group-advice-blocked-skip').click();
    await expect(page).toHaveURL(/\/g\/history-sink(\?|$)/);
    await expect(page.getByTestId('skipmany-partitions')).toHaveText(/^\d+, \d+$/);
    await expect(page).not.toHaveURL(/skip=/);
    // One partition in the address is the jump of one, as it was.
    await page.goto(crossingUrl('gestes', 'history-sink', 'orders.history', 'partitions', { skip: '41' }));
    await expect(page.getByTestId('skip-where')).toContainText('Partition 41', { timeout: 30_000 });
    await expect(page.getByTestId('skipmany-partitions')).toHaveCount(0);
  });
});

// An entry begun and never completed (Koncierge stopped between the entry and the end of the writing): the journal does not say it was done.
test.describe('entrée commencée', () => {
  const started = (id: number, action: string, target: string, details: Record<string, unknown>) => ({ id, ts: Date.now() - id, actor: 'admin', action, target, details });
  test('it reads "started, result unknown" and never as done; restoring it needs the confirmation that nobody knows whether the deletion happened', async ({ page }) => {
    const changes = [{ group: 'old-g', topic: 'orders', partition: 0, old: 12, new: -1 }];
    await page.route('**/api/v1/audit*', (route) =>
      route.fulfill({
        json: [
          started(7002, 'action.started.group.delete', 'gestes/old-g', { state: 'started', changes, after: { group: 'old-g', state: 'Empty', topics: [], positions: 1 } }),
          started(7001, 'action.started.message.produce', 'gestes/orders', { state: 'started', after: {} }),
        ],
      }),
    );
    await page.goto(`${base}/journal`);
    await view(page, 'audit-view-table');
    // What the line holds is read in the column of the line chosen.
    const sheet = page.getByTestId('audit-sheet-entry');
    const del = page.locator('[data-testid="journal-entry"][data-id="7002"]');
    await expect(del).toContainText('Suppression de consumer group');
    await expect(del).toHaveAttribute('data-state', 'started');
    await del.locator('td').first().click();
    await expect(sheet.getByTestId('journal-started')).toHaveText('Commencée, résultat inconnu');
    await expect(sheet.getByTestId('journal-started-say')).toContainText('pas ce qui a eu lieu');
    await expect(sheet.getByTestId('journal-started-meant')).toHaveText('Prévu : supprimer le consumer group et sa position.');
    for (const said of [del, sheet]) {
      await expect(said).not.toContainText('supprimé');
      await expect(said).not.toContainText('effacée');
    }
    const msg = page.locator('[data-testid="journal-entry"][data-id="7001"]');
    await expect(msg).toContainText('Production d’un message');
    await msg.locator('td').first().click();
    await expect(sheet).toContainText('Commencée, résultat inconnu');
    await expect(page.getByTestId('journal-restore-7001')).toHaveCount(0);
    // Restoring: the confirmation first, then the panel.
    await page.getByTestId('journal-restore-7002').click();
    await expect(page.getByTestId('journal-started-confirm')).toContainText('On ne sait pas si la suppression a eu lieu');
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await page.getByTestId('journal-started-ack').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await expect(page.getByTestId('journal-started-confirm')).toHaveCount(0);
  });
});

test.describe('plan de l’assistant, les panneaux nouveaux', () => {
  test('a jump of several partitions prepared by the assistant opens the panel of several partitions, filled, and nothing ran', async ({ page }) => {
    const bearer = await token(page);
    const path = await assistantPlan(page, bearer, 'plan_group_skip', { group: 'orders-archive', topic: 'orders', partitions: [1, 2], count: 2 });
    await page.goto(path);
    await expect(page).toHaveURL(/\/g\/orders-archive(\?|$)/);
    await expect(page.getByTestId('skipmany-partitions')).toHaveText('1, 2');
    await expect(page.getByTestId('action-panel')).toContainText('orders');
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.skip');
    await expect(page.getByTestId('skipmany-row')).toHaveCount(2);
    for (const row of await page.getByTestId('skipmany-row').all()) expect(Number(await row.getAttribute('data-new')) - Number(await row.getAttribute('data-old'))).toBe(2);
    await expect(page.getByTestId('action-confirm')).toContainText('Sauter 4 messages sur 2 partitions');
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('a restoration prepared by the assistant opens the entry of the journal and its panel, with the preview, and nothing ran', async ({ page }) => {
    const bearer = await token(page);
    const name = `assist-gone-${Date.now()}`;
    const positions = [{ topic: 'orders', partition: 0, offset: 3 }, { topic: 'orders', partition: 1, offset: 4 }];
    await act(page, { kind: 'offsets.reset', group: name, fresh: true, topics: ['orders'], to: 'positions', positions }, 'gestes');
    await act(page, { kind: 'group.delete', group: name }, 'gestes');
    const audit = (await (await page.request.get('/api/v1/audit?cluster=gestes&limit=20')).json()) as { id: number; action: string; target: string }[];
    const entry = audit.find((e) => e.action === 'action.group.delete' && e.target === `gestes/${name}`);
    expect(entry).toBeTruthy();
    const path = await assistantPlan(page, bearer, 'plan_offsets_restore', { audit_id: entry!.id });
    expect(path).toContain('/journal?plan=');
    await page.goto(path);
    // The gesture of the address is the one opened, in the column, with its restoration.
    await expect(page.getByTestId('journal-picked')).toContainText(/Suppression.*group/); // cut in the middle by the column when long
    await expect(page.getByTestId('audit-sheet-entry')).toHaveCount(1);
    await expect(page).toHaveURL((u) => u.searchParams.get('entry') === String(entry!.id));
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.restore');
    await expect(page.getByTestId('action-confirm')).toContainText('Recréer le consumer group');
    await expect(page).not.toHaveURL(/plan=/);
    expect(await commits(page, name)).toBeNull(); // nothing ran: the group is still gone
  });

  test('a deletion prepared by the assistant opens its panel, and a new group opens its form, each with the preview and nothing run', async ({ page }) => {
    const bearer = await token(page);
    const del = await assistantPlan(page, bearer, 'plan_group_deletion', { group: 'orders-archive' });
    await page.goto(del);
    await expect(page.getByTestId('group-delete-preview')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    const fresh = await assistantPlan(page, bearer, 'plan_offsets_reset', { group: 'orders-archive-assistant', new_group: true, topics: ['orders'], start: 'start', like_group: 'orders-archive' });
    await page.goto(fresh);
    await expect(page.getByTestId('fresh-name')).toHaveValue('orders-archive-assistant');
    await expect(page.getByTestId('fresh-positions')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
  });
});
