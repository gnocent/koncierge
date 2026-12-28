// The column on the right of Contrôles, in pure functions: what it shows, what to do, the whole list of one check.
import type { CheckFinding, CheckId, ChecksFull } from '../../lib/api/checks.ts';
import type { Lu } from './address.ts';
import { findingsOf, said, type Context } from './shape.ts';

/** `quiet`: nothing to flag and nothing chosen, the column only says the rule. */
export type Shown = { kind: 'control'; check: CheckId; quiet?: boolean } | { kind: 'broker'; id: number } | { kind: 'topic'; name: string } | { kind: 'family'; name: string };

const WEIGHT = { severe: 2, warn: 1, info: 0 } as const;
const worst = (r: ChecksFull): CheckFinding | undefined => [...r.findings].sort((a, b) => WEIGHT[b.severity] - WEIGHT[a.severity])[0];
const blind = (r: ChecksFull) => r.population.brokers.find((b) => b.config === 'unread');

/** The element of the address when it is known, else the check chosen, else the worst of the screen. */
export function shown(r: ChecksFull, address: { control: CheckId | null; lu: Lu | null }): Shown {
  const { lu, control } = address;
  if (lu?.kind === 'broker' && r.population.brokers.some((b) => b.id === Number(lu.name))) return { kind: 'broker', id: Number(lu.name) };
  if (lu?.kind === 'topic' && r.population.topics.some((t) => t.name === lu.name)) return { kind: 'topic', name: lu.name };
  if (lu?.kind === 'family' && r.population.families.some((f) => f.name === lu.name)) return { kind: 'family', name: lu.name };
  if (control) return { kind: 'control', check: control };
  const b = blind(r);
  const f = worst(r);
  // A grave finding comes before a broker not read.
  if (b && (!f || f.severity === 'info')) return { kind: 'broker', id: b.id };
  // A tie names no broker.
  if (f?.scope === 'broker' && !f.tie && r.population.brokers.some((v) => v.id === Number(f.objects[0]))) return { kind: 'broker', id: Number(f.objects[0]) };
  if (f?.scope === 'topic') return { kind: 'topic', name: f.objects[0] };
  if (f?.family !== undefined) return { kind: 'family', name: f.family };
  const found = f?.check ?? r.checks.find((c) => c.state === 'found')?.check;
  return found ? { kind: 'control', check: found } : { kind: 'control', check: 'family_outlier', quiet: true };
}

export interface Advice {
  texte: string;
  gras: string[];
  /** Where to go to see why nothing can be said. */
  health?: boolean;
}

const RETENTION = /retention\.(ms|hours|minutes|bytes)$/;
const COPIES = ['min.insync.replicas', 'default.replication.factor', 'replication.factor', 'offsets.topic.replication.factor', 'transaction.state.log.replication.factor', 'transaction.state.log.min.isr'];
const span = (v: string) => (Number(v) < 0 ? Infinity : Number(v));

/** How the topics of a family were gathered: by a rule declared for it, or by their name. */
export const groupedBy = (f: { name: string; declared: boolean }, words: Context['words']): string => (f.declared ? words.t('cb.side.byRule', { name: f.name }) : words.t('cb.side.byName'));

/** Why giving the one apart the value of the others would do harm. */
function harm(f: CheckFinding): 'permits' | 'fewer' | 'erases' | 'cleanup' | undefined {
  const key = f.key ?? '';
  const here = (f.values ?? []).filter((v) => !v.absent).map((v) => v.value);
  const there = f.majority_absent ? undefined : f.majority_value;
  // Unset, Kafka creates topics on demand.
  if (key === 'auto.create.topics.enable') return there === 'true' || there === undefined ? 'permits' : undefined;
  if (key === 'unclean.leader.election.enable') return there === 'true' ? 'permits' : undefined;
  if (COPIES.includes(key)) return here.some((v) => Number(v) > Number(there ?? 1)) ? 'fewer' : undefined;
  if (RETENTION.test(key)) return there === undefined || !here.length || here.some((v) => span(v) > span(there)) ? 'erases' : undefined;
  return key.endsWith('cleanup.policy') ? 'cleanup' : undefined;
}

