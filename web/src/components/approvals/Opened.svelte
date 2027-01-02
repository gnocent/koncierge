<script lang="ts">
  import { targetOf } from '../../pages/approvals/shape';
  // The request open: who asks, what it changes today and after, and what it waits for. It only shows; nothing here writes. A kind with no
  // drawing of its own shows its two previews as the sheet does.
  import ActionPlanView from '../ActionPlanView.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import { kindPicto } from '../../pages/approvals/picto';
  import DrawMark from '../group/draw/DrawMark.svelte';
  import ChangeView from './Change.svelte';
  import { lot } from '../../pages/approvals/lanes';
  import { num } from '../../lib/format';
  import type { Change, Gate } from '../../pages/approvals/shape';
  import type { ApprovalDetail, ApprovalRequest } from '../../lib/api';
  import { MARK } from '../../pages/approvals/shape';
  import { t, type Key } from '../../lib/i18n';
  import { list, span, when } from '../../lib/groupSay';

  let {
    cluster,
    request,
    detail,
    change,
    gates,
    word,
    state,
    now,
    href,
    calm = false,
    why = '',
  }: {
    cluster: string;
    request: ApprovalRequest;
    /** The detail of this request, when it was read. */
    detail: ApprovalDetail | null;
    change: Change | null;
    gates: Gate[];
    word: string;
    /** The word of the state of a request that no longer waits. */
    state: string;
    now: number;
    href: string;
    /** An interrupted request or one with no answer from Kafka: to check, not drawn as a failure. */
    calm?: boolean;
    /** What stops it, when something does. */
    why?: string;
  } = $props();

  const waiting = $derived(request.state === 'pending');
  const bulk = $derived(lot(request));
  const left = $derived(Math.max(0, request.expires - now));
  const level = $derived(left < 3_600_000 ? 'bad' : left < 10_800_000 ? 'warn' : '');
  /** The share of the day of the request that is left. */
  const share = $derived(Math.min(1, left / Math.max(1, request.expires - request.created)));
  const plan = $derived(detail?.preview_now?.fingerprint ? detail.preview_now : detail?.preview);
  const title = $derived(request.can_decide ? 'aps.open.yours' : request.cannot === 'own' ? 'aps.open.own' : 'aps.open.notmine');
  const at = (ms: number) => when(ms / 1000, now / 1000);
  // An hour of today takes « at »; a day already says it.
  const until = (ms: number) => t(/^\d/.test(at(ms)) ? 'aps.open.expires' : 'aps.open.expires.day', { time: at(ms) });
</script>

