// One action, without its drawing: the preview the server computes without writing anything, the confirmation, the run with its token or the
// request for approval, what follows and the refusals. `ActionPanel` draws it; a screen may draw it another way. Called while a component
// is created: it asks the first preview at the mount and follows the form.
import { onDestroy, onMount, tick, untrack } from 'svelte';
import { askPlan, canConfirm, drawnPlan, forget, madeSecret, runCall, rereadRun, runPlan, startAgain, type FlowIO, type FlowState } from './actionFlow';
import { clusterChange, doneNotice, errorText, kafkaRefusal, needsApproval, retypeGap } from './actions';
import { api, ApiError, executeBody, executePath, type ActionBody, type ActionPlan, type ActionResult, type ConfigView, type PlacementView } from './api';
import { clusters } from './clusters.svelte';
import { secretField } from './connectSettings';
import { t, tn } from './i18n';
import { givenOnce } from './formKeeps';
import { notice } from './notice.svelte';
import { reloadAll } from './poll.svelte';
import { enc, router } from './router.svelte';

/** What the screen gives, as getters: each is read when it is needed. */
export interface ActionInput {
  readonly cluster: string;
  /** What the form says, null while it says nothing usable. */
  readonly request: ActionBody | null;
  /** There is a form: without one, the preview comes at once. */
  readonly form: boolean;
  /** Reads the views again afterwards; off when the object is gone. */
  readonly reload: boolean;
  /** A form of blocks only: the preview comes at once, and again at each change. */
  readonly live: boolean;
  /** Keeps the previous drawing, pale, while the preview that a click of this drawing asked for is computed (the copy of rights only). */
  readonly steady?: boolean;
  /** A form filled by a plan of the assistant: its preview comes once, as soon as it says something usable. */
  readonly previewFirst: boolean;
  /** Says what was done in the notice of the screens. */
  readonly notify: boolean;
  /** A number that, when it changes, forgets the preview and what follows it. */
  readonly fresh: number;
  /** What only the execution takes, as a password: it is no part of the preview. */
  readonly atRun?: Partial<ActionBody>;
  /** The names of the settings that the form types masked. */
  readonly secrets: string[];
  /** The form leaves: once done. */
  leave: () => void;
  ondone?: (result?: ActionResult, plan?: ActionPlan, replayed?: boolean, entry?: number) => void;
  /** Told the preview that is shown, and null when none is. */
  onplan?: (plan: ActionPlan | null) => void;
}

class State implements FlowState {
  plan = $state.raw<FlowState['plan']>(null);
  planned = $state('');
  asked = 0;
  gesture = 0;
  ran = $state.raw<FlowState['ran']>(null);
  busy = $state<FlowState['busy']>(null);
  failure = $state('');
  changed = $state.raw<FlowState['changed']>(null);
  moved = $state<FlowState['moved']>(false);
  kafka = $state.raw<FlowState['kafka']>(null);
  unknown = $state.raw<FlowState['unknown']>(null);
  finished = $state.raw<FlowState['finished']>(null);
  sent = $state.raw<FlowState['sent']>(null);
}

