<script lang="ts">
  // The sheet of one request for approval, as the page reads it: the way back, what the address finds (not found, error, loading), then the head
  // of the request (title, state, who asked, who decided, why), the notes of the gesture, the two previews and the decision (approve, refuse, withdraw).
  import type { Snippet } from 'svelte';
  import ConnectBulkBalance from '../connect/ConnectBulkBalance.svelte';
  import RefusedGroups from '../RefusedGroups.svelte';
  import Decide from './Decide.svelte';
  import Summary from './Summary.svelte';
  import type { Gate } from '../../pages/approvals/decide';
  import ActionPlanView from '../ActionPlanView.svelte';
  import SchemaReaders from '../SchemaReaders.svelte';
  import type { ACLView, ActionPlan, ApprovalDetail, ApprovalRequest, BulkResult } from '../../lib/api';
  import { noteText } from '../../lib/actions';
  import { refusedGesture, sentNothingWords, type RefusalGroup } from '../../lib/refusals';
  import { t, type Key } from '../../lib/i18n';

  let {
    list,
    missing,
    failure,
    detail,
    mine,
    waiting,
    moved,
    kindWord,
    stateWord,
    when,
    left,
    cut,
    unsure,
    refusedGroups,
    bulk,
    onretry,
    retryShut = '',
    retrying,
    blockedWhy,
    ownNote,
    requiredBy,
    cluster,
    ask,
    now,
    errorWords,
    gate,
    typed = $bindable(),
    why = $bindable(),
    busy,
    decide,
    touches,
  }: {
    /** What the action reaches, in words. */
    touches?: string;
    /** The address of the list, where « back » leads. */
    list: string;
    missing: boolean;
    failure: string;
    detail: ApprovalDetail | null;
    mine: boolean;
    waiting: boolean;
    moved: boolean;
    kindWord: (kind: string, away?: number[], balance?: boolean, summary?: ApprovalRequest['summary']) => string;
    stateWord: (r: { state: string; result?: string }) => string;
    when: (ms?: number) => string;
    left: (r: ApprovalRequest) => string;
    /** A request stopped in the middle of its run (the action may have run in part). */
    cut: (r: { state: string; result?: string }) => boolean;
    /** A request whose action Kafka did not answer: it may have run, in whole or in part. */
    unsure: (r: { state: string; result?: string }) => boolean;
    refusedGroups: RefusalGroup[] | null;
    /** The balance of the bulk of connectors that was approved, when the request is one. */
    bulk: BulkResult | null;
    /** The retry of the refused ones: the page prepares the new request. */
    onretry: (names: string[]) => void;
    /** When not empty, the retry is closed and this is why. */
    retryShut?: string;
    /** The panel of the new request of the retry, held by the page. */
    retrying: Snippet;
    /** What the caller may do, and why not: the page reads it. */
    gate: Gate;
    blockedWhy: string;
    ownNote: string;
    requiredBy: (list: { cluster: string; families: string[] }[]) => string;
    cluster: string;
    /** The preview kept by the request, when it was asked. */
    ask: ActionPlan | undefined;
    /** The preview of now, as the server gives it (a plan, or the error that stopped it). */
    now: ApprovalDetail['preview_now'];
    /** The error that stopped the preview of now, in words. */
    errorWords: (e: { code: string; error: string }) => string;
    /** The name typed again (destructive) and the reason of a refusal: the page reads them to decide. */
    typed: string;
    why: string;
    busy: 'approve' | 'refuse' | 'withdraw' | null;
    decide: (what: 'approve' | 'refuse' | 'withdraw') => void | Promise<void>;
  } = $props();

  // The drawing of a copy says what the denials left out give back: the warning of it (raw, in English) is not said twice.
  const drawsMore = (n: { code: string }, after: unknown) => n.code === 'acl_copy_more' && !!(after as ACLView | undefined)?.copy;
  const deciding = $derived(gate.view === 'decide');
  // Who cannot decide has no gate: the author of a request to produce still reads the preview of now, with what they typed.
  const nowPlan = $derived(deciding ? gate.plan : now?.fingerprint ? (now as ActionPlan) : null);
