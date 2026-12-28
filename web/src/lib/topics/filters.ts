// v34 D1 a9: the filters of the Topics list as groups of toggle options, pure (no DOM, no router, no clock).
// The parameters of the address are those of v33 (`OrgFilters`, `TopicNatureFilter`): the address holds one value per parameter, so a
// group takes one option at a time. A value of the address that no option names (a free team, a threshold typed on a slider) stays an
// option of its group, active, so that it shows as a token and one click removes it.
import type { Say } from './state';

export interface FilterOption {
  id: string;
  titre: string;
}
/** The shape `FilterLine` and `FilterDrawer` take. */
export interface FilterGroup {
  id: string;
  titre: string;
  options: FilterOption[];
}

/** What the server counted for the options of a group (the list at the other filters); absent when not known. */
export interface FilterCounts {
  natures?: Partial<Record<string, number>>;
  splits?: Partial<Record<string, number>>;
  readIdles?: Partial<Record<string, number>>;
}

/** The formats of the page (sizes and numbers depend on the preferences, so they come in). */
export interface FilterFormat {
  bytes: (n: number) => string;
  num: (n: number) => string;
}

const MIB = 1024 * 1024;
const KIB = 1024;

/** Each filter: the parameter of the address, the options it offers (in the unit of the address), the name v33 gave its blocks. */
interface Spec {
  param: string;
  name: string;
  values: (string | number)[];
}
const SPECS: Spec[] = [
  { param: 'nature', name: 'org-nature', values: ['user', 'kafka', 'streams', 'connect', 'other', 'all'] },
  { param: 'health', name: 'org-health', values: ['ok', 'under_replicated', 'under_min_isr', 'offline'] },
  { param: 'team', name: 'org-team', values: [] },
  { param: 'readers', name: 'org-readers', values: ['any', 'none'] },
  { param: 'min_bytes', name: 'org-min-bytes', values: [MIB, 1024 * MIB, 10 * 1024 * MIB] },
  { param: 'min_partitions', name: 'org-min-partitions', values: [6, 12, 48] },
  { param: 'split', name: 'org-split', values: ['under', 'over', 'concentrated', 'rule'] },
  { param: 'read_idle', name: 'org-read-idle', values: ['24h', '7d', '15d'] },
  { param: 'min_lag', name: 'org-min-lag', values: [100, 10_000, 100_000] },
  { param: 'min_mean_size', name: 'org-min-mean-size', values: [KIB, 100 * KIB, 512 * KIB] },
  { param: 'family', name: 'org-family', values: [] },
  { param: 'tag', name: 'org-tag', values: [] },
];

/** The parameters the groups drive. */
export const FILTER_GROUP_PARAMS = SPECS.map((s) => s.param);

const withCount = (text: string, n: number | undefined) => (n === undefined ? text : `${text} (${n})`);

/**
 * The address' value of each parameter, as text. A value the server would refuse (a 400 of the whole list) is not a filter, as in
 * `listFilters` (not imported: it reaches the stores, and this module stays pure); a free name (team, family, tag) is kept.
 */
export function addressValues(q: URLSearchParams): Record<string, string> {
  const out: Record<string, string> = {};
  for (const s of SPECS) {
    const v = q.get(s.param);
    if (!v) continue;
    if (typeof s.values[0] === 'number') {
      const n = Number(v);
      if (Number.isFinite(n) && n > 0) out[s.param] = String(n);
    } else if (!s.values.length || s.values.includes(v)) out[s.param] = v;
  }
  return out;
}

/** The options that are on, written `group:option` (the form `FilterLine` takes). */
export const activeFilters = (q: URLSearchParams): string[] => Object.entries(addressValues(q)).map(([p, v]) => `${p}:${v}`);

