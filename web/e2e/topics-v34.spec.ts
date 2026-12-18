import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { listFacts, listState, topicState, type Say } from '../src/lib/topics/state';
import { activeFilters, filterPatch, filterTestids, topicGroups } from '../src/lib/topics/filters';
import { levelOf } from '../src/lib/level';
import { packets, visibleKeys, GRID_MAX_KEYS } from '../src/lib/topics/series';
import { atLeast, placeMap, tierOf, valueOf, type MapItem, type Tile } from '../src/lib/topics/map';

// v34 D1 (z2, a9, a11): the state of the Topics screens and the placement of the map, outside the browser (pure functions).
const say: Say = (key, params, n) => `${key}${n === undefined ? '' : `#${n}`}${params ? `|${Object.values(params).join(',')}` : ''}`;
const row = (name: string, o: Record<string, unknown> = {}) => ({ name, internal: false, offline: 0, under_min_isr: 0, under_replicated: 0, readers: 1, never_written: false, level: { state: 'ok' as const }, ...o });

test.describe('the state of the list of topics', () => {
  test('a calm list says so; a topic nobody reads or in trouble is counted, a technical or never written one is not', () => {
    const f = listFacts([row('a'), row('b', { readers: undefined }), row('c', { under_replicated: 2, level: { state: 'bad' as const } }), row('__x', { internal: true, readers: 0 }), row('d', { readers: 0, never_written: true })]);
    expect(f).toEqual({ total: 5, faulty: ['c'], unread: ['b'], mute: false, worst: 'bad', underWorst: 'bad' });
    const calm = listState(listFacts([row('a')]), say);
    expect(calm.niveau).toBe('ok');
    expect(calm.conseils?.map((c) => c.texteTestid)).toEqual(['topics-advice-none']);
  });
  test('the worst comes first: a silent source, then topics in trouble, then topics nobody reads', () => {
    const f = { total: 9, faulty: ['a', 'b', 'c', 'd'], unread: ['e'], mute: true, worst: 'bad' as const };
    const s = listState(f, say);
    expect(s.niveau).toBe('mute');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['topics-advice-mute', 'topics-advice-faulty', 'topics-advice-unread']);
    expect(s.conseils?.[1].texte).toContain('a, b, c +1');
    expect(listState({ ...f, mute: false }, say).niveau).toBe('bad');
    expect(listState({ ...f, mute: false, faulty: [], worst: 'warn' }, say).niveau).toBe('warn');
    // The colour is the level served: an unread topic is advice, not a level (worst ok stays ok).
    expect(listState({ ...f, mute: false, faulty: [], worst: 'ok' }, say).niveau).toBe('ok');
  });
});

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

const items = (n: number, fam = 'f'): MapItem[] => Array.from({ length: n }, (_, i) => ({ name: `${fam}.t${String(i).padStart(2, '0')}`, family: fam, value: (n - i) ** 2, partitions: 3, bytes: 1000 }));
const area = (b: { w: number; h: number }) => b.w * b.h;

