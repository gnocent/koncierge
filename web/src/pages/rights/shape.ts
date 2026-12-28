// What the board of the rights of Koncierge computes from a reading: the rows of rights by resource, the right each function is drawn
// under, the clusters that are named or folded, the verdict and the figures.
import type { ClusterRights, FunctionRights, FunctionState, RightNeed } from '../../lib/api';
import type { Tr } from '../../lib/fleetSummary';

/** A right in words: the operation and what it is on. */
export function onWords(n: Pick<RightNeed, 'operation' | 'resource' | 'name'>, t: (key: 'krb.on.Topic' | 'krb.on.Group' | 'krb.on.Cluster' | 'krb.on.named', values: Record<string, string>) => string): string {
  if (n.name && n.name !== '*') return t('krb.on.named', { op: n.operation, name: n.name });
  if (n.resource === 'Topic' || n.resource === 'Group' || n.resource === 'Cluster') return t(`krb.on.${n.resource}`, { op: n.operation });
  return t('krb.on.named', { op: n.operation, name: n.resource });
}

export const rightKey = (n: Pick<RightNeed, 'operation' | 'resource' | 'name'>): string => `${n.operation} ${n.name && n.name !== '*' ? n.name : n.resource}`;

export type Zone = 'topics' | 'groups' | 'cluster' | 'internal' | 'none';
const ZONES: Zone[] = ['topics', 'groups', 'cluster', 'internal', 'none'];
/** The operations in the order they are read: what reads first, then what acts. */
const OPERATIONS = ['Describe', 'DescribeConfigs', 'Read', 'ClusterAction', 'Write', 'Create', 'AlterConfigs', 'Alter', 'Delete'];
const rank = (op: string) => (OPERATIONS.indexOf(op) + 1 || OPERATIONS.length + 1);

/** A right on one named topic, or on a resource that is not known, is of the internals. */
export function zoneOf(n: Pick<RightNeed, 'resource' | 'name'>): Zone {
  if (n.name && n.name !== '*') return 'internal';
  return n.resource === 'Topic' ? 'topics' : n.resource === 'Group' ? 'groups' : n.resource === 'Cluster' ? 'cluster' : 'internal';
}

/** The right that is the function's own, when it asks several: `Operation Resource`; by default the first it asks. */
const OWN: Record<string, string> = {
  'group-offsets': 'Describe Group',
  'metadata-log': 'ClusterAction Cluster',
  'schema-history': 'Read Topic',
  replay: 'Write Topic',
  'offsets-write': 'Read Group',
  'offsets-delete': 'Delete Group',
  placement: 'Alter Cluster',
  'topic-delete': 'Delete Topic',
};

export function homeOf(f: Pick<FunctionRights, 'id' | 'needs'>): RightNeed | undefined {
  return f.needs.find((n) => `${n.operation} ${n.resource}` === OWN[f.id]) ?? f.needs[0];
}

export interface Row {
  /** `''` for what asks no ACL of Kafka. */
  key: string;
  need?: RightNeed;
  functions: FunctionRights[];
}

/** The rows of each resource: a right under which a function is drawn, or that lacks. A resource without a row is left out. */
export function zones(c: Pick<ClusterRights, 'functions'>): { zone: Zone; rows: Row[] }[] {
  const rows = new Map<string, Row & { zone: Zone }>();
  const row = (n: RightNeed | undefined) => {
    const key = n ? rightKey(n) : '';
    let r = rows.get(key);
    if (!r) rows.set(key, (r = { key, need: n, functions: [], zone: n ? zoneOf(n) : 'none' }));
    return r;
  };
  for (const f of c.functions) {
    row(homeOf(f)).functions.push(f);
    for (const n of f.needs) if (n.state === 'missing' || n.state === 'partial') row(n);
  }
  return ZONES.map((zone) => ({ zone, rows: [...rows.values()].filter((r) => r.zone === zone).sort((a, b) => rank(a.need?.operation ?? '') - rank(b.need?.operation ?? '')) })).filter((z) => z.rows.length);
}

/** How much a cluster lacks: a closed function weighs more than any number of partial ones. */
export const lacks = (c: ClusterRights): number => c.counts.closed * 100 + c.counts.degraded;
export const worstFirst = (clusters: readonly ClusterRights[]): ClusterRights[] => [...clusters].sort((a, b) => lacks(b) - lacks(a));
/** The cluster read: that of the address, else the one that lacks the most. */
export const chosenCluster = (clusters: readonly ClusterRights[], id: string | null): ClusterRights | undefined => clusters.find((c) => c.id === id) ?? worstFirst(clusters)[0];

/** The rights whose lack closes or cuts a function: what only the configuration shuts is not a lack. */
export const hurting = (c: Pick<ClusterRights, 'rights' | 'functions'>) =>
  c.rights.filter((r) => (r.state === 'missing' || r.state === 'partial') && !(r.functions.length && r.functions.every((id) => c.functions.find((f) => f.id === id)?.state === 'shut')));

const REST = new Set(['connect', 'registry']);

/** The last attempt to read the brokers did not go through, wholly or in part. */
const failed = (c: ClusterRights): boolean => !!(c.err || c.err_kind);

