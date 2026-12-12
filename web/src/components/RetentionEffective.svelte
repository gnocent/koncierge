<script lang="ts">
  // The retention that a topic really has: which of its two limits decides, and how long a message stays; a sentence, two gauges,
  // the calculation written out. Nothing is read from a message: the sizes and the pace of the log come from the collection.
  import type { EffectiveRetention } from '../lib/api';
  import { t } from '../lib/i18n';
  import { configDuration } from '../lib/configReadable';
  import { calculation, control, proposal, say, sizeGauge, tally, timeGauge } from '../lib/retentionEffective';
  import RetentionBars from './RetentionBars.svelte';
  import Info from './Info.svelte';

  let {
    retention,
    at,
    curvesHref,
    partitionHref,
    onpropose,
    blocked = '',
  }: {
    /** Absent when the series of the day could not be read. */
    retention: EffectiveRetention | undefined;
    /** A date in the past: the block is only computed in live. */
    at: number | undefined;
    curvesHref?: string;
    /** Where a partition is looked at. */
    partitionHref: (p: number) => string;
    /** Opens the editor on the setting that would keep the time set (operators only: absent for the others). */
    onpropose?: (retentionBytes: number) => void;
    /** Why nothing can be changed now (the cluster does not answer, or refuses to read the configuration): the proposal is then not prepared, as the editor is not offered. */
    blocked?: string;
  } = $props();

  const words = $derived(retention ? say(retention) : null);
  const time = $derived(retention ? timeGauge(retention) : null);
  const size = $derived(retention ? sizeGauge(retention) : null);
  const calc = $derived(retention && retention.verdict === 'size' ? calculation(retention) : '');
  const proposed = $derived(retention ? proposal(retention) : null);
  const check = $derived(retention ? control(retention) : '');
</script>

<section class="panel ret" data-testid="retention-effective" data-verdict={at === undefined ? (retention?.verdict ?? 'none') : 'past'}>
  <h4>
    {t('reteff.title')}<Info text={t('reteff.help')} />
    {#if curvesHref}<a class="go" href={curvesHref} data-testid="retention-curves">{t('reteff.curves')} ↗</a>{/if}
  </h4>
  {#if at !== undefined}
    <p class="say muted" data-testid="retention-live-only">{t('reteff.liveOnly')}</p>
  {:else if !retention || !words}
    <p class="say muted" data-testid="retention-unavailable">{t('reteff.unavailable')}</p>
  {:else}
    <p class="say" data-testid="retention-say">{words.main}</p>
    {#each words.more as m, i (i)}<p class="say more" data-testid="retention-more">{m}</p>{/each}
    {#if time}
      <div class="gauge" data-testid="retention-time">
        <span class="lab">{t('reteff.time')}</span>
        <div class="trk">
          <i class="rng" style:left={`${time.gauge.left}%`} style:width={`${time.gauge.width}%`}></i>
          {#if time.gauge.set !== undefined}<i class="set" style:left={`${time.gauge.set}%`}></i>{/if}
        </div>
        <span class="val">{time.text}</span>
      </div>
    {/if}
    {#if size}
      <div class="gauge" data-testid="retention-size">
        <span class="lab">{t('reteff.size')}</span>
        {#if size.gauge.set === undefined}
          <div class="trk off"></div>
        {:else}
          <div class="drawn"><RetentionBars partitions={retention.partitions} hrefOf={partitionHref} /></div>
        {/if}
        <span class="val">{size.text}</span>
      </div>
    {/if}
    {#if proposed}
      <div class="proposal" data-testid="retention-proposal">
        <div>
          <b>{t('reteff.proposal.title', { set: configDuration(retention.set_ms) })}</b>
          <p>{proposed.text}</p>
        </div>
        {#if onpropose}
          <div class="prep">
            <button type="button" onclick={() => onpropose(proposed.limit)} disabled={!!blocked} data-testid="retention-propose">{t('reteff.proposal.prepare')}</button>
            {#if blocked}<span class="muted" data-testid="retention-propose-blocked">{blocked}</span>{/if}
          </div>
        {/if}
      </div>
    {/if}
    {#if calc}<p class="calc" data-testid="retention-calc">{calc}</p>{/if}
    {#if check}<p class="calc" data-testid="retention-control">{check}</p>{/if}
    <p class="tally" data-testid="retention-tally">
      {#each tally(retention) as x (x.verdict)}<span data-verdict={x.verdict}>{t('reteff.tally', { verdict: t(`reteff.verdict.${x.verdict}`), n: x.n })}</span>{/each}
    </p>
  {/if}
</section>

<style>
  .ret {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0;
  }
  .go {
    margin-left: auto;
    font-size: var(--t1);
    font-weight: 400;
  }
  .say {
    margin: 0;
    line-height: 1.45;
    overflow-wrap: anywhere;
  }
  .more {
    color: var(--muted);
    font-size: var(--t1);
  }
  .gauge {
    display: grid;
    grid-template-columns: 6.5rem minmax(8rem, 1fr) minmax(0, 2fr);
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .lab {
    color: var(--muted);
  }
  .trk {
    position: relative;
    height: 0.7rem;
    border-radius: var(--r1);
    background: var(--layer);
    border: 1px solid var(--tile-border);
  }
  .trk.off {
    opacity: 0.45;
  }
  .rng {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: 0;
    background: color-mix(in srgb, var(--accent) 70%, transparent);
  }
  .set {
    position: absolute;
    top: -0.2rem;
    bottom: -0.2rem;
    width: 2px;
    background: var(--text);
  }
  .val {
    overflow-wrap: anywhere;
  }
  .drawn {
    min-width: 0;
  }
  .proposal {
    display: flex;
    gap: var(--s3);
    align-items: center;
    justify-content: space-between;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
  }
  .prep {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .proposal p {
    margin: var(--s1) 0 0;
  }
  .calc {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .tally {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  @media (max-width: 40rem) {
    .gauge {
      grid-template-columns: 1fr;
      gap: var(--s1);
    }
  }
</style>