test.describe('the placement of the map', () => {
  test('the measure of a row, never negative', () => {
    expect(valueOf({ bytes: 5, rate: 2 }, 'size')).toBe(5);
    expect(valueOf({ rate: 2 }, 'produced')).toBe(2);
    expect(valueOf({}, 'lag')).toBe(0);
  });
  test('one zone per family, filling the box; areas follow the totals', () => {
    const zones = placeMap([...items(4, 'a'), ...items(4, 'b').map((t) => ({ ...t, value: t.value * 3 }))], { width: 1100, height: 560 });
    expect(zones.map((z) => z.family).sort()).toEqual(['a', 'b']);
    expect(zones.reduce((a, z) => a + area(z), 0)).toBeCloseTo(1100 * 560, 3);
    const [big, small] = [...zones].sort((x, y) => area(y) - area(x));
    expect(big.family).toBe('b');
    expect(area(big) / area(small)).toBeCloseTo(3, 3);
  });
  test('the same input gives the same map', () => {
    const o = { width: 800, height: 400 };
    expect(placeMap(items(30), o)).toEqual(placeMap([...items(30)].reverse(), o));
  });
  test('a rich family keeps one « others » tile whatever the passes: names cumulated, no duplicate key', () => {
    const many = items(200);
    for (const o of [{ width: 600, height: 300 }, { width: 900, height: 200 }, { width: 1100, height: 560 }]) {
      const [z] = placeMap(many, o);
      const others = z.tiles.filter((t): t is Extract<Tile, { kind: 'others' }> => t.kind === 'others');
      expect(others.length).toBeLessThanOrEqual(1);
      const seen = z.tiles.flatMap((t) => (t.kind === 'others' ? t.names : [t.name]));
      expect(seen.sort()).toEqual(many.map((t) => t.name).sort());
    }
  });
  test('small surfaces melt into « N others »: every topic is somewhere, once', () => {
    const many = items(60);
    const [z] = placeMap(many, { width: 600, height: 300 });
    const others = z.tiles.filter((t): t is Extract<Tile, { kind: 'others' }> => t.kind === 'others');
    expect(others).toHaveLength(1);
    const seen = z.tiles.flatMap((t) => (t.kind === 'others' ? t.names : [t.name]));
    expect(seen.sort()).toEqual(many.map((t) => t.name).sort());
    expect(others[0].partitions).toBe(others[0].names.length * 3);
    for (const t of z.tiles) if (t.kind === 'topic') expect(t.w >= 84 && t.h >= 30).toBe(true);
  });
  test('a roomy family keeps every topic; a zero measure keeps a surface', () => {
    const [z] = placeMap([...items(3)].map((t) => ({ ...t, value: 0 })), { width: 1100, height: 560 });
    expect(z.tiles.every((t) => t.kind === 'topic')).toBe(true);
    expect(z.tiles.every((t) => area(t) > 0)).toBe(true);
    expect(placeMap([], { width: 10, height: 10 })).toEqual([]);
  });
  test('a family too small for a tile keeps a way in: its header filters it; every topic has a path', () => {
    const tiny = (n: number) => items(n, 'legacy-events').map((t) => ({ ...t, value: 1 }));
    const all = [...items(20, 'big').map((t) => ({ ...t, value: t.value * 1000 })), ...tiny(1), ...tiny(1).map((t) => ({ ...t, family: 'x', name: 'x.t' }))];
    const zones = placeMap(all, { width: 900, height: 300 });
    expect(zones.some((z) => z.reach === 'header')).toBe(true);
    for (const z of zones) {
      if (z.reach === 'header') expect(z.tiles).toEqual([]);
      else expect(z.tiles.some((t) => t.w >= 12 && t.h >= 12)).toBe(true);
    }
    // Every topic is under a tile, or in « N others », or in a family whose header is the way in: none is lost.
    const reached = zones.flatMap((z) => (z.reach === 'header' ? [`header:${z.family}`] : z.tiles.flatMap((t) => (t.kind === 'others' ? t.names : [t.name]))));
    expect(reached.filter((n) => !n.startsWith('header:')).length + zones.filter((z) => z.reach === 'header').reduce((a, z) => a + z.topics, 0)).toBe(all.length);
  });
  test('a roomy map has no header-only family; the name of 80 characters changes nothing to the placement', () => {
    const long = 'a'.repeat(80);
    const base = items(3);
    const zones = placeMap(base.map((t, i) => (i === 0 ? { ...t, name: long } : t)), { width: 1100, height: 560 });
    expect(zones.every((z) => z.reach === 'tiles')).toBe(true);
    expect(zones[0].tiles.some((t) => t.kind === 'topic' && t.name === long)).toBe(true);
  });
  test('the level of a tile is the level served for the topic; none served, mute, never ok', () => {
    expect(levelOf({ level: { state: 'bad', cause: 'offline' } })).toEqual({ niveau: 'bad', cause: 'offline' });
    expect(levelOf({ level: { state: 'warn' } }).niveau).toBe('warn');
    expect(levelOf({ level: { state: 'ok' } }).niveau).toBe('ok');
    expect(levelOf({}).niveau).toBe('mute');
  });
  test('what a tile shows grows with its room', () => {
    expect(tierOf(100, 200)).toBe('name');
    expect(tierOf(130, 90)).toBe('curve');
    expect(tierOf(130, 100)).toBe('pads');
    expect(tierOf(160, 130)).toBe('retention');
    expect(tierOf(160, 150)).toBe('meta');
    expect(atLeast('pads', 'curve')).toBe(true);
    expect(atLeast('curve', 'pads')).toBe(false);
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
    expect(g.find((x) => x.id === 'team')?.options.map((o) => o.id)).toEqual(['paiement', 'rare']);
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

test.describe('the series of the map', () => {
  const tl = (name: string, tier: Tile extends infer T ? (T extends { tier: infer R } ? R : never) : never): Tile => ({ kind: 'topic', name, tier, x: 0, y: 0, w: 1, h: 1 });
  test('only the tiles that draw a curve ask for their series, once each', () => {
    const others: Tile = { kind: 'others', family: 'f', names: ['x'], partitions: 1, bytes: 1, x: 0, y: 0, w: 1, h: 1, content: { mini: false, totals: false, list: 0 } };
    expect(visibleKeys([tl('a', 'name'), tl('b', 'curve'), tl('c', 'meta'), tl('b', 'pads'), others])).toEqual(['b', 'c']);
  });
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
const CLUSTER = 'kafka4';
const SCREENS = [
  { name: 'topics', tab: 'topics', map: 'org-blocks', marked: ['partitions', 'bytes', 'produced', 'lag'] },
  { name: 'families', tab: 'families', map: 'family-map', marked: ['topics', 'partitions', 'bytes', 'produced', 'read', 'groups', 'lag'] },
];
const MARK = '.barre, .paves, .spark, .fleche';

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
        const content = `[data-testid="${sc.map}"], [data-testid="org-blocks-note"], [data-testid="catalog-orphans"]`;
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
          if (c?.varies) expect(c.marks, `column ${id} varies and carries no mark`).toBeGreaterThan(0);
        }
        expect(cols.some((c) => c.varies), 'some column varies').toBe(true);
      });
    });
  }
});