export type ClusterState = 'bad' | 'unread' | 'unsure' | 'readOnly' | 'open';
/** `unsure`: nothing is seen to lack, but something could not be checked. */
export const stateOf = (c: ClusterRights): ClusterState => (lacks(c) ? 'bad' : !c.read_at ? 'unread' : c.counts.unknown || failed(c) ? 'unsure' : c.counts.shut ? 'readOnly' : 'open');

/** What to do, for the right side. `stale`: the page itself could not be read again. "Nothing" is said only when all was checked. */
export function todoOf(c: ClusterRights, stale: boolean, words: Tr, time: (ms: number) => string, label: (id: string) => string): string {
  const { t, tn } = words;
  if (stale) return t('krb.todo.stale');
  if (failed(c) && c.read_at) return t('krb.todo.silent', { time: time(c.read_at) });
  const account = c.account ?? t('krb.todo.account');
  const worst = hurting(c)[0];
  if (worst) {
    const n = c.functions.filter((f) => worst.functions.includes(f.id) && (f.state === 'closed' || f.state === 'degraded')).length;
    const refused = c.functions.filter((f) => REST.has(f.id) && f.state === 'closed').map((f) => label(f.id)).join(', ');
    return [tn('krb.todo.give', n, { right: onWords(worst, t), account }), refused ? t('krb.todo.rest', { fn: refused }) : ''].filter(Boolean).join(' ');
  }
  if (lacks(c)) {
    // Connect and the registry have their own credentials: no right of the Kafka account opens them.
    const refused = c.functions.filter((f) => f.state === 'closed' || f.state === 'degraded');
    const names = (rest: boolean) => refused.filter((f) => REST.has(f.id) === rest).map((f) => label(f.id)).join(', ');
    const kafka = names(false), rest = names(true);
    return [kafka || !rest ? t('krb.todo.denied', { account, fn: kafka }) : '', rest ? t('krb.todo.rest', { fn: rest }) : ''].filter(Boolean).join(' ');
  }
  if (!c.readable) return t('krb.todo.cannot');
  if (!c.read_at) return t(failed(c) ? 'krb.todo.failed' : 'krb.todo.unread');
  if (c.counts.unknown) return tn('krb.todo.unsure', c.counts.unknown);
  return t(c.counts.shut ? 'krb.todo.shut' : 'krb.todo.open');
}

/** Under the account: how many rights it holds, at least that many while one is not known. */
export function grantedWords(c: ClusterRights, words: Tr): string {
  const granted = c.rights.filter((r) => r.state === 'granted').length;
  const unsure = c.rights.some((r) => r.state === 'unknown');
  if (!c.read_at || (unsure && !granted)) return words.t('krb.account.unread');
  return `${unsure ? '≥ ' : ''}${words.tn('krb.account.granted', granted)}`;
}

/** Past this many clusters, those that lack a right are named and the others are squares. */
export const CROWD = 7;
const NAMED = 5;

export function column(clusters: readonly ClusterRights[], current: ClusterRights | undefined, query: string): { named: ClusterRights[]; rest: ClusterRights[] } {
  const all = worstFirst(clusters);
  if (all.length <= CROWD) return { named: all, rest: [] };
  const q = query.trim().toLowerCase();
  const wanted = q ? all.filter((c) => `${c.name} ${c.id}`.toLowerCase().includes(q)) : all.filter((c) => lacks(c) > 0);
  let named = wanted.slice(0, NAMED);
  // The cluster read is always named.
  if (!q && current && !named.includes(current)) named = [...named.slice(0, NAMED - 1), current];
  return { named, rest: all.filter((c) => !named.includes(c)) };
}

export type Level = 'ok' | 'warn' | 'bad' | 'mute';
export interface Figure {
  id: 'degraded' | 'complete' | 'shut' | 'unknown' | 'clusters' | 'read';
  valeur: string;
  libelle: string;
  niveau?: 'warn';
}

