// What the settings screen reads from its address and counts at its head. Pure: no Svelte, no DOM.
import type { Key, PluralKey } from '../../lib/i18n';

export type Words = (key: Key, params?: Record<string, string | number>) => string;
/** A counted noun (`tn`). */
export type Count = (key: PluralKey, n: number) => string;
export type View = 'sections' | 'versions' | 'exchange';

export interface Address {
  view: View;
  section: string | null;
  /** The YAML text rather than the drawing or the form: asked for, or a link names one of its lines. */
  yaml: boolean;
  edit: string | null;
  lu: string | null;
}

export function addressOf(q: URLSearchParams): Address {
  const view = q.get('view');
  return {
    view: view === 'versions' || view === 'exchange' ? view : 'sections',
    section: q.get('section'),
    yaml: q.get('tab') === 'yaml' || !!q.get('line'),
    edit: q.get('edit'),
    lu: q.get('lu'),
  };
}

/** What belongs to the section left: dropped when another one is picked. */
export const OF_SECTION = { tab: null, line: null, edit: null, lu: null };

/** The sections the page lists: those of the database, and those the file keeps for a secret written inline. */
export const listed = <S extends { where: string; reason?: string }>(sections: S[]) => sections.filter((s) => s.where === 'database' || s.reason === 'secret_inline');

interface HeldCluster {
  actions?: { enabled?: boolean; security?: boolean; approval?: string[] };
}

/** At its default as saved and as it runs: the one case a section may be drawn as such (« nothing leaves »). */
export const untouched = (s: { present: boolean; state?: string }) => !s.present && (s.state ?? 'applied') === 'applied';

/** Whether what runs is the default; `inForce` is read only when the saved text is not in force, and undefined when it could not be told. */
export function runsDefault(s: { present: boolean; state?: string }, inForce: unknown): boolean | undefined {
  if ((s.state ?? 'applied') === 'applied') return !s.present;
  return inForce === undefined ? undefined : inForce === null;
}

export interface Figure {
  id: string;
  valeur: string;
  libelle: string;
  indisponible?: boolean;
  testid: string;
}

/** The five figures: they tell what runs (`clusters` and `teams` are the values in force), never a draft; what was not read is not zero. */
export function figures(input: { clusters?: unknown; teams?: unknown; inForce?: Record<string, unknown>; sections: { key: string; where: string; reason?: string; present: boolean; state?: string; count?: number }[] }, say: Words, count: Count, short = false): Figure[] {
  const clusters = Array.isArray(input.clusters) ? (input.clusters as HeldCluster[]) : undefined;
  const held = listed(input.sections);
  const section = held.find((s) => s.key === 'teams');
  // Without its value, the count of the overview is that of the saved text: it stands only when that text is the one in force.
  const teams = Array.isArray(input.teams) ? input.teams.length : !section || (section.state ?? 'applied') !== 'applied' ? undefined : (section.count ?? (section.present ? undefined : 0));
  const figure = (id: string, n: number | undefined, value: (n: number) => string, label: string): Figure => ({ id, valeur: n === undefined ? '—' : value(n), libelle: label, indisponible: n === undefined, testid: `settings-figure-${id}` });
  const of = (test: (c: HeldCluster) => unknown) => clusters?.filter(test).length;
  const open = of((c) => c.actions?.enabled);
  const defaults = held.map((s) => runsDefault(s, input.inForce?.[s.key]));
  return [
    figure('clusters', clusters?.length, (n) => count(short ? 'settingsFrame.fig.short.clusters' : 'settingsFrame.fig.clusters', n), open === undefined ? say('settingsFrame.fig.clusters.label') : open === clusters!.length && open > 0 ? say('settingsFrame.fig.write.all') : say('settingsFrame.fig.write', { n: open })),
    figure('security', of((c) => c.actions?.security), (n) => (short ? say('settingsFrame.fig.short.security', { n }) : count('settingsFrame.fig.security', n)), say('settingsFrame.fig.security.label')),
    figure('approval', of((c) => c.actions?.approval?.length), (n) => say(short ? 'settingsFrame.fig.short.approval' : 'settingsFrame.fig.approval', { n }), say('settingsFrame.fig.approval.label')),
    figure('teams', teams, (n) => count('settingsFrame.fig.teams', n), say('settingsFrame.fig.teams.label')),
    figure('default', defaults.includes(undefined) ? undefined : defaults.filter(Boolean).length, (n) => say(short ? 'settingsFrame.fig.short.default' : 'settingsFrame.fig.default', { n, total: held.length }), say(short ? 'settingsFrame.fig.short.default.label' : 'settingsFrame.fig.default.label')),
  ];
}

