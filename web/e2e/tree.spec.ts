import { test, expect } from '@playwright/test';
import { patterns } from '../src/lib/routes';
import { redirected } from '../src/lib/redirects';
import { match } from '../src/lib/routes';
import { OFFRES, domaines, ecrans, hrefOf, menuOf, screenOf, type Ecran } from '../src/lib/tree';
import { EXEMPLES, LOGIN_PATH, screenPaths } from './frame-helpers';

// The table of the tree and its redirections, outside the browser.
const query = (s = '') => new URLSearchParams(s);

test.describe('the table of the tree', () => {
  test('every route has a line, and every route cited exists', () => {
    const names = new Set(patterns.map(([n]) => n));
    const cited = new Set(ecrans.map((e) => e.route));
    for (const n of names) expect(cited.has(n), `route ${n} has no line`).toBe(true);
    for (const n of cited) expect(names.has(n), `route ${n} does not exist`).toBe(true);
  });

  test('the ids and the testids are unique, and a line without mcp says why', () => {
    const ids = ecrans.map((e) => e.id);
    expect(new Set(ids).size).toBe(ids.length);
    const testids = ecrans.map((e) => e.testid).filter((x): x is string => !!x);
    expect(new Set(testids).size).toBe(testids.length);
    for (const e of ecrans) if (e.mcp.length === 0) expect(e.sans_mcp, e.id).toBeTruthy();
    for (const e of ecrans) if (e.parent) expect(ids, e.id).toContain(e.parent);
  });

  test('a route and a query give the screen; the crossing is told from the group', () => {
    expect(screenOf('org', query('tab=topics'))?.id).toBe('topics');
    expect(screenOf('org', query('tab=groups'))?.id).toBe('groupes');
    expect(screenOf('org', query())?.id).toBe('familles');
    expect(screenOf('org', query('tab=families'))?.id).toBe('familles');
    expect(screenOf('org', query('tab=unknown'))?.id).toBe('familles');
    expect(screenOf('org', query('tab=notes'))?.id).toBe('fiches');
    expect(screenOf('group', query(), { group: 'g' })?.id).toBe('groupe');
    expect(screenOf('group', query(), { group: 'g', topic: 't' })?.id).toBe('croisement');
    expect(screenOf('cluster', query())?.id).toBe('brokers');
  });

  test('the menu of a domain follows what the cluster offers, and an address fills the path', () => {
    expect(menuOf('donnees').map((e) => e.id)).toEqual(['familles', 'topics', 'messages']);
    expect(menuOf('donnees', { schema_registry: true }).map((e) => e.id)).toContain('schemas');
    expect(menuOf('exploitation', { approvals: true, actions: true }).map((e) => e.id)).toContain('approbations');
    const topics = ecrans.find((e) => e.id === 'topics') as Ecran;
    expect(hrefOf(topics, 'prod 1')).toBe('/c/prod%201/org?tab=topics');
    expect(hrefOf(ecrans.find((e) => e.id === 'broker') as Ecran, 'a', { broker: '4' })).toBe('/c/a/b/4');
  });
});

test.describe('the addresses the proofs walk', () => {
  test('every line without lot has an address, and the address leads to that line', () => {
    const paths = screenPaths();
    const wanted = ecrans.filter((e) => !e.lot && e.id !== 'connexion').map((e) => e.id);
    for (const id of wanted) expect(paths.some((p) => p.id === id), `line ${id} has no address`).toBe(true);
    for (const p of paths) {
      const url = new URL(p.path, 'http://x');
      const r = match(url.pathname);
      expect(screenOf(r.name, url.searchParams, r.params)?.id, p.path).toBe(p.id);
    }
    const login = match(LOGIN_PATH);
    expect(screenOf(login.name, new URLSearchParams(), login.params)?.id).toBe('connexion');
  });

  test('a screen whose line has a `si` is walked on an example that offers it', () => {
    for (const p of screenPaths()) {
      const e = ecrans.find((l) => l.id === p.id) as Ecran;
      if (e.si && p.offre) expect(p.offre[e.si], `${p.path}: ${e.id} needs ${e.si}, the example does not offer it`).toBe(true);
    }
  });

  // `teams` is exempt: every cluster and every account of the simulator offers it, so no example says « no » (S0d-criteres.md, part 5).
  // The side « no » of `teams` is proved without a browser by dT4 (`menuOf` with an offer without it).
  test('each `si` of the table has an example that offers it and one that does not', () => {
    const names = new Set(ecrans.map((e) => e.si).filter((s): s is NonNullable<Ecran['si']> => !!s));
    for (const si of names) {
      expect(EXEMPLES.some((x) => x.offre[si]), `${si}: no example that offers it`).toBe(true);
      if (si !== 'teams') expect(EXEMPLES.some((x) => !x.offre[si]), `${si}: no example that does not`).toBe(true);
    }
  });
});

