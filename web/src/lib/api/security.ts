// Types and calls of the domain "security" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get } from './http';

/** How the reading of a part of the security ended: no authorizer, a right missing, a request the cluster does not know. */
export type SecurityState = 'ok' | 'no_authorizer' | 'denied' | 'unsupported' | 'error' | 'pending';

export interface SecurityRead {
  state: SecurityState;
  message?: string;
  /** When it was read: the security is not in the captures, it is as it is now. */
  at: number;
}

export interface SecuritySettings {
  super_users_known: boolean;
  super_users?: string[];
  allow_everyone_if_no_acl?: boolean;
}

export type ResourceType = 'topic' | 'group' | 'cluster' | 'transactional_id' | 'delegation_token' | 'user';

/** Whether the collection follows the changes of the ACLs (the journal tells those made outside Koncierge); `pending` before its first reading. */
export interface ACLTracking {
  state: 'ok' | 'pending' | 'no_authorizer' | 'denied' | 'unsupported';
  at?: number;
}

export interface SecurityOverview {
  acls: SecurityRead & { count: number; by_type: Partial<Record<ResourceType, number>>; by_operation: Record<string, number>; denies: number; tracking: ACLTracking };
  users: SecurityRead & { count: number };
  quotas: SecurityRead & { count: number };
  settings: SecuritySettings;
  authorizer?: string;
}

export interface ACL {
  resource_type: ResourceType;
  pattern: 'literal' | 'prefixed';
  name: string;
  principal: string;
  host: string;
  operation: string;
  permission: 'allow' | 'deny';
  /** The team that owns the principal; absent when none does. */
  team?: string;
}

export interface ACLQuery {
  principal?: string;
  type?: string;
  name?: string;
  match?: 'resource';
  operation?: string;
  permission?: string;
  /** A team's name, or `-` for the principals no team owns. */
  team?: string;
  /** A principal to the letter; `q`: text of the principal or the name; `everyone`: those of User:*. */
  account?: string;
  /** `literal:<name>` or `prefixed:<name>`: that resource alone, to the letter. */
  exact?: string;
  q?: string;
  everyone?: 1;
  limit: number;
  offset: number;
}

export interface SCRAMUser extends Partial<AccountReview> {
  name: string;
  mechanisms: { mechanism: string; iterations: number }[];
  /** The team that owns the principal User:<name>; absent when none does. */
  team?: string;
  /** Absent when the brokers hide super.users. */
  super_user?: boolean;
  /** Its mechanisms at the least number of iterations. */
  weak?: string[];
  /** The ACLs that name the account (`User:<name>`, `User:*` aside); absent when the ACLs cannot be read. */
  acl_count?: number;
  /** The limits that apply to the account, by key, with where each comes from (the precedence of Kafka); absent when the quotas cannot be read. */
  quotas?: Record<string, { value: number; level: string; entity: { type: string; name: string }[]; default: boolean }>;
}

export interface Quota {
  entity: { type: 'user' | 'client-id' | 'ip'; name: string }[];
  values: Record<string, number>;
  /** Whom the quota applies to, given the others of the cluster (the precedence of Kafka, computed by the server); absent from a source that does not say. */
  applies?: QuotaScope;
  /** Limit by limit, by key: what masks it, or what applies where it is not set. */
  limits?: Record<string, QuotaLimit>;
}

/** `level` is the entry of the precedence; `except` the entries placed before it that take a part of its connections (`except_more` more, not named); `nobody`: never read. */
export interface QuotaScope {
  level: string;
  default: boolean;
  except: { type: 'user' | 'client-id' | 'ip'; name: string }[][];
  except_more: number;
  nobody: boolean;
}

export type Effect = 'allow' | 'deny' | 'none';

export interface Right {
  operation: string;
  /** The effect from a host that no ACL names. */
  effect: Effect;
  /** The hosts that an ACL names and for which the effect is another. */
  hosts?: { host: string; effect: Effect }[];
  acls: ACL[];
}

