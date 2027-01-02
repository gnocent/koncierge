<script lang="ts">
  import { targetOf } from '../../pages/approvals/shape';
  // One request in a line: the same three columns as the one open, smaller. The whole line opens it.
  import CurveIcon from '../CurveIcon.svelte';
  import { kindPicto } from '../../pages/approvals/picto';
  import DrawMark from '../group/draw/DrawMark.svelte';
  import ChangeView from './Change.svelte';
  import { lot } from '../../pages/approvals/lanes';
  import { MARK, worst, type Change, type Gate } from '../../pages/approvals/shape';
  import type { ApprovalRequest } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import { unprefixed } from '../../pages/approvals/decide';
  import { span, when } from '../../lib/groupSay';

  let { request, change, gates, word, state, now, href, calm = false }: { request: ApprovalRequest; change: Change | null; gates: Gate[]; word: string; state: string; now: number; href: string; calm?: boolean } = $props();

  const waiting = $derived(request.state === 'pending');
  const left = $derived(Math.max(0, request.expires - now));
  const gate = $derived(worst(gates));
  const bulk = $derived(lot(request));
  const at = (ms: number) => when(ms / 1000, now / 1000);
  // An hour of today takes « at »; a day already says it.
  const until = (ms: number) => t(/^\d/.test(at(ms)) ? 'aps.open.expires' : 'aps.open.expires.day', { time: at(ms) });
</script>

<a class="row" {href} data-testid={`approval-line-${request.id}`} data-id={request.id} data-state={request.state} data-target={request.target} data-kind={request.kind}>
  <span class="who">
    <CurveIcon name="person" size={22} />
    <span><b>{request.author}</b><span class="muted">{t('aps.open.since', { time: at(request.created) })}</span></span>
  </span>
  <span class="what">
    <span class="name"><span class="muted"><CurveIcon name={kindPicto(request.kind)} size={16} /> {word}</span><b>{targetOf(request)}</b>{#if request.destructive}<span class="deny" data-testid="approval-destructive">{t('approval.destructive')}</span>{/if}</span>
    {#if change}<ChangeView {change} done={request.state === 'executed'} compact />{/if}
  </span>
  <span class="gate" class:stopped={waiting && gate?.code === 'blocked'}>
    {#if waiting}
      <span class="time"><b class:bad={left < 3_600_000} class:warn={left >= 3_600_000 && left < 10_800_000}>{span(left / 1000)}</b><span class="muted">{until(request.expires)}</span></span>
      {#if gate}<span class={gate.state} data-gate={gate.code}><svg class="mark" viewBox="0 0 18 18" width="18" height="18" aria-hidden="true"><DrawMark x={9} y={9} state={MARK[gate.state]} label={t(`aps.gate.${gate.code}` as Key)} /></svg> {t(`aps.gate.${gate.code}` as Key)}</span>{/if}
    {:else}
      <span class="time"><b class:bad={request.state === 'failed' && !calm}>{state}</b><span class="muted">{at(request.decided ?? request.expires)}</span></span>
      <span>{request.decision_reason ?? (request.decided_by ? t('aps.open.by', { user: request.decided_by }) : t('aps.open.noanswer'))}</span>
      {#if bulk}
        <span data-testid="approvals-bulk-line" data-id={request.id} data-done={bulk.done} data-refused={bulk.refused} data-failed={bulk.failed}>
          {t('approval.bulk.done')} {num(bulk.done)} · <span class:deny={bulk.refused}>{t('approval.bulk.refused')} {num(bulk.refused)}</span> · <span class:deny={bulk.failed}>{t('approval.bulk.failed')} {num(bulk.failed)}</span>
        </span>
      {:else if request.state === 'failed' && request.result}
        <span class:deny={!calm} class:muted={calm} class="result">{calm ? unprefixed(request.result) : request.result}</span>
      {/if}
    {/if}
  </span>
</a>

<style>
  .row {
    display: grid;
    grid-template-columns: minmax(8rem, 10rem) minmax(0, 1fr) minmax(12rem, 16rem);
    gap: var(--s5);
    margin-bottom: var(--s2);
    color: inherit;
    text-decoration: none;
    font-size: var(--t2);
  }
  @container (max-width: 760px) {
    .row {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s1);
    }
  }
  .who,
  .what,
  .gate {
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .row:hover > span,
  .row:focus-visible > span {
    border-color: var(--accent);
  }
  .who {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .who > span,
  .name,
  .gate {
    display: flex;
    flex-direction: column;
    justify-content: center;
  }
  .what {
    display: grid;
    grid-template-columns: minmax(8rem, 14rem) minmax(0, 1fr);
    align-items: center;
    gap: var(--s3);
  }
  @container (max-width: 1000px) {
    .what {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s1);
    }
  }
  .gate.stopped {
    border: 2px solid var(--bad);
  }
  .time {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--s2);
  }
  b.bad,
  .deny {
    color: var(--bad-ink);
  }
  b.warn {
    color: var(--warn-ink);
  }
  /* What joins who asks to what it changes, and that to what holds it. */
  .row > .what {
    position: relative;
  }
  .row > .what::before,
  .row > .what::after {
    content: '';
    position: absolute;
    top: 50%;
    width: var(--s5);
  }
  .row > .what::before {
    right: 100%;
    height: 0.6rem;
    translate: 0 -50%;
    background: linear-gradient(90deg, color-mix(in srgb, var(--gesture) 15%, var(--surface)), color-mix(in srgb, var(--gesture) 55%, var(--surface)));
  }
  .row > .what::after {
    left: 100%;
    border-top: 2px dashed var(--gesture);
  }
  @container (max-width: 760px) {
    .row > .what::before,
    .row > .what::after {
      display: none;
    }
  }
  .result {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mark {
    vertical-align: middle;
  }
</style>