export function actionRun(input: ActionInput) {
  const s = new State();
  let force = $state(false);
  let typed = $state('');
  let reason = $state('');
  let destroyed = false;
  onDestroy(() => (destroyed = true));

  const name = $derived(clusters.byId(input.cluster)?.name ?? input.cluster);
  const families = $derived(clusters.byId(input.cluster)?.approval ?? []);
  const body = $derived(input.request && (force ? { ...input.request, force } : input.request));
  const key = $derived(body ? JSON.stringify(body) : '');
  // A click of the drawing (`live`) keeps the previous drawing, pale, while the new preview is computed: it can be read, not confirmed.
  const drawn = $derived(drawnPlan(s, key, !!input.steady));
  const shown = $derived(drawn.plan);
  const stale = $derived(drawn.stale);
  // Allowing to move back opens nothing on a group that refuses anyway.
  const refused = $derived(!!shown?.blockers.some((n) => n.code === 'group_active'));
  const backward = $derived(!refused && (force || !!shown?.blockers.some((n) => n.code === 'offsets_backward')));
  const blocked = $derived(!!shown?.blockers.length);
  const named = $derived(!shown?.destructive || typed === shown.confirm);
  // What differs in the name typed again, said exactly, and the name copied instead of retyped: the deletion of a group has them (figure 7d);
  // the other destructive actions ask for the name as they always did.
  const ofAGroup = $derived(!!shown?.kind.startsWith('group.'));
  const gap = $derived(ofAGroup && shown?.destructive && shown.confirm ? retypeGap(typed, shown.confirm) : null);
  const gapText = $derived(gap ? (gap.kind === 'differs' ? t('action.retype.gap.differs', { at: gap.at }) : tn(`action.retype.gap.${gap.kind}` as 'action.retype.gap.missing', gap.n, { typed: gap.typedEnd, wanted: gap.wantedEnd })) : '');
  const ready = $derived(!stale && canConfirm(s, shown, typed));
  // A replay onto another cluster is submitted when a family of either cluster applies: the one it writes to
  // is read from the summary of that cluster, the server deciding in the end.
  const target = $derived(input.request?.kind === 'topic.replay' && input.request.target_cluster && input.request.target_cluster !== input.cluster ? input.request.target_cluster : '');
  const targetFamilies = $derived(target ? (clusters.byId(target)?.approval ?? []) : []);
  const submitsHere = $derived(!!shown && needsApproval(families, shown.kind, shown.destructive));
  const submitsThere = $derived(!!shown && !!target && needsApproval(targetFamilies, shown.kind, shown.destructive));
  // The server decides in the end; this says what the button will do.
  const submits = $derived(submitsHere || submitsThere);
  const hint = $derived.by(() => {
    if (!shown) return '';
    if (blocked) return t('action.hint.blocked');
    if (!named) return t('action.hint.name');
    if (submits) return t('approval.hint');
    // An election runs at once; a balance of the leaders that reorders runs as a job.
    if (shown.kind.startsWith('placement.') && (shown.kind !== 'placement.leaders' || !!(shown.after as PlacementView | undefined)?.moves?.length)) return t('action.hint.job');
    return shown.reversible ? t('action.hint.reversible') : shown.destructive ? t('action.hint.final') : t('action.hint.once');
  });

  // The call that the button sends, written as `api.actionRun` builds it. What only the execution takes
  // (`atRun`) shows as a fixed text, never its value, typed or not; so do the values of the settings of
  // a connector that the server says are secrets (`secrets` of the form, which come from its fields, and those of
  // the plan shown, for a setting typed by hand too), or that a name gives away as secrets, as before the server said it.
  const call = $derived.by(() => {
    if (!shown || stale || !body) return null;
    const hide = t('action.api.atRun');
    const hidden = input.atRun ? Object.fromEntries(Object.entries(input.atRun).filter(([, v]) => v !== undefined).map(([k]) => [k, hide])) : undefined;
    // `********` is the marker that a connector sends to keep its secret in place, not a secret: it shows and
    // copies as it is, so that a call replayed keeps the secret. Only a value really typed is replaced.
    let replaced = false;
    const said = (shown.after as ConfigView | undefined)?.secrets;
    const secret = (k: string) => input.secrets.includes(k) || (said?.includes(k) ?? false) || secretField(k, '');
    const settings =
      body.settings &&
      Object.fromEntries(
        Object.entries(body.settings).map(([k, v]) => {
          if (v === '' || v === '********' || !secret(k)) return [k, v];
          replaced = true;
          return [k, hide];
        }),
      );
    const sent = executeBody(settings ? { ...body, settings } : body, shown.fingerprint, shown.destructive ? shown.confirm : undefined, hidden as Partial<ActionBody> | undefined, submits ? reason.trim() : undefined, shown.execution_token);
    return { path: `/api/v1${executePath(input.cluster)}`, text: JSON.stringify(sent, null, 2), atRun: !!hidden && Object.keys(hidden).length > 0, replaced };
  });

  // The password that Koncierge made comes back with the error of a lost answer: it goes to the notice, once.
  function lostPassword(e: unknown): string {
    const pw = e instanceof ApiError ? e.body?.generated_password : undefined;
    return typeof pw === 'string' && pw ? ` ${t('action.unknown.password')} ${pw}` : '';
  }

  const io: FlowIO = {
    preview: (b) => api.actionPlan(input.cluster, b),
    execute: (c) => api.actionRun(c.cluster, c.body, c.fingerprint, c.confirm, c.atRun, c.reason, c.token),
    applied: async (r, { cluster, done, body: sent }, current) => {
      // A form that has moved on can no longer say it itself.
      if (input.notify || !current) notice.show(doneNotice(cluster, done, r.result!, { fresh: sent.fresh }));
      if (input.reload) await reloadAll();
      if (!current) {
        // A password or the balance of a bulk is given this once: it goes to whoever shows it, however late.
        if (madeSecret(r) || givenOnce(sent.kind)) input.ondone?.(r.result, done, r.replayed, r.audit_id);
        return;
      }
      input.ondone?.(r.result, done, r.replayed, r.audit_id);
      input.leave();
      if (r.result?.job !== undefined) router.go(`/c/${enc(cluster)}/moves?job=${r.result.job}`);
      if (r.result?.replay !== undefined) router.go(`/c/${enc(cluster)}/replays?job=${r.result.replay}`);
    },
    failed: (e, { cluster, body: sent }, lost) => {
      const vars = { cluster: clusters.byId(cluster)?.name ?? cluster, what: [sent.kind, sent.topic ?? sent.group].filter(Boolean).join(' ') };
      // A lost answer may have written: « failed » would invite to send it twice.
      notice.show({ text: lost ? t('action.unknown.late', vars) + lostPassword(e) : t('action.failed.late', { ...vars, msg: errorText(e, sent.kind) }) });
    },
    gone: () => destroyed,
    again: () => preview(),
    kind: () => body?.kind,
    clusterChange,
    errorText,
    kafkaRefusal,
    apiError: (e) => (e instanceof ApiError ? e : null),
  };

  async function ask(auto: boolean) {
    if (body) await askPlan(s, io, body, key, auto);
  }
  const preview = () => ask(false);

  async function run() {
    if (shown && body && ready) await runPlan(s, io, runCall(input.cluster, body, shown, typed, input.atRun, submits, reason));
  }

  const reread = () => rereadRun(s, io);

  async function setForce(on: boolean) {
    force = on;
    s.moved = false;
    await tick();
    await preview();
  }

  let first = true;
  onMount(() => {
    // The preview of the mount is the first one: previewFirst would ask the same again.
    if (!input.form) {
      if (body) first = false;
      ask(true);
    }
  });

  $effect(() => {
    if (!first || !input.previewFirst || !body) return;
    first = false;
    untrack(() => ask(true));
  });

  $effect(() => {
    if (input.live && key) untrack(() => ask(true));
  });

  let seen = untrack(() => input.fresh);
  $effect(() => {
    if (input.fresh === seen) return;
    seen = input.fresh;
    untrack(() => {
      forget(s);
      typed = reason = '';
      force = false;
    });
  });

  $effect(() => {
    const p = shown;
    untrack(() => input.onplan?.(p));
  });

  return {
    get name() { return name; },
    get families() { return families; },
    get body() { return body; },
    get shown() { return shown; },
    get stale() { return stale; },
    get refused() { return refused; },
    get backward() { return backward; },
    get blocked() { return blocked; },
    get named() { return named; },
    get ofAGroup() { return ofAGroup; },
    get gap() { return gap; },
    get gapText() { return gapText; },
    get ready() { return ready; },
    get target() { return target; },
    get targetFamilies() { return targetFamilies; },
    get submitsHere() { return submitsHere; },
    get submitsThere() { return submitsThere; },
    get submits() { return submits; },
    get hint() { return hint; },
    get call() { return call; },
    get busy() { return s.busy; },
    get failure() { return s.failure; },
    get changed() { return s.changed; },
    get moved() { return s.moved; },
    get kafka() { return s.kafka; },
    get unknown() { return s.unknown; },
    get finished() { return s.finished; },
    get sent() { return s.sent; },
    get force() { return force; },
    get typed() { return typed; },
    set typed(v: string) { typed = v; },
    get reason() { return reason; },
    set reason(v: string) { reason = v; },
    preview,
    /** A form sent by its button: the word on what moved goes. */
    submit() {
      s.moved = false;
      return preview();
    },
    run,
    reread,
    startAgain: () => startAgain(s, io),
    setForce,
  };
}