export interface ResourceAccess {
  resource_type: ResourceType;
  name: string;
  acls: number;
  no_acl: boolean;
  fallback?: 'allow' | 'deny' | 'unknown';
  /** `super`: in super.users, above the ACLs; absent otherwise, or when the brokers hide super.users. */
  principals: { principal: string; super?: boolean; rights: Right[] }[];
}

export interface PatternAccess {
  resource_type: ResourceType;
  pattern: 'literal' | 'prefixed';
  name: string;
  rights: Right[];
  /** A prefix or the wildcard counts the topics or groups that exist, less those where denials refuse everything it allows. */
  covers?: { count: number; sample: string[] };
  /** The denials of other patterns that decide its rights (a name) or cut into it (a prefix, the wildcard): the first ones. */
  denied_by?: ACL[];
  /** How many there are in all. */
  denied_total?: number;
}

export interface PrincipalReport {
  principal: string;
  /** The team that owns it; absent when none does. */
  team?: string;
  super_user: boolean | null;
  patterns: PatternAccess[];
}

export interface SecurityAccess extends SecurityRead {
  settings: SecuritySettings;
  total: number;
  truncated?: boolean;
  resource?: ResourceAccess;
  principal?: PrincipalReport;
  /** What the patterns of a principal reach among the objects used over the last 24 hours (epoch ms); absent with its reason in touches_absent. */
  touches?: { topics: Touched; groups: Touched; from: number; to: number; last: number };
  /** `unread` is never served: the page sets it when the reading of the usage failed. */
  touches_absent?: 'acls_unreadable' | 'no_collection' | 'not_asked' | 'unread';
}

/** The objects that a principal's patterns cover, and among them those used in the period. */
export interface Touched {
  covered: number;
  used: number;
}

export type SecurityPage<T> = SecurityRead & { total: number; offset: number; items: T[] };

export type QuotaEntity = Quota['entity'][number];

/** An application whose ACLs are those of kafka-acls --producer or --consumer. */
export interface ACLRecipe {
  kind: 'producer' | 'consumer';
  principal: string;
  host?: string;
  topic: string;
  topic_pattern?: 'literal' | 'prefixed';
  group?: string;
  group_pattern?: 'literal' | 'prefixed';
  idempotent?: boolean;
  transactional_id?: string;
  transactional_id_pattern?: 'literal' | 'prefixed';
}

/** An operation that a principal gains or loses, from every host or from one. */
export interface Grant {
  operation: string;
  host?: string;
}

/** What a change does to one principal on resources that fare the same way: one named, several that a pattern covers, or none yet (count 0). */
export interface RightsRow {
  principal: string;
  resource_type: ResourceType;
  pattern: 'literal' | 'prefixed';
  name: string;
  count: number;
  sample?: string[];
  gains: Grant[];
  losses: Grant[];
}

export interface RightsPreview {
  rows: RightsRow[];
  /** The rows before the cap: the first ones are shown. */
  total: number;
  /** The resources that no ACL covered and that the first one closes. */
  closes: { count: number; sample: string[] };
}

/** What a plan on ACLs shows (`after`). */
export interface ACLView {
  bindings: ACL[];
  skipped?: ACL[];
  rights: RightsPreview;
}

/** An account before or after a plan on it. */
export interface SCRAMView {
  exists: boolean;
  mechanisms: { mechanism: string; iterations: number }[];
}

/** The limits of an entity before or after a plan on them. */
export interface QuotaView {
  entity: QuotaEntity[];
  values: Record<string, number>;
}

/** A node of the flow of the rights: a principal, the folded others, an operation, a resource by pattern, or the exact names of a type folded. */
export interface SecurityFlowNode {
  id: string;
  kind: 'principal' | 'others' | 'operation' | 'resource' | 'named';
  name?: string;
  resource_type?: ResourceType;
  /** Principals folded in `others`, names folded in `named`. */
  names?: number;
  count: number;
  denies: number;
  broad: number;
}

