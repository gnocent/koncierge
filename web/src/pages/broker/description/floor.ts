// What the tab Description of a broker says of a figure that is only a floor, or that was not read. Pure: the words are given.
import type { FlowDisk } from '../../../lib/api/brokerFlow';
import type { ClusterMap } from '../../../lib/api/home';
import type { Words } from './top';

/** The delay of a consumer group: « ≥ » when its bound is open. */
export function ageSaid(behind: { age?: number; lo?: number; open?: boolean } | undefined, duration: (ms: number) => string): string {
  const age = behind?.age ?? behind?.lo;
  return age === undefined ? '—' : `${behind?.open ? '≥ ' : ''}${duration(age)}`;
}

/** A rate that may leave something out. A floor of nothing says nothing. */
export function rateFigure(v: number | undefined, partial: boolean | undefined, said: (v: number) => string, nothing: string): string {
  if (v === undefined) return '—';
  if (!v) return partial ? '—' : nothing;
  return `${partial ? '≥ ' : ''}${said(v)}`;
}

/** The way to its consumer groups: « none » only when they were all read. */
export function groupsWay(total: number | undefined, partial: boolean | undefined, { t, tn, num }: Pick<Words, 't' | 'tn' | 'num'>): string {
  if (total === undefined) return t('broker.toTopology');
  if (partial) return total ? t('bdesc.detail.groupsAtLeast', { n: num(total) }) : t('bdesc.detail.groupsUnread');
  return total ? tn('mhealth.side.groups', total) : t('mhealth.side.noGroup');
}

/** The free space of the disks, the directories of one disk counted once; undefined when one is not read. */
export function freeOf(disks: FlowDisk[]): number | undefined {
  const counted: (FlowDisk & { total: number; used: number })[] = [];
  for (const d of disks) {
    if (d.total === undefined || d.used === undefined) return undefined;
    // The same rule as the server: one total, and as much free to a thousandth of it.
    const seen = d.same_disk && counted.some((c) => c.same_disk && c.total === d.total && Math.abs(c.used - d.used!) <= c.total / 1000);
    if (!seen) counted.push(d as FlowDisk & { total: number; used: number });
  }
  return counted.length ? counted.reduce((a, d) => a + d.total - d.used, 0) : undefined;
}

/** Whether a broker of the map says that it votes: without it, the quorum was not read. */
export const quorumRead = (map: ClusterMap | null | undefined): boolean =>
  !!map?.racks.some((r) => r.machines.some((m) => m.brokers.some((x) => x.voter || x.quorum_leader)));

/** A directory that is offline says why nothing of it is known. */
export const offlineRows = (disk: { offline?: boolean }, { t }: Pick<Words, 't'>) =>
  disk.offline ? [{ label: t('disks.offline'), value: t('disks.offlineBody'), tone: 'bad' as const, whole: true }] : [];