/** The families of approval a version takes away, by cluster, from the entries the server names « cluster: family ». A cluster removed is not one: nothing goes through it any more. */
export function removedFamilies(weaker: { kind: string; detail: string }[]): { cluster: string; families: string[] }[] {
  const out = new Map<string, string[]>();
  for (const w of weaker) {
    if (w.kind !== 'approval_family_removed') continue;
    const at = w.detail.lastIndexOf(': ');
    const cluster = w.detail.slice(0, at);
    out.set(cluster, [...(out.get(cluster) ?? []), w.detail.slice(at + 2)]);
  }
  return [...out].map(([cluster, families]) => ({ cluster, families }));
}

/** The one word a section says in the list at the left; `key` of a text, and its count when it counts. */
export function navWord(s: { key: string; present: boolean; count?: number; thresholds_set?: string[] }, auth: string | undefined): { key: string; n?: number } | null {
  if (!s.present) {
    if (s.key === 'auth.ldap') return auth === undefined ? null : { key: `settingsFrame.nav.auth.${auth}` };
    return ['masking', 'assistant', 'export'].includes(s.key) ? { key: `settingsFrame.nav.default.${s.key}` } : { key: 'settings.absent' };
  }
  if (s.count === undefined) return null;
  if (s.key === 'alerts') return { key: s.thresholds_set?.length === 0 ? 'settingsFrame.nav.rules.default' : 'settingsFrame.nav.rules', n: s.count };
  return { key: s.key === 'clusters' ? 'settingsFrame.nav.clusters' : `settings.count.${s.key}`, n: s.count };
}

export const RIGHTS = ['write', 'security', 'produce', 'approval'] as const;
export type Right = (typeof RIGHTS)[number];

export interface ClusterFacts {
  id: string;
  name: string;
  env: string;
  write: boolean;
  security: boolean;
  produce: boolean;
  families: string[];
  tls: boolean;
  principal: string;
  strict: boolean;
  max: number;
  maxReplication: number;
  minThrottle: number;
  maxThrottle: number;
  maxReplay: number;
  brokers: string[];
  sim: boolean;
  also: ('agents' | 'registry' | 'connect')[];
  keep: string;
  /** What the column does not show of the connection, as one text: only whether it differs is said. */
  link: string;
}

type Obj = Record<string, unknown>;
const obj = (v: unknown): Obj => (typeof v === 'object' && v !== null && !Array.isArray(v) ? (v as Obj) : {});
const word = (v: unknown) => (typeof v === 'string' || typeof v === 'number' ? String(v) : '');
const list = (v: unknown) => (Array.isArray(v) ? v.map(String) : []);

export function clusterFacts(value: unknown): ClusterFacts {
  const c = obj(value);
  const a = obj(c.actions);
  const g = obj(a.guardrails);
  // The guards the server applies when the text says nothing.
  const n = (v: unknown, fallback: number) => (typeof v === 'number' && v > 0 ? v : fallback);
  const tls = obj(c.tls);
  return {
    id: word(c.id),
    name: word(c.name) || word(c.id),
    env: word(c.environment),
    write: a.enabled === true,
    security: a.security === true,
    produce: a.produce === true,
    families: list(a.approval),
    tls: tls.enabled === true,
    principal: word(c.principal),
    strict: g.strict === true,
    max: n(g.max_partitions, 1000),
    maxReplication: n(g.max_replication, 5),
    minThrottle: n(g.min_throttle_mib, 10),
    maxThrottle: n(g.max_throttle_mib, 500),
    maxReplay: n(g.max_replay_messages, 100000),
    brokers: list(c.bootstrap),
    sim: word(c.sim) !== '',
    also: [...(c.metrics || c.hosts ? (['agents'] as const) : []), ...(c.schema_registry ? (['registry'] as const) : []), ...(Array.isArray(c.connect) && c.connect.length ? (['connect'] as const) : [])],
    keep: word(obj(c.retention).aggregates),
    link: JSON.stringify([c.sasl, { ...tls, enabled: undefined }, c.client_id, c.metrics, c.hosts, c.schema_registry, c.connect]),
  };
}

