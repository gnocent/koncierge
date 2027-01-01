// What the screens of the security share: the operations that a type of resource
// takes, the limits that an entity takes, and how a limit is said.
import type { ACL, Quota, ResourceType, SCRAMUser } from './api';
import { bytes, bytesFit, locale, num, rate } from './format';
import { t, tk } from './i18n';

/** The operations an ACL on a resource of that type can name, All aside (as the server checks them). */
export const OPERATIONS: Record<ResourceType, string[]> = {
  topic: ['Read', 'Write', 'Create', 'Delete', 'Alter', 'Describe', 'DescribeConfigs', 'AlterConfigs'],
  group: ['Read', 'Delete', 'Describe'],
  cluster: ['Create', 'ClusterAction', 'DescribeConfigs', 'AlterConfigs', 'IdempotentWrite', 'Alter', 'Describe'],
  transactional_id: ['Describe', 'Write'],
  delegation_token: ['Describe'],
  user: ['CreateTokens', 'DescribeTokens'],
};

/** The types of resource, in the order the screens give them. */
export const TYPES = Object.keys(OPERATIONS) as ResourceType[];

/** The one name of the resource cluster in Kafka. */
export const CLUSTER_NAME = 'kafka-cluster';

/** What an entity of a quota takes: addresses their connections, the others their bytes, requests and changes. */
export type QuotaKind = 'user' | 'client-id' | 'ip' | 'user+client-id';
export const quotaKeys = (kind: QuotaKind): string[] =>
  kind === 'ip' ? ['connection_creation_rate'] : ['producer_byte_rate', 'consumer_byte_rate', 'request_percentage', 'controller_mutation_rate'];

/** A limit with its unit: byte rates in bytes per second, the others as they are. */
export function limitText(key: string, v: number): string {
  if (key.endsWith('_byte_rate')) return `${bytes(v)}/s`;
  if (key === 'request_percentage') return `${num(v)} %`;
  if (key.endsWith('_rate')) return `${rate(v)}/s`;
  return num(v);
}

/**
 * The way to write the limits of one key down a column of quotas: byte rates in the unit the largest of them asks for, the other
 * rates in thousands once one of them reaches 1 000, so that the figures of a column can be compared. A key that is not a rate is
 * written as `limitText` does.
 */
export function limitFit(key: string, values: number[]): (v: number) => string {
  if (key.endsWith('_byte_rate')) {
    const fit = bytesFit(values, '/s');
    // « 1 Mio/s », not « 1,0 Mio/s »: only the decimal separator of the language, the other one groups thousands.
    const empty = new RegExp(`\\${(1.5).toLocaleString(locale())[1]}0+(?=\\s)`);
    return (v) => fit(v).replace(empty, '');
  }
  if (key.endsWith('_rate') && Math.max(0, ...values) >= 1000) {
    return (v) => `${rate(v / 1000)} k/s`;
  }
  return (v) => limitText(key, v);
}

export const entityWords = (e: Quota['entity']) => e.map((x) => `${x.type} ${x.name === '' ? t('security.quotas.default') : x.name}`).join(' + ');

/** A principal as typed: a bare name is a user. */
export const principalOf = (s: string) => {
  const v = s.trim();
  return v && !v.includes(':') ? `User:${v}` : v;
};

/** An ACL in one line: what it does, where, for whom, from which host. */
export const aclText = (a: ACL) => `${a.permission} ${a.operation} ${a.pattern === 'prefixed' ? `${a.name}*` : a.name} · ${a.principal} · ${a.host}`;

/** The ACLs a selection holds are told apart by all they say. */
export const aclKey = (a: { resource_type: string; pattern: string; name: string; principal: string; host: string; operation: string; permission: string }) =>
  [a.resource_type, a.pattern, a.name, a.principal, a.host, a.operation, a.permission].join('\u0000');

/** An ACL as an action takes it: what Kafka knows of it, without the team of its account, which the lists add and an action refuses. */
export const bareACL = ({ resource_type, pattern, name, principal, host, operation, permission }: ACL): ACL => ({ resource_type, pattern, name, principal, host, operation, permission });

/**
 * The quotas that apply to an account, one phrase for each limit (« user svc · 50 MB/s written »; « cluster default » when the limit comes
 * from a default entry), « no quota » when none applies, « quotas unreadable » when the server did not say.
 */
export function appliedQuotaWords(u: Pick<SCRAMUser, 'quotas'>): string[] {
  if (!u.quotas) return [t('security.users.quotasUnreadable')];
  const keys = Object.keys(u.quotas).sort();
  if (!keys.length) return [t('security.users.noQuota')];
  return keys.map((k) => {
    const q = u.quotas![k];
    const what = `${limitText(k, q.value)} ${tk(`security.users.quotaKey.${k}`, {}, k)}`;
    return `${q.default ? t('security.users.quotaDefault') : entityWords(q.entity as Quota['entity'])} · ${what}`;
  });
}

/** Whom a quota applies to, in words: what the server computed (`applies`), read, never computed again. */
export function quotaScopeWords(q: Quota): string {
  const a = q.applies;
  if (!a) return t('security.quotas.scope.unknown');
  if (a.level === 'ip') return t('security.quotas.scope.ip');
  if (a.nobody) return t('security.quotas.scope.nobody');
  const except = a.except.length
    ? t('security.quotas.scope.except', { list: a.except.map(entityWords).join(', ') }) + (a.except_more > 0 ? t('security.quotas.scope.more', { n: String(a.except_more) }) : '')
    : '';
  if (a.level === 'user_client') return t('security.quotas.scope.line') + except;
  if (a.level === 'user') return t('security.quotas.scope.allClients') + except;
  if (a.level === 'client') return t('security.quotas.scope.noOwn') + except;
  if (a.level === 'user_default') return t('security.quotas.scope.defaultUsers') + except;
  if (a.level === 'client_default') return t('security.quotas.scope.defaultClients') + except;
  return t('security.quotas.scope.other', { entity: entityWords(q.entity) }) + except;
}