/** What to do, the first that is true: the reading is old, a broker is not read, the worst finding, nothing. */
export function advice(r: ChecksFull, x: Context, stale: boolean): Advice {
  const { words } = x;
  const f = worst(r);
  // A lone broker that permits against the others has no finding of its own.
  const lone = r.checks.find((c) => c.state === 'found' && c.level !== 'info' && (c.check === 'auto_create' || c.check === 'unclean_election') && !findingsOf(r, c.check).length)?.check;
  if (!lone && (!f || f.severity === 'info')) {
    if (stale) return { texte: words.t('cb.todo.stale', { time: x.clock(r.at) }), gras: [], health: true };
    const b = blind(r);
    if (b) return { texte: words.t('cb.todo.blind', { id: b.id }), gras: [words.t('cb.broker', { id: b.id })] };
  }
  if (lone && (!f || f.severity === 'info')) return { texte: words.t(`cb.todo.${lone as 'auto_create'}`), gras: [] };
  if (!f) {
    const k = r.checks.find((c) => c.state === 'found')?.check;
    if (k === 'auto_create' || k === 'unclean_election') return { texte: words.t(`cb.todo.${k}`), gras: [] };
    return { texte: words.t('cb.todo.none'), gras: [] };
  }
  const name = f.objects[0];
  // Inherited: one change in the brokers fixes them all.
  if (f.check === 'min_isr_one' && f.scope === 'cluster') return { texte: words.tn('cb.todo.minIsrDefault', f.total), gras: ['min.insync.replicas'] };
  if (f.check === 'min_isr_one') return { texte: words.t('cb.todo.minIsr', { topic: name }), gras: [name, 'min.insync.replicas'] };
  if (f.check === 'unclean_election' && f.scope === 'topic') return { texte: words.t('cb.todo.uncleanTopic', { topic: name }), gras: [name] };
  if (f.check === 'auto_create' || f.check === 'unclean_election') return { texte: words.t(`cb.todo.${f.check}`), gras: [] };
  if (f.check === 'family_outlier') {
    const value = f.values?.[0];
    const why = harm(f);
    const say = { topic: name, key: f.key ?? '', here: said(f.key ?? '', value?.value ?? '', x), there: said(f.key ?? '', f.majority_value ?? '', x) };
    return { texte: words.t(why && why !== 'permits' ? `cb.todo.family.${why}` : 'cb.todo.family', say), gras: [name] };
  }
  if (f.tie) return { texte: words.t('cb.todo.tie', { key: f.key ?? '' }), gras: [] };
  // The same broker may carry a harmless gap and a dangerous one: the dangerous one decides.
  for (const g of r.findings) {
    const why = g.scope === 'broker' && !g.tie && g.objects.includes(name) ? harm(g) : undefined;
    if (!why) continue;
    const key = g.key ?? '';
    const v = g.values?.find((w) => w.objects.includes(name)) ?? g.values?.[0];
    const say = { id: name, key, here: said(key, v?.value ?? '', x), there: g.majority_absent ? words.t('cb.unset') : said(key, g.majority_value ?? '', x) };
    const gras = [words.t('cb.broker', { id: name })];
    if (why === 'permits') return { texte: words.tn(key.startsWith('auto') ? 'cb.todo.permits.auto' : 'cb.todo.permits.unclean', g.majority_count ?? 0, say), gras };
    if (why === 'fewer') return { texte: words.tn('cb.todo.fewer', g.majority_count ?? 0, say), gras };
    return { texte: words.t(`cb.todo.${why}`, say), gras };
  }
  return { texte: words.t('cb.todo.align', { id: name }), gras: [words.t('cb.broker', { id: name })] };
}

export interface Item {
  label: string;
  value: string;
  /** What a click reads; none: a line that only says. */
  lu?: string;
}

