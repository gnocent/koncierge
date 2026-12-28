import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { topicState, type Say } from '../src/lib/topics/state';
import { activeFilters, filterPatch, filterTestids, topicGroups } from '../src/lib/topics/filters';
import { levelOf } from '../src/lib/level';
import { packets, GRID_MAX_KEYS } from '../src/lib/topics/series';

// v34 D1 (z2, a9, a11): the state of the Topics screens and the placement of the map, outside the browser (pure functions).
const say: Say = (key, params, n) => `${key}${n === undefined ? '' : `#${n}`}${params ? `|${Object.values(params).join(',')}` : ''}`;
const row = (name: string, o: Record<string, unknown> = {}) => ({ name, internal: false, offline: 0, under_min_isr: 0, under_replicated: 0, readers: 1, never_written: false, level: { state: 'ok' as const }, ...o });

test.describe('the state of a topic', () => {
  const none = { past: false, leaderless: [], future: [], level: 'ok' as const };
  test('nothing to say: ok, one line of advice', () => {
    const s = topicState(none, say);
    expect(s.niveau).toBe('ok');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['topic-advice-none']);
  });
  test('each fact has the testid of its v33 banner', () => {
    const s = topicState({ past: false, mute: { since: '14 min' }, tour: { read: 3, total: 9, eta: '10:00' }, leaderless: [{ id: 2, readAt: '09:00' }, { id: 4 }], future: [1] }, say);
    expect(s.niveau).toBe('mute');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['topic-mute', 'topic-tour', 'topic-leaderless', 'topic-future']);
    expect(s.conseils?.[2].texte).toContain('2, 4');
    expect(topicState({ ...none, leaderless: [{ id: 2 }], level: 'bad' }, say).niveau).toBe('bad');
    expect(topicState({ ...none, future: [1], level: 'warn' }, say).niveau).toBe('warn');
    expect(topicState({ ...none, tour: { read: 1, total: 2, eta: 'x' }, level: 'warn' }, say).niveau).toBe('warn');
  });
  test('at a past date the live banners are silent; a silent source stays', () => {
    const live = { level: 'ok' as const, mute: undefined, tour: { read: 1, total: 2, eta: 'x' }, leaderless: [{ id: 2 }], future: [1] };
    expect(topicState({ ...live, past: true }, say).niveau).toBe('ok');
    expect(topicState({ ...live, past: true, mute: { since: '' } }, say).conseils?.map((c) => c.texteTestid)).toEqual(['topic-mute']);
  });
});

const fmt = { bytes: (n: number) => `${n}B`, num: (n: number) => String(n) };
const groupsOf = (qs: string, extra: { teams?: string[]; past?: boolean } = {}) => topicGroups({ query: new URLSearchParams(qs), say, fmt, ...extra });