test.describe('what the offer shows', () => {
  test('the `si` of every line is null or a name of OFFRES', () => {
    for (const e of ecrans) if (e.si !== null) expect(OFFRES as readonly string[], `${e.id}: si ${JSON.stringify(e.si)}`).toContain(e.si);
  });

  // Two oracles: `menuOf` on one side; on the other, the lines of the table without `si` plus the conditional entries written in the example.
  test('for each example and each domain, the menu is the entries without `si` and the conditional ones of the example', () => {
    for (const x of EXEMPLES) {
      for (const d of domaines) {
        const wanted = [...ecrans.filter((e) => e.domaine === d && e.menu && e.si === null).map((e) => e.testid), ...(x.conditionnelles[d] ?? [])].sort();
        const got = menuOf(d, x.offre).map((e) => e.testid).sort();
        expect(got, `${x.id} ${d}`).toEqual(wanted);
      }
    }
  });

  // The side « no » of `teams`: no example says it (S0d-criteres.md, part 5), so it is proved here.
  test('an offer without `teams` hides the teams entry', () => {
    const sans = { schema_registry: true, connect: true, actions: true, approvals: true, operates: true };
    expect(menuOf('organisation', sans).map((e) => e.testid)).not.toContain('org-tab-teams');
    expect(menuOf('organisation', { ...sans, teams: true }).map((e) => e.testid)).toContain('org-tab-teams');
  });
});

