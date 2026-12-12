// What the page of the rights of Koncierge says of a right and of a function, in one place for the page and its cards.
import type { Picto } from './pictos';
import type { RightNeed } from './api';

/** A right as the ACLs write it: Operation · resource. The star says "all" for the topics and the groups; the cluster is one, it has none. */
export function needLabel(n: Pick<RightNeed, 'operation' | 'resource' | 'name'>): string {
  const name = n.name && n.name !== '*' ? ` ${n.name}` : n.resource === 'Cluster' ? '' : ' *';
  return `${n.operation} · ${n.resource}${name}`;
}

/** The pictogram of each function of Koncierge (drawings of the project, see pictos.ts). */
export const functionPicto: Record<string, Picto> = {
  connection: 'plug',
  metadata: 'cluster',
  'topic-configs': 'note',
  'broker-configs': 'broker',
  'log-dirs': 'disk',
  'reassignments-read': 'reassign',
  quorum: 'controller',
  groups: 'people',
  'group-offsets': 'queue',
  'offsets-stream': 'streams',
  'metadata-log': 'events',
  producers: 'net-out',
  'scram-read': 'lock',
  'acl-read': 'shield',
  'quotas-read': 'gauge',
  'messages-read': 'messages',
  'messages-produce': 'disk-write',
  replay: 'replay',
  'offsets-write': 'people',
  'offsets-delete': 'caution',
  'group-delete': 'caution',
  'group-member-remove': 'people',
  placement: 'reassign',
  leaders: 'crown',
  'topic-create': 'cylinder',
  'topic-config': 'note',
  'topic-partitions': 'copies',
  'topic-delete': 'caution',
  'topic-purge': 'critical',
  'scram-write': 'lock',
  'acl-write': 'shield',
  'quotas-write': 'gauge',
  connect: 'flow',
  registry: 'schema',
  'schema-history': 'schema',
};