export type Field = 'link' | 'name' | 'env' | 'tls' | 'principal' | 'brokers' | 'maxReplication' | 'move' | 'maxReplay' | 'strict' | 'also' | 'keep';

export interface Move {
  k: Right | 'max' | Field;
  /** `write`, `security`, `produce`: open or shut; `approval`: the family added (`was` undefined) or gone (`now` undefined); the others as `FIELDS` reads them. */
  was?: boolean | string | number;
  now?: boolean | string | number;
}

/** How the column words the transport of a cluster. */
export const tlsWord = (c: ClusterFacts) => (!c.tls ? 'without' : c.principal ? 'certificate' : 'yes');

/** What else the column of a cluster shows: every field of `ClusterFacts` but its rights, its partitions and the `id` it is found by. A test holds this. */
const FIELDS: [Field, (c: ClusterFacts) => string | number | boolean][] = [
  // A cluster that has no name of its own is shown by its `id`.
  ['name', (c) => (c.name === c.id ? '' : c.name)],
  ['env', (c) => c.env],
  ['tls', tlsWord],
  ['principal', (c) => c.principal],
  // Simulated brokers have no address to show.
  ['brokers', (c) => (c.sim ? '' : c.brokers.join(', '))],
  ['maxReplication', (c) => c.maxReplication],
  ['move', (c) => `${c.minThrottle}-${c.maxThrottle}`],
  ['maxReplay', (c) => c.maxReplay],
  ['strict', (c) => c.strict],
  ['also', (c) => c.also.join(',')],
  ['keep', (c) => c.keep],
  ['link', (c) => c.link],
];

/** What differs between a cluster as it runs and as it is written. */
export function moves(running: ClusterFacts, written: ClusterFacts): Move[] {
  const out: Move[] = [];
  for (const k of ['write', 'security', 'produce'] as const) if (running[k] !== written[k]) out.push({ k, was: running[k], now: written[k] });
  for (const f of written.families) if (!running.families.includes(f)) out.push({ k: 'approval', now: f });
  for (const f of running.families) if (!written.families.includes(f)) out.push({ k: 'approval', was: f });
  if (running.max !== written.max) out.push({ k: 'max', was: running.max, now: written.max });
  // Simulated or not is said on the line of the brokers.
  for (const [k, of] of FIELDS) if (of(running) !== of(written) || (k === 'brokers' && running.sim !== written.sim)) out.push({ k, was: of(running), now: of(written) });
  return out;
}

const facts = (value: unknown) => (Array.isArray(value) ? value.map(clusterFacts) : []);

/** The clusters that are still followed although the saved text has them no more. */
export function gone(running: unknown, saved: unknown): ClusterFacts[] {
  const kept = new Set(facts(saved).map((c) => c.id));
  return facts(running).filter((c) => !kept.has(c.id));
}

/** How many clusters wait for a restart: added, removed, or written otherwise than they run. */
export function waitingClusters(running: unknown, saved: unknown): number {
  const now = new Map(facts(running).map((c) => [c.id, c]));
  return facts(saved).filter((c) => !now.has(c.id) || moves(now.get(c.id)!, c).length > 0).length + gone(running, saved).length;
}

export interface Column {
  env: string;
  /** Places in the list, those that differ from the others first. */
  at: number[];
  /** How many differ from the rest, when most of the column is the same; undefined when there is no usual one. */
  apart?: number;
}

// The environments of the application, in the order of the home page; a cluster that declares none comes last.
const ENVS = ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development', ''];