function title(s: Spec, v: string | number, say: Say, fmt: FilterFormat, counts: FilterCounts): string {
  const id = String(v);
  switch (s.param) {
    case 'nature': return withCount(say(`nature.${id}`), id === 'user' || id === 'all' ? undefined : counts.natures?.[id] || undefined);
    case 'health': return say(id === 'ok' ? 'donnees.filter.healthOk' : `filter.health.${id}`);
    case 'readers': return say(`filter.readers.${id}`);
    case 'split': return withCount(say(`filter.split.${id}`), counts.splits?.[id]);
    case 'read_idle': return withCount(say(`filter.readIdle.${id}`), counts.readIdles && (counts.readIdles[id] ?? 0));
    case 'min_bytes': return say('donnees.filter.min.bytes', { n: fmt.bytes(Number(v)) });
    case 'min_partitions': return say('donnees.filter.min.partitions', { n: fmt.num(Number(v)) });
    case 'min_lag': return say('donnees.filter.min.lag', { n: fmt.num(Number(v)) });
    case 'min_mean_size': return say('donnees.filter.min.meanSize', { n: fmt.bytes(Number(v)) });
    case 'team': return id === '-' ? say('team.none') : say('donnees.filter.teamIs', { name: id });
    case 'family': return say('donnees.filter.familyIs', { name: id });
    default: return say('donnees.filter.tagIs', { name: id });
  }
}

const GROUP_TITLES: Record<string, string> = {
  nature: 'nature.label',
  health: 'filter.health',
  team: 'donnees.filter.team',
  readers: 'filter.readers',
  min_bytes: 'filter.size',
  min_partitions: 'filter.partitions',
  split: 'filter.split',
  read_idle: 'filter.readIdle',
  min_lag: 'filter.lag',
  min_mean_size: 'topiclist.filter.meanSize',
  family: 'donnees.filter.family',
  tag: 'donnees.filter.tag',
};

export interface GroupsInput {
  query: URLSearchParams;
  say: Say;
  fmt: FilterFormat;
  /** The teams to offer; the one the address holds is added when it is not among them. */
  teams?: string[];
  counts?: FilterCounts;
  /** The split verdicts exist live only: at a past date their group is not offered. */
  past?: boolean;
}

/**
 * The groups of the list, in the order of the maquette: Nature, Santé, Équipe, Lecture, Taille, Partitions, Découpage, Dernière lecture, Retard (then the mean size, v33).
 * The family and the tag have no group of their own: they appear only when the address holds one, to be taken off.
 */
export function topicGroups(i: GroupsInput): FilterGroup[] {
  const held = addressValues(i.query);
  const counts = i.counts ?? {};
  const out: FilterGroup[] = [];
  for (const s of SPECS) {
    if (s.param === 'split' && i.past) continue;
    // What no team owns is a choice of its own, `-`, as on the consumer groups.
    let ids: (string | number)[] = s.param === 'team' ? (i.teams?.length ? [...i.teams, '-'] : []) : [...s.values];
    const have = held[s.param];
    if (have !== undefined && !ids.map(String).includes(have)) {
      // A threshold typed on a slider falls in its place among the notches; a name is appended.
      if (typeof s.values[0] === 'number') ids = [...(ids as number[]), Number(have)].sort((a, b) => a - b);
      else ids = [...ids, have];
    }
    if (!ids.length) continue;
    out.push({ id: s.param, titre: i.say(GROUP_TITLES[s.param]), options: ids.map((v) => ({ id: String(v), titre: title(s, v, i.say, i.fmt, counts) })) });
  }
  return out;
}

/** The `data-testid` of each option: `${name}-${option}`, the names v33 gave its blocks (`org-health-offline`). */
export function filterTestids(groups: FilterGroup[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const g of groups) {
    const name = SPECS.find((s) => s.param === g.id)?.name ?? `org-${g.id}`;
    for (const o of g.options) out[`${g.id}:${o.id}`] = `${name}-${g.id === 'team' && o.id === '-' ? 'none' : o.id}`;
  }
  return out;
}

/**
 * The change of the address when the options on go from `prev` to `next`: a parameter to its new value, or to null (off). One value per
 * parameter, so the option added last wins in its group. The default nature (applications) is the absence of the parameter, unless a
 * search is on (it then looks everywhere, so the choice has to be said). A topic no group reads has no lag: taking « no reader »
 * takes the threshold of the lag off, as in v33. `offset` goes back to the first page.
 */
export function filterPatch(prev: string[], next: string[], search = false): Record<string, string | null> {
  const patch: Record<string, string | null> = { offset: null };
  const split = (k: string): [string, string] => [k.slice(0, k.indexOf(':')), k.slice(k.indexOf(':') + 1)];
  for (const k of prev) if (!next.includes(k)) patch[split(k)[0]] = null;
  for (const k of next) {
    if (prev.includes(k)) continue;
    const [p, v] = split(k);
    patch[p] = p === 'nature' && v === 'user' && !search ? null : v;
    if (p === 'readers' && v === 'none') patch.min_lag = null;
  }
  return patch;
}