export function topline(o: { c: ClusterRights; clusters: readonly ClusterRights[]; narrow: boolean; time: (ms: number) => string; stale?: boolean; words: Tr }): { verdict: { niveau: Level; nom: string; texte: string }; items: Figure[] } {
  const { c, clusters, narrow } = o;
  const { t, tn } = o.words;
  const n = c.counts;
  // Connect and the registry have their own credentials: what they close is not for lack of a Kafka right.
  const restClosed = c.functions.some((f) => f.state === 'closed' && REST.has(f.id));
  const kafkaClosed = c.functions.some((f) => f.state === 'closed' && !REST.has(f.id));
  const missing = restClosed && !kafkaClosed ? 0 : hurting(c).filter((r) => r.state === 'missing').length;
  const verdict: { niveau: Level; nom: string; texte: string } = n.closed
    ? { niveau: 'bad', nom: tn('krb.verdict.closed', n.closed), texte: missing ? tn(narrow ? 'krb.verdict.closed.short' : 'krb.verdict.closed.text', missing) + (restClosed ? t('krb.verdict.closed.rest') : '') : t('krb.verdict.closed.denied') }
    : n.degraded
      ? { niveau: 'warn', nom: tn('krb.verdict.partial', n.degraded), texte: t('krb.verdict.partial.text') }
      : !c.read_at
        ? { niveau: 'mute', nom: t('krb.verdict.unread'), texte: t('krb.verdict.unread.text') }
        : o.stale || failed(c)
          ? { niveau: 'mute', nom: t('krb.verdict.stale'), texte: t('krb.verdict.stale.text', { time: o.time(c.read_at) }) }
          : n.unknown
            ? { niveau: 'mute', nom: tn('krb.verdict.unsure', n.unknown), texte: t('krb.verdict.unread.text') }
            : n.shut
          ? { niveau: 'ok', nom: t('krb.verdict.readOnly'), texte: t('krb.verdict.readOnly.text') }
          : { niveau: 'ok', nom: t('krb.verdict.open'), texte: t('krb.verdict.open.text') };
  const items: Figure[] = [];
  if (n.closed && n.degraded) items.push({ id: 'degraded', valeur: t('krb.partial', { n: n.degraded }), libelle: t('krb.verdict.partial.text'), niveau: 'warn' });
  items.push({ id: 'complete', valeur: tn('krb.fig.open', n.complete), libelle: t('krb.fig.open.label', { total: c.functions.length }) });
  if (n.shut) items.push({ id: 'shut', valeur: tn('krb.fig.shut', n.shut), libelle: t('krb.fig.shut.label') });
  if (n.unknown) items.push({ id: 'unknown', valeur: tn('krb.fig.unknown', n.unknown), libelle: t('krb.fig.unknown.label') });
  const lacking = clusters.filter((x) => lacks(x) > 0).length;
  // One of them may lack no Kafka right at all, its REST access only being refused.
  const onlyRest = clusters.some((x) => lacks(x) > 0 && x.functions.some((f) => REST.has(f.id) && f.state === 'closed') && x.functions.every((f) => REST.has(f.id) || (f.state !== 'closed' && f.state !== 'degraded')));
  // Those where nothing is seen to lack but not all could be checked: the count of those that lack is then a floor.
  const unchecked = clusters.filter((x) => stateOf(x) === 'unsure' || stateOf(x) === 'unread').length;
  const of = (k: number) => (clusters.length > 1 ? t('krb.fig.lacking', { n: k, total: clusters.length }) : String(k));
  items.push(
    unchecked && !lacking
      ? { id: 'clusters', valeur: of(unchecked), libelle: t('krb.fig.unchecked.label') }
      : { id: 'clusters', valeur: (unchecked ? '≥ ' : '') + of(lacking), libelle: t(narrow || onlyRest ? 'krb.fig.lacking.short' : 'krb.fig.lacking.label'), niveau: lacking ? 'warn' : undefined },
  );
  items.push({
    id: 'read',
    valeur: c.read_at ? t('krb.fig.read', { time: o.time(c.read_at) }) : t('krb.fig.never'),
    libelle: t(c.err_kind === 'timeout' ? 'krb.fig.silent' : failed(c) ? 'krb.fig.failed' : 'krb.fig.hourly'),
    niveau: failed(c) ? 'warn' : undefined,
  });
  return { verdict, items };
}

/** A right as the address writes it (`lu=`). */
export const readKey = (n: Pick<RightNeed, 'operation' | 'resource' | 'name'>): string => rightKey(n).replace(' ', '.');

export const stateIn = (c: Pick<ClusterRights, 'functions'>, id: string): FunctionState => c.functions.find((f) => f.id === id)?.state ?? 'unknown';

/** The columns of the table: every cluster up to five, else those that lack a right (three or four) and the one read; the others are counted. */
export function columns(clusters: readonly ClusterRights[], current: ClusterRights): { named: ClusterRights[]; rest: ClusterRights[] } {
  const all = worstFirst(clusters);
  if (all.length <= 5) return { named: all, rest: [] };
  let named = all.slice(0, Math.max(3, Math.min(4, all.filter((c) => lacks(c) > 0).length)));
  if (!named.includes(current)) named = [...named.slice(0, -1), current];
  return { named, rest: all.filter((c) => !named.includes(c)) };
}

/** The two halves of the table: what reads, then what acts and what asks no ACL. */
export function halves(c: Pick<ClusterRights, 'functions'>): { group: FunctionRights['group']; functions: FunctionRights[] }[][] {
  const of = (group: FunctionRights['group']) => ({ group, functions: c.functions.filter((f) => f.group === group) });
  return [[of('read')], [of('write'), of('service')].filter((p) => p.functions.length)];
}

/** The lines of the export: every function of every cluster, whatever the screen folds. Nothing of the account. */
export function exportRows(clusters: readonly ClusterRights[], label: (id: string) => string): Record<string, unknown>[] {
  return clusters.flatMap((c) =>
    c.functions.map((f) => ({
      cluster: c.id,
      function: f.id,
      label: label(f.id),
      group: f.group,
      state: f.state,
      lacking: f.needs.filter((n) => n.state === 'missing' || n.state === 'partial').map((n) => `${n.operation} ${n.name ?? n.resource}`).join('; '),
    })),
  );
}
