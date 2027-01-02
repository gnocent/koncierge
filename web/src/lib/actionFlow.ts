// The calls of one action and what their answers leave behind, with nothing of the screen: the preview that writes nothing, the run with its
// token, the request for approval, the answers that stop it. `actionRun.svelte.ts` holds the state; the server calls are given, so that the
// flow is tested alone.
import type { ActionBody, ActionPlan, ActionResult, ApprovalRequest } from './api';
import type { kafkaRefusal } from './actions';

export interface FlowState {
  plan: ActionPlan | null;
  /** The form that the plan shown answers. */
  planned: string;
  /** The number of the last preview asked: the answer of an earlier one is dropped. */
  asked: number;
  /** The number of the gesture: a run is answered to the one that sent it. */
  gesture: number;
  /** The plan whose run succeeded: it is not confirmed again. */
  ran: ActionPlan | null;
  busy: 'plan' | 'run' | null;
  failure: string;
  /** The refusal 409 cluster_changed, of the preview or of the run: the ids it names (empty when it names none). */
  changed: { expected: string; received: string } | null;
  moved: false | 'stale' | 'blocked';
  /** Kafka refused a commit of offsets after the launch (the rare case): its code, the words for it, and what was written before. */
  kafka: ReturnType<typeof kafkaRefusal>;
  // A message.produce whose answer was lost (the connection cut, no answer from Kafka, or the server saying it does not know): Kafka may have
  // written some or all of it. The confirmation is gone for this preview: it can be read again (the second call with the same token, which
  // writes nothing and gives what the first recorded), or the person says that they checked and starts again, which is a new decision.
  // Neither a new preview nor a change of the form takes it away: it keeps the call that was sent, to be read again as it went.
  unknown: { audit?: number; call: RunCall; password?: string } | null;
  // A message.produce whose token was consumed and that Kafka certainly refused (nothing was written): the plan is finished, and confirming
  // it again could only give the same recorded refusal. Only a new preview goes on; replayed says that the refusal shown is the one of a
  // first call read again.
  finished: { replayed: boolean } | null;
  /** The request made instead of the run, and the password made for it, shown here once. */
  sent: { approval: ApprovalRequest; password?: string } | null;
}

export interface RunAnswer {
  /** With `plan_finished`: the entry of the journal of the gesture. */
  audit_id?: number;
  approval?: ApprovalRequest;
  generated_password?: string;
  result?: ActionResult;
  replayed?: boolean;
}

/** What one run sends, kept as it was at the click. */
export interface RunCall {
  cluster: string;
  body: ActionBody;
  done: ActionPlan;
  fingerprint: string;
  /** The name typed again, of a destructive action only. */
  confirm?: string;
  atRun?: Partial<ActionBody>;
  /** The reason of a request for approval only. */
  reason?: string;
  token?: string;
}

export function runCall(cluster: string, body: ActionBody, done: ActionPlan, typed: string, atRun: Partial<ActionBody> | undefined, submits: boolean, reason: string): RunCall {
  return { cluster, body, done, fingerprint: done.fingerprint, confirm: done.destructive ? typed : undefined, atRun, reason: submits ? reason.trim() : undefined, token: done.execution_token };
}

/** Whether the answer carries a password made for the run. */
export function madeSecret(r: RunAnswer): boolean {
  return !!r.result?.password;
}

/** The plan shown: a form that changes takes the preview away, what is shown is what will run. */
export function shownPlan(s: FlowState, key: string): ActionPlan | null {
  return s.plan && s.planned === key ? s.plan : null;
}

/**
 * What is drawn: the plan shown, or (`steady` only: the copy of rights, whose drawing a click changes) the previous plan while the new one is
 * computed, `stale`. A stale plan is drawn and nothing else: it is never confirmed, its fingerprint and token never leave.
 */
export function drawnPlan(s: FlowState, key: string, steady: boolean): { plan: ActionPlan | null; stale: boolean } {
  const plan = shownPlan(s, key);
  if (plan) return { plan, stale: false };
  return steady && key && s.plan ? { plan: s.plan, stale: true } : { plan: null, stale: false };
}

export interface FlowIO {
  preview: (body: ActionBody) => Promise<ActionPlan>;
  execute: (call: RunCall) => Promise<RunAnswer>;
  /** What follows a run that was done, not one that was submitted. `current`: the gesture that sent it is still the one of the screen. */
  applied: (r: RunAnswer, call: RunCall, current: boolean) => Promise<void>;
  /** Says a failed run that the form can no longer say itself: it has changed, or it is gone. */
  failed?: (e: unknown, call: RunCall, lost: boolean) => void;
  gone?: () => boolean;
  /** A new preview of the form as it is now. */
  again: () => Promise<void>;
  /** The kind of the form as it is now. */
  kind: () => string | undefined;
  clusterChange: (e: unknown) => FlowState['changed'];
  errorText: (e: unknown, kind?: string) => string;
  kafkaRefusal: (e: unknown, kind: string) => FlowState['kafka'];
  /** The error when it is the server's answer, null otherwise. */
  apiError: (e: unknown) => { code: string; body?: Record<string, unknown> } | null;
}

