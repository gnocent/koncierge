// The totals of a machine of a reassignment. A copy partly read gives none: a sum of what was read is not what is copied. Pure.
import type { GiverMachine, Receiver } from './model';

const whole = (list: Receiver[], of: (r: Receiver) => number) => (list.some((r) => r.blind) ? null : list.reduce((n, r) => n + of(r), 0));
export const copiedOf = (list: Receiver[]) => whole(list, (r) => r.copied_bytes);
export const leftOf = (list: Receiver[]) => whole(list, (r) => r.left);

/** What a giving machine still has to send, or gave once the job is over. It is summed from the listed partitions: a cut list gives none. */
export const giverLeft = (g: GiverMachine, over: boolean, cut: boolean) => (cut || g.parts.some((p) => p.copied === null) ? null : over ? g.copied : g.total - g.copied);
