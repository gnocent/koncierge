// The editor of the rules on events (`alerts.events`): a rule as the file writes it (`EventSpec`) to the fields of the
// form and back, without losing anything the form does not say; its checks, which follow those of the server (config,
// `EventRule.Check`); the families of the types of event the form offers as blocks. Types and pure functions only,
// so that the tests of Playwright read it as it is.
import type { ClusterEventRule, EventSpec } from './api';

/**
 * The 48 types of event of the journal by family, as the editor offers them (a family of the page Events is split where it holds two kinds of
 * thing: the quorum goes with the brokers, the positions and the log directories have their own). `config.EventTypes` is the same list.
 */
export const EVENT_FAMILIES: Record<string, string[]> = {
  topics: ['topic_created', 'topic_deleted', 'topic_config_changed', 'partitions_added'],
  brokers: ['broker_joined', 'broker_left', 'broker_restarted', 'broker_release_changed', 'broker_log_dirs_changed', 'broker_config_changed', 'quorum_leader_changed', 'quorum_voters_changed'],
  partitions: ['leader_changed', 'isr_shrunk', 'isr_expanded', 'partition_offline', 'partition_online', 'replicas_changed', 'reassignment_started', 'reassignment_finished'],
  groups: ['group_created', 'group_deleted', 'group_state_changed', 'group_members_changed', 'group_rebalanced', 'group_clients_changed'],
  collection: ['capture_failed', 'capture_partial', 'metadata_log_gap', 'collection_gap'],
  positions: ['offsets_rewound', 'offsets_removed', 'offset_beyond_end'],
  acl: ['acl_added', 'acl_removed'],
  log_dirs: ['log_dir_offline', 'log_dir_online'],
  connect: ['connector.failed', 'connector.recovered', 'connector.created', 'connector.deleted', 'connector.config_changed', 'connector.state_changed', 'connect.gap'],
  schema: ['schema.registered', 'schema.deleted', 'schema.level_changed', 'schema.mode_changed'],
};

/** Every type a rule on events may name. */
export const EVENT_TYPES: string[] = Object.values(EVENT_FAMILIES).flat();

export const EVENT_SEVERITIES = ['info', 'warn', 'severe'] as const;

/** The keys of a rule on events that the form has fields for; every other key is kept as it is (`extra`). */
const KNOWN = ['name', 'types', 'match', 'except', 'severity', 'clusters', 'off_in'];

/** The fields of the form: text or lists of values, as typed; `extra` is what the form does not know. */
export interface EventForm {
  name: string;
  types: string[];
  match: string;
  except: string;
  severity: string;
  /** Empty for all the clusters. */
  clusters: string[];
  offIn: string[];
  extra: Record<string, unknown>;
}

export const emptyEventForm = (): EventForm => ({ name: '', types: [], match: '', except: '', severity: '', clusters: [], offIn: [], extra: {} });

const asText = (v: unknown): string => (v === undefined || v === null ? '' : String(v));

/** The rule as the form shows it: every key the form knows in its field, the others in `extra`. */
export function eventToForm(r: EventSpec): EventForm {
  const extra: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(r)) if (!KNOWN.includes(k)) extra[k] = v;
  return {
    name: asText(r.name),
    types: [...(r.types ?? [])],
    match: asText(r.match),
    except: asText(r.except),
    severity: asText(r.severity),
    clusters: [...(r.clusters ?? [])],
    offIn: [...(r.off_in ?? [])],
    extra,
  };
}

/** The form as a rule, the keys in the order of the reference, the unknown ones after, nothing for a field left empty. */
export function formToEvent(f: EventForm): EventSpec {
  const out: Record<string, unknown> = { name: f.name, types: [...f.types] };
  if (f.match) out.match = f.match;
  if (f.except) out.except = f.except;
  if (f.severity) out.severity = f.severity;
  if (f.clusters.length) out.clusters = [...f.clusters];
  if (f.offIn.length) out.off_in = [...f.offIn];
  for (const [k, v] of Object.entries(f.extra)) out[k] = v;
  return out as EventSpec;
}

/** The rule on events that GET .../rules gives, as the file writes it. */
export function eventSpecOfApi(r: ClusterEventRule): EventSpec {
  const s: Record<string, unknown> = { name: r.name, types: [...r.types] };
  if (r.match) s.match = r.match;
  if (r.except) s.except = r.except;
  if (r.severity) s.severity = r.severity;
  if (r.clusters?.length) s.clusters = [...r.clusters];
  if (r.off_in?.length) s.off_in = [...r.off_in];
  return s as EventSpec;
}

/** What is wrong with a field: its key in the rule and a stable code, the same as the server's. */
export interface EventProblem {
  field: string;
  code: string;
}

const NAME = /^[a-z0-9-]+$/;

/**
 * The checks of the server on the form, so that most refusals come before the save. `others` are the names of the other rules (thresholds and
 * events: one list), `environments` those the catalog gives, `clusters` the clusters of the file when the screen knows them.
 */
export function checkEvent(f: EventForm, others: string[], environments?: string[], clusters?: string[]): EventProblem[] {
  const out: EventProblem[] = [];
  const bad = (field: string, code: string) => out.push({ field, code });
  if (!NAME.test(f.name)) bad('name', 'bad_name');
  else if (others.includes(f.name)) bad('name', 'duplicate_name');
  if (f.types.length === 0) bad('types', 'types_required');
  else if (f.types.some((t) => !EVENT_TYPES.includes(t))) bad('types', 'unknown_type');
  if (f.severity && !(EVENT_SEVERITIES as readonly string[]).includes(f.severity)) bad('severity', 'bad_severity');
  for (const key of ['match', 'except'] as const) {
    if (!f[key]) continue;
    try {
      new RegExp(f[key]);
    } catch {
      bad(key, 'bad_pattern');
    }
  }
  if (clusters && f.clusters.some((c) => !clusters.includes(c))) bad('clusters', 'unknown_cluster');
  f.offIn.forEach((e, i) => {
    if (environments && !environments.includes(e)) bad('off_in', 'unknown_environment');
    else if (f.offIn.indexOf(e) !== i) bad('off_in', 'duplicate_environment');
  });
  return out;
}

/** Which families a list of types covers in full, and which in part: for the blocks of the form. */
export function familyState(types: string[], family: string): 'all' | 'some' | 'none' {
  const mine = EVENT_FAMILIES[family] ?? [];
  const n = mine.filter((t) => types.includes(t)).length;
  return n === 0 ? 'none' : n === mine.length ? 'all' : 'some';
}

/** The types with a whole family added or taken out (types out of the family, and any unknown one, stay in their place). */
export function toggleFamily(types: string[], family: string): string[] {
  const mine = EVENT_FAMILIES[family] ?? [];
  if (familyState(types, family) === 'all') return types.filter((t) => !mine.includes(t));
  return [...types, ...mine.filter((t) => !types.includes(t))];
}
