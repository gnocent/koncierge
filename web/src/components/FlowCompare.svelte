<script lang="ts">
  // The comparison of the flow with an older date (?vs=): the row that chooses the date, one read, « Actualiser », « Quitter la
  // comparaison ». The dates are blocks (an hour ago, yesterday at the same hour, a week ago) or a free one. The flow itself is drawn
  // by the page: this is what says what is compared with what, and what is not shown.
  import type { Flow } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { changeWords, totalChanges, totalsWords } from '../lib/flowcompare';
  import Info from './Info.svelte';
  import { t } from '../lib/i18n';
  import { local, localMoment, offsetText } from '../lib/localDate';
  import Blocks, { type Choice } from './Blocks.svelte';

  let {
    flow,
    vs,
    at,
    failed = null,
    playHref,
    onpick,
    onreload,
    onquit,
  }: {
    flow: Flow | null;
    /** The older date asked for, ms; none while the row is open and no date is chosen yet. */
    vs?: number;
    /** The date of the flow asked for (the address), none when it is the present. */
    at: number | undefined;
    /** The comparison could not be read: the flow stays, with no mark; `order` is a date that is not before the one of the flow, `nodata` a newer side that the history does not hold yet. */
    failed?: 'order' | 'unread' | 'nodata' | null;
    /** The replay of the flow from the older date to the newer one: it leaves the comparison. */
    playHref?: string;
    onpick: (vs: number) => void;
    onreload: () => void;
    onquit: () => void;
  } = $props();

  const HOUR = 3_600_000;
  const SPANS = { h1: HOUR, d1: 24 * HOUR, d7: 7 * 24 * HOUR } as const;
  type Preset = keyof typeof SPANS | 'other' | 'off';
  const SLICE = 300_000;
  // The newer side: the date asked for, or the last slice of 5 minutes that is finished, counted on the date of the flow (the clock of the server, not the one of the browser); the answer tells it once it is read.
  const recent = $derived(flow?.compare?.at ?? at ?? Math.floor((flow?.at ?? Date.now()) / SLICE) * SLICE);
  const preset = $derived<Preset>(vs === undefined ? 'off' : ((Object.keys(SPANS) as (keyof typeof SPANS)[]).find((k) => Math.abs(recent - vs - SPANS[k]) <= SLICE) ?? 'other'));
  const choices = $derived<Choice<Preset>[]>([
    { value: 'off', key: 'off', text: t('flow.compare.off') },
    { value: 'h1', text: t('flow.compare.h1') },
    { value: 'd1', text: t('flow.compare.d1') },
    { value: 'd7', text: t('flow.compare.d7') },
    { value: 'other', text: t('flow.compare.other') },
  ]);
  // The free date: a field on the clock chosen (the browser's, or UTC), to the minute; an hour the clock skips is refused.
  let gap = $state(false);
  const free = $derived(local(vs ?? recent - SPANS.d1).slice(0, 16));
  function choose(p: Preset) {
    if (p === 'off') {
      onquit();
      return;
    }
    if (p !== 'other') onpick(recent - SPANS[p]);
    else if (preset !== 'other') onpick(recent - SPANS.d1 - 30 * 60_000);
  }
  function typed(value: string) {
    const m = localMoment(value);
    gap = m.gap;
    if (Number.isFinite(m.ms)) onpick(m.ms);
  }
</script>

<div class="compare" data-testid="flow-compare-row">
  <Blocks label={t('flow.compare.with')} {choices} value={preset} onchange={choose} name="flow-compare" />
  {#if preset === 'other'}
    <label class="free"
      ><input type="datetime-local" value={free} max={local(recent).slice(0, 16)} onchange={(e) => typed(e.currentTarget.value)} aria-invalid={gap} data-testid="flow-compare-date" /><span class="clock"
        >{offsetText(vs ?? recent)}</span
      ></label
    >
  {/if}
  <button onclick={onreload} data-testid="flow-compare-reload">↻ {t('flow.compare.reload')}</button>
  <span class="spacer"></span>
  <button onclick={onquit} data-testid="flow-compare-quit">{t('flow.compare.quit')} ×</button>
</div>
{#if gap}<p class="muted" role="alert" data-testid="flow-compare-gap">{t('action.reset.gap')}</p>{/if}
{#if vs !== undefined}
  {#if failed === 'nodata'}
    <p class="muted basis" data-testid="flow-compare-none">{t('flow.compare.noneRecent', { vs: dateTime(vs) })}</p>
  {:else if failed}
    <p class="warnline" role="alert" data-testid="flow-compare-failed">
      {t(failed === 'order' ? 'flow.compare.failed.order' : 'flow.compare.failed')}
      <button onclick={onreload} data-testid="flow-compare-retry">{t('flow.compare.retry')}</button>
    </p>
  {:else if flow?.compare?.none === 'collect_silent'}
    <p class="warnline" role="alert" data-testid="flow-compare-silent">{t('flow.compare.silent', { last: dateTime(flow.compare.last_read ?? 0), vs: dateTime(vs) })}</p>
  {:else if flow?.compare?.none}
    <p class="muted basis" data-testid="flow-compare-none">
      {flow.compare.history_from ? t('flow.compare.none', { vs: dateTime(vs), from: dateTime(flow.compare.history_from) }) : t('flow.compare.noneNoStart', { vs: dateTime(vs) })}
    </p>
  {:else if flow?.compare}
    <p class="muted basis" data-testid="flow-compare-summary">
      {#if flow.compare.truncated}
        {t('flow.compare.truncated', { n: totalChanges(flow.compare).toLocaleString() })}
        <span data-testid="flow-compare-totals">{totalsWords(flow.compare)}</span>
      {:else}
        {t('flow.compare.summary', { vs: dateTime(vs), at: dateTime(recent), side: t(flow.compare.last_read ? 'flow.compare.side.reading' : at === undefined ? 'flow.compare.side.slice' : 'flow.compare.side.date'), what: changeWords(flow.compare) })}
        {t('flow.compare.sides')}
      {/if}
      <Info text={t('flow.compare.rules')} />
      {#if playHref}<a class="play" href={playHref} data-testid="flow-compare-play">▶ {t('flow.compare.play', { vs: dateTime(vs), at: dateTime(recent) })}</a>{/if}
    </p>
  {/if}
  {#if !failed && !flow?.live}<p class="muted basis" data-testid="flow-compare-hidden">{t('flow.compare.hidden')}</p>{/if}
{/if}

<style>
  .compare {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s3);
    margin: 0 0 var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
  }
  .free {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .clock {
    font-size: var(--t1);
    color: var(--muted);
  }
  .warnline {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--warn);
  }
  .play {
    margin-left: var(--s2);
    font-weight: 600;
  }
  .basis {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
</style>