/** `auto`: a preview that nobody clicked (the address, the seed, the reload) tries nothing on the cluster; the first click does. The reassignments keep their v32 behaviour. */
export async function askPlan(s: FlowState, io: FlowIO, body: ActionBody, key: string, auto: boolean) {
  const id = ++s.asked;
  // A run in flight keeps the gesture busy: nothing can be sent twice.
  if (s.busy !== 'run') s.busy = 'plan';
  s.failure = '';
  s.changed = null;
  s.finished = null;
  try {
    const p = await io.preview(auto && !body.kind.startsWith('placement.') ? { ...body, no_try: true } : body);
    if (id !== s.asked) return;
    s.plan = p;
    s.planned = key;
  } catch (e) {
    if (id !== s.asked) return;
    s.plan = null;
    s.changed = io.clusterChange(e);
    if (!s.changed) s.failure = io.errorText(e);
  }
  if (s.busy !== 'run') s.busy = null;
}

/** Whether the plan shown may be confirmed: nothing blocks it, the name of a destructive one is typed again, and nothing has ended it. */
export function canConfirm(s: FlowState, shown: ActionPlan | null, typed: string): boolean {
  return !!shown && shown !== s.ran && !shown.blockers.length && (!shown.destructive || typed === shown.confirm) && !s.busy && !s.changed && !s.unknown && !s.finished;
}

/** The answer to a run that says nothing of what Kafka did: no answer at all, one that is not the server's, or the server saying it does not know (produce_result_unknown, action_result_unknown). A refusal that the server makes (4xx, 502 action_failed) is a known one: nothing was written. */
function lostAnswer(code: string | undefined): boolean {
  return code === undefined || code === 'produce_result_unknown' || code === 'action_result_unknown' || code === 'http';
}

export async function runPlan(s: FlowState, io: FlowIO, call: RunCall) {
  const { done } = call;
  const { gesture, asked } = s;
  // A new gesture, or a new preview, has taken the place of the one that sent this run.
  const current = () => s.gesture === gesture && s.asked === asked;
  s.busy = 'run';
  s.failure = '';
  s.changed = null;
  s.kafka = null;
  s.moved = false;
  let r: RunAnswer;
  try {
    r = await io.execute(call);
  } catch (e) {
    s.busy = null;
    const api = io.apiError(e);
    const late = !current() || !!io.gone?.();
    const lost = lostAnswer(api?.code);
    // A lost answer stays on the form that is still there, whatever it has become.
    if (late && (io.gone?.() || !lost)) io.failed?.(e, call, lost);
    // Kept whatever the screen has become: Kafka may have written.
    if (lost) {
      const audit = Number(api?.body?.audit_id);
      // The password that Koncierge made for an account comes with an answer that may have changed it: shown once, here.
      const password = api?.body?.generated_password;
      s.unknown = { audit: Number.isFinite(audit) && audit > 0 ? audit : undefined, call, ...(typeof password === 'string' && password ? { password } : {}) };
      return;
    }
    if (api?.body?.plan_finished === true) s.unknown = null;
    if (late) return;
    if (api?.body?.plan_finished === true) {
      // The token was consumed and Kafka refused for certain: this plan is over, whatever is corrected on the cluster.
      s.finished = { replayed: api.body.replayed === true };
      s.failure = io.errorText(e, io.kind());
    } else if (api && (api.code === 'plan_stale' || api.code === 'plan_blocked' || api.code === 'execution_token_expired')) {
      // The cluster moved: what it would do now, to look at before going on.
      s.moved = api.code === 'plan_blocked' ? 'blocked' : 'stale';
      await io.again();
    } else {
      // A refusal for another cluster: nothing ran, the preview stays and its button gives way to the refusal.
      s.changed = io.clusterChange(e);
      s.kafka = io.kafkaRefusal(e, call.body.kind);
      if (!s.changed && !s.kafka) s.failure = io.errorText(e, call.body.kind);
    }
    return;
  }
  s.unknown = null;
  if (r.approval) {
    // Submitted, not run: nothing changed on the cluster, so nothing to read again and `ondone` stays unsaid.
    // Said even late: a password made for it is given this once.
    s.sent = { approval: r.approval, password: r.generated_password ?? (r.approval as { generated_password?: string }).generated_password };
    s.busy = null;
    return;
  }
  s.ran = done;
  try {
    await io.applied(r, call, current() && !io.gone?.());
  } catch (e) {
    s.failure = io.errorText(e, call.body.kind);
  }
  s.busy = null;
}

/** The second call with the token of the preview: it never writes, it gives what the first one recorded. Only a production is held
 * to run once by its token: any other call sent again could act twice. */
export async function rereadRun(s: FlowState, io: FlowIO) {
  if (s.unknown?.call.body.kind === 'message.produce' && !s.busy) await runPlan(s, io, s.unknown.call);
}

/** The person says that they checked what became of a lost run: they may preview again, and decide again. */
export function startAgain(s: FlowState, io: FlowIO) {
  s.unknown = null;
  return io.again();
}

/** A new gesture: nothing of the last one stays, not even a preview that would match the same text again. A run in flight stays
 * busy until its answer, and a lost answer stays until the person has read it or checked. */
export function forget(s: FlowState) {
  s.gesture++;
  s.asked++;
  s.plan = null;
  s.planned = '';
  s.failure = '';
  s.moved = false;
  s.kafka = null;
  s.changed = null;
  s.finished = null;
  s.sent = null;
  if (s.busy !== 'run') s.busy = null;
}