</script>

<p class="back"><a class="act" href={list} data-testid="approval-back">{t('approval.back')}</a></p>
{#if missing}
  <p class="banner warn" data-testid="approval-missing">{t('approval.notfound')}</p>
{:else if failure && !detail}
  <p class="banner warn" role="alert" data-testid="approval-error">{failure}</p>
{:else if !detail}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  <section class="detail" data-testid="approval-detail" data-id={detail.id} data-state={detail.state}>
    <Summary {cluster} request={detail} kind={kindWord(detail.kind, detail.away, detail.balance, detail.summary)} {when} now={Date.now()} {touches} sheet />
    <p class="state">
      <span class="badge {detail.state}" data-testid="approval-state">{stateWord(detail)}</span>
      {#if mine}<span class="me" data-testid="approval-mine">{t('approval.yours')}</span>{/if}
      {#if waiting}<span class="muted small">{t('approval.expiresIn', { time: left(detail) })}</span>{/if}
    </p>
    {#if detail.state === 'executed' || detail.state === 'failed' || detail.state === 'refused'}
      <p class="said" data-testid="approval-decided">{t(`approval.d.${detail.state}` as Key, { user: detail.decided_by ?? '', date: when(detail.decided) })}</p>
    {:else if detail.state === 'withdrawn'}
      <p class="said" data-testid="approval-decided">{t('approval.d.withdrawn', { date: when(detail.decided) })}</p>
    {:else if detail.state === 'expired'}
      <p class="said" data-testid="approval-decided">{t('approval.d.expired', { date: when(detail.expires) })}</p>
    {/if}
    {#if detail.decision_reason}<p class="said" data-testid="approval-refusal">{t('approval.d.refusal', { reason: detail.decision_reason })}</p>{/if}

    {#if failure}<p class="banner warn" role="alert" data-testid="approval-error">{failure}</p>{/if}
    {#if moved}<p class="banner warn" role="status" data-testid="approval-stale">{t('approval.error.plan_stale')}</p>{/if}

    {#if detail.state === 'failed' && detail.result}
      <p class="lead">{t(unsure(detail) ? 'approval.d.unknownLead' : cut(detail) ? 'approval.d.interruptedLead' : 'approval.d.failedLead')}</p>
      {#if refusedGroups && refusedGesture(detail.kind)}
        <RefusedGroups gesture={refusedGesture(detail.kind) as 'cancel' | 'unthrottle' | 'elect'} groups={refusedGroups} testid="approval-refusal" tone="plain" />
      {:else if refusedGesture(detail.kind) || cut(detail) || unsure(detail)}
        {#if sentNothingWords(detail.result)}<p class="fail" data-testid="approval-sentnothing">{sentNothingWords(detail.result)}</p>{/if}
        <details class="orig" data-testid="approval-failure"><summary>{t('refusal.originalOwn')}</summary><pre>{detail.result}</pre></details>
      {:else}
        <pre class="fail" data-testid="approval-failure">{detail.result}</pre>
      {/if}
    {/if}
    {#if bulk}
      <ConnectBulkBalance at={detail.decided ?? 0} res={bulk} approvedBy={detail.decided_by} approvedAt={detail.decided} {onretry} shut={retryShut} />
    {/if}
    {@render retrying()}
    {#if detail.state === 'expired'}<p class="banner" data-testid="approval-expired">{t('approval.d.expiredNote')}</p>{/if}

    {#if detail.required_by?.length}
      <p class="muted" data-testid="approval-required">{requiredBy(detail.required_by)}</p>
    {/if}
    {#if waiting && !deciding}
      <p class="banner" data-testid="approval-own">{ownNote}</p>
    {/if}
    {#if blockedWhy}
      <p class="banner bad" role="alert" data-testid="approval-blocked">{t('approval.blocked', { why: blockedWhy })}</p>
    {/if}

    <Decide {gate} bind:typed bind:why {busy} {decide} />

    <div class="previews">
      <section class="panel pv" data-testid="approval-asked">
        <h3>{t('approval.preview.asked')} <span class="muted small">{when(detail.created)}</span></h3>
        {#if ask}
          {#each ask.warnings ?? [] as n (n.code + n.detail)}
            {#if !drawsMore(n, ask.after)}<p class="note warning" data-testid={`approval-asked-warning-${n.code}`}>{noteText('warning', n, { cluster, targetName: detail?.target_cluster_name })}</p>{/if}
          {/each}
          <ActionPlanView {cluster} kind={ask.kind} target={ask.target} before={ask.before} after={ask.after} changes={ask.changes} total={ask.changes_total} blockers={ask.blockers} validated={ask.validated} settled={!waiting} />
          {#if ask.schema_readers}<SchemaReaders readers={ask.schema_readers} {cluster} subject={ask.target} kept />{/if}
        {:else}
          <p class="muted small">{t('approval.preview.none')}</p>
        {/if}
      </section>
      {#if (deciding || (mine && waiting && detail.kind === 'message.produce')) && now}
        <section class="panel pv now" class:dead={!nowPlan} data-testid="approval-now">
          <h3>{t('approval.preview.now')} {#if blockedWhy}<span class="badge failed">{t('approval.blockedBadge')}</span>{/if}</h3>
          {#if nowPlan}
            {#each nowPlan.warnings ?? [] as n (n.code + n.detail)}
              {#if !drawsMore(n, nowPlan.after)}<p class="note warning" data-testid={`approval-warning-${n.code}`}>{noteText('warning', n, { cluster, targetName: detail?.target_cluster_name })}</p>{/if}
            {/each}
            {#each nowPlan.blockers ?? [] as n (n.code + n.detail)}
              <p class="note blocker" data-testid={`approval-blocker-${n.code}`}>{noteText('blocker', n)}</p>
            {/each}
            <ActionPlanView {cluster} kind={nowPlan.kind} target={nowPlan.target} before={nowPlan.before} after={nowPlan.after} changes={nowPlan.changes} total={nowPlan.changes_total} blockers={nowPlan.blockers} validated={nowPlan.validated} />
            {#if nowPlan.schema_readers}<SchemaReaders readers={nowPlan.schema_readers} {cluster} subject={nowPlan.target} />{/if}
          {:else}
            <p class="muted small" data-testid="approval-nopreview">{t('approval.nopreview', { why: now.error ? errorWords(now.error) : '' })}</p>
          {/if}
        </section>
      {/if}
    </div>
  </section>
{/if}

<style>
  .back {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .state {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin: var(--s2) 0;
  }
  .said {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .me {
    padding: 0 var(--s2);
    border-radius: var(--r2);
    border: 1px solid var(--accent);
    color: var(--accent);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .badge.pending,
  .badge.running {
    color: var(--accent);
    border-color: var(--accent);
  }
  .badge.executed {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .badge.refused,
  .badge.failed {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .badge.expired {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
  .orig {
    margin-top: var(--s1);
    font-size: var(--t2);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .lead {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  .fail {
    margin: 0 0 var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--bad);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
    color: var(--bad-ink);
    font-family: var(--mono);
    font-size: var(--t2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .banner.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
    color: var(--bad-ink);
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
    font-weight: 600;
  }
  /* The two previews, one above the other: a wide table scrolls in its own block, not the page. */
  .previews {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s2);
  }
  .pv {
    padding: var(--s2) var(--s3);
    min-width: 0;
    overflow-x: auto;
  }
  .pv.now {
    border-color: var(--accent);
    box-shadow: var(--shadow), inset 3px 0 0 var(--accent);
  }
  .pv.dead {
    border-color: var(--bad);
    box-shadow: var(--shadow), inset 3px 0 0 var(--bad);
  }
  .note {
    margin: 0 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t2);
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
</style>
