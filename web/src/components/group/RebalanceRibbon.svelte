<script lang="ts">
  // The rebalances of a group over the period of the band, as a ribbon (v34, C4a): one stroke each, its length the duration, its colour the cause
  // (the cause is also in the bubble of the stroke and in the legend, never by colour alone), and the card of the last one. A stroke leads to its line in the table.
  import { CAUSE_KINDS, rebalanceRibbon, type CauseKind } from '../../lib/rebalanceRibbon';
  import type { StoredEvent } from '../../lib/api';
  import { rebalanceCause } from '../../lib/rebalances';
  import { dateTime, duration, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let {
    events,
    from,
    to,
    open,
    now,
    cut = false,
    href,
  }: {
    events: StoredEvent[];
    from: number;
    to: number;
    open?: { since?: number; cause: string };
    now: number;
    cut?: boolean;
    /** The address of a stroke: the table at the line of the rebalance. None for the one in progress (it has no id yet): its stroke is not a link. */
    href: (id?: number) => string | undefined;
  } = $props();

  const ribbon = $derived(rebalanceRibbon({ events, from, to, open, now, cut, causeOf: rebalanceCause }));
  const span = (a: number, b: number) => `${timeOfDay(a)} – ${timeOfDay(b)}`;
  const kindWord = (k: CauseKind) => t(`group.ribbon.kind.${k}` as Key);
  const last = $derived(ribbon.last);
</script>

<section class="ribbon" aria-label={t('group.ribbon.label')} data-testid="group-ribbon">
  <div class="track" data-testid="group-ribbon-track">
    {#each ribbon.strokes as s (s.id ?? 'open')}
      {@const say = t('group.ribbon.stroke', { span: s.open ? `${timeOfDay(s.from)} →` : span(s.from, s.to), cause: s.cause })}
      <svelte:element
        this={s.id === undefined ? 'span' : 'a'}
        class="stroke k-{s.kind}"
        class:open={s.open}
        style:left="{s.x * 100}%"
        style:width="{s.w * 100}%"
        href={s.id === undefined ? undefined : href(s.id)}
        role={s.id === undefined ? 'img' : undefined}
        aria-label={say}
        use:tip={say}
        data-testid="group-ribbon-stroke"
        data-id={s.id}
        data-kind={s.kind}
        data-open={s.open}
      ></svelte:element>
    {/each}
  </div>
  <div class="foot">
    <ul class="legend" aria-label={t('group.ribbon.legend')} data-testid="group-ribbon-legend">
      {#each CAUSE_KINDS as k (k)}<li data-kind={k}><i class="dot k-{k}"></i>{kindWord(k)}</li>{/each}
    </ul>
    <span class="count small muted" data-testid="group-ribbon-count">{tn('group.rebalanceList.count', ribbon.total)}</span>
  </div>
  {#if ribbon.total === 0}
    <p class="muted small" data-testid="group-ribbon-none">{t('group.ribbon.none')}</p>
  {:else if last}
    <div class="card" data-testid="group-ribbon-last" data-open={last.open}>
      <b>{last.open ? t('group.ribbon.lastOpen') : t('group.ribbon.last')}</b>
      <span class="mono">{last.open ? timeOfDay(last.from) : dateTime(last.to)}</span>
      <span data-testid="group-ribbon-last-took">{last.open ? '' : last.durMs !== undefined ? t('group.rebalanceList.took', { d: duration(last.durMs) }) : t('group.rebalanceList.unknownLength')}</span>
      <span data-testid="group-ribbon-last-cause"><i class="dot k-{last.kind}"></i>{last.cause}</span>
    </div>
  {/if}
  {#if ribbon.cut}<p class="muted small" data-testid="group-ribbon-cut">{t('group.rebalanceList.cut', { n: ribbon.total })}</p>{/if}
</section>

<style>
  .ribbon { display: grid; gap: var(--s2); margin: var(--s2) 0; }
  .track { position: relative; height: 28px; background: var(--well); border: 1px solid var(--border); border-radius: var(--r1); overflow: hidden; }
  .stroke { position: absolute; top: 4px; bottom: 4px; min-width: 4px; border-radius: var(--r1); }
  .stroke.open { background-image: repeating-linear-gradient(135deg, rgb(255 255 255 / 45%) 0 3px, transparent 3px 6px); }
  .stroke:focus-visible { outline: 2px solid var(--accent-ring); outline-offset: 1px; }
  .k-first { background-color: var(--grey); }
  .k-joined { background-color: var(--series-4); }
  .k-left { background-color: var(--series-3); }
  .k-both { background-color: var(--series-5); }
  .k-moved { background-color: var(--series-1); }
  .foot { display: flex; flex-wrap: wrap; gap: var(--s1) var(--s3); align-items: center; }
  .legend { display: flex; flex-wrap: wrap; gap: var(--s1) var(--s3); list-style: none; margin: 0; padding: 0; font-size: var(--t1); }
  .legend li { display: inline-flex; align-items: center; gap: var(--s1); }
  .dot { display: inline-block; width: 10px; height: 10px; border-radius: var(--r1); margin-right: var(--s1); }
  .legend .dot { margin-right: 0; }
  .count { margin-left: auto; }
  .card { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s1) var(--s3); padding: var(--s2) var(--s3); background: var(--panel); border: 1px solid var(--tile-border); border-radius: var(--r1); }
  p { margin: 0; }
</style>
