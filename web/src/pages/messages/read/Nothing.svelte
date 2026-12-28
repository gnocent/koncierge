<script lang="ts">
  // A reading that found nothing: the day asked, what was judged of it and what was not; the same day on the partition where the
  // key asked is written; and the ways on. A topic that holds nothing says so, and offers to wait.
  import type { TopicTimeline } from '../../../lib/api/topics';
  import { num, shortCount, shortTime } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import type { Nothing } from './nothing';
  import { dayOf, shapeOf } from './what';
  import { reading } from '../../../lib/readout';
  import { dayRead } from '../../../components/messages/dayRead';

  let { found, timeline, chosenParts, judged, why, empty, groups, notJson, keyAt, filtered, unproven, ongoOn, onkey, onclear, onfromdate, onwait }: {
    found: Nothing;
    /** Null while asked; false when it could not be had. */
    timeline: TopicTimeline | null | false;
    chosenParts?: Set<number>;
    /** The messages judged. */
    judged: number;
    /** Why it stopped, when it did. */
    why: string;
    /** No partition holds a message. */
    empty: boolean;
    /** The consumer groups of the topic. */
    groups: number;
    /** The messages judged whose value is not JSON. */
    notJson: number;
    keyAt: number | null;
    filtered: boolean;
    /** The reading did not cover what was asked. */
    unproven: boolean;
    /** Absent: nothing follows. */
    ongoOn?: () => void;
    onkey: () => void;
    onclear: () => void;
    onfromdate: () => void;
    onwait: () => void;
  } = $props();

  let width = $state(0);
  const H = 190;
  const SMALL = 110;
  const day = $derived(timeline ? dayOf(timeline, chosenParts) : null);
  const one = $derived(timeline && keyAt !== null ? dayOf(timeline, new Set([keyAt])) : null);
  const shape = $derived(day && width ? shapeOf(day, width, H) : null);
  const oneShape = $derived(one && width ? shapeOf(one, width, SMALL) : null);
  // The hours under the axis, every four of them.
  const hours = $derived.by(() => {
    if (!day || !width) return [];
    const every = 4 * 3_600_000;
    const span = day.step * day.total.length;
    const out: { x: number; at: number }[] = [];
    for (let at = Math.ceil(day.from / every) * every; at < day.from + span; at += every) {
      const x = ((at - day.from) / span) * width;
      if (x > 24 && x < width - 110) out.push({ x, at });
    }
    return out;
  });
  const stopX = $derived(day && found.stopAt !== null ? Math.min(width, Math.max(0, ((found.stopAt - day.from) / (day.step * day.total.length)) * width)) : null);
</script>

