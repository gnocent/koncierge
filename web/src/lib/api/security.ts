// Types and calls of the domain "security" of the koncierge REST API (see web/src/lib/api.ts, the façade).
import { enc, get, put, send } from './http';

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
  /** What comes from a declaration of a super administrator (the brokers do not say it); absent when nothing does or when a broker answers. */
  declared?: { super_users: boolean; allow_everyone: boolean; by: string; at: number };
  /** The base did not answer: a declaration may exist that is not shown. */
  declared_unread?: boolean;
}

/** What a super administrator declares of the settings that the brokers hide: an empty list, or null, is no longer declared; what is left out stays. */
export interface SecurityDeclaration {
  super_users?: string[];
  allow_everyone?: boolean | null;
}

export type ResourceType = 'topic' | 'group' | 'cluster' | 'transactional_id' | 'delegation_token' | 'user';

/** Whether the collection follows the changes of the ACLs (the journal tells those made outside Koncierge); `pending` before its first reading. */
export interface ACLTracking {
  state: 'ok' | 'pending' | 'no_authorizer' | 'denied' | 'unsupported';
  at?: number;
}

export interface SecurityOverview {
  acls: SecurityRead & { count: number; by_type: Partial<Record<ResourceType, number>>; by_operation: Record<string, number>; hosts?: { host: string; count: number }[]; hosts_total?: number; denies: number; tracking: ACLTracking };
  /** `count` is the SCRAM accounts, `certificate` those that the certificates name. */
  users: SecurityRead & { count: number; certificate: number };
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
  /** The machine an ACL is limited to, to the letter (`*`: no limit); `host_text`: a piece of the address. */
  host?: string;
  host_text?: string;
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

/** Where an account comes from: a SCRAM account that the cluster lists, a name that the listeners compute from a certificate, or neither. */
export type AccountOrigin = 'password' | 'certificate' | 'unknown';

/** Whether a listener can give a name: `unproven` when Koncierge cannot tell, `unknown` when the rules of the listener cannot be computed. */
export type ListenerGives = 'yes' | 'no' | 'unproven' | 'unknown';

/** Why no listener gives a name: spaces or letter case Kafka does not write, another way of writing it (`written`), a short name that no rule gives, a rule that gives the certificate another name, no listener that asks for a certificate. */
export type NeverWhy = 'spaces' | 'case' | 'written' | 'short' | 'rule' | 'refused' | 'no_certificate';

/** What to know of a listener whose names are not all computed: in English words, and as a code. */
export interface ListenerWhy {
  why?: string;
  why_code?: 'unread' | 'protocol' | 'class' | 'rules' | 'rule' | 'anonymous' | 'stale' | 'unproven' | 'no_cert' | 'disagree';
  /** The broker that is not read, or the rule that is not computed. */
  why_n?: number;
}

/** A listener of the brokers, one column of the names. */
export interface SecurityListener extends ListenerWhy {
  name: string;
  auth: 'certificate' | 'sasl' | 'none';
  /** The listener between the brokers. */
  inter: boolean;
  state: 'ok' | 'unknown';
  /** `ssl.principal.mapping.rules`, for a listener of certificates. */
  rules?: string;
  /** The brokers do not all give it the same settings. */
  differs: boolean;
}

export interface SCRAMUser extends Partial<AccountReview> {
  name: string;
  /** Empty (never null) for an account of a certificate. */
  mechanisms: { mechanism: string; iterations: number }[];
  /** The CN and the OU of a name written as a certificate's. */
  cn?: string;
  ou?: string;
  /** No listener gives the name: the ACLs that name it serve nothing. */
  never?: boolean;
  never_why?: NeverWhy;
  /** Why the origin is not known. */
  why?: 'anonymous' | 'scram_unread' | 'sasl_any' | 'no_listener' | 'not_proven' | 'settings_unread';
  /** What each listener of certificates makes of the name; `rule` 0 is the name whole. */
  names?: { listener: string; gives: ListenerGives; rule: number; name?: string }[];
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

/** A copy of the rights of an account: what the form asks (`copy` of an acl.create). `without` are ACLs of the source, as the plan gave them. */
export interface ACLCopy {
  from: string;
  to: string;
  without?: ACL[];
}

/** What a copy does with one ACL of the source: it is written, the other account has it, or it was taken out of the copy. */
export type ACLCopyState = 'create' | 'held' | 'removed';

/** The ACLs of the source, in the name of the source, in the order the drawing gives them. */
export interface ACLCopyEntry {
  acl: ACL;
  state: ACLCopyState;
}

/** What a copy shows in `after.copy`: `held` ACLs of the other account before, the entries, and the rights that taking out a denial gives it beyond the source. */
export interface ACLCopyView {
  from: string;
  to: string;
  held: number;
  /** The first ACLs of the source, those that the copy writes before those that the other account holds; `entries_more` counts those left out. */
  entries: ACLCopyEntry[];
  entries_more?: number;
  /** All the ACLs of the source, by what the copy makes of them. */
  counts: { create: number; held: number; removed: number };
  /** The first rows; `more_total` counts them all. */
  more?: RightsRow[];
  more_total?: number;
  /** Accounts that other ACLs name may gain too: too many to be compared. */
  more_unnamed?: boolean;
  /** The source is a super user: a denial binds nothing to it, so none is said to forbid it something. */
  source_super?: boolean;
}

/** What a plan on ACLs shows (`after`). */
export interface ACLView {
  bindings: ACL[];
  skipped?: ACL[];
  /** Absent from a copy blocked by what it would write: nothing of it is computed. */
  rights?: RightsPreview;
  /** A copy of the rights of an account only. */
  copy?: ACLCopyView;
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
  /** What the super users owe to a declaration (the brokers do not say them); absent when nothing is. */
  declared?: SecuritySettings['declared'];
  declared_unread?: boolean;
  /** Whether Kafka hides no topic from Koncierge, null when its account is not known. */
  all_topics?: boolean | null;
  /** When the topics counted were read (ms); absent when they are not. */
  topology_at?: number;
}

/** A column of the drawing by team: the accounts of a team, or the topics of one. `none`: without a team; `everyone`: what `User:*` is given. */
export interface TeamFrom {
  kind: 'team' | 'none' | 'everyone';
  name: string;
  accounts: number;
}

export interface TeamTo {
  kind: 'team' | 'none';
  name: string;
  topics: number;
}

/** What the accounts of one side may do on the topics of the other: `from` and `to` are positions in the two lists. */
export interface TeamLink {
  from: number;
  to: number;
  right: 'write' | 'read';
  topics: number;
  accounts: number;
  /** Three accounts at most: `accounts` tells how many there are. */
  who: { principal: string; pattern: 'literal' | 'prefixed'; name: string; topics: number }[];
}

/** A rule that would give a team to accounts that have none: the names that start with `prefix` (`orders-`), and the one team whose topics start like them. */
export interface TeamHint {
  prefix: string;
  accounts: number;
  team: string;
}

/** Who may touch the topics of which team. Nothing but the state is served when the ACLs cannot be read. */
export interface SecurityTeams extends SecurityRead {
  topology?: boolean;
  /** The accounts that an ACL names and those of them that have a team, before the filters: `teamed` 0 says that no account has one. */
  named?: number;
  teamed?: number;
  /** Only when `teamed` is 0. */
  hint?: TeamHint;
  all_topics?: boolean | null;
  topology_at?: number;
  from?: TeamFrom[];
  to?: TeamTo[];
  links?: TeamLink[];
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
  /** The accounts of the origin listed that no listener gives the name of, and the ACLs that name them; `never_elsewhere`: those of the other origins. */
  never: number;
  never_acls: number;
  never_elsewhere: number;
  /** False when the names of this origin could not be judged: a `never` of 0 then says nothing. */
  never_known?: boolean;
}

export interface AccountFamily extends RowKey {
  readers: number;
  writers: number;
}

export type SecurityUsers = SecurityPage<SCRAMUser> & {
  wildcard_acls?: number;
  summary?: UsersSummary;
  /** Every account of the cluster by origin, whatever the one listed (always served; optional here for the callers that build a page by hand). */
  origins?: Record<AccountOrigin, number>;
  listeners?: SecurityListener[];
  families?: AccountFamily[];
  families_more?: number;
  /** The reading of the ACLs that `acl_count`, `review` and `families` rest on. */
  acls?: SecurityRead;
  topology_at?: number;
  /** What the super users owe to a declaration (the brokers do not say them); absent when nothing is. */
  declared?: SecuritySettings['declared'];
  declared_unread?: boolean;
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

/** What is tried: a certificate (PEM) or a name, one of them. Built by `outgoing` (lib/certificate.ts), never from the raw text. */
export type CertificateIn = { certificate: string; name?: never } | { name: string; certificate?: never };

export type CertificateState = 'valid' | 'expired' | 'not_yet' | 'not_client';

export interface TriedCertificate {
  cn: string;
  /** As Kafka writes it, in the order of the certificate. */
  subject: string;
  /** The subject without its CN. */
  rest: string;
  issuer_cn: string;
  issuer: string;
  not_before: string;
  not_after: string;
  state: CertificateState;
  /** A broker takes it only if its own store holds it, and then looks neither at its dates nor at its usage. */
  self_signed: boolean;
  /** Also an authority (CA:TRUE). */
  authority: boolean;
  /** The other certificates of the text. */
  others: number;
}

/** What a name may do among the topics that Koncierge sees. */
export interface CertificateAccess {
  /** False when the time ran out: only `acl_count` is then told. */
  computed: boolean;
  acl_count: number;
  super_user?: boolean;
  /** Topics permitted from a machine that no ACL names. */
  reads: number;
  /** Among `reads`, those that are refused from the machines of `read_except`. */
  reads_except: number;
  read_except: string[];
  /** Topics permitted from the machines of `read_hosts` only. */
  reads_hosts: number;
  read_hosts: string[];
  writes: number;
  writes_hosts: number;
  write_hosts: string[];
  writes_except: number;
  write_except: string[];
  /** Among `reads` and `writes`, those that only `User:*` or the default of the brokers permit. */
  reads_everyone: number;
  writes_everyone: number;
  /** Topics that no ACL covers when the brokers do not say what the default is. */
  unknown: number;
}

export interface CertificateListener extends ListenerWhy {
  /** When the brokers do not all answer alike, whether they disagree or are each stopped by a rule of their own: what each makes of it, those that
   * give the same answer together. */
  by_broker?: ({ brokers: number[]; state: 'named' | 'refused' | 'unknown'; principal?: string } & ListenerWhy)[];
  name: string;
  auth: 'certificate';
  inter: boolean;
  differs: boolean;
  /** `not_given`: a short name was asked about, and this listener gives it to no certificate. */
  state: 'named' | 'refused' | 'not_given' | 'unknown';
  /** The position, from 1, of the rule that took the name. */
  rule?: number;
  rule_text?: string;
  /** The name given, without `User:`, when named. */
  principal?: string;
  /** Absent when the certificate cannot connect, the ACLs or the topics are not read, or the listener does not name it. */
  access?: CertificateAccess;
}

/** What each listener that asks for a certificate makes of it, and what the name may do. */
export interface CertificateTry {
  /** The time of the server, in ms. */
  at: number;
  /** Absent when a name was given. */
  certificate?: TriedCertificate;
  name: string;
  /** False when the listeners are not all read: a missing one proves nothing. */
  listeners_read: boolean;
  listeners: CertificateListener[];
  topics: number;
  topics_read: boolean;
  topology_at?: number;
  all_topics: boolean | null;
  acls: SecurityRead;
  settings: SecuritySettings;
}

export const securityApi = {
  /** Declares the super.users and the default that the brokers hide; nothing is written to Kafka. Answers the settings as shown. */
  declareSecurity: (c: string, body: SecurityDeclaration) => put<SecuritySettings>(`/clusters/${enc(c)}/security/declared`, body),
  /** The security of a cluster, part by part: as it is now, never at a date. `host`: a machine to count with the first ones. */
  security: (c: string, q: { host?: string }, s?: AbortSignal) => get<SecurityOverview>(`/clusters/${enc(c)}/security`, { ...q }, s),
  securityACLs: (c: string, q: ACLQuery, s?: AbortSignal) => get<SecurityPage<ACL>>(`/clusters/${enc(c)}/security/acls`, { ...q }, s),
  /** The same ACLs as `securityACLs`, gathered for the flow: same filters, same reading of the cluster. */
  securityFlow: (c: string, q: SecurityFlowQuery, s?: AbortSignal) => get<SecurityFlow>(`/clusters/${enc(c)}/security/flow`, { ...q }, s),
  /** Who may write and read what; `row=<pattern>:<name>` gives one row without cap. */
  securityRights: (c: string, q: Omit<ACLQuery, 'limit' | 'offset'> & { row?: string }, s?: AbortSignal) => get<SecurityRights>(`/clusters/${enc(c)}/security/rights`, { ...q }, s),
  /** What the accounts of each team may do on the topics of each team: same filters as `securityRights`. */
  securityTeams: (c: string, q: Omit<ACLQuery, 'limit' | 'offset'>, s?: AbortSignal) => get<SecurityTeams>(`/clusters/${enc(c)}/security/teams`, { ...q }, s),
  /** Who may do what on a resource (`topic:orders`), or what a principal (`User:alice`) may do. */
  securityAccess: (c: string, q: { resource?: string; principal?: string; account?: string; touches?: 0 }, s?: AbortSignal) => get<SecurityAccess>(`/clusters/${enc(c)}/security/access`, { ...q }, s),
  /** Tries a certificate or a name on the listeners: a test, nothing is kept, a private key is refused (400 `private_key`). */
  securityCertificate: (c: string, body: CertificateIn) => send<CertificateTry>('POST', `/clusters/${enc(c)}/security/certificate`, body),
  securityUsers: (c: string, q: { q?: string; origin?: AccountOrigin; mechanism?: string; team?: string; no_acl?: boolean; account?: string; quotas?: 0; limit: number; offset: number }, s?: AbortSignal) => get<SecurityUsers>(`/clusters/${enc(c)}/security/users`, { ...q }, s),
  securityQuotas: (c: string, q: { type?: string; q?: string; team?: string; limit: number; offset: number }, s?: AbortSignal) => get<QuotaPage>(`/clusters/${enc(c)}/security/quotas`, { ...q }, s),
};
