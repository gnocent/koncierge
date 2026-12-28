import { readFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// « Photo de cette vue » (figure 2): the link of the photo keeps the path and a white list of the query, on EVERY route of the router, and
// never anything that could carry the content of a Kafka message. Each screen is opened with a hostile query; the body the screen posts and the
// link the server keeps are read.

// Its own account (never `admin`, whose drafts message-compose-v33.spec.ts counts and erases on the same server): the two files may run at once.
const ACCOUNT = 'dpo';

const HOSTILE = 'value=SECRET-VALUE&key=SECRET-KEY&header=SECRET-HEADER&decoded=SECRET-DECODED&where=SECRET-WHERE&q=SECRET-Q&filter=SECRET-FILTER&detail=SECRET-DETAIL';
const MOMENT = 'at=1700000000000&win=24h';

/** One address per route of the router (null: signed in, one is led elsewhere); the photo is `[path, kept query]` or null when not offered. */
const ROUTES: Record<string, { open: string | null; path?: string; kept?: string[] } | undefined> = {
  home: { open: '/', path: '/', kept: [] },
  login: { open: null },
  settings: { open: '/settings' },
  audit: { open: '/audit' },
  dashboardGlobal: { open: '/dashboard' },
  dashboard: { open: '/c/banc/dashboard' },
  konciergeHealth: { open: '/koncierge/health' },
  konciergeRights: { open: '/koncierge/rights' },
  courriers: { open: '/courriers' },
  bricks: { open: '/_briques' },
  newCluster: { open: '/clusters/new' },
  cluster: { open: '/c/banc', path: '/c/banc', kept: ['at', 'win'] },
  rack: { open: '/c/banc/rack/r1', path: '/c/banc/rack/r1', kept: ['at', 'win'] },
  machine: { open: '/c/banc/m/h1', path: '/c/banc/m/h1', kept: ['at', 'win'] },
  broker: { open: '/c/banc/b/1', path: '/c/banc/b/1', kept: ['at', 'win'] },
  flow: { open: '/c/banc/flow', path: '/c/banc/flow', kept: ['at', 'win', 'level', 'view', 'lu'] },
  org: { open: '/c/banc/org', path: '/c/banc/org', kept: ['at', 'win', 'tab'] },
  topic: { open: '/c/banc/t/orders', path: '/c/banc/t/orders', kept: ['at', 'win', 'tab'] },
  group: { open: '/c/banc/g/billing', path: '/c/banc/g/billing', kept: ['at', 'win'] },
  journal: { open: '/c/banc/journal', path: '/c/banc/journal', kept: ['at', 'win'] },
  events: { open: '/c/banc/events', path: '/c/banc/events', kept: ['at', 'win'] },
  compare: { open: '/c/banc/compare', path: '/c/banc/compare', kept: ['at', 'win'] },
  alerts: { open: '/c/banc/alerts', path: '/c/banc/alerts', kept: ['at', 'win'] },
  moves: { open: '/c/banc/moves', path: '/c/banc/moves', kept: ['at'] },
  operations: { open: '/c/banc/operations', path: '/c/banc/operations', kept: ['at'] },
  replays: { open: '/c/banc/replays', path: '/c/banc/replays', kept: [] },
  messages: { open: '/c/banc/messages', path: '/c/banc/messages', kept: [] },
  cleanup: { open: '/c/banc/cleanup', path: '/c/banc/cleanup', kept: ['idle', 'as'] },
  checks: { open: '/c/banc/checks', path: '/c/banc/checks', kept: ['control'] },
  approvals: { open: '/c/banc/approvals', path: '/c/banc/approvals', kept: ['at'] },
  security: { open: '/c/banc/security', path: '/c/banc/security', kept: ['at'] },
  schemas: { open: '/c/banc/schemas', path: '/c/banc/schemas', kept: ['at', 'win'] },
  connect: { open: '/c/banc/connect', path: '/c/banc/connect', kept: ['at', 'win'] },
  streams: { open: '/c/banc/streams', path: '/c/banc/streams', kept: ['at', 'win'] },
  stream: { open: '/c/banc/streams/app1', path: '/c/banc/streams/app1', kept: ['at', 'win'] },
  versions: { open: '/c/banc/versions', path: '/c/banc/versions', kept: ['at', 'win'] },
  spread: { open: '/c/banc/spread', path: '/c/banc/spread', kept: ['at', 'win'] },
  connector: { open: '/c/pilote/connect/main/audit-sink', path: '/c/pilote/connect/main/audit-sink', kept: ['at', 'win'] },
  notfound: { open: '/nowhere' },
};

const csrf = async (page: Page) => ((await (await page.request.get('/api/v1/session')).json()) as { csrf?: string }).csrf ?? '';
async function clean(page: Page) {
  const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
  const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': await csrf(page) };
  for (const d of items) await page.request.delete(`/api/v1/messages/drafts/${d.id}`, { headers });
}

/** Opens the screen, then the tray; returns the body that « Photo de cette vue » posts, or null when the tray does not offer it. */
async function take(page: Page, address: string): Promise<{ link: string; kind: string } | null> {
  await page.goto(address);
  await expect(page.getByTestId('header-photo-toggle')).toBeVisible();
  await page.getByTestId('header-photo-toggle').click();
  await expect(page.getByTestId('tray-new')).toBeVisible();
  const item = page.getByTestId('tray-this-view');
  if ((await item.count()) === 0) return null;
  const posted = page.waitForRequest((r) => r.method() === 'POST' && /\/messages\/drafts\/\d+\/pieces$/.test(r.url()));
  await item.click();
  const body = (await posted).postDataJSON() as { link: string; kind: string };
  await expect(page.getByTestId('tray-said')).toContainText('Photo ajoutée au courrier.');
  return body;
}

test.describe('photo de cette vue', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(300_000);
    await login(page, ACCOUNT);
    await clean(page);
  });
  test.afterEach(async ({ page }) => {
    await clean(page);
  });

  test('every route of the router is in the table of this spec', () => {
    const source = readFileSync(new URL('../src/lib/routes.ts', import.meta.url), 'utf8');
    const names = [...new Set([...source.matchAll(/^\s*\['(\w+)',\s*\//gm)].map((m) => m[1]))];
    expect(names.length).toBeGreaterThan(20);
    expect(names.filter((n) => !(n in ROUTES))).toEqual([]);
  });

  for (const [name, r] of Object.entries(ROUTES)) {
    if (!r || r.open === null) continue;
    test(`${name}: ${r.path === undefined ? 'not offered' : 'the link keeps the path and a white list'}`, async ({ page }) => {
      const tail = r.path === undefined ? '' : `${r.open}${name === 'topic' ? '?tab=config&' : name === 'org' ? '?tab=groups&' : '?'}${MOMENT}&${HOSTILE}`;
      const body = await take(page, r.path === undefined ? r.open : tail);
      if (r.path === undefined) {
        expect(body).toBeNull();
        return;
      }
      expect(body).not.toBeNull();
      const link = new URL(body!.link, 'http://x');
      expect(link.pathname).toBe(r.path);
      expect([...link.searchParams.keys()].filter((k) => !(r.kept ?? []).includes(k))).toEqual([]);
      expect(body!.link).not.toMatch(/SECRET|value=|key=|header=|decoded=|where=|detail=/);
      // The link that the server keeps is clean as well.
      const { items } = (await (await page.request.get('/api/v1/messages/drafts')).json()) as { items: { id: number }[] };
      const one = (await (await page.request.get(`/api/v1/messages/drafts/${items[0].id}`)).json()) as { pieces: { link: string }[] };
      expect(one.pieces).toHaveLength(1);
      expect(one.pieces[0].link).not.toMatch(/SECRET|value=|key=|header=|decoded=|where=|detail=/);
    });
  }

  test('the messages of a topic and the screens that read messages keep the path alone, even with a date', async ({ page }) => {
    for (const address of [`/c/banc/t/orders?tab=messages&${MOMENT}&${HOSTILE}`, `/c/banc/messages?topic=orders&${MOMENT}&${HOSTILE}`, `/c/banc/replays?${MOMENT}&${HOSTILE}`]) {
      const body = await take(page, address);
      expect(body).not.toBeNull();
      expect(body!.link).not.toContain('?');
      await clean(page);
    }
  });

  test('the home is the fleet, a cluster screen names its cluster', async ({ page }) => {
    expect((await take(page, '/'))?.kind).toBe('fleet');
    await clean(page);
    expect((await take(page, '/c/banc/alerts'))?.kind).toBe('view');
  });
});
