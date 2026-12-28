// What the switch of a rule writes in the section `alerts`: `off_in` of the environment of the cluster, or `exclude` for a shipped problem
// left out at startup. Pure: the value of the section in, the value to save out.
import type { ClusterRulesView } from '../../../lib/api/alerts.ts';
import type { Chosen } from './address.ts';

export interface Target {
  list: 'rules' | 'events' | 'shipped';
  name: string;
  on: boolean;
  /** Left out by `alerts.exclude`: putting it back waits for a restart. */
  excluded: boolean;
  cuttable: boolean;
  offIn: string[];
  defaultOffIn: string[];
  /** The clusters a rule is limited to; absent for all. */
  clusters?: string[];
}

export function targetOf(view: ClusterRulesView, lu: Chosen): Target | null {
  if (lu.kind === 'family') return null;
  if (lu.kind === 'rule') {
    const r = view.items?.find((x) => x.name === lu.name);
    return r ? { list: r.kind === 'event' ? 'events' : 'rules', name: r.name, on: r.active !== false, excluded: false, cuttable: true, offIn: r.off_in ?? [], defaultOffIn: [], clusters: r.clusters } : null;
  }
  const p = view.shipped.find((x) => x.kind === lu.name);
  if (p) return { list: 'shipped', name: p.kind, on: p.active, excluded: p.excluded, cuttable: p.cuttable, offIn: p.off_in, defaultOffIn: p.default_off_in };
  const th = view.thresholds.find((x) => x.name === lu.name);
  return th ? { list: 'shipped', name: th.name, on: th.active, excluded: false, cuttable: th.cuttable, offIn: th.off_in, defaultOffIn: th.default_off_in } : null;
}

/** A cut asked for, or its answer, is of the cluster and the environment where the switch was clicked: it says nothing anywhere else. */
export const stands = (asked: { cluster: string; env: string }, cluster: string, env: string): boolean => asked.cluster === cluster && asked.env === env;

/** The clusters that a cut reaches: those of the environment, among those of the rule. */
export function reached<C extends { id: string; environment: string }>(all: C[], env: string, scope?: string[]): C[] {
  return all.filter((c) => (c.environment || 'undeclared') === env && (!scope?.length || scope.includes(c.id)));
}

type Entry = { name: string; off_in?: string[] };
const same = (a: string[], b: string[]) => a.length === b.length && a.every((x) => b.includes(x));

/** The section with the rule cut in `env` (`on` false) or followed there. `excludedNow`: the kinds the server says are left out, for a section without `exclude`. */
export function switched(value: Record<string, unknown>, target: Target, on: boolean, env: string, excludedNow: string[]): Record<string, unknown> {
  const next = structuredClone(value);
  // A section without the list runs with the default one: an empty list would let every problem in.
  if (on && target.excluded) next.exclude = (Array.isArray(next.exclude) ? (next.exclude as string[]) : excludedNow).filter((k) => k !== target.name);
  const list = Array.isArray(next[target.list]) ? (next[target.list] as Entry[]) : [];
  const old = list.find((e) => e.name === target.name);
  // A shipped rule without an entry runs at its default.
  const before = old?.off_in ?? (target.list === 'shipped' ? target.offIn : []);
  if (on && !before.includes(env)) return next;
  const offIn = on ? before.filter((e) => e !== env) : [...before.filter((e) => e !== env), env];
  const entry: Entry = { ...(old ?? { name: target.name }), off_in: offIn };
  if (target.list === 'shipped' ? same(offIn, target.defaultOffIn) : !offIn.length) delete entry.off_in;
  const bare = target.list === 'shipped' && Object.keys(entry).length === 1;
  const out = old ? list.flatMap((e) => (e === old ? (bare ? [] : [entry]) : [e])) : bare ? list : [...list, entry];
  if (out.length) next[target.list] = out;
  else delete next[target.list];
  return next;
}

/** A shipped rule that arrives switched off and was never switched on: it is cut in every environment. */
export const offByDefault = (r: { off_in: string[]; default_off_in: string[] }, environments: string[]): boolean =>
  r.default_off_in.length > 0 && environments.every((e) => r.off_in.includes(e));
