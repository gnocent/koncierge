// What the open request lets this caller do, and why not. Pure: no Svelte, no DOM, no clock. It only closes gestures: the server checks
// everything again when one is run.
import type { ActionPlan, ApprovalCheck, ApprovalDetail } from '../../lib/api/actions';

export interface Read {
  /** The request that the address names: nothing is decided of another one. */
  wanted?: number;
  cluster: string;
  detail: ApprovalDetail | null;
  me?: string;
  now: number;
  /** The source no longer answers. */
  mute: boolean;
  /** The detail is being read, or its last reading failed: what is shown may date. */
  reading: boolean;
  unreadable: boolean;
  /** How the second reading of the list found the request. */
  check?: ApprovalCheck;
}

export type Shut = 'reading' | 'unreadable' | 'expired' | 'blocked' | 'nopreview' | 'mute';
export type Gesture = 'approve' | 'refuse' | 'withdraw';

export interface Gate {
  view: 'none' | 'decide' | 'withdraw';
  approve: Shut | null;
  refuse: Shut | null;
  destructive: boolean;
  /** The name to type again. */
  name: string;
  /** The preview of now, the one that is approved. */
  plan: ActionPlan | null;
  /** The preview of now against the one of the request: it changed, or nothing tells that it did not. */
  diff: 'changed' | 'maybe' | null;
}

const NONE: Gate = { view: 'none', approve: 'reading', refuse: 'reading', destructive: false, name: '', plan: null, diff: null };

// The fingerprint does not move for what follows the log (a replay of the whole log): the content of the two previews is compared too.
const content = (p: ActionPlan) => JSON.stringify([p.before, p.after, p.changes, p.changes_total]);

export function gate({ wanted, cluster, detail: d, me, now, mute, reading, unreadable, check }: Read): Gate {
  if (!d || d.id !== wanted || d.cluster !== cluster || d.state !== 'pending') return NONE;
  // Every caller is an operator, but not every one who cannot decide a request is its author: only the author withdraws.
  if (!d.can_decide) return me && d.author === me ? { ...NONE, view: 'withdraw' } : NONE;
  const plan = d.preview_now?.fingerprint ? (d.preview_now as ActionPlan) : null;
  const asked = d.preview as ActionPlan | undefined;
  // A gesture to produce is compared by the server (plan_moved): the two previews of it are not served alike.
  const changed = check === 'moved' || (!!asked?.fingerprint && !!plan && (d.plan_moved ?? (asked.fingerprint !== plan.fingerprint || content(asked) !== content(plan))));
  const stale: Shut | null = reading ? 'reading' : unreadable ? 'unreadable' : d.expires <= now ? 'expired' : null;
  const held: Shut | null = check === 'blocked' || d.preview_now?.blockers?.length ? 'blocked' : !plan ? 'nopreview' : !d.can_approve ? 'blocked' : mute ? 'mute' : null;
  return {
    view: 'decide',
    approve: stale ?? held,
    refuse: stale,
    destructive: !!(plan?.destructive ?? d.destructive),
    name: plan?.confirm ?? d.confirm ?? '',
    plan,
    diff: changed ? 'changed' : plan && !asked?.fingerprint ? 'maybe' : null,
  };
}

/** What the answer of an approval says of the action: it ran, it failed, or Kafka did not answer (the result begins with `unknown:`). */
export function approvedOutcome(a: { state?: string; result?: string } | undefined): 'executed' | 'failed' | 'unknown' {
  if (a?.state === 'failed') return a.result?.startsWith('unknown:') ? 'unknown' : 'failed';
  return 'executed';
}

/** The result of a request that ends without a certain answer, without its prefix (`unknown:`, `interrupted:`). */
export const unprefixed = (result: string): string => result.replace(/^(unknown|interrupted):\s*/, '');

/** Which gestures are closed, with what is typed and what is under way. */
export function shut(g: Gate, { typed, why, busy }: { typed: string; why: string; busy: Gesture | null }): Record<Gesture, boolean> {
  const named = !g.destructive || (!!g.name && typed === g.name);
  return {
    approve: g.view !== 'decide' || !!g.approve || !g.plan || !named || busy !== null,
    refuse: g.view !== 'decide' || !!g.refuse || !why.trim() || busy !== null,
    withdraw: g.view !== 'withdraw' || busy !== null,
  };
}

/** Where a button « … » of the head of the screen puts the focus: a field or a section, never a button that writes. */
export const focusOf = (what: Gesture, g: Gate): string =>
  what === 'refuse' ? 'approval-refuse-reason' : what === 'withdraw' ? 'approval-withdraw-zone' : g.destructive && g.approve !== 'blocked' && g.approve !== 'nopreview' ? 'approval-typed' : 'approval-decide';

export interface Io {
  approve: (id: number, fingerprint: string, confirm?: string) => Promise<unknown>;
  refuse: (id: number, reason: string) => Promise<unknown>;
  withdraw: (id: number) => Promise<unknown>;
  done: (what: Gesture, id: number) => unknown;
  /** The request that the address names when the answer comes. */
  wanted: () => number | undefined;
  code: (e: unknown) => string;
  /** Shows the error, or clears it (`null`); `stale`: the preview that was approved is no longer the one of the cluster. */
  say: (e: unknown, stale: boolean) => void;
  reread: (id: number) => unknown;
}

/** Runs one gesture, if it is open: the one place where the decision writes. */
export async function send(what: Gesture, g: Gate, { id, typed, why }: { id: number; typed: string; why: string }, io: Io): Promise<void> {
  if (shut(g, { typed, why, busy: null })[what]) return;
  try {
    // What is approved is the preview that was shown, by its fingerprint.
    if (what === 'approve') await io.approve(id, g.plan!.fingerprint, g.destructive ? typed : undefined);
    else if (what === 'refuse') await io.refuse(id, why.trim());
    else await io.withdraw(id);
    await io.done(what, id);
  } catch (e) {
    // The request open is no longer this one: its error and its reading again are not for the one in front of the eyes.
    if (io.wanted() !== id) return;
    const code = io.code(e);
    const stale = code === 'plan_stale' || code === 'plan_blocked';
    io.say(e, stale);
    await io.reread(id);
    if (stale) io.say(null, true);
  }
}
