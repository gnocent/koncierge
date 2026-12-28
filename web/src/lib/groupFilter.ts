// The filter of the six tabs of a consumer group (`q=` in the address): which partitions it keeps. Pure: no Svelte, no DOM.
import { partitionKey } from './groupChoice.ts';
import type { GroupMember } from './api/groups.ts';
import type { GroupModel, Topic } from './groupModel.ts';

/** The name of a member as the filter reads it: its client.id and the last four characters of its id. */
export const memberName = (client: string | null, id: string): string => `${client} · ${id.slice(-4)}`;

/** Is there something to look for? One topic, a few partitions and a few members are all in sight; a filter that is on always shows. */
export const searchable = (model: Pick<GroupModel, 'crowd' | 'rows' | 'members' | 'topics'>, query: string): boolean =>
  !!query.trim() || !!model.crowd || model.topics.length > 1 || model.rows.length >= 20 || model.members.length > 10;

/**
 * The keys of the partitions kept, or null without a filter; the rules of the server (internal/clusters/group_filter.go), in their
 * order. The exact name of a topic keeps this topic alone; the exact name of a family, its topics; « p5 » or « 5 », this partition in
 * every topic; else what the topic, the host, the name of the member (its client.id and the last four letters of its id) or its
 * instance id hold, whatever the case. Before the number: the exact name of a host, then of a member, keeps what it holds.
 * `readers`: the members of a share group, whose rows name none; a partition is kept when one of those assigned it is, or, with none,
 * as held by nobody.
 */
export function matching(
  model: Pick<GroupModel, 'rows' | 'members'> & { topics?: Pick<Topic, 'name' | 'family'>[] },
  query: string,
  readers?: Pick<GroupMember, 'id' | 'client_id' | 'client_host' | 'assigned'>[],
): Set<string> | null {
  const q = query.trim();
  if (!q) return null;
  const rows = readers ? held(model.rows, readers) : model.rows;
  const exact = rows.some((r) => r.topic === q);
  const family = new Map((model.topics ?? []).map((t) => [t.name, t.family]));
  const ofFamily = !exact && rows.some((r) => family.get(r.topic) === q);
  const number = /^p?(\d+)$/i.exec(q)?.[1];
  const low = q.toLowerCase();
  const instances = new Map(model.members.map((m) => [m.id, m.instance]));
  const nameOf = (r: (typeof rows)[number]) => (r.member === null ? null : memberName(r.client, r.member));
  const ofHost = !exact && !ofFamily && rows.some((r) => r.host === q);
  const ofMember = !exact && !ofFamily && !ofHost && rows.some((r) => nameOf(r) === q);
  const keep = rows.filter((r) =>
    exact ? r.topic === q
      : ofFamily ? family.get(r.topic) === q
      : ofHost ? r.host === q
      : ofMember ? nameOf(r) === q
      : number !== undefined ? r.partition === Number(number)
      : [r.topic, r.host, nameOf(r), r.member === null ? null : instances.get(r.member)].some((v) => v?.toLowerCase().includes(low)),
  );
  return new Set(keep.map((r) => partitionKey(r.topic, r.partition)));
}

/** One row for each reader of a partition, that of the partition itself when nobody is assigned it. */
function held(rows: GroupModel['rows'], readers: NonNullable<Parameters<typeof matching>[2]>): GroupModel['rows'] {
  const of = new Map<string, typeof readers>();
  for (const m of readers)
    for (const [topic, partitions] of Object.entries(m.assigned ?? {}))
      for (const p of partitions) {
        const key = partitionKey(topic, p);
        of.set(key, [...(of.get(key) ?? []), m]);
      }
  return rows.flatMap((r) => of.get(partitionKey(r.topic, r.partition))?.map((m) => ({ ...r, member: m.id, client: m.client_id, host: m.client_host })) ?? [r]);
}