<div class="none" data-testid="messages-empty">
  <div bind:clientWidth={width}></div>
  {#if empty}
    <p><b>{t('mread.none.empty')}</b></p>
    {#if groups}<p class="muted">{tn('mread.none.waiting', groups, { n: num(groups) })}</p>{/if}
    <p><button type="button" class="btn" onclick={onwait} data-testid="messages-wait">{t('mread.none.wait')}</button></p>
  {:else}
    <div class="head">
      <p>{#if day}<b>{chosenParts ? tn('mread.say.parts', chosenParts.size) : t('mread.say.allParts')}</b>, {tn('mread.none.produced', day.produced, { n: shortCount(day.produced) })}{:else}<b>{t('mread.top.nothing')}</b>{/if}</p>
      <span class="gap"></span>
      {#if ongoOn}<button type="button" class="btn" onclick={ongoOn} data-testid="messages-next">{found.stopAt === null ? t('mread.none.goOn') : t('mread.none.goOnFrom', { time: shortTime(found.stopAt) })}</button>{/if}
      <button type="button" class="btn" onclick={onfromdate} data-testid="messages-empty-date">{t('messages.nomatch.date')}</button>
      {#if filtered}<button type="button" class="btn" onclick={onclear} data-testid="messages-none-clear">{t('mread.none.clear')}</button>{/if}
    </div>
    {#if found.stopAt !== null}
      <p data-testid="messages-budget"><b>{tn('mread.none.stop', judged, { time: shortTime(found.stopAt), n: num(judged) })}</b> <span class="muted">{why}</span></p>
    {/if}
    {#if filtered && unproven}<p class="muted" data-testid="messages-empty-advice">{t('messages.emptyFiltered', { n: num(judged) })}</p>{/if}
    {#if notJson}<p class="not-json" data-testid="messages-not-json">{tn('mread.top.notJson', notJson, { n: num(notJson) })}</p>{/if}
    {#if day && shape}
      <svg {width} height={H} role="img" aria-label={t('mread.none.curve')} use:reading={{ n: day.total.length, x0: 0, x1: width, top: 0, bottom: H, read: dayRead(day, t('mread.panel.produced')) }}>
        <defs>
          <pattern id="none-unread" width="8" height="8" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="8" stroke="var(--border-strong)" stroke-width="3" /></pattern>
          <linearGradient id="none-judged" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-2)" stop-opacity="0.1" /><stop offset="1" stop-color="var(--series-2)" stop-opacity="0.4" /></linearGradient>
          <clipPath id="none-in">{#if found.judged}<rect x={found.judged[0] * width} y="0" width={Math.max(3, (found.judged[1] - found.judged[0]) * width)} height={H} />{/if}</clipPath>
          <clipPath id="none-out">{#each found.unread as [a, b] (a)}<rect x={a * width} y="0" width={(b - a) * width} height={H} />{/each}</clipPath>
        </defs>
        {#each shape as run (run.line)}
          <path class="quiet" d={run.line} data-curve="produced" />
          <path d={run.area} fill="url(#none-unread)" clip-path="url(#none-out)" />
          <path d={run.area} fill="url(#none-judged)" clip-path="url(#none-in)" />
          <path class="judged" d={run.line} clip-path="url(#none-in)" />
        {/each}
        {#if stopX !== null}<line class="stop" x1={stopX} x2={stopX} y1="0" y2={H} />{/if}
      </svg>
    {:else}
      <p class="muted">{t(timeline === false ? 'mread.panel.noDay' : 'mread.panel.dayAsked')}</p>
    {/if}
    {#if keyAt !== null}
      <div class="head">
        <p><b>{t('mread.none.alone', { p: keyAt })}</b>, {t('mread.none.keyHere')}{#if one}&nbsp;: {tn('mread.none.messages', one.produced, { n: shortCount(one.produced) })}{/if}</p>
        <span class="gap"></span>
        <button type="button" class="btn primary" onclick={onkey} data-testid="messages-none-key">{t('mread.where.readOnly', { p: keyAt })}</button>
      </div>
      {#if oneShape}
        <svg {width} height={SMALL} aria-hidden="true" use:reading={{ n: one!.total.length, x0: 0, x1: width, top: 0, bottom: SMALL, read: dayRead(one!, `p${keyAt}`) }}>{#each oneShape as run (run.line)}<path class="area" d={run.area} /><path class="line" d={run.line} data-curve="produced" />{/each}</svg>
      {/if}
    {/if}
    {#if day}
      <svg {width} height="18" class="hours" aria-hidden="true">
        {#each hours as h (h.at)}<text x={h.x} y="13" text-anchor="middle">{shortTime(h.at)}</text>{/each}
        <text class="now" x={width} y="13" text-anchor="end">{t('mread.panel.now')}</text>
      </svg>
      <div class="legend">
        <span><i class="in"></i>{t('mread.none.legendJudged')}</span>
        {#if found.unread.length}<span><i class="out"></i>{t('mread.none.legendUnread')}</span>{/if}
        {#if keyAt !== null}<span><i class="made"></i>{t('mread.none.legendProduced')}</span>{/if}
      </div>
    {/if}
  {/if}
</div>

<style>
  .none {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
  }
  p {
    margin: 0;
  }
  .head,
  .legend {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .head b:first-child {
    display: inline-block;
  }
  .head b:first-child::first-letter {
    text-transform: uppercase;
  }
  .not-json {
    color: var(--warn-ink);
  }
  .gap {
    flex: 1;
  }
  svg {
    display: block;
    flex: none;
  }
  .quiet,
  .judged,
  .line {
    fill: none;
    stroke-width: 1.5;
  }
  .quiet {
    stroke: var(--border-strong);
  }
  .judged {
    stroke: var(--series-2);
  }
  .line {
    stroke: var(--series-1);
  }
  .area {
    fill: var(--series-1);
    fill-opacity: 0.25;
  }
  .stop {
    stroke: var(--text);
    stroke-width: 2;
  }
  .hours text {
    fill: var(--muted);
    font-size: var(--t2);
  }
  .hours .now {
    fill: var(--text);
    font-weight: 600;
  }
  .legend {
    color: var(--muted);
    font-size: var(--t2);
  }
  .legend {
    gap: var(--s3);
  }
  .legend i {
    display: inline-block;
    width: 22px;
    height: 10px;
    margin-right: var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  .legend .in {
    background: color-mix(in srgb, var(--series-2) 30%, transparent);
    border-color: var(--series-2);
  }
  .legend .out {
    background: repeating-linear-gradient(45deg, var(--border-strong) 0 2px, transparent 2px 5px);
  }
  .legend .made {
    background: var(--series-1);
    border-color: var(--series-1);
  }
</style>
