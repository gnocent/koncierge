import { test, expect, type Page, type Request } from '@playwright/test';
import { login, scenario } from './helpers';

// v34 lot A, F1/F2: the audit of the switches of views. On every screen that has a ViewSwitch, the block of the view chosen starts at the same y
// (8 px) whatever the view: the switch picks the block, nothing of a size near its own sits above it).
// The block measured is the view's own: the first element below the switch that is not drawn in every
// view of the switch (what all the views share, a panel, a bar, a header, is not the view); no threshold of size. The blocks of two views must differ
// (else the test would pass with the same block in both, the defect A2 of origin). A screen with no switch, or too slow to draw it in 15 s, fails.
// No fixed delay and no threshold in ms: each measure waits for the page to await no answer of the API, then for the layout to be the same on two frames in a row.
test.use({ viewport: { width: 1440, height: 900 } });

const TOLERANCE = 8;

// A screen with nothing to show draws the same empty panel in every view, whose block cannot then be told apart: these screens are given data first
// (posed in the answers of the API, or written behind the interface), the same each time.
const HOUR = 3_600_000;
const job = (id: number, o: Record<string, unknown> = {}) => ({ id, cluster: 'atelier', actor: 'admin', source: 'commandes', target: `commandes.rejeu${id}`, spec: { keep_partitions: true }, state: 'done', created: 1_700_000_000_000, updated: 1_700_000_000_000, partitions: 4, partitions_done: 4, messages: 1000, bytes: 0, done_messages: 1000, done_bytes: 0, lost: 0, ...o });
const request = (id: number) => ({ id, cluster: 'approvals', kind: 'topic.delete', target: `topic-${id}`, destructive: id === 2, author: 'auteur', state: 'pending', created: Date.now() - 3 * HOUR, expires: Date.now() + (20 + id) * HOUR });
const PREPARE: Record<string, (page: Page) => Promise<void>> = {
  'org-notes': async (page) => {
    const csrf = ((await (await page.request.get('/api/v1/session')).json()).csrf as string | undefined) ?? '';
    const r = await page.request.post('/api/v1/notes', { data: { title: 'F2 place of the views', keywords: ['f2-place'], body: 'x' }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf } });
    expect(r.ok(), await r.text()).toBe(true);
  },
  replays: async (page) => {
    const jobs = [job(2, { state: 'running', done_messages: 400 }), job(1)];
    await page.route('**/api/v1/clusters/atelier/replays**', (route) => {
      const path = new URL(route.request().url()).pathname;
      if (path.endsWith('/replays')) return route.fulfill({ json: { items: jobs } });
      const id = Number(path.split('/').pop());
      return route.fulfill({ json: { job: jobs.find((j) => j.id === id) ?? jobs[0], items: [] } });
    });
  },
  moves: async (page) => {
    // The jobs block exists once a job is listed: the real list, one running job added (as moves-v34.spec does).
    const posed = { id: 9001, cluster: 'atelier', kind: 'placement.move', target: 'orders', actor: 'admin', state: 'running', rate: 1048576, brokers: [], created: 1, updated: 1, counts: { pending: 3 }, bytes: { pending: 1024 } };
    await page.route(/\/api\/v1\/clusters\/atelier\/moves(\?|$)/, async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const res = await route.fetch();
      const body = await res.json();
      return route.fulfill({ response: res, json: { ...body, items: [posed, ...(body.items ?? [])] } });
    });
    await page.route('**/api/v1/clusters/atelier/moves/9001*', (r) => r.fulfill({ json: { job: posed, items: [] } }));
  },
  // The masking has its two views once a rule aims at the topic: the demo has none, two are posed in the answer.
  'topic-config-masking': async (page) => {
    const rule = (name: string, field: string) => ({ rule: name, pattern: 'orders', field, method: 'last-4', category: 'PII' });
    await page.route('**/api/v1/clusters/demo/topics/orders/masking', (r) => r.fulfill({ json: { rules: [rule('pii-key', 'key'), rule('pii-email', 'value.customer.email')], unmasked: false, exempt_by: null } }));
  },
  approvals: async (page) => {
    const items = [request(1), request(2), request(3)];
    await page.route(/\/api\/v1\/clusters\/approvals\/approvals(\?.*)?$/, async (route) => {
      const real = await (await route.fetch()).json();
      await route.fulfill({ json: { ...real, items, counts: { pending: items.length } } });
    });
  },
};
// The switches of views: ViewSwitch (aria-label "Vues" / "Views") and the group « Vues du volet » of the settings of a topic (Topic.svelte, class pick);
// not the other groups of toggles of a page (filters, marks, keys).
const GROUP = '[role="group"][aria-label="Vues"], [role="group"][aria-label="Views"], [role="group"][aria-label="Vues du volet"], [role="group"][aria-label="Views of the pane"]';
/** The switches in sight (a hidden one earlier in the page must not be taken for the first). */
const VISIBLE = `:is(${GROUP}):visible`;

