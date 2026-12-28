// The lines of the table of the Members tab: machines, then their members, the parts of each machine and the small bars of each member.
// Pure: no Svelte, no DOM. A figure that is not measured stays null.
import type { GroupModel, Machine, Member } from '../../../lib/groupModel.ts';

/** A part of a whole, in percent; `little`: more than nothing and under 1 %. */
export interface Part { percent: number | null; little: boolean }
/** A small bar: its value, the fraction of the bar it fills, and where the mark of the fair share is (null: no mark). */
export interface Bar { value: number | null; fraction: number; fair: number | null }
export interface HostLine { kind: 'host'; key: string; machine: Machine; racks: number; produced: Part; read: Part; lag: Part }
export interface MemberLine { kind: 'member'; key: string; member: Member; partitions: Bar; produced: Bar; read: Bar; lag: Bar }
export type Line = HostLine | MemberLine;
export interface MemberTable {
  lines: Line[];
  /** The consumer group is late: the machines say their part of the lag. */
  late: boolean;
  /** The top of the one scale of the curves of unread messages. */
  peak: number;
}

/** Under this many unread messages a bar or a curve does not fill up: two messages are not a lag. */
const FLOOR = 1000;

const partOf = (v: number | null, whole: number | null): Part => {
  const percent = v === null || !whole ? null : (100 * v) / whole;
  return { percent, little: percent !== null && percent > 0 && percent < 1 };
};
const bar = (value: number | null, most: number, fair: number | null): Bar => ({ value, fraction: value === null ? 0 : value / most, fair: fair === null ? null : fair / most });
const top = (l: (number | null)[], floor: number) => l.reduce<number>((a, v) => Math.max(a, v ?? 0), floor);

/** `whole`: the consumer group the fair share is that of, when `model` is the part a filter keeps. */
export function table(model: GroupModel, whole: GroupModel = model): MemberTable {
  const { members, total } = model;
  const n = whole.members.length || 1;
  const late = total.late > 0;
  const most = {
    partitions: top(members.map((m) => m.partitions), 1),
    rate: top(members.flatMap((m) => [m.produced, m.read]), 0.001),
    lag: top(members.map((m) => m.lag), FLOOR),
  };
  const fair = {
    partitions: whole.rows.length / n,
    produced: whole.total.produced === null ? null : whole.total.produced / n,
    lag: late && whole.total.lag !== null ? whole.total.lag / n : null,
  };
  const lines = model.machines.flatMap((machine): Line[] => [
    {
      kind: 'host',
      key: `host:${machine.host}`,
      machine,
      racks: new Set(machine.members.map((m) => m.rack)).size,
      produced: partOf(machine.produced, total.produced),
      read: partOf(machine.read, total.read),
      lag: partOf(machine.lag, total.lag),
    },
    ...machine.members.map((m): MemberLine => ({
      kind: 'member',
      key: m.id,
      member: m,
      partitions: bar(m.partitions, most.partitions, fair.partitions),
      produced: bar(m.produced, most.rate, fair.produced),
      read: bar(m.read, most.rate, null),
      lag: bar(m.lag, most.lag, fair.lag),
    })),
  ]);
  return { lines, late, peak: members.reduce((a, m) => top(m.lagCells, a), FLOOR) };
}