export interface SecurityFlowLink {
  from: string;
  to: string;
  count: number;
  denies: number;
  broad: number;
}

/** The ACLs the filters keep, gathered by principal, operation and resource. */
export interface SecurityFlow extends SecurityRead {
  total: number;
  principals: SecurityFlowNode[];
  operations: SecurityFlowNode[];
  resources: SecurityFlowNode[];
  links: SecurityFlowLink[];
}

export type SecurityFlowQuery = Omit<ACLQuery, 'limit' | 'offset'>;

export type RowPattern = 'literal' | 'prefixed';

/** A row of topics: a root prefix, an exact name outside every prefix, or `*`. */
export interface RowKey {
  pattern: RowPattern;
  name: string;
}

/** A count of names, with the first of them. */
export interface Coverage {
  count: number;
  sample: string[];
}

/** From which machines a right holds, all of them when empty; `by_host`: it changes from a topic to another. */
export interface HostScope {
  only_from?: string[];
  except_from?: string[];
  by_host?: boolean;
}

/** What every ACL, those of * and of everyone included, makes of an account on a row. */
export interface Party extends HostScope {
  principal: string;
  effect: Effect;
  /** Those of the row it is permitted on; absent when the topics were not read. */
  topics?: number;
  /** Those that decide, none for a super user. */
  acls: ACL[];
  acls_total: number;
  super_user?: boolean;
}

/** An operation that the ACLs deny and that no Party tells; `hosts` absent: from every machine. */
export interface Refusal {
  operation: string;
  principal: string;
  hosts?: string[];
}

export interface RowRight extends HostScope {
  topics?: number;
}

export interface TopicRightsRow extends RowKey {
  topics?: number;
  sample?: string[];
  acls: number;
  writers: Party[];
  readers: Party[];
  writers_more?: number;
  readers_more?: number;
  everyone?: { read?: RowRight; write?: RowRight };
  refused?: Refusal[];
}

export type AccountKind = 'admin' | 'everywhere' | 'write' | 'read' | 'group' | 'other' | 'denied' | 'none';

export interface Reach extends HostScope {
  topics?: number;
  except?: Coverage;
}

export interface Account {
  principal: string;
  kind: AccountKind;
  acls: number;
  acls_kept: number;
  denies: number;
  writes: RowKey[];
  writes_more?: number;
  reads: RowKey[];
  reads_more?: number;
  other: string[];
  refused: string[];
  everywhere?: { read?: Reach; write?: Reach };
  /** Absent when the brokers hide super.users. */
  super_user?: boolean;
  /** Empty without a SCRAM account of that name, null when the accounts were not read. */
  scram: string[] | null;
}

/** What goes round the topic rows; each coverage absent when it cannot be known. */
export interface Beyond {
  supers?: Coverage;
  admins: Coverage;
  everywhere: Coverage;
  groups: { named: { count: number; sample: RowKey[] }; accounts: Coverage };
  uncovered?: Coverage;
  star_only?: Coverage;
  gone?: Coverage;
}

export type Fallback = 'allow' | 'deny' | 'unknown';

export interface RightsSummary {
  accounts: number;
  acls: number;
  denies: number;
  denied: Coverage;
  /** `read` and `written` count topics, absent when the topics were not read. */
  /** `read_from`, `written_from`: the machines those counts hold from, absent when from every one. */
  everyone: { read?: number; written?: number; sample?: string[]; read_from?: HostScope; written_from?: HostScope; any: number; grants: number; operations: string[] };
  fallback: Fallback;
}

