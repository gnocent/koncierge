// The state of a topic, a broker, a machine or a rack and what to do about it, as the server says them: `state` and `advice` of the
// detail of a topic or a broker, and of each machine and rack of the map.

export type ObjectKind = 'topic' | 'broker' | 'machine' | 'rack';

export interface ObjectState {
  /** With the calm `cpu_unknown`: no agent reads the broker nor its machine. */
  no_agent?: boolean;
  level: 'ok' | 'warn' | 'bad' | 'mute';
  /** The word of the pill. */
  code: string;
  /** What is written when there is nothing to do; served only when the object is judged good or empty. */
  calm?: string;
  /** The number `calm` says. */
  n?: number;
  /** How many times its neighbours a broker, a machine or a rack is written: a whole number, absent under 2. */
  times?: number;
}

/** One piece of advice. Instants and durations are in ms, shares are of one (0 to 1). */
export type ServedAdvice =
  | { code: 'offline'; partitions: number[]; brokers: number[]; safe?: boolean }
  | { code: 'under_min_isr'; partitions: number[]; brokers?: number[] }
  | { code: 'extend_retention'; group: string; age_ms?: number; kept_ms?: number }
  | { code: 'restart_reader'; group: string; erased?: boolean; unsure?: boolean; since?: number }
  | { code: 'repair_connector'; connector: string; connect: string; since?: number; group?: string }
  | { code: 'add_members'; group: string; members: number; need?: number; capped?: boolean; cap?: number; by?: 'partitions' | 'widest_topic' | 'tasks'; connector?: string; connect?: string }
  | { code: 'look_members'; group: string; pace?: 'slower' | 'same' | 'faster' }
  /** `share` is what the machine reads of what is written to it; absent when nothing is. */
  | { code: 'look_machine'; group: string; host: string; share?: number; connector?: string; connect?: string }
  | { code: 'under_replicated'; copies: number; brokers: number[] }
  | { code: 'watch'; group?: string; age_ms?: number; silent?: boolean }
  /** `n` counts the other readers that are stopped too. */
  | { code: 'reader_stopped'; group: string; since?: number; unsure?: boolean; connector?: string; connect?: string; n?: number }
  | { code: 'no_reader'; compacted?: boolean; bytes?: number; team?: string }
  | { code: 'rack_rule'; partitions: number[] }
  | { code: 'heavy'; partitions: number[]; share: number }
  /** A topic names its partitions; a broker or a place counts them. */
  | { code: 'leaders_away'; partitions?: number[]; n?: number }
  | { code: 'restart'; host?: string; brokers: number[]; all?: boolean }
  | { code: 'network' }
  | { code: 'late_copies'; replicas: number; from?: number }
  | { code: 'only_copy'; topic: string; n: number; topics?: number; alone?: boolean; wait?: number; rack?: string }
  | { code: 'read_only' | 'quorum'; n?: number; wait?: number; rack?: string }
  | { code: 'check_host'; host: string; port?: number; broker: number; since?: number; out_of_isr?: number }
  | { code: 'restart_group'; group: string; connector?: string; connect?: string; since?: number; unsure?: boolean }
  | { code: 'cut_retention'; topic: string; share?: number; full_at?: number; after?: string; min_ms?: number; broker?: number; group?: string; age_ms?: number }
  | { code: 'free_disk'; broker: number }
  | { code: 'issue'; kind: string; remedy?: string }
  | { code: 'give_leaders'; broker: number; topic: string; leaders: number; to: 'rack' | 'machine'; quiet?: boolean }
  | { code: 'move'; topic: string; partition: number; from: number; to: number; quiet?: boolean }
  | { code: 'give_replicas'; broker: number; from: number; replicas: number; quiet?: boolean };

/** What an answer of the server holds of an object. */
export interface Judged {
  state?: ObjectState;
  /** Two at most, the gravest first. Empty: nothing to do. Absent: not judged. */
  advice?: ServedAdvice[];
}