/**
 * [name, address]. Taken out of the list after reading the code (no switch of the views of one subject on them):
 * - group-flow: the choice « Vue du flux » (Group.svelte, Blocks group-flow-block) picks the content of one block (sankey of the machines or partitions and members), kept in a local state, not in the address;
 * - group-access: the Settings tab has one choice of axis (what warns, who may), no switch of views of one subject (0.59);
 * - topic-messages, messages: one list of the messages read, its JSON / Tableau / Brut forms left in 0.59 (c3-messages-fiche, § 6);
 * - broker-config: one choice of axis (what differs, all), no view (0.59);
 * - schemas: one button, Tableau, turned on or off in the row of the filters (the drawing validated on 23/12, c4-schemas-fiche);
 * - broker-summary, broker-health: pages/broker/Summary and Health draw no ViewSwitch nor Blocks of views (their views are other tabs);
 * - settings-alerts: the section alerts is AlertRules; the only ViewSwitch of Settings is the form / YAML pair of one setting picked, not a switch of views of the screen.
 */
const SCREENS: [string, string][] = [
  ['org-families', '/c/demo/org?tab=families'],
  ['org-topics', '/c/demo/org?tab=topics'],
  ['org-groups', '/c/demo/org?tab=groups'],
  ['org-teams', '/c/demo/org?tab=teams'],
  ['org-notes', '/c/demo/org?tab=notes'],
  ['topic-partitions', '/c/demo/t/orders?tab=partitions'],
  ['topic-consumers', '/c/demo/t/orders?tab=consumers'],
  ['topic-activity', '/c/demo/t/orders?tab=activity'],
  ['topic-config', '/c/demo/t/orders?tab=config'],
  ['topic-config-masking', '/c/demo/t/orders?tab=config&view=masking'],
  ['topic-config-schemas', '/c/atelier/t/orders?tab=config&view=schemas'],
  ['group-topics', '/c/demo/g/billing?view=topics'],
  ['group-crossing', '/c/demo/g/clickstream-agg/t/clickstream'],
  ['group-members', '/c/demo/g/billing?view=members'],
  ['group-activity', '/c/demo/g/billing?view=activity'],
  ['broker-replicas', '/c/agents/b/1?tab=replicas&win=1h'],
  ['broker-restarts', '/c/demo/b/1?tab=restarts'],
  ['cluster-map', '/c/demo'],
  ['flow', '/c/demo/flow?level=topics'],
  ['compare', '/c/demo/compare'],
  ['events', '/c/demo/events'],
  ['alerts', '/c/demo/alerts'],
  ['operations', '/c/demo/operations?block=history'],
  ['moves', '/c/atelier/moves'],
  ['streams', '/c/streams33/streams'],
  ['connect', '/c/atelier/connect'],
  ['connector', '/c/atelier/connect/main/warehouse-sink'],
  ['security', '/c/atelier/security'],
  ['journal', '/c/atelier/journal'],
  ['replays', '/c/atelier/replays'],
  ['spread', '/c/atelier/spread?measure=cpu'],
  ['versions', '/c/demo/versions'],
  ['approvals', '/c/approvals/approvals'],
  ['audit', '/audit'],
  ['clusters', '/'],
];