<section class="opened" data-testid="approval-open-drawing" data-id={request.id} data-state={request.state}>
  <div class="who box">
    <CurveIcon name="person" size={32} />
    <b>{request.author}</b>
    <span class="muted">{t('aps.open.since', { time: at(request.created) })}</span>
    {#if request.reason}<p>{request.reason}</p>{/if}
  </div>
  <div class="what box">
    <h3><a {href}><CurveIcon name={kindPicto(request.kind)} size={20} /> {word} <b>{targetOf(request)}</b></a></h3>
    {#if request.destructive}<p class="destructive" data-testid="approval-destructive">{t('approval.destructive')}</p>{/if}
    {#if change}
      <ChangeView {change} done={request.state === 'executed'} />
      {#if change.readers.length}<p class="readers">{t('aps.open.reads', { groups: list(change.readers) })}</p>{/if}
    {:else if plan?.kind}
      <ActionPlanView {cluster} kind={plan.kind} target={plan.target ?? request.target} before={plan.before} after={plan.after} changes={plan.changes} total={plan.changes_total} blockers={plan.blockers ?? []} validated={plan.validated} settled={!waiting} />
    {:else}
      <p class="muted">{t('aps.open.noshape')}</p>
    {/if}
  </div>
  <div class="gate box" class:mine={waiting && request.can_decide}>
    {#if waiting}
      <h3><CurveIcon name={request.can_decide ? 'stamp' : 'lock'} size={20} /> {t(title as Key)}</h3>
      <p class="time"><b class={level}>{span(left / 1000)}</b><span class="muted">{until(request.expires)}</span></p>
      <span class="gauge" aria-hidden="true"><i class={level} style="width: {share * 100}%"></i></span>
      <ul>
        {#each gates as g (g.code)}
          <li class={g.state} data-gate={g.code}><svg class="mark" viewBox="0 0 18 18" width="18" height="18" aria-hidden="true"><DrawMark x={9} y={9} state={MARK[g.state]} label={t(`aps.gate.${g.code}` as Key)} /></svg> <span>{t(`aps.gate.${g.code}` as Key)}{#if g.code === 'blocked' && why}<span class="why" data-testid="approval-open-why">{why}</span>{/if}</span></li>
        {/each}
      </ul>
    {:else}
      <h3 class:bad={request.state === 'failed' && !calm}><CurveIcon name="stamp" size={20} /> {state}</h3>
      <p>{request.decided_by ? `${t('aps.open.by', { user: request.decided_by })}, ${at(request.decided ?? request.expires)}` : `${t('aps.open.noanswer')}, ${at(request.expires)}`}</p>
      {#if request.decision_reason}<p><b>{request.decision_reason}</b></p>{/if}
      {#if bulk}
        <p data-testid="approvals-bulk-line" data-id={request.id} data-done={bulk.done} data-refused={bulk.refused} data-failed={bulk.failed}>
          {t('approval.bulk.done')} {num(bulk.done)} · <span class:deny={bulk.refused}>{t('approval.bulk.refused')} {num(bulk.refused)}</span> · <span class:deny={bulk.failed}>{t('approval.bulk.failed')} {num(bulk.failed)}</span>
        </p>
      {/if}
    {/if}
  </div>
</section>

<style>
  .opened {
    display: grid;
    grid-template-columns: minmax(8rem, 10rem) minmax(0, 1fr) minmax(12rem, 16rem);
    gap: var(--s5);
    margin-bottom: var(--s3);
  }
  @container (max-width: 760px) {
    .opened {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .box {
    min-width: 0;
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .what {
    border: 2px solid var(--accent);
  }
  .gate.mine {
    border: 2px solid var(--accent);
  }
  .who {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--s1);
    text-align: center;
    font-size: var(--t2);
  }
  h3 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    font-size: var(--t3);
    font-weight: 400;
  }
  h3 a {
    color: inherit;
    text-decoration: none;
  }
  p {
    margin: var(--s1) 0 0;
    font-size: var(--t2);
  }
  .time {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--s2);
  }
  .time b {
    font-size: var(--t4);
  }
  h3.bad,
  .destructive,
  .deny,
  b.bad {
    color: var(--bad-ink);
  }
  b.warn {
    color: var(--warn-ink);
  }
  .gauge {
    display: flex;
    justify-content: flex-end;
    height: 0.75rem;
    margin: var(--s2) 0;
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--muted) 12%, var(--surface));
    overflow: hidden;
  }
  .gauge i {
    background: linear-gradient(color-mix(in srgb, var(--gesture) 35%, var(--surface)), var(--gesture));
  }
  .gauge i.bad {
    background: linear-gradient(color-mix(in srgb, var(--bad) 35%, var(--surface)), var(--bad));
  }
  .gauge i.warn {
    background: linear-gradient(color-mix(in srgb, var(--warn) 35%, var(--surface)), var(--warn));
  }
  ul {
    display: grid;
    gap: var(--s2);
    margin: var(--s3) 0 0;
    padding: 0;
    list-style: none;
    font-size: var(--t2);
  }
  .mark {
    flex: none;
  }
  li {
    display: flex;
    align-items: start;
    gap: var(--s2);
  }
  li.deny {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .why {
    display: block;
    margin-top: var(--s1);
    font-weight: 400;
  }
  /* What joins who asks to what it changes, and that to what holds it. */
  .what.box {
    position: relative;
  }
  .what.box::before,
  .what.box::after {
    content: '';
    position: absolute;
    top: 50%;
    width: var(--s5);
  }
  .what.box::before {
    right: 100%;
    height: 0.6rem;
    translate: 0 -50%;
    background: linear-gradient(90deg, color-mix(in srgb, var(--gesture) 15%, var(--surface)), color-mix(in srgb, var(--gesture) 55%, var(--surface)));
  }
  .what.box::after {
    left: 100%;
    border-top: 2px dashed var(--gesture);
  }
  @container (max-width: 760px) {
    .what.box::before,
    .what.box::after {
      display: none;
    }
  }
</style>
