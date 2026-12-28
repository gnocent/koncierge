import { test, expect, type Page } from '@playwright/test';
import { hasLine2, screenPaths, TWO_LINE_HEADER, type ScreenPath } from './frame-helpers';
import { actionCall, login } from './helpers';

// The bar of actions of the header (`ActionBar`, `role="toolbar"`), on every screen that has one in S0.
// The list is written here: a screen of it without its bar fails, it is never skipped. Where the bar needs a state (an operator, an offer, a request, a job), the entry
// puts the state up. Addresses come from `screenPaths()`, the one source; an entry names the line of the table by its `id`.
const WIDTH = 1280;
const PX = 1;

interface Entry {
  /** The line of the table (`screenPaths()`), or the state the bar needs. */
  id: string;
  /** The account, when it is not the one of the address. */
  compte?: string;
  /** Puts the state up and gives the address to open, else the address of the table. */
  setup?: (page: Page) => Promise<string>;
  /** The bar may take more than one line at 1280 px: the four screens that have their own lot. */
  wraps?: boolean;
}

/** The topics the setups need have fixed names and are created only when absent: a pass does not pile up topics and requests on the shared clusters. */
async function ensureTopic(page: Page, cluster: string, topic: string): Promise<boolean> {
  if ((await page.request.get(`/api/v1/clusters/${cluster}/topics/${topic}`)).ok()) return false;
  const make = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const plan = await (await actionCall(page, 'plan', make, cluster)).json();
  const created = await actionCall(page, 'execute', { ...make, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
  expect(created.status(), await created.text()).toBe(200);
  return true;
}

/** Approvals: a request posed by the spec on the cluster that submits (an author asks, the bar needs at least one); posed once, then found again. */
async function approvalRequest(page: Page): Promise<string> {
  const cluster = 'approvals';
  const topic = 'barre-approbation';
  const pending = async () => ((await (await page.request.get(`/api/v1/clusters/${cluster}/approvals`)).json()).items ?? []).some((r: { target: string; state: string }) => r.target === topic && r.state === 'pending');
  if (!(await pending())) {
    await ensureTopic(page, cluster, topic);
    const del = { kind: 'topic.delete', topic };
    const dplan = await (await actionCall(page, 'plan', del, cluster)).json();
    const r = await actionCall(page, 'execute', { ...del, fingerprint: dplan.fingerprint, confirm: dplan.confirm }, cluster);
    expect(r.status(), await r.text()).toBe(202);
  }
  return `/c/${cluster}/approvals`;
}

/** Replays: a job of the cluster open to actions (`atelier`), the page opened on it. */
async function replayJob(page: Page): Promise<string> {
  const cluster = 'atelier';
  const url = `/api/v1/clusters/${cluster}`;
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const head = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
  // A cluster has one replay at a time: what a test left running is cancelled.
  for (const j of ((await (await page.request.get(`${url}/replays`)).json()).items ?? []) as { id: number; state: string }[]) {
    if (j.state === 'running' || j.state === 'paused') await page.request.post(`${url}/replays/${j.id}/cancel`, { headers: head });
  }
  const run = async (body: Record<string, unknown>) => {
    const plan = await (await actionCall(page, 'plan', body, cluster)).json();
    const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
    expect(r.ok(), await r.text()).toBe(true);
    return r;
  };
  const from = 'barre-rejeu-source';
  const to = 'barre-rejeu-cible';
  const fresh = await ensureTopic(page, cluster, from);
  await ensureTopic(page, cluster, to);
  if (fresh) for (let i = 0; i < 3; i++) await run({ kind: 'message.produce', topic: from, partition: i, key: `k${i}`, value: `v${i}` });
  const id = (await (await run({ kind: 'topic.replay', topic: from, target: to })).json()).result.replay as number;
  return `/c/${cluster}/replays?job=${id}`;
}

// The screens with a bar: one line per address of the note.
const BARRE: Entry[] = [
  { id: 'brokers' }, // the home of the cluster: d7
  { id: 'rack' }, // zoom: d8
  { id: 'machine' }, // zoom: d8
  { id: 'broker' }, // d9, operator account
  { id: 'topic' }, // d11, operator account, current date
  { id: 'groupe' }, // d13
  { id: 'operations' }, // d17, offer `operates`
  { id: 'alertes' }, // d18
  { id: 'evenements' }, // d18
  { id: 'approbations', setup: approvalRequest }, // d19, a request
  { id: 'audit' }, // d20: the platform journal
  { id: 'journal' }, // d20: the journal of a cluster, same page
  { id: 'reassignations' }, // d21: the entry button of a cluster closed to actions
  { id: 'rejeux', setup: replayJob }, // d21, a job
  { id: 'topics' }, // d23
  { id: 'familles' }, // creates a topic, as the topics do (0.60)
];

// The screens of the note whose bar held the export only: it moved to the foot of the right column, and the header has no bar (0.59).
// The crossing of a consumer group and a topic is no longer a screen: its address leads to the lag of the group.
const SANS_BARRE: Entry[] = [{ id: 'flux' }, { id: 'streams' }, { id: 'groupes' }];

const found = (e: Entry): ScreenPath => {
  const p = screenPaths().find((x) => x.id === e.id && !x.exemple);
  if (!p) throw new Error(`no address of screenPaths() for ${e.id}`);
  return p;
};

/** Measures the bar of the header: edges and top in the page, the content edge of the header, the vertical centres of its children, and what opens a panel of its own or not. */
async function measure(page: Page) {
  // The foot of the right column has a bar of its own on some screens: the one measured here is the header's.
  await expect(page.locator('[data-testid="screen"] .entete [role=toolbar]'), 'one bar of actions in the header').toHaveCount(1);
  return page.evaluate(() => {
    const bar = document.querySelector('[data-testid="screen"] .entete [role=toolbar]') as HTMLElement;
    const head = document.querySelector('[data-testid="screen"] .entete') as HTMLElement;
    const b = bar.getBoundingClientRect();
    const h = head.getBoundingClientRect();
    const cs = getComputedStyle(head);
    const centres = [...bar.children].filter((c) => c.getClientRects().length).map((c) => { const r = c.getBoundingClientRect(); return r.top + r.height / 2; });
    const own = (el: Element) => !!el.closest('.xp, .photo');
    const popups = [...bar.querySelectorAll('[aria-haspopup], [role=menu]')].filter((el) => !own(el)).map((el) => el.getAttribute('data-testid') ?? el.outerHTML.slice(0, 80));
    return {
      right: b.right,
      contentRight: h.right - parseFloat(cs.paddingRight) - parseFloat(cs.borderRightWidth),
      // The centre of the bar: the compact bar of an object (A1, 24 px) is centred in the line where the others are stretched over it.
      top: b.top + b.height / 2 + window.scrollY,
      headTop: h.top + window.scrollY,
      // From level 6 of the line of an object, the bar has a row of its own under the name.
      oneRow: Number(head.dataset.n) < 6,
      spread: centres.length ? Math.max(...centres) - Math.min(...centres) : 0,
      children: centres.length,
      popups,
    };
  });
}

test.describe(`the bar of actions of the header (${WIDTH} px)`, () => {
  test.use({ viewport: { width: WIDTH, height: 900 } });

  test('the list holds the lines of the note', () => {
    expect(BARRE.length + SANS_BARRE.length).toBe(19);
    for (const e of [...BARRE, ...SANS_BARRE]) expect(found(e).id).toBe(e.id);
  });

  for (const e of BARRE) {
    test(`${e.id}: its right edge is the one of the header, no menu of actions, one line${e.wraps ? ' (not asked: its lot)' : ''}`, async ({ page }) => {
      const p = found(e);
      await login(page, p.compte === 'supa' ? 'admin' : (e.compte ?? p.compte));
      await page.goto(e.setup ? await e.setup(page) : p.path);
      const m = await measure(page);
      expect.soft(Math.abs(m.right - m.contentRight), `right edge ${m.right} against ${m.contentRight}`).toBeLessThanOrEqual(PX);
      expect.soft(m.popups, 'a menu of actions under the bar').toEqual([]);
      if (!e.wraps) expect.soft(m.spread, `the bar is on one line (${m.children} children)`).toBeLessThanOrEqual(4);
    });
  }

  for (const e of SANS_BARRE) {
    test(`${e.id}: no bar of actions in the header, one export at the foot of the column`, async ({ page }) => {
      const p = found(e);
      await login(page, p.compte === 'supa' ? 'admin' : (e.compte ?? p.compte));
      await page.goto(p.path);
      await expect(page.locator('.droite').getByRole('button', { name: 'Exporter' })).toHaveCount(1);
      await expect(page.locator('[data-testid="screen"] .entete [role=toolbar]')).toHaveCount(0);
    });
  }

  test('the bar sits at the same height on every one of these screens', async ({ page }) => {
    test.setTimeout(240_000);
    // The header of a screen without line 2 (the platform journal) sticks right under line 1: its bar is one line of the frame higher by design, so the screens are compared by group, as `frame-hauteur.spec.ts` does.
    const tops: Record<string, number> = {};
    const heads: Record<string, number> = {};
    const oneRow: Record<string, boolean> = {};
    const group: Record<string, boolean> = {};
    for (const e of BARRE) {
      const p = found(e);
      await login(page, p.compte === 'supa' ? 'admin' : (e.compte ?? p.compte));
      await page.goto(e.setup ? await e.setup(page) : p.path);
      const m = await measure(page);
      tops[e.id] = m.top;
      heads[e.id] = m.headTop;
      oneRow[e.id] = m.oneRow;
      group[e.id] = hasLine2(p);
      await page.context().clearCookies();
    }
    for (const withLine2 of [true, false]) {
      // A header of two lines (the broker, decided on 06/12) holds its bar on the second one: it is not compared.
      const ids = Object.keys(tops).filter((id) => group[id] === withLine2 && !TWO_LINE_HEADER.has(id));
      // The header starts at the same place everywhere; the bar is compared between the screens whose line holds on one row.
      for (const id of ids) expect.soft(Math.abs(heads[id] - heads[ids[0]]), `${id}: top of the header ${heads[id]} against ${heads[ids[0]]}`).toBeLessThanOrEqual(PX);
      const single = ids.filter((id) => oneRow[id]);
      for (const id of single) expect.soft(Math.abs(tops[id] - tops[single[0]]), `${id}: top ${tops[id]} against ${tops[single[0]]}`).toBeLessThanOrEqual(PX);
    }
  });
});