/** The gaps found by the survey of F1 (pass of 10/12), left for their step: the test stays, marked fixme with the reason. */
const KNOWN: Record<string, string> = {};

type Cand = { sig: string; y: number };
type Spot = { cands: Cand[] | null; n: number };

/** The elements that follow the switch number `g`, below its row, in sight, in the order of the page: a signature (test id, else tag, class and first words) and a y.
 * The figures are left out of the words: a count, as that of the audit, changes between two readings. */
async function spot(page: Page, g: number): Promise<Spot> {
  return page.evaluate(
    ({ sel, g }) => {
      const groups = [...document.querySelectorAll<HTMLElement>(sel)].filter((e) => e.getClientRects().length > 0);
      const sw = groups[g];
      if (!sw) return { cands: null, n: groups.length };
      const row = sw.getBoundingClientRect().bottom;
      const root = document.querySelector('main') ?? document.body;
      const cands: { sig: string; y: number }[] = [];
      for (const el of root.querySelectorAll<HTMLElement>('*')) {
        if (cands.length >= 400) break;
        if (sw.contains(el) || el.contains(sw) || el.closest('.tools-slot') || !(sw.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
        if (['SCRIPT', 'STYLE', 'OPTION', 'PATH', 'SPAN', 'I', 'B'].includes(el.tagName.toUpperCase())) continue;
        const r = el.getBoundingClientRect();
        const cs = getComputedStyle(el);
        if (r.height < 1 || r.width < 1 || r.top < row - 1 || cs.visibility !== 'visible' || cs.position === 'absolute' || cs.position === 'fixed') continue;
        const sig = el.getAttribute('data-testid') ?? `${el.tagName.toLowerCase()}.${(el.getAttribute('class') ?? '').split(/\s+/).filter((c) => c && !c.startsWith('svelte-'))[0] ?? ''}:${(el.textContent ?? '').trim().replace(/\d+/g, '0').slice(0, 24)}`;
        cands.push({ sig, y: Math.round(r.top + window.scrollY) });
      }
      return { cands, n: groups.length };
    },
    { sel: GROUP, g },
  );
}

/** The answers of the API a page still awaits: a block drawn in two answers (the Audit: its gestures, then the alerts around them) is not settled between the two. */
const awaited = new WeakMap<Page, Set<Request>>();
function follow(page: Page) {
  const asked = new Set<Request>();
  awaited.set(page, asked);
  page.on('request', (r) => void (r.url().includes('/api/') && r.resourceType() !== 'eventsource' && asked.add(r)));
  page.on('requestfinished', (r) => void asked.delete(r));
  page.on('requestfailed', (r) => void asked.delete(r));
}

/** Waits for the page to await nothing and for the layout to be the same on two frames in a row, then answers it. */
async function settled(page: Page, g: number): Promise<Spot> {
  let last: Spot = { cands: null, n: 0 };
  await expect(async () => {
    expect([...(awaited.get(page) ?? [])].map((r) => r.url())).toEqual([]);
    const a = await spot(page, g);
    await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    const b = await spot(page, g);
    expect(b).toEqual(a);
    last = b;
  }).toPass({ timeout: 20_000 });
  return last;
}

test.describe('the view chosen is shown at the same place whatever the view', () => {
  test.beforeEach(async ({ page }) => {
    follow(page);
    await login(page);
  });
  for (const [name, path] of SCREENS) {
    test(name, async ({ page }) => {
      test.fixme(name in KNOWN, KNOWN[name]);
      await PREPARE[name]?.(page);
      // The comparison draws its view only once its two dates are given: the range of the scenario, where a machine is lost (as compare-v34.spec).
      const s = name === 'compare' ? await scenario(page) : undefined;
      await page.goto(s ? `${path}?from=${s.lost - 40_000}&to=${s.lost + 20_000}` : path);
      // No switch in 15 s is a failure of the screen, not a skip.
      await page.locator(VISIBLE).first().waitFor({ state: 'visible', timeout: 15_000 });
      const count = (await settled(page, 0)).n;
      const gaps: string[] = [];
      for (let g = 0; g < count; g++) {
        const ids = await page.locator(VISIBLE).nth(g).locator('button:not([disabled])').evaluateAll((bs) => bs.map((b) => b.getAttribute('data-testid') ?? ''));
        if (ids.length < 2) continue;
        const seen: { id: string; cands: Cand[]; url: string }[] = [];
        for (const id of ids) {
          // the switch is drawn again inside the new view (its header): look for it by its button
          await page.locator(VISIBLE).nth(g).locator(`button[data-testid="${id}"]`).click({ timeout: 10_000 }).catch(() => page.getByTestId(id).first().click({ timeout: 10_000 }));
          const s = await settled(page, Math.min(g, Math.max(0, (await spot(page, g)).n - 1)));
          seen.push({ id, cands: s.cands ?? [], url: page.url() });
        }
        // What other views draw too (a panel, a bar, a header, even the grid of another view) is not the view: the block of a view is the first element
        // that no other view draws, so two views can never be taken to start with the same block.
        const own = seen.map((v) => ({ id: v.id, ...(v.cands.find((c) => seen.every((w) => w === v || !w.cands.some((d) => d.sig === c.sig))) ?? { sig: '', y: -1 }) }));
        for (const o of own) if (!o.sig) gaps.push(`switch ${g}: ${o.id} draws no block of its own`);
        const found = own.filter((o) => o.sig);
        for (let i = 0; i < found.length; i++)
          for (let j = i + 1; j < found.length; j++) {
            if (found[i].sig === found[j].sig) gaps.push(`switch ${g}: ${found[i].id} and ${found[j].id} start with the same block (${found[i].sig})`);
            if (Math.abs(found[i].y - found[j].y) > TOLERANCE) gaps.push(`switch ${g}: ${found[i].id} (${found[i].sig}) y=${found[i].y}, ${found[j].id} (${found[j].sig}) y=${found[j].y}`);
          }
        // The same view reached by its address (a deep link, the first drawing of the page) puts its block at the y it has when it was reached by a click.
        for (let k = 0; k < own.length; k++) {
          if (!own[k].sig) continue;
          await page.goto(seen[k].url);
          await page.locator(VISIBLE).first().waitFor({ state: 'visible', timeout: 15_000 });
          const d = (await settled(page, g)).cands ?? [];
          const same = d.find((c) => c.sig === own[k].sig);
          if (!same) gaps.push(`switch ${g}: ${own[k].id} by its address does not draw its block (${own[k].sig})`);
          else if (Math.abs(same.y - own[k].y) > TOLERANCE) gaps.push(`switch ${g}: ${own[k].id} (${own[k].sig}) y=${own[k].y} by click, y=${same.y} by its address`);
        }
      }
      expect(gaps, `${name}: the block of the view is not its own or not at the same y`).toEqual([]);
    });
  }
});

// The drawing of the partitions belongs to its form alone: the table draws none (the defect A2 of origin drew a grid above the other views).
test('the drawing of the partitions is drawn in the drawing form only', async ({ page }) => {
  await login(page);
  await page.goto('/c/demo/t/orders?tab=partitions');
  const drawing = page.getByTestId('topic-partitions').locator('svg.draw');
  await expect(drawing).toBeVisible({ timeout: 15_000 });
  await page.getByTestId('topic-parts-form-table').click({ timeout: 10_000 });
  await expect(page).toHaveURL(/form=table/);
  await expect(page.getByTestId('topic-parts-table')).toBeVisible();
  await expect(drawing).toHaveCount(0);
  await page.getByTestId('topic-parts-form-map').click({ timeout: 10_000 });
  await expect(drawing).toBeVisible();
});