export function columns(clusters: ClusterFacts[]): Column[] {
  const key = (c: ClusterFacts) => `${c.write}${c.security}${c.produce}${[...c.families].sort()}`;
  return ENVS.flatMap((env) => {
    const at = clusters.flatMap((c, i) => ((ENVS.includes(c.env) ? c.env : '') === env ? [i] : []));
    if (!at.length) return [];
    const count = new Map<string, number>();
    for (const i of at) count.set(key(clusters[i]), (count.get(key(clusters[i])) ?? 0) + 1);
    const [usual, most] = [...count].sort((a, b) => b[1] - a[1])[0];
    if (at.length <= 2 || most < at.length * 0.65) return [{ env, at }];
    const apart = at.filter((i) => key(clusters[i]) !== usual);
    return [{ env, at: [...apart, ...at.filter((i) => key(clusters[i]) === usual)], apart: apart.length }];
  });
}

// --- the history ------------------------------------------------------------------------------------------------------

/** How many columns of versions stand in a panel of this width: three at 1280, four at 1440, six at 1920. */
export const versionColumns = (width: number) => Math.max(1, Math.min(8, Math.floor(width / 205)));

/** The time between a version and the one before it, in the largest unit that says it. */
export function elapsed(ms: number): { unit: 's' | 'min' | 'h' | 'day'; n: number } {
  if (ms < 90_000) return { unit: 's', n: Math.max(1, Math.round(ms / 1000)) };
  if (ms < 5_400_000) return { unit: 'min', n: Math.round(ms / 60_000) };
  if (ms < 129_600_000) return { unit: 'h', n: Math.round(ms / 3_600_000) };
  return { unit: 'day', n: Math.round(ms / 86_400_000) };
}

export interface NamedChange {
  count: number;
  names: string[];
}

export interface SectionChange {
  section: string;
  status: 'added' | 'removed' | 'changed';
  apply: 'restart' | 'hot' | 'partial';
  lines_added: number;
  lines_removed: number;
  added: NamedChange;
  removed: NamedChange;
  changed: NamedChange;
  /** Those that change of rank, where the order decides; the server alone says it. */
  reordered?: NamedChange;
}

/** What the things of a section are called. Masking and alerts name rules and keys alike: a word that holds for both. */
export const nounOf = (section: string) => (section === 'clusters' || section === 'teams' ? section : section === 'masking' || section === 'alerts' ? 'settings' : 'keys');

const named = (n: NamedChange) => `${n.names.join(', ')}${n.count > n.names.length ? ', …' : ''}`;

/** What a version did to a section: a line of counts and a line of names, never a value. A change that no name tells is counted in lines. */
export function changeWords(c: SectionChange, count: Count): { head: string; full: string; names: string } {
  const noun = nounOf(c.section);
  const parts = (
    [
      ['added', '+ ', ''],
      ['removed', '− ', ''],
      ['changed', '', '.changed'],
    ] as const
  ).filter(([k]) => c[k].count > 0);
  const moved = c.reordered?.count ? c.reordered : undefined;
  if (moved && !parts.length) {
    const said = count('settingsPast.n.reordered' as PluralKey, moved.count);
    return { head: said, full: said, names: named(moved) };
  }
  if (!parts.length) {
    const head = [c.lines_added ? `+ ${count('settingsPast.n.lines' as PluralKey, c.lines_added)}` : '', c.lines_removed ? `− ${count('settingsPast.n.lines' as PluralKey, c.lines_removed)}` : ''];
    const said = head.filter(Boolean).join(', ');
    return { head: said, full: said, names: '' };
  }
  const full = [...parts.map(([k, sign, form]) => sign + count(`settingsPast.n.${noun}${form}` as PluralKey, c[k].count)), ...(moved ? [count('settingsPast.n.reordered' as PluralKey, moved.count)] : [])].join(', ');
  return {
    // Several kinds of change hold on one line without their noun, which the lane says.
    head: parts.length === 1 ? full : parts.map(([k, sign]) => (k === 'changed' ? count(`settingsPast.short.${noun}` as PluralKey, c[k].count) : sign + c[k].count)).join(', '),
    full,
    names: parts.map(([k]) => named(c[k])).join(', '),
  };
}