/** Nothing but the state is served when the ACLs cannot be read: every other field is then absent. */
export interface SecurityRights extends SecurityRead {
  topology?: boolean;
  rows?: TopicRightsRow[];
  rows_more?: { rows: number; topics?: number };
  accounts?: Account[];
  accounts_more?: number;
  /** What `User:*` is given; absent when no ACL names it. */
  everyone?: Account;
  beyond?: Beyond;
  summary?: RightsSummary;
  /** Whether Kafka hides no topic from Koncierge, null when its account is not known. */
  all_topics?: boolean | null;
  /** When the topics counted were read (ms); absent when they are not. */
  topology_at?: number;
}

export type ReviewReason = 'no_acl' | 'all_rights' | 'gone_topic';

/** What the ACLs say of an account; absent from a user when they are not read. */
export interface AccountReview {
  admin: boolean;
  reads: RowKey[];
  reads_more?: number;
  writes: RowKey[];
  writes_more?: number;
  review: { reason: ReviewReason; topic?: string; more?: number }[];
}

export interface UsersSummary {
  accounts: number;
  weak: number;
  sha256: number;
  sha512_only: number;
  supers?: number;
  review?: { no_acl: number; all_rights: number; gone_topic?: number };
}

export interface AccountFamily extends RowKey {
  readers: number;
  writers: number;
}

export type SecurityUsers = SecurityPage<SCRAMUser> & {
  wildcard_acls?: number;
  summary?: UsersSummary;
  families?: AccountFamily[];
  families_more?: number;
  /** The reading of the ACLs that `acl_count`, `review` and `families` rest on. */
  acls?: SecurityRead;
  topology_at?: number;
};

export interface QuotaLimit {
  /** Absent when the entry does not set this limit. */
  value?: number;
  /** The first entry placed before that covers all of it. */
  masked?: { level: string; entity: QuotaEntity[] };
  fallback?: { value: number; level: string; entity: QuotaEntity[] };
  by_account: boolean;
}

export interface QuotaSummary {
  quotas: number;
  limits: number;
  masked: number;
  own: number;
  /** Absent when the accounts are not read. */
  at_default?: { limited: boolean; count: number; names: string[] };
  lowest?: { value: number; entity: QuotaEntity[]; key: string };
}

export type QuotaPage = SecurityPage<Quota> & { summary?: QuotaSummary };

export const securityApi = {
  /** The security of a cluster, part by part: as it is now, never at a date. */
  security: (c: string, s?: AbortSignal) => get<SecurityOverview>(`/clusters/${enc(c)}/security`, {}, s),
  securityACLs: (c: string, q: ACLQuery, s?: AbortSignal) => get<SecurityPage<ACL>>(`/clusters/${enc(c)}/security/acls`, { ...q }, s),
  /** The same ACLs as `securityACLs`, gathered for the flow: same filters, same reading of the cluster. */
  securityFlow: (c: string, q: SecurityFlowQuery, s?: AbortSignal) => get<SecurityFlow>(`/clusters/${enc(c)}/security/flow`, { ...q }, s),
  /** Who may write and read what; `row=<pattern>:<name>` gives one row without cap. */
  securityRights: (c: string, q: Omit<ACLQuery, 'limit' | 'offset'> & { row?: string }, s?: AbortSignal) => get<SecurityRights>(`/clusters/${enc(c)}/security/rights`, { ...q }, s),
  /** Who may do what on a resource (`topic:orders`), or what a principal (`User:alice`) may do. */
  securityAccess: (c: string, q: { resource?: string; principal?: string; account?: string; touches?: 0 }, s?: AbortSignal) => get<SecurityAccess>(`/clusters/${enc(c)}/security/access`, { ...q }, s),
  securityUsers: (c: string, q: { q?: string; mechanism?: string; team?: string; no_acl?: boolean; account?: string; quotas?: 0; limit: number; offset: number }, s?: AbortSignal) => get<SecurityUsers>(`/clusters/${enc(c)}/security/users`, { ...q }, s),
  securityQuotas: (c: string, q: { type?: string; q?: string; team?: string; limit: number; offset: number }, s?: AbortSignal) => get<QuotaPage>(`/clusters/${enc(c)}/security/quotas`, { ...q }, s),
};