/** Everything one check has to say, element by element: what the drawing folds under « et N autres » is all here. */
export function whole(r: ChecksFull, k: CheckId, x: Context): Item[] {
  const { words } = x;
  const p = r.population;
  const found = findingsOf(r, k);
  if (k === 'family_outlier') {
    const rank = { apart: 0, no_majority: 1, partial: 2, same: 3, small: 4 };
    return [...p.families]
      .sort((a, b) => rank[a.state] - rank[b.state] || b.topics - a.topics)
      .map((f) => ({ label: f.name, value: f.state === 'partial' ? words.tn('cb.unreadTopics', f.unread) : words.t(`cb.state.${f.state}`), lu: `family:${f.name}` }));
  }
  if (k === 'min_isr_one') {
    const rank = { weak: 0, unread: 1, few: 2, moving: 3 };
    return p.topics.flatMap((t) => (t.copies ? [{ label: t.name, value: words.t(`cb.state.${t.copies}`), lu: `topic:${t.name}`, at: rank[t.copies] }] : [])).sort((a, b) => a.at - b.at).map(({ at: _, ...i }) => i);
  }
  const topics = found.filter((f) => f.scope === 'topic').flatMap((f) => f.objects.map((n) => ({ label: n, value: words.t('cb.state.allows'), lu: `topic:${n}` })));
  const brokers = p.brokers.flatMap((b) => {
    const lu = `broker:${b.id}`;
    const label = words.t('cb.broker', { id: b.id });
    if (b.config === 'unread') return [{ label, value: words.t('cb.unread'), lu }];
    if (!b.apart.includes(k)) return [];
    const mine = found.filter((f) => f.scope !== 'topic' && f.objects.includes(String(b.id)));
    const value = mine.map((f) => `${f.key} = ${f.values?.find((v) => v.objects.includes(String(b.id)))?.value ?? f.found}`).join(', ');
    return [{ label, value: value || words.t('cb.cause.here'), lu }];
  });
  return [...brokers, ...topics];
}

export interface Way {
  key: string;
  path: string;
  query?: Record<string, string>;
}

/** The ways out of the element read on the right; `base` is the address of the cluster. */
export function linksOf(r: ChecksFull, s: Shown, base: string): Way[] {
  const families: Way = { key: 'cb.side.familiesLink', path: `${base}/org` };
  if (s.kind === 'broker') {
    const page = `${base}/b/${s.id}`;
    if (r.population.brokers.find((b) => b.id === s.id)?.config === 'unread')
      return [{ key: 'cb.side.itsHealth', path: page }, { key: 'cb.side.health', path: '/koncierge/health', query: { cluster: decodeURIComponent(base.slice(3)) } }];
    return [{ key: 'cb.side.itsSettings', path: page, query: { tab: 'config' } }, { key: 'cb.side.drift', path: `${base}/spread` }];
  }
  if (s.kind === 'topic') {
    const out: Way[] = [{ key: 'cb.side.itsConfig', path: `${base}/t/${encodeURIComponent(s.name)}`, query: { tab: 'config' } }];
    const apart = findingsOf(r, 'family_outlier').find((f) => f.objects.includes(s.name));
    if (apart?.family !== undefined) out.push({ key: 'cb.side.itsFamily', path: `${base}/checks`, query: { lu: `family:${apart.family}` } });
    return out;
  }
  if (s.kind === 'family') return [families];
  return s.check === 'family_outlier' ? [families] : [];
}

/** The fewest topics a family is compared from, as the server judges. */
const FROM = 5;

/** How the families are compared. */
export function familyRule(r: ChecksFull, x: Context): { label: string; value: string }[] {
  const { words } = x;
  const list = r.population.families;
  const compared = list.filter((f) => f.state !== 'small').length;
  return [
    { label: words.t('cb.side.from'), value: words.tn('cb.side.topicCount', FROM) },
    compared
      ? { label: words.t('cb.side.compared'), value: words.tn('cb.side.familyCount', compared) }
      : { label: words.t('cb.side.biggest'), value: words.tn('cb.side.topicCount', Math.max(0, ...list.map((f) => f.topics))) },
    { label: words.t('cb.side.majority'), value: words.t('cb.side.percent') },
  ];
}

/** The export: one finding and one value a line. */
export const lines = (r: ChecksFull): Record<string, unknown>[] =>
  r.findings.flatMap((f) =>
    (f.values?.length ? f.values : [{ value: f.found, objects: f.objects }]).map((v) => ({ check: f.check, severity: f.severity, scope: f.scope, family: f.family, key: f.key, value: v.value, majority: f.majority_value, objects: v.objects.join(' ') })),
  );