/** What going back would do, from the changes of the version compared with the saved one: what goes, what comes back, what changes, and when. */
export function revertEffects(changes: SectionChange[], say: Words, section: (key: string) => string): string[] {
  return changes.flatMap((c) => {
    const when = say(`settingsPast.when.${c.apply}` as Key);
    const effects = (['removed', 'added', 'changed'] as const)
      .filter((k) => c[k].count > 0)
      .map((k) => {
        const form = c[k].count > 1 ? 'other' : 'one';
        const what = say(`settingsPast.the.${nounOf(c.section)}.${form}` as Key, { names: named(c[k]) });
        return say(`settingsPast.effect.${k}.${form}` as Key, { what, when });
      });
    if (c.reordered?.count) effects.push(say('settingsPast.effect.reordered' as Key, { names: named(c.reordered), when }));
    return effects.length ? effects : [say('settingsPast.effect.section' as Key, { what: section(c.section), when })];
  });
}

/** The stroke of a lane under a column (`i`, oldest first): solid once the section has a text of its own, dashed while it is at its default. */
export function laneKept(columns: (SectionChange | undefined)[], i: number, present: boolean): boolean {
  const first = columns.findIndex((c) => !!c);
  if (first < 0) return present;
  if (i < first) return columns[first]!.status !== 'added';
  const last = columns.slice(0, i + 1).reverse().find((c) => !!c);
  return last?.status !== 'removed';
}

/** The version the right column tells: the one asked for, from the list or as read, and no other; without one, the one before the saved. */
export function chosenVersion<V extends { id: number }>(list: V[] | null, asked: number | undefined, read: V | undefined): V | undefined {
  if (asked === undefined) return list?.[1] ?? list?.[0];
  return list?.find((v) => v.id === asked) ?? (read?.id === asked ? read : undefined);
}

/** The lane of a section under the columns shown. The list is newest first: what the newer versions out of the window did still tells the columns. */
export function windowLane(list: { changes?: SectionChange[] }[], start: number, fit: number, key: string, present: boolean): boolean[] {
  const all = list.slice(0, start + fit).reverse().map((v) => v.changes?.find((c) => c.section === key));
  return all.slice(0, Math.max(0, all.length - start)).map((_, i) => laneKept(all, i, present));
}

/** A section as it opens: a draft stays on the version it was started from, which is the lock of its save. */
export function openDraft<T extends { base_version: number; text: string }>(draft: { text: string; from: T } | undefined, read: T) {
  const stale = !!draft && draft.from.base_version !== read.base_version;
  return { loaded: stale ? draft!.from : read, text: draft?.text ?? read.text, stale };
}

/** What the try of an import announces: nothing tried, refused, or how many sections a version would change (0: no version). */
export function trialOf(preview: { can_apply?: boolean; changed?: string[]; sections?: { status: string }[] } | null): number | 'refused' | undefined {
  if (!preview) return undefined;
  if (!preview.can_apply) return 'refused';
  return preview.changed?.length ? (preview.sections ?? []).filter((s) => s.status !== 'unchanged').length : 0;
}

/** The production clusters written without a second agreement. */
export const unguarded = (clusters: ClusterFacts[]) => clusters.filter((c) => c.env === 'production' && c.write && !c.families.length).map((c) => c.name);

/** What every name starts with, up to a dash: in a crowd it is said once. */
export function sharedPrefix(names: string[]): string {
  let p = names[0] ?? '';
  for (const n of names) while (!n.startsWith(p)) p = p.slice(0, -1);
  return p.slice(0, p.lastIndexOf('-') + 1);
}

/** Past this many clusters, a box is a line. */
export const CROWD = 15;

/** The keys of a cluster each part of its form draws: an error under one of them is said on that part. */
export const FORM_PARTS = {
  gestures: ['actions.enabled', 'actions.security', 'actions.produce'],
  approvals: ['actions.approval'],
  guard: ['actions.guardrails'],
  identity: ['id', 'name', 'environment', 'client_id', 'principal'],
  connection: ['bootstrap', 'tls', 'sasl'],
  agents: ['metrics'],
  registry: ['schema_registry'],
  connect: ['connect'],
};
/** The parts that stay folded until they are asked for. */
export const REST_PARTS = ['identity', 'connection', 'agents', 'registry', 'connect'] as const;
