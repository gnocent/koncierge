<script lang="ts">
  // One action, in the page of its object: what is asked, then the preview the
  // server computes without writing anything, then a click. Nothing here writes
  // before that click, and a blocker or a missing name leaves the button off.
  // A destructive action takes its name typed again, the cluster in full view.
  // On a cluster that submits the family of the action to a second operator, the
  // same preview ends on "Submit for approval": nothing runs, a request is made.
  import { onMount, tick, untrack, type Snippet } from 'svelte';
  import { approvalSentence, clusterChange, doneNotice, errorText, kafkaRefusal, needsApproval, noteText, retypeGap } from '../lib/actions';
  import { api, ApiError, executeBody, executePath, type ActionBody, type ActionPlan, type ActionResult, type ApprovalRequest, type ConfigView, type PlacementView } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { copyText } from '../lib/clipboard';
  import { secretField } from '../lib/connectSettings';
  import { t, tn } from '../lib/i18n';
  import { notice } from '../lib/notice.svelte';
  import { reloadAll } from '../lib/poll.svelte';
  import { session } from '../lib/session.svelte';
  import { tip } from '../lib/tip';
  import { enc, href, router } from '../lib/router.svelte';
  import SchemaReaders from './SchemaReaders.svelte';
  import ActionPlanView from './ActionPlanView.svelte';
  import GroupActiveGuide from './GroupActiveGuide.svelte';
  import Icon from './Icon.svelte';
  import { remedyOrigin } from '../lib/plan.svelte';
  import { oterRappel, poserRappel } from '../lib/apercu.svelte';

  let {
    cluster,
    title,
    request,
    label,
    help,
    said,
    reload = true,
    live = false,
    previewFirst = false,
    previewLabel,
    notify = true,
    fresh = 0,
    atRun,
    secrets = [],
    children,
    notes,
    onclose,
    ondone,
    onplan,
  }: {
    cluster: string;
    title: string;
    /** What the form says, null while it says nothing usable. */
    request: ActionBody | null;
    /** The words of the confirmation button: given the plan shown, for one that counts what it will do. */
    label: string | ((plan: ActionPlan) => string);
    /** What the action changes and what it does not, in one sentence. */
    help?: string;
    /** A sentence on the plan shown, above the confirmation button, when it has something to say. */
    said?: (plan: ActionPlan) => string;
    /** Reads the views again afterwards; off when the object is gone. */
    reload?: boolean;
    /** A form of blocks only: the preview comes at once, and again at each change. */
    live?: boolean;
    /** A form filled by a plan of the assistant: its preview comes once, as soon as it says something usable. */
    previewFirst?: boolean;
    /** The words of the button that asks for the preview, when "see the preview" is not what it does (a form that shows a plan already: refresh it). */
    previewLabel?: string;
    /** Says what was done in the notice of the screens; off for a form that says it itself, in the place where it stays. */
    notify?: boolean;
    /** A number that, when it changes, makes the panel forget its preview and what follows it: the form goes on with a new gesture. */
    fresh?: number;
    /** What only the execution takes, as a password: it is no part of the preview, and the plan stays valid when it is typed. */
    atRun?: Partial<ActionBody>;
    /** The names of the settings that the form types masked (the fields that the server says are secrets): their values show as a fixed text in the equivalent call, as those that the plan says are secrets do. */
    secrets?: string[];
    /** The form. Without one, the preview comes at once. */
    children?: Snippet;
    /** Lines under the notes of the preview (a gesture of Connect says there whether a repository drives the connector). */
    notes?: Snippet;
    onclose: () => void;
    /** Called once it is done, with what the cluster gave back (a password made for an account, shown once by whoever asks for it), the plan that ran, and for a gesture of messages whether the answer is the result of a first call read again. */
    ondone?: (result?: ActionResult, plan?: ActionPlan, replayed?: boolean) => void;
    /** Told the preview that is shown, and null when none is: a form that points out in its fields what the blockers say. */
    onplan?: (plan: ActionPlan | null) => void;
  } = $props();

  // The form leaves, applied or cancelled: the banner of "what to do" that proposed it leaves with it.
  function leave() {
    if (el) oterRappel(el);
    remedyOrigin.current = null;
    onclose();
  }

  let el = $state<HTMLElement>();
  let plan = $state.raw<ActionPlan | null>(null);
  let planned = $state('');
  let force = $state(false);
  let typed = $state('');
  let busy = $state<'plan' | 'run' | null>(null);
  let failure = $state('');
  // The refusal 409 cluster_changed, of the preview or of the run: the ids it names (empty when it names none).
  let changed = $state.raw<{ expected: string; received: string } | null>(null);
  let moved = $state<false | 'stale' | 'blocked'>(false);
  // Kafka refused a commit of offsets after the launch (the rare case): its code, the words for it, and what was written before.
  let refused_ = $state.raw<{ code: string; text: string; nothing: string; written: number; total: number } | null>(null);
  let reason = $state('');
  // A message.produce whose answer was lost (the connection cut, no answer from Kafka, or the server saying it does not know): Kafka may have
  // written some or all of it. The confirmation is gone for this preview: it can be read again (the second call with the same token, which
  // writes nothing and gives what the first recorded), or the gesture previewed again, which is a new decision.
  let unknown = $state.raw<{ audit?: number } | null>(null);
  // A message.produce whose token was consumed and that Kafka certainly refused (nothing was written): the plan is finished, and confirming
  // it again could only give the same recorded refusal. Only a new preview goes on; replayed says that the refusal shown is the one of a
  // first call read again.
  let finished = $state.raw<{ replayed: boolean } | null>(null);
  // The request made instead of the run, and the password made for it, shown here once.
  let sent = $state.raw<{ approval: ApprovalRequest; password?: string } | null>(null);
  let copied = $state(false);
  // The text of the equivalent call that was copied: the button says so until the text changes.
  let copiedCall = $state('');
  let asked = 0;

  const name = $derived(clusters.byId(cluster)?.name ?? cluster);
  const families = $derived(clusters.byId(cluster)?.approval ?? []);
  const body = $derived(request && (force ? { ...request, force } : request));
  const key = $derived(body ? JSON.stringify(body) : '');
  // A form that changes takes the preview away: what is shown is what will run.
  const shown = $derived(plan && planned === key ? plan : null);
  // Allowing to move back opens nothing on a group that refuses anyway.
  const refused = $derived(!!shown?.blockers.some((n) => n.code === 'group_active'));
  const backward = $derived(!refused && (force || !!shown?.blockers.some((n) => n.code === 'offsets_backward')));
  const blocked = $derived(!!shown?.blockers.length);
  // What the plan shown has to say beside its button, when the form has something to add.
  const aside = $derived(shown && said ? said(shown) : '');
  const named = $derived(!shown?.destructive || typed === shown.confirm);
  // What differs in the name typed again, said exactly, and the name copied instead of retyped: the deletion of a group has them (figure 7d);
  // the other destructive actions ask for the name as they always did.
  const ofAGroup = $derived(!!shown?.kind.startsWith('group.'));
  const gap = $derived(ofAGroup && shown?.destructive && shown.confirm ? retypeGap(typed, shown.confirm) : null);
  const gapText = $derived(gap ? (gap.kind === 'differs' ? t('action.retype.gap.differs', { at: gap.at }) : tn(`action.retype.gap.${gap.kind}` as 'action.retype.gap.missing', gap.n, { typed: gap.typedEnd, wanted: gap.wantedEnd })) : '');
  let copiedName = $state(false);
  async function copyName() {
    if (shown?.confirm) copiedName = await copyText(shown.confirm);
  }
  const ready = $derived(!!shown && !blocked && named && !busy && !changed && !unknown && !finished);
  // A replay onto another cluster is submitted when a family of either cluster applies: the one it writes to
  // is read from the summary of that cluster, the server deciding in the end.
  const target = $derived(request?.kind === 'topic.replay' && request.target_cluster && request.target_cluster !== cluster ? request.target_cluster : '');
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
    if (!shown || !body) return null;
    const hide = t('action.api.atRun');
    const hidden = atRun ? Object.fromEntries(Object.entries(atRun).filter(([, v]) => v !== undefined).map(([k]) => [k, hide])) : undefined;
    // `********` is the marker that a connector sends to keep its secret in place, not a secret: it shows and
    // copies as it is, so that a call replayed keeps the secret. Only a value really typed is replaced.
    let replaced = false;
    const said = (shown.after as ConfigView | undefined)?.secrets;
    const secret = (k: string) => secrets.includes(k) || (said?.includes(k) ?? false) || secretField(k, '');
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
    return { path: `/api/v1${executePath(cluster)}`, text: JSON.stringify(sent, null, 2), atRun: !!hidden && Object.keys(hidden).length > 0, replaced };
  });

  // `auto`: a preview that nobody clicked (the address, the seed, the reload) tries nothing on the cluster; the first click does. The reassignments keep their v32 behaviour.
  const preview = () => ask(false);
  async function ask(auto: boolean) {
    if (!body) return;
    const [sent, id] = [body, ++asked];
    const wanted = key;
    busy = 'plan';
    failure = '';
    changed = null;
    unknown = null;
    finished = null;
    try {
      const p = await api.actionPlan(cluster, auto && !sent.kind.startsWith('placement.') ? { ...sent, no_try: true } : sent);
      if (id !== asked) return;
      plan = p;
      planned = wanted;
    } catch (e) {
      if (id !== asked) return;
      plan = null;
      changed = clusterChange(e);
      if (!changed) failure = errorText(e);
    }
    busy = null;
  }

  /** The answer of a message.produce that says nothing of what Kafka did: no answer at all, one that is not the server's, or the server saying it does not know. A refusal that the server makes (4xx, 502 action_failed) is a known one: nothing was written. */
  function lostAnswer(e: unknown): boolean {
    return !(e instanceof ApiError) || e.code === 'produce_result_unknown' || e.code === 'http';
  }

  async function run() {
    if (!shown || !body || !ready) return;
    await execute(shown);
  }

  /** The second call with the token of the preview: it never writes, it gives what the first one recorded. */
  async function reread() {
    if (!shown || !body || !unknown || busy) return;
    await execute(shown);
  }

  async function execute(done: ActionPlan) {
    if (!body) return;
    busy = 'run';
    failure = '';
    changed = null;
    refused_ = null;
    moved = false;
    try {
      const r = await api.actionRun(cluster, body, done.fingerprint, done.destructive ? typed : undefined, atRun, submits ? reason.trim() : undefined, done.execution_token);
      unknown = null;
      if (r.approval) {
        // Submitted, not run: nothing changed on the cluster, so nothing to read again and `ondone` stays unsaid.
        sent = { approval: r.approval, password: r.generated_password ?? (r.approval as { generated_password?: string }).generated_password };
        busy = null;
        return;
      }
      if (notify) notice.show(doneNotice(cluster, done, r.result, { fresh: body.fresh }));
      if (reload) await reloadAll();
      ondone?.(r.result, done, r.replayed);
      leave();
      if (r.result?.job !== undefined) router.go(`/c/${enc(cluster)}/moves?job=${r.result.job}`);
      if (r.result?.replay !== undefined) router.go(`/c/${enc(cluster)}/replays?job=${r.result.replay}`);
    } catch (e) {
      busy = null;
      if (done.kind === 'message.produce' && lostAnswer(e)) {
        const audit = e instanceof ApiError ? Number(e.body?.audit_id) : NaN;
        unknown = { audit: Number.isFinite(audit) && audit > 0 ? audit : undefined };
      } else if (e instanceof ApiError && e.body?.plan_finished === true) {
        // The token was consumed and Kafka refused for certain: this plan is over, whatever is corrected on the cluster.
        finished = { replayed: e.body.replayed === true };
        failure = errorText(e, body?.kind);
      } else if (e instanceof ApiError && (e.code === 'plan_stale' || e.code === 'plan_blocked' || e.code === 'execution_token_expired')) {
        // The cluster moved: what it would do now, to look at before going on.
        moved = e.code === 'plan_blocked' ? 'blocked' : 'stale';
        await preview();
      } else {
        // A refusal for another cluster: nothing ran, the preview stays and its button gives way to the refusal.
        changed = clusterChange(e);
        refused_ = kafkaRefusal(e, body?.kind ?? '');
        if (!changed && !refused_) failure = errorText(e, body?.kind);
      }
    }
  }

  async function copyCall() {
    if (call && (await copyText(call.text))) copiedCall = call.text;
  }

  async function copyPassword() {
    if (sent?.password) copied = await copyText(sent.password);
  }

  async function toggleForce(e: Event) {
    force = (e.currentTarget as HTMLInputElement).checked;
    moved = false;
    await tick();
    await preview();
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    moved = false;
    preview();
  }

  onMount(() => {
    notice.clear();
    el?.scrollIntoView({ block: 'nearest' });
    // The preview of the mount is the first one: previewFirst would ask the same again.
    if (!children) {
      if (body) first = false;
      ask(true);
    }
  });

  let first = true;
  $effect(() => {
    if (!first || !previewFirst || !body) return;
    first = false;
    untrack(() => ask(true));
  });

  $effect(() => {
    if (live && key) untrack(() => ask(true));
  });

  // A new gesture: nothing of the last one stays, not even a preview that would match the same text again.
  let seen = untrack(() => fresh);
  $effect(() => {
    if (fresh === seen) return;
    seen = fresh;
    untrack(() => {
      asked++;
      plan = null;
      planned = '';
      typed = failure = reason = '';
      moved = false;
      force = false;
      refused_ = null;
      changed = null;
      unknown = finished = null;
      sent = null;
      busy = null;
    });
  });

  $effect(() => {
    const p = shown;
    untrack(() => onplan?.(p));
  });

  // The right column reminds of the preview while one is shown (not once the request is sent: the preview is gone), unless this panel stands in the column itself (the reminder would fold its form).
  $effect(() => {
    const root = el;
    if (!shown || sent || !root || root.closest('[data-testid="side-panel"]')) return;
    poserRappel(root, {
      titre: title,
      cluster: target ? (clusters.byId(target)?.name ?? target) : name,
      voir: () => {
        const target = root.querySelector<HTMLElement>('[data-testid="action-preview"]');
        if (!target) return;
        target.tabIndex = -1;
        target.scrollIntoView({ block: 'nearest' });
        target.focus({ preventScroll: true });
      },
    });
    return () => oterRappel(root);
  });
