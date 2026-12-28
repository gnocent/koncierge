// The choices of the drawer of the list of consumer groups, one value a parameter of the address, and what a change of them writes there. A
// block says what it would give: the list at the other filters, counted by the server. Pure: the words are given.
import type { Groupe } from '../../components/frame/FilterDrawer.svelte';
import type { GroupCounts } from '../../lib/api/groups';
import { CLASSIC_STATES, GROUP_STATES } from '../../lib/groupState.ts';

export interface FilterWords {
  title: (param: string) => string;
  option: (param: string, value: string) => string;
}

export interface Drawer {
  groups: Groupe[];
  /** By `param:value`, the identifiers of the former blocks. */
  testids: Record<string, string>;
  /** The options on, `param:value`. */
  active: string[];
}

const TYPES = ['classic', 'consumer', 'share', 'streams'];
const BALANCES = ['balanced', 'unbalanced', 'idle', 'no_member', 'unmeasured', 'not_applicable'];
/** In the order of `lib/verdict`; all are offered, 0 included. */
const VERDICTS = ['retention', 'stuck', 'stopped', 'hot_partition', 'slow', 'unsettled', 'healthy', 'idle', 'unknown'];

// Written out, so that the check of the identifiers finds them.
const teamId = (v: string) => (v === '-' ? { testid: 'org-team-none' } : { testid: `org-team-${v}` });

export function drawer({ counts, query, teams, words }: { counts: GroupCounts | undefined; query: URLSearchParams; teams: readonly string[]; words: FilterWords }): Drawer {
  const testids: Record<string, string> = {};
  const active: string[] = [];
  const groups: Groupe[] = [];
  const add = (param: string, values: readonly string[], by?: Partial<Record<string, number>>) => {
    if (!values.length) return;
    const chosen = query.get(param) ?? '';
    groups.push({
      id: param,
      titre: words.title(param),
      options: values.map((v) => {
        testids[`${param}:${v}`] = param === 'team' ? teamId(v).testid : `org-${param}-${v}`;
        if (chosen === v) active.push(`${param}:${v}`);
        return { id: v, titre: words.option(param, v), n: by ? (by[v] ?? 0) : undefined };
      }),
    });
  };
  /** Those the cluster has, and the one chosen: it must be possible to take it off. */
  const here = (param: string, all: readonly string[], by: Partial<Record<string, number>> | undefined, always: readonly string[] = []) =>
    all.filter((v) => !by || (by[v] ?? 0) > 0 || always.includes(v) || query.get(param) === v);

  add('team', teams.length ? [...teams, '-'] : []);
  const types = counts ? here('type', TYPES, counts.type) : [];
  if (types.length > 1 || query.get('type')) add('type', types, counts?.type);
  add('trend', ['rising', 'stable', 'falling', 'up_to_date'], counts?.trend);
  add('nature', ['app', 'connect', 'streams'], counts?.nature);
  add('balance', here('balance', BALANCES, counts?.balance), counts?.balance);
  add('coordination', ['coordinated', 'manual'], counts?.coordination);
  add('state', here('state', GROUP_STATES, counts?.state ?? {}, CLASSIC_STATES), counts?.state);
  add('health', ['ok', 'warn', 'bad']);
  add('verdict', VERDICTS, counts?.verdict);
  // The threshold has its scale after the blocks; set, it is a token of the line like the others, and « clear all » takes it off.
  const lag = query.get('min_lag');
  if (lag && Number(lag) > 0) add('min_lag', [lag]);
  return { groups, testids, active };
}

/** The parameters to write after the drawer or the line said which options are on: several of one group, the one just taken stays. */
export function picked(next: string[], d: Drawer): Record<string, string | null> {
  const out: Record<string, string | null> = {};
  for (const g of d.groups) {
    const on = next.filter((k) => k.startsWith(`${g.id}:`));
    const was = d.active.find((k) => k.startsWith(`${g.id}:`));
    const now = on.find((k) => k !== was) ?? on[0];
    if (now !== was) out[g.id] = now ? now.slice(g.id.length + 1) : null;
  }
  return out;
}