test.describe('the filters of the list of topics', () => {
  test('the groups of the maquette, in order; no team group without teams', () => {
    expect(groupsOf('').map((g) => g.id)).toEqual(['nature', 'health', 'readers', 'min_bytes', 'min_partitions', 'split', 'read_idle', 'min_lag', 'min_mean_size']);
    expect(groupsOf('', { teams: ['paiement', 'logistique'] }).map((g) => g.id)).toContain('team');
    expect(groupsOf('', { past: true }).map((g) => g.id)).not.toContain('split');
  });
  test('what the address holds is what is on, with the parameters of v33', () => {
    expect(activeFilters(new URLSearchParams('nature=kafka&health=offline&readers=none&min_partitions=12&split=rule&read_idle=7d&min_lag=100&team=paiement'))).toEqual([
      'nature:kafka', 'health:offline', 'team:paiement', 'readers:none', 'min_partitions:12', 'split:rule', 'read_idle:7d', 'min_lag:100',
    ]);
    expect(activeFilters(new URLSearchParams(''))).toEqual([]);
  });
  test('a value the server would refuse is not a filter', () => {
    expect(activeFilters(new URLSearchParams('split=nope&read_idle=1y&nature=app&min_lag=-3&min_lag=x'))).toEqual([]);
  });
  test('a free value stays an option, active: a team, a threshold typed on a slider', () => {
    const g = groupsOf('team=rare&min_bytes=5242880&min_partitions=20&family=pay', { teams: ['paiement'] });
    expect(g.find((x) => x.id === 'team')?.options.map((o) => o.id)).toEqual(['paiement', '-', 'rare']);
    expect(g.find((x) => x.id === 'min_bytes')?.options.map((o) => o.id)).toEqual(['1048576', '5242880', '1073741824', '10737418240']);
    expect(g.find((x) => x.id === 'min_partitions')?.options.map((o) => o.id)).toEqual(['6', '12', '20', '48']);
    expect(g.find((x) => x.id === 'family')?.options.map((o) => o.id)).toEqual(['pay']);
    const q = new URLSearchParams('team=rare&min_bytes=5242880&family=pay');
    for (const k of activeFilters(q)) expect(g.some((x) => x.options.some((o) => `${x.id}:${o.id}` === k))).toBe(true);
  });
  test('the counts of the server go in the titles, the default nature has none', () => {
    const g = topicGroups({ query: new URLSearchParams(''), say, fmt, counts: { natures: { kafka: 2, user: 40 }, splits: { under: 0, rule: 1 }, readIdles: { '7d': 3 } } });
    const titles = (id: string) => g.find((x) => x.id === id)!.options.map((o) => o.titre);
    expect(titles('nature')[0]).toBe('nature.user');
    expect(titles('nature')[1]).toBe('nature.kafka (2)');
    expect(titles('split')).toEqual(['filter.split.under (0)', 'filter.split.over', 'filter.split.concentrated', 'filter.split.rule (1)']);
    expect(titles('read_idle')[1]).toBe('filter.readIdle.7d (3)');
  });
  test('the testids are the names v33 gave its blocks', () => {
    const ids = filterTestids(groupsOf(''));
    expect(ids['health:offline']).toBe('org-health-offline');
    expect(ids['nature:user']).toBe('org-nature-user');
    expect(ids['read_idle:24h']).toBe('org-read-idle-24h');
  });
  test('a click changes one parameter, goes back to the first page, one value per parameter', () => {
    expect(filterPatch([], ['health:offline'])).toEqual({ offset: null, health: 'offline' });
    expect(filterPatch(['health:offline'], ['health:offline', 'health:ok'])).toEqual({ offset: null, health: 'ok' });
    expect(filterPatch(['health:offline'], [])).toEqual({ offset: null, health: null });
    expect(filterPatch(['min_lag:100', 'team:a'], ['team:a'])).toEqual({ offset: null, min_lag: null });
  });
  test('the default nature is no parameter, unless a search is on; no reader takes the lag off', () => {
    expect(filterPatch(['nature:kafka'], ['nature:kafka', 'nature:user'])).toEqual({ offset: null, nature: null });
    expect(filterPatch([], ['nature:user'], true)).toEqual({ offset: null, nature: 'user' });
    expect(filterPatch(['min_lag:100'], ['min_lag:100', 'readers:none'])).toEqual({ offset: null, readers: 'none', min_lag: null });
  });
});

test.describe('the series of the topics', () => {
  test('the keys are cut into packets of 200 at most, none lost', () => {
    const keys = Array.from({ length: 450 }, (_, i) => `t${i}`);
    const p = packets(keys);
    expect(p.map((x) => x.length)).toEqual([GRID_MAX_KEYS, GRID_MAX_KEYS, 50]);
    expect(p.flat()).toEqual(keys);
    expect(packets([])).toEqual([]);
  });
});

test.describe('the awkward states of the map (a20b)', () => {
  test('a topic served without a level is mute, whatever its trouble: the client does not recompute it', () => {
    expect(levelOf(row('t', { offline: 2, level: undefined }) as { level?: never }).niveau).toBe('mute');
    expect(levelOf({ level: { state: 'bad' } }).niveau).toBe('bad');
  });
  test('clearing the filters drops every one taken and the paging, nothing else', () => {
    const taken = activeFilters(new URLSearchParams('nature=kafka&health=offline&readers=none&sort=name'));
    expect(taken.length).toBeGreaterThan(0);
    const patch = filterPatch(taken, [], true);
    expect(patch.offset).toBeNull();
    for (const k of taken) expect(patch[k.slice(0, k.indexOf(':'))]).toBeNull();
    expect('sort' in patch).toBe(false);
  });
});

// a27: the criteria of D1 on the real screens, Topics and Families, with counts and positions only (no time threshold).
// `kafka4act` is `kafka4` open to actions: its bar has commands to measure.
const CLUSTER = 'kafka4act';
const SCREENS = [
  { name: 'topics', tab: 'topics', map: 'org-blocks', marked: ['bytes'] },
];
// The table of v0.59 draws one mark, the bar of the size; the other figures are words and numbers.
const MARK = '.bar, .barre, .paves, .spark, .fleche';