</script>

<section class="panel action rise" class:danger={shown?.destructive} aria-label={title} data-testid="action-panel" bind:this={el}>
  <header>
    <h2>{title}</h2>
    <span class="on" data-testid="action-where"><Icon name="cluster" size={13} /> {name}</span>
    {#if sent}<span class="badge sent" data-testid="approval-sent-badge">{t('approval.sent')}</span>{/if}
    <span class="spacer"></span>
    <button class="close" aria-label={t('common.close')} onclick={leave} data-testid="action-cancel">×</button>
  </header>

  {#if sent}
    <div class="submitted" role="status" data-testid="approval-sent">
      {#if sent.password}
        <p class="made">
          {t('approval.password', { user: sent.approval.target })}
          <code class="mono" data-testid="approval-password">{sent.password}</code>
          <button type="button" onclick={copyPassword} data-testid="approval-password-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
        </p>
        <p class="banner warn" data-testid="approval-password-once">{t('approval.password.once')}</p>
      {/if}
      <p>
        <span data-testid="approval-sent-text">{t('approval.sent.text', { id: sent.approval.id })}</span>
        <a href={href(`/c/${enc(cluster)}/approvals`, { approval: sent.approval.id })} data-testid="approval-sent-link">{t('approval.sent.link')}</a>
      </p>
    </div>
  {:else}
    {@render working()}
  {/if}
</section>

{#snippet working()}
  {#if help}<p class="help" data-testid="action-help">{help}</p>{/if}

  {#if children}
    <form class="ask" novalidate onsubmit={submit} data-testid="action-form">
      {@render children()}
      {#if !live}<button type="submit" class="see" disabled={!request || busy !== null} data-testid="action-preview-button">{previewLabel ?? t('action.preview')}</button>{/if}
    </form>
  {/if}

  {#if failure}<p class="banner warn" role="alert" data-testid="action-error">{failure}</p>{/if}
  <!-- The refusal for another cluster: alone when no preview is shown, and under the preview, where its button
       stays and runs nothing, when the run is what was refused. -->
  {#snippet refusal(c: { expected: string; received: string })}
    <p class="banner bad" role="alert" data-testid="action-cluster-changed">
      <b>{c.expected && c.received ? t('action.clusterChanged', { cluster: name, expected: c.expected, received: c.received }) : t('action.clusterChanged.noIds', { cluster: name })}</b>
      <span class="mono muted small">cluster_changed</span>
    </p>
  {/snippet}
  {#if changed && !shown}
    {@render refusal(changed)}
    <p class="muted hint" data-testid="action-hint">{t('action.clusterChanged.hint')}</p>
  {/if}
  {#if moved}<p class="banner warn" role="status" data-testid="action-stale" data-kind={moved}>{t(moved === 'blocked' ? 'action.stale.blocked' : 'action.stale')}</p>{/if}
  {#if refused_}
    <div class="banner bad" role="alert" data-testid="action-kafka-refused">
      <p><b>{t('action.refused.title')}</b> <span class="mono" data-testid="action-kafka-code">{refused_.code}</span></p>
      <p>{refused_.text}</p>
      <p data-testid="action-kafka-state">{refused_.written ? t('action.refused.partial', { written: String(refused_.written), total: String(refused_.total) }) : refused_.nothing}</p>
    </div>
  {/if}
  {#if busy === 'plan' && !shown}<p class="muted loading">{t('action.previewing')}</p>{/if}

  {#if shown}
    <div class="preview" data-testid="action-preview" data-kind={shown.kind}>
      <h3>{t('action.previewTitle')}</h3>
      {#each shown.blockers as n (n.code + n.detail)}
        <p class="note blocker" data-testid={`action-blocker-${n.code}`}><Icon name="cross" size={15} /> <span use:tip={n.reason ? n.detail : undefined}>{noteText('blocker', n, { cluster, placement: shown.kind.startsWith('placement.') })}</span>{#if n.code === 'demotion_overlaps' || n.code === 'demoted_not_back'} <a href={href(`/c/${enc(cluster)}/operations`)} data-testid="action-blocker-away-link">{t('placement.away.see')} ↗</a>{/if}{#if n.code === 'throttle_in_use'} <a href={href(`/c/${enc(cluster)}/moves`)} data-testid="action-blocker-outside-link"><Icon name="move" size={13} /> {t('outside.title')} ↗</a>{/if}</p>
      {/each}
      {#each shown.warnings as n (n.code + n.detail)}
        <p class="note warning" data-testid={`action-warning-${n.code}`}><Icon name="losses" size={15} /> <span use:tip={n.reason ? n.detail : undefined}>{noteText('warning', n, { cluster, placement: shown.kind.startsWith('placement.') })}</span>{#if n.code === 'disk_over_target' && session.info?.super} <a href="/settings?section=alerts" data-testid="action-warning-objective-link">{t('action.warning.disk_over_target.link')} ↗</a>{/if}</p>
      {/each}
      {#if notes}{@render notes()}{/if}

      {#if refused && body?.group && (shown.kind === 'offsets.reset' || shown.kind === 'offsets.skip')}
        <GroupActiveGuide {cluster} group={body.group} busy={busy !== null} oncheck={preview} />
      {/if}

      <ActionPlanView {cluster} kind={shown.kind} target={shown.target} before={shown.before} after={shown.after} changes={shown.changes} total={shown.changes_total} blockers={shown.blockers} validated={shown.validated} />
      {#if shown.schema_readers}<SchemaReaders readers={shown.schema_readers} {cluster} subject={shown.target} />{/if}

      {#if backward}
        <label class="force"><input type="checkbox" checked={force} disabled={busy !== null} onchange={toggleForce} data-testid="action-force" /> {t('action.force')}</label>
      {/if}

      {#if shown.destructive && !blocked}
        <div class="retype" data-testid="action-retype">
          <p>
            <Icon name="losses" size={16} />
            <span>{t('action.retype.on')} <strong data-testid="action-cluster">{name}</strong> <span class="mono muted">{cluster}</span></span>
          </p>
          <label>
            <span>{t('action.retype.ask')} <code>{shown.confirm}</code></span>
            <input type="text" autocomplete="off" spellcheck="false" bind:value={typed} data-testid="action-typed" />
          </label>
          {#if ofAGroup}
            <p class="copyname">
              <button type="button" class="link" onclick={copyName} data-testid="action-copy-name">{copiedName ? t('action.retype.copied') : t('action.retype.copy')}</button>
              <span class="muted">{t('action.retype.orPaste')}</span>
            </p>
          {/if}
          {#if gap}
            <p class="gap" role="status" data-testid="action-retype-gap" data-kind={gap.kind}>{gapText}</p>
          {/if}
        </div>
      {/if}

      {#if aside}<p class="muted said" data-testid="action-said">{aside}</p>{/if}
      {#if submits}
        {#if submitsHere}<p class="banner info approval" data-testid="approval-note">{approvalSentence(name, families)}</p>{/if}
        {#if submitsThere}<p class="banner info approval" data-testid="approval-note-target">{approvalSentence(clusters.byId(target)?.name ?? target, targetFamilies)}</p>{/if}
        {#if shown.kind.startsWith('offsets.') || shown.kind.startsWith('group.')}
          <ol class="chain" data-testid="approval-chain" aria-label={t('approval.chain.label')}>
            <li><b>{t('approval.chain.prepared')}</b><small>{t('approval.chain.prepared.say')}</small></li>
            <li class="here" aria-current="step"><b>{t('approval.chain.submitted')}</b><small>{t('approval.chain.submitted.say')}</small></li>
            <li><b>{t('approval.chain.second')}</b><small>{t('approval.chain.second.say')}</small></li>
            <li><b>{t('approval.chain.run')}</b><small>{t('approval.chain.run.say')}</small></li>
            <li><b>{t('approval.chain.journal')}</b><small>{t('approval.chain.journal.say')}</small></li>
          </ol>
        {/if}
        <label class="why">
          <span>{t('approval.reason')}</span>
          <input type="text" maxlength="200" autocomplete="off" bind:value={reason} data-testid="approval-reason" />
        </label>
      {/if}
      {#if changed}{@render refusal(changed)}{/if}
      {#if unknown}
        <div class="banner warn unknown" role="alert" data-testid="action-unknown">
          <p><b>{t('action.unknown.title')}</b> {t('action.unknown.text')}</p>
          {#if unknown.audit}<p class="muted small" data-testid="action-unknown-audit">{t('action.unknown.audit', { id: unknown.audit })} <span class="mono">produce_result_unknown</span></p>{/if}
          <p class="tools">
            <button type="button" onclick={reread} disabled={busy !== null} data-testid="action-unknown-read">{busy === 'run' ? t('action.running') : t('action.unknown.read')}</button>
            <button type="button" onclick={preview} disabled={busy !== null} data-testid="action-unknown-again">{t('action.unknown.again')}</button>
          </p>
        </div>
      {:else if finished}
        <div class="banner warn unknown" role="alert" data-testid="action-finished">
          <p><b>{t('action.finished.title')}</b> {t('action.finished.text')}</p>
          <p class="muted small" data-testid="action-finished-which">{finished.replayed ? t('action.finished.replayed') : t('action.finished.first')}</p>
          <p class="tools"><button type="button" onclick={preview} disabled={busy !== null} data-testid="action-finished-again">{t('action.finished.again')}</button></p>
        </div>
      {:else}
      <div class="go">
        <button class="confirm" class:danger={shown.destructive} disabled={!ready || !!changed} onclick={run} data-testid="action-confirm">{busy === 'run' ? (submits ? t('approval.submitting') : t('action.running')) : submits ? t('approval.submit') : typeof label === 'function' ? label(shown) : label}</button>
        <span class="muted hint" data-testid="action-hint">{changed ? t('action.clusterChanged.hint') : hint}</span>
      </div>
      {/if}
    </div>

    {#if call}
      <details class="api" data-testid="action-api">
        <summary data-testid="action-api-toggle">{t('action.api.title')}</summary>
        <p class="req mono" data-testid="action-api-request"><b>POST</b> {call.path}</p>
        <pre class="mono" data-testid="action-api-body">{call.text}</pre>
        <div class="tools">
          <button type="button" onclick={copyCall} data-testid="action-api-copy">{copiedCall === call.text ? t('secret.copied') : t('secret.copy')}</button>
          <span class="muted" data-testid="action-api-note">{t('action.api.note')}{call.replaced ? ` ${t('action.api.note.replace', { text: t('action.api.atRun') })}` : call.atRun ? ` ${t('action.api.note.atRun')}` : ''}</span>
        </div>
      </details>
    {/if}
  {/if}
{/snippet}

<style>
  .chain {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .chain li {
    display: grid;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--panel);
  }
  .chain li.here {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .chain small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .action {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    border-color: var(--accent);
    box-shadow: var(--shadow), inset 3px 0 0 var(--accent);
    scroll-margin-top: var(--sticky-top);
  }
  .action.danger {
    border-color: var(--bad);
    box-shadow: var(--shadow), inset 3px 0 0 var(--bad);
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
    /* A name of 249 characters breaks inside the title instead of pushing the close button out of the page. */
    min-width: 0;
    overflow-wrap: anywhere;
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .on {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .close {
    padding: 0 var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-size: var(--t3);
    line-height: 1.3;
    color: var(--muted);
  }
  .close:hover {
    color: var(--text);
  }
  .help {
    margin: 0 0 var(--s2);
    font-size: var(--t1);
  }
  .ask {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  .ask :global(label) {
    display: grid;
    gap: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .ask :global(label.grow) {
    flex: 1 1 14rem;
  }
  .ask :global(label.wide) {
    flex: 1 1 100%;
  }
  .ask :global(label input),
  .ask :global(label select),
  .ask :global(label textarea) {
    font-size: var(--t1);
    padding-block: var(--s1);
    color: var(--text);
  }
  .ask :global(label.check) {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--text);
  }
  .ask :global(fieldset) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: 0;
    padding: 0;
    border: none;
  }
  .ask :global(legend) {
    padding: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .see {
    font-weight: 500;
    padding-block: var(--s1);
    border-color: var(--accent);
    color: var(--accent);
  }
  .preview {
    padding-top: var(--s2);
    border-top: 1px solid var(--tile-border);
    animation: rise var(--slow) var(--ease) backwards;
  }
  .banner.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .note {
    display: flex;
    align-items: flex-start;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    white-space: pre-line;
  }
  .note :global(svg) {
    flex: none;
    margin-top: var(--s1);
  }
  .blocker {
    color: var(--bad-ink);
    background: color-mix(in srgb, var(--bad) 10%, transparent);
    font-weight: 500;
  }
  .warning {
    color: var(--warn-ink);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
  .force {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
    font-size: var(--t1);
    font-weight: 500;
  }
  .retype {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--bad);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
  }
  .retype p {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0;
    color: var(--bad-ink);
    font-size: var(--t2);
  }
  .retype strong {
    font-size: var(--t3);
  }
  .retype label {
    display: grid;
    gap: 0;
    font-size: var(--t1);
  }
  .retype code {
    font-family: var(--mono);
    font-size: var(--t1);
    font-weight: 600;
    user-select: all;
  }
  .retype input {
    max-width: 26rem;
    font-family: var(--mono);
  }
  .retype .copyname {
    font-size: var(--t1);
  }
  .retype .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
    text-decoration: underline;
  }
  .retype .gap {
    font-size: var(--t1);
  }
  .unknown p {
    margin: 0 0 var(--s1);
  }
  .unknown .tools {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s1) 0 0;
  }
  .go {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-top: var(--s2);
  }
  .confirm {
    font-weight: 600;
    border-color: var(--go-border);
    background: var(--go-bg);
    color: var(--go-ink);
    box-shadow: var(--go-shadow);
  }
  .confirm.danger {
    border-color: color-mix(in srgb, var(--bad) 80%, #000);
    background: linear-gradient(180deg, color-mix(in srgb, var(--bad) 78%, #fff), var(--bad));
    color: var(--on-bad);
  }
  .confirm:disabled {
    opacity: 0.42;
  }
  .said {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .said + .go {
    margin-top: var(--s1);
  }
  .hint {
    font-size: var(--t1);
  }
  .approval {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
  }
  .why {
    display: grid;
    gap: 0;
    max-width: 40rem;
    font-size: var(--t1);
    color: var(--muted);
  }
  .why input {
    font-size: var(--t1);
    color: var(--text);
  }
  .api {
    margin-top: var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .api summary {
    cursor: pointer;
    font-size: var(--t1);
    font-weight: 600;
  }
  .api .req {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .api pre {
    margin: var(--s1) 0 var(--s1);
    padding: var(--s1) var(--s2);
    max-height: 18rem;
    overflow: auto;
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
  .api .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .sent {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .submitted p {
    margin: 0 0 var(--s2);
  }
  .submitted .made {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .submitted code {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--well);
    font-size: var(--t3);
    letter-spacing: 0.04em;
    user-select: all;
  }
</style>
