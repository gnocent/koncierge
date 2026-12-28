// "Just before" for a problem or an alert (v33, lot D4a): which object it speaks of, and the three counts of what stood close in time. Time and
// distance only; nothing here says that one thing caused another.
import type { ChronicleBefore, ChronicleKind } from './api';

const GROUP = ['retention_risk', 'stopped_with_lag', 'growing_lag', 'group_late', 'group_rebalancing', 'group_member_lagging', 'group_stuck', 'group_emptied', 'group_no_position', 'group_coordinator_lost', 'members_unbalanced'];
const TOPIC = ['no_reader', 'producer_silent', 'future_timestamp'];
const BROKER = ['broker_fenced', 'broker_mute', 'broker_lost'];

/** The object of a problem: its own when it bears on one object, otherwise the cluster. */
export function beforeObject(issueKind: string, subject: string | undefined, items: { name: string }[] | undefined, total: number): { kind: ChronicleKind; name: string } {
  const kind: ChronicleKind | null = GROUP.includes(issueKind) ? 'group' : TOPIC.includes(issueKind) ? 'topic' : BROKER.includes(issueKind) ? 'broker' : null;
  // A broker problem names its broker (its subject): the elements are topics.
  const name = kind === 'broker' ? subject : total <= 1 ? (items?.[0]?.name ?? subject) : undefined;
  return kind && name ? { kind, name } : { kind: 'cluster', name: '' };
}

/** What stood on the object, next to it, and elsewhere in the window. A change read after the date counts with its side. The ACL that cover the object are counted apart. */
export function beforeCounts(b: ChronicleBefore, kind: string, name: string): { self: number; near: number; elsewhere: number; acl: number } {
  const late = b.late ?? [];
  const mine = (i: { object: { kind: string; name: string } }) => i.object.kind === kind && i.object.name === name;
  const own = [...b.self, ...late.filter(mine)];
  return {
    self: own.filter((i) => !i.covers).length,
    acl: own.filter((i) => !!i.covers).length,
    near: b.near.length + late.filter((i) => !mine(i)).length,
    elsewhere: Object.values(b.elsewhere ?? {}).reduce((s, n) => s + n, 0),
  };
}