test.describe('the redirections', () => {
  // Lots D2 and P2 fill the tables of the topic and of the broker (`topic-v34.spec.ts`, `broker-v34.spec.ts`), lot E2 that of the operations (`operations-v34.spec.ts`); the other lines redirect nothing yet.
  test('the table redirects nothing outside the topic, the broker, the operations, the versions, the gaps, the group, the connector, the crossing and the security', () => {
    expect(ecrans.filter((e) => !['topic', 'broker', 'operations', 'versions', 'ecarts', 'groupe', 'connecteur', 'croisement', 'securite', 'equipes'].includes(e.id)).flatMap((e) => e.redirige)).toEqual([]);
    // The versions take the old block of the operations, keeping the date and the window.
    expect(ecrans.find((e) => e.id === 'versions')!.redirige.map((r) => r.quand)).toEqual([{ block: 'versions' }]);
    // The gaps take the old view of the home, keeping the measure, the grouping, the sort, the date and the window.
    expect(ecrans.find((e) => e.id === 'ecarts')!.redirige.map((r) => r.quand)).toEqual([{ map: 'spread' }]);
    // The broker redirects the three v33 addresses of the inventory (decision 1 of lot P): the directory, the disks, the curves.
    expect(ecrans.find((e) => e.id === 'broker')!.redirige.map((r) => r.quand)).toEqual([{ present: 'dir' }, { hl: 'disks' }, { hl: 'curves' }]);
    expect(redirected('/c/a/org', 'tab=topics')).toBeNull();
    // A12, A13: the list of the teams is the objects, the quotas have one view, and the other tabs of the security stay.
    expect(redirected('/c/a/org', 'tab=teams&as=list&team=-&at=5')).toBe('/c/a/org?team=-&at=5&tab=teams&as=objects');
    expect(redirected('/c/a/security', 'tab=quotas&as=table&q=x')).toBe('/c/a/security?q=x&tab=quotas');
    expect(redirected('/c/a/security', 'tab=quotas&as=draw')).toBe('/c/a/security?tab=quotas');
    expect(redirected('/c/a/security', 'tab=users')).toBeNull();
    expect(ecrans.find((e) => e.id === 'securite')!.volets).toEqual(['acls', 'users', 'quotas']);
  });

  // Lot C3a: the three tabs of the group that became a place under another tab, never in the presence of a topic (the crossing keeps its own pages until C3b).
  test('the group redirects its three old tabs, keeping the date and the rebalance, and never under a topic', () => {
    expect(ecrans.find((e) => e.id === 'groupe')!.volets).toEqual(['flow', 'description', 'topics', 'members', 'access', 'activity']);
    const g = '/c/a/g/G';
    expect(redirected(g, 'view=retention&at=2026-12-01')).toBe(`${g}?at=2026-12-01&view=topics&sub=retention`);
    expect(redirected(g, 'view=rebalances&rb=7&at=2026-12-01')).toBe(`${g}?rb=7&at=2026-12-01&view=activity`);
    expect(redirected(g, 'view=history')).toBe(`${g}?view=topics&sub=curves`);
    // Under a topic the rules of the group do not apply: the lines of the group all say `absent: topic`, and the crossing has its own.
    for (const r of ecrans.find((e) => e.id === 'groupe')!.redirige) expect(r.quand).toHaveProperty('absent', 'topic');
    // The addresses of v34 and the other tabs of the group stay.
    for (const q of ['view=topics&sub=retention', 'view=activity&sub=curves', 'view=activity', 'view=members', 'view=access', '']) expect(redirected(g, q), q).toBeNull();
  });

  // Lot C5.27: the list of the Connect clusters with a connector in its address leads to the sheet, whatever the view and the gesture.
  test('the list of Connect with a connector redirects to the sheet, keeping the gesture, the date, the window and the history pane', () => {
    const f = '/c/a/connect/main/X';
    expect(redirected('/c/a/connect', 'connect=main&connector=X')).toBe(f);
    expect(redirected('/c/a/connect', 'connect=main&connector=X&view=history&gesture=restart_failed&win=7d')).toBe(`${f}?view=history&gesture=restart_failed&win=7d`);
    expect(redirected('/c/a/connect', 'connect=main&connector=X&gesture=restart_failed&at=2026-12-01')).toBe(`${f}?gesture=restart_failed&at=2026-12-01`);
    expect(redirected('/c/a/connect', 'connect=main&connector=a%2Fb%20c')).toBe('/c/a/connect/main/a%2Fb%20c');
    // Without a connector (or without its Connect cluster) the list stays; the sheet itself stays.
    for (const q of ['', 'connect=main', 'connect=main&view=history', 'connector=X']) expect(redirected('/c/a/connect', q), q).toBeNull();
    expect(redirected(f, 'view=history&connector=Y')).toBeNull();
  });

  // Lot C3b: the six old views of the crossing go to their place in the page of the group, the topic and the context kept.
  test('the crossing redirects its six old views, keeping the topic, the date, the plan, the skip, the member and the rebalance', () => {
    const t = '/c/a/g/G/t/T';
    const keep = 'at=2026-12-01&plan=p&skip=1&member=m1&rb=7';
    const to: Record<string, string> = {
      partitions: 'view=topics&sub=messages',
      flow: 'view=topics&sub=flow',
      timeline: 'view=topics&sub=time',
      retention: 'view=topics&sub=retention',
      history: 'view=topics&sub=curves',
      rebalances: 'view=activity',
    };
    for (const [v, vers] of Object.entries(to)) {
      const got = redirected(t, `view=${v}&${keep}`);
      expect(got, v).not.toBeNull();
      const u = new URL(got!, 'http://x');
      expect(u.pathname, v).toBe(t);
      expect(u.search.slice(1).split('&').sort(), v).toEqual([...keep.split('&'), ...vers.split('&')].sort());
      // Without the topic, the old address of the crossing means nothing for the group (partitions, flow, timeline stay).
      if (['partitions', 'flow', 'timeline'].includes(v)) expect(redirected('/c/a/g/G', `view=${v}`), v).toBeNull();
    }
    // The views that stay in the group are not redirected under a topic.
    for (const q of ['view=topics&sub=messages', 'view=activity', 'view=members', 'view=access', '']) expect(redirected(t, q), q).toBeNull();
  });

  const lines = (): Ecran[] => {
    const to = { ...(ecrans.find((e) => e.id === 'groupes') as Ecran), redirige: [{ route: 'org', quand: { tab: 'consumers' } }, { route: 'events' }] };
    return [to];
  };

  test('a rule written in the test sends the old address to the screen, keeping the date and taking the condition off', () => {
    expect(redirected('/c/a/org', 'tab=consumers&at=2026-12-01', lines())).toBe('/c/a/org?at=2026-12-01&tab=groups');
    expect(redirected('/c/a/events', '', lines())).toBe('/c/a/org?tab=groups');
  });

  test('an address the rules do not name stays, and an unknown path stays', () => {
    expect(redirected('/c/a/org', 'tab=topics', lines())).toBeNull();
    expect(redirected('/c/a/flow', '', lines())).toBeNull();
    expect(redirected('/nowhere', '', lines())).toBeNull();
  });
});