async function open(page: Page, tab: string, table = false) {
  await login(page);
  await page.goto(`/c/${CLUSTER}/org?tab=${tab}${table ? '&as=table' : ''}`);
  await expect(page.getByTestId('action-bar')).toBeVisible();
  await expect(page.getByTestId('org')).toBeVisible();
}

test.describe('critères D1', () => {
  for (const sc of SCREENS) {
    test.describe(sc.name, () => {
      test('1440 x 900: the bar is wholly in the first screen and the map starts in it', async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, sc.tab);
        const bar = (await page.getByTestId('action-bar').boundingBox())!;
        // v34 F2 (adapted): `org` now holds the filters above the map, so the top of the map is measured on the map itself.
        const map = (await page.getByTestId(sc.map).boundingBox())!;
        expect(bar.y + bar.height, 'bottom of the bar').toBeLessThanOrEqual(900);
        expect(map.y, 'top of the map').toBeLessThan(900);
      });

      test('1440 x 900: 35 commands at most in the first screen, the content aside', async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, sc.tab);
        // The commands of the work zone (the screen), not those of the content (the map with its note, the orphans); the filters and the key count, as before the
        // filters moved into `org` (v34 F2, adapted: the exclusion is the map alone, not the whole of `org`). A folded menu or a closed drawer draws none.
        const content = `[data-testid="${sc.map}"], [data-testid="org-blocks-note"], [data-testid="catalog-orphans"], [data-testid="around"]`;
        const n = await page
          .getByTestId('screen')
          .locator('button:visible, a:visible, input:visible, select:visible')
          .evaluateAll((els, content) => els.filter((e) => !e.closest(content)).length, content);
        expect(n, 'visible commands').toBeLessThanOrEqual(35);
        expect(n).toBeGreaterThan(0);
      });

      test('1280 px: the bar of actions is on one line', async ({ page }) => {
        await page.setViewportSize({ width: 1280, height: 900 });
        await open(page, sc.tab);
        const spread = await page.getByTestId('action-bar').evaluate((bar) => {
          const c = [...bar.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
          return c.length ? Math.max(...c) - Math.min(...c) : 0;
        });
        expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
      });

      test('table view: a column whose values vary carries a mark of trend', async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, sc.tab, true);
        const rows = page.locator('[data-testid="org"] tbody tr');
        await expect(rows.first()).toBeVisible();
        const cols = await page.locator('[data-testid="org"] tbody td[data-col]').evaluateAll(
          (tds, mark) => {
            const by: Record<string, { texts: Set<string>; marks: number }> = {};
            for (const td of tds as HTMLElement[]) {
              if (!td.getClientRects().length) continue;
              const c = (by[td.dataset.col!] ??= { texts: new Set(), marks: 0 });
              c.texts.add((td.textContent ?? '').trim());
              if (td.querySelector(mark)) c.marks++;
            }
            return Object.entries(by).map(([id, c]) => ({ id, varies: c.texts.size > 1, marks: c.marks }));
          },
          MARK,
        );
        for (const id of sc.marked) {
          const c = cols.find((x) => x.id === id);
          expect(c, `column ${id} is shown`).toBeDefined();
          if (c?.varies) expect(c.marks, `column ${id} varies and carries no mark`).toBeGreaterThan(0);
        }
        expect(cols.some((c) => c.varies), 'some column varies').toBe(true);
      });
    });
  }
});

test('a family of which the filters keep a part says how many topics its figures are of', async ({ page }) => {
  await login(page);
  const list = async (more = '') => (await (await page.request.get(`/api/v1/clusters/large/topics?limit=200${more}`)).json()).items as { name: string; family: string }[];
  const all = await list();
  const one = all.find((a) => all.some((b) => b.name !== a.name && b.family === a.family))!;
  const kept = (await list(`&q=${encodeURIComponent(one.name)}`)).filter((x) => x.family === one.family).length;
  const detail = page.getByTestId('object-detail');
  await page.goto(`/c/large/org?tab=topics&q=${encodeURIComponent(one.name)}&lu=${encodeURIComponent(`family:${one.family}`)}`);
  await expect(detail).toContainText(one.family, { timeout: 30_000 });
  await expect(detail).toContainText(kept > 1 ? `${kept} topics retenus par les filtres` : '1 topic retenu par les filtres');
});
