// The filters of the lists of the organization (families, topics, groups): each one
// is a parameter of the address, and the same one of the API, so that a copied
// address, an export and the assistant all say the same thing.
import { TOPIC_NATURES, type BalanceState, type GroupListQuery, type GroupType, type ListQuery, type VerdictName } from './api';
import { TOPOLOGY } from './criteres';
import { GROUP_TYPES } from './shareGroup';
import { VERDICTS } from './verdict';

export type ListView = 'topics' | 'groups' | 'families';

export type ListFilters = Pick<ListQuery, 'family' | 'team' | 'tag' | 'health' | 'readers' | 'state' | 'coordination' | 'activity' | 'verdict' | 'topic' | 'group' | 'type' | 'min_bytes' | 'min_lag' | 'min_partitions' | 'min_mean_size' | 'nature' | 'split' | 'read_idle'> &
  Pick<GroupListQuery, 'trend' | 'topic_family' | 'host' | 'net' | 'coordinator' | 'broker' | 'balance'>;

/** The shares of the load between the members the groups are filtered by (the same names as the server's). */
export const BALANCES: BalanceState[] = ['balanced', 'unbalanced', 'idle', 'no_member', 'unmeasured', 'not_applicable'];

/** The slopes the groups are filtered by. */
export const TRENDS = ['rising', 'stable', 'falling', 'up_to_date'] as const;

/** The natures of a group; the list of topics has a parameter of the same name with values of its own, so each list validates the value it takes. */
export const GROUP_NATURES = ['app', 'connect', 'streams'] as const;

/** The values that `nature` takes on each list: one that comes from the address of the other list is ignored (sent, it would be a 400 of the whole list). */
const NATURES: Partial<Record<ListView, readonly string[]>> = { topics: [...TOPIC_NATURES, 'all'], groups: GROUP_NATURES };

/** The lengths of silence the list of topics is filtered by (the last advance of a group). */
export const READ_IDLES = ['24h', '7d', '15d'] as const;

/** What the list of topics keeps by the verdict on its partitions. */
export const SPLITS = ['under', 'over', 'concentrated', 'rule'];

const NUMBERS = ['min_bytes', 'min_lag', 'min_partitions', 'min_mean_size'] as const;

/** What each list takes: a parameter that another list takes is not sent to it. */
const TAKES: Record<ListView, (keyof ListFilters)[]> = {
  topics: ['family', 'team', 'tag', 'group', 'broker', 'health', 'readers', 'nature', 'split', 'min_bytes', 'min_lag', 'min_partitions', 'min_mean_size', 'read_idle'],
  groups: ['family', 'team', 'topic', 'topic_family', 'state', 'coordination', 'activity', 'verdict', 'type', 'health', 'min_lag', 'trend', 'nature', 'host', 'net', 'coordinator', 'broker', 'balance'],
  families: ['health', 'min_lag', 'min_bytes'],
};

/** Every filter of the lists, for what clears them all; `on` names the rack or the machine of the brokers asked. */
export const FILTER_PARAMS = ['family', 'team', 'tag', 'health', 'readers', 'state', 'coordination', 'activity', 'verdict', 'topic', 'topic_family', 'group', 'type', 'trend', 'nature', 'split', 'read_idle', 'host', 'net', 'coordinator', 'broker', 'on', 'balance', ...NUMBERS] as const;

/** The filters of a list, as the address holds them. */
export function listFilters(q: URLSearchParams, view: ListView): ListFilters {
  const out: Record<string, string | number> = {};
  for (const k of TAKES[view]) {
    const v = q.get(k);
    if (!v) continue;
    // A verdict that does not exist would be a 400 of the whole list.
    if (k === 'verdict' && !VERDICTS.includes(v as VerdictName)) continue;
    // Nor would a type that Kafka does not have.
    if (k === 'type' && !GROUP_TYPES.includes(v as GroupType)) continue;
    if (k === 'split' && !SPLITS.includes(v)) continue;
    if (k === 'read_idle' && !(READ_IDLES as readonly string[]).includes(v)) continue;
    if (k === 'trend' && !(TRENDS as readonly string[]).includes(v)) continue;
    // The nature has values of its own on each list: a topic's on the groups, a group's on the topics, would be a 400 of the whole list.
    if (k === 'nature' && !NATURES[view]?.includes(v)) continue;
    // A value of the topology that the server would refuse (a 400 of the whole list): an identifier, a list of them, a sub-network, a share.
    if (TOPOLOGY[k]?.test(v) === false) continue;
    if (k === 'balance' && !BALANCES.includes(v as BalanceState)) continue;
    if ((NUMBERS as readonly string[]).includes(k)) {
      const n = Number(v);
      if (Number.isFinite(n) && n > 0) out[k] = n;
    } else out[k] = v;
  }
  return out as ListFilters;
}
