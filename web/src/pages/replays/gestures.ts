// What can be done to a replay, and what a click may send. Pure: the page says what the account and the date allow.

export type Command = 'pause' | 'resume' | 'cancel';

export interface Allowed {
  /** An operator on a cluster open to actions. */
  act: boolean;
  /** The cancellation only stops: it also goes through on a cluster closed to actions. */
  cancel: boolean;
}

/** The buttons of a replay: a pause or a resumption, and the cancellation of one that is not over. */
export function offered(state: string, { act, cancel }: Allowed): Command[] {
  const out: Command[] = [];
  if (act && state === 'running') out.push('pause');
  if (act && state === 'paused') out.push('resume');
  if (cancel && (state === 'running' || state === 'paused')) out.push('cancel');
  return out;
}

/** One replay at a time on a cluster: the state of the one that holds the opening of another, paused ones included. */
export const heldBy = (jobs: readonly { state: string }[]): 'running' | 'paused' | null =>
  jobs.some((j) => j.state === 'running') ? 'running' : jobs.some((j) => j.state === 'paused') ? 'paused' : null;

/** A past date shuts every gesture. A cluster closed to actions answers `readonly` before `past`: on a past date it is a past date all the same. */
export const pastShut = (at: number | undefined, hard: string | null): boolean => at !== undefined && (hard === 'past' || hard === 'readonly');

/** The replay a gesture aims at: numbers are only unique on their cluster. */
export const aim = (cluster: string, id: number): string => `${cluster}/${id}`;

/** A command leaves only for the replay drawn when it was asked, offered then, with nothing already on its way. */
export function maySend(what: Command, aimed: string, drawn: { key: string; state: string } | null, allowed: Allowed & { past: boolean; busy: boolean }): boolean {
  return !!drawn && drawn.key === aimed && !allowed.past && !allowed.busy && offered(drawn.state, allowed).includes(what);
}

/** The replays read, only for the cluster they were read on: another cluster has nothing of them. */
export const ofCluster = <T>(read: { cluster: string; jobs: T } | null, cluster: string): T | null => (read?.cluster === cluster ? read.jobs : null);
