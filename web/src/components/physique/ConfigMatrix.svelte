<script lang="ts">
  // The configurations that differ between the brokers (v34 P5d j2): one line per key that differs, one dot per broker (full when it is off the majority),
  // the value of the majority on the right. The head of a column of a broker that differs is a link to its summary, where its identity lives (EC-2, cited).
  import type { ConfigGaps } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { configMatrix } from '../../lib/physique/spread';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';

  let {
    answer,
    brokers,
    base,
    keep,
    failed = '',
  }: {
    answer: ConfigGaps | null;
    /** The brokers of the map, in order. */
    brokers: number[];
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    failed?: string;
  } = $props();

  const LONG = 24;
  const m = $derived(configMatrix(answer, brokers));
  const label = (v: { value: string; absent?: boolean }): string => (v.absent ? t('phys.gap.absent') : v.value === '' ? t('phys.gap.empty') : v.value);
  /** The brokers that differ on at least one key: their column head is a link. */
  const odd = $derived(new Set(m.rows.flatMap((r) => r.cells.filter((c) => c.differs).map((c) => c.broker))));
  const cols = $derived(`minmax(9rem, 14rem) repeat(${brokers.length}, 1.8rem) minmax(5rem, 1fr)`);
</script>

<section class="cm" id="spread-configs" data-testid="spread-configs" aria-label={t('phys.spread.cfg.major')}>
  {#if failed && !answer}
    <p class="note" data-testid="spread-configs-failed">{t('phys.spread.cfg.failed', { msg: failed })}</p>
  {:else if !answer}
    <p class="note" data-testid="spread-configs-waiting">{t('phys.spread.cfg.waiting')}</p>
  {:else if answer.brokers === 0 || answer.tracked === 0}
    <p class="note" data-testid="spread-configs-unread">{t('phys.spread.cfg.unread')}</p>
  {:else}
    <h3 data-testid="spread-configs-title">{tn('phys.spread.cfg.title', m.tracked)}</h3>
    {#if m.rows.length === 0}
      <p class="same" data-testid="spread-configs-same">{tn('phys.spread.cfg.same', m.tracked, { n: num(m.tracked) })}</p>
    {:else}
      <div class="scroll" class:long={brokers.length > LONG} data-testid="spread-configs-scroll">
        <div class="row head" style:grid-template-columns={cols}>
          <span></span>
          {#each brokers as id (id)}
            {#if odd.has(id)}
              <a class="col" href={keep(`${base}/b/${id}`)} use:tip={t('phys.spread.cfg.odd')} data-testid={`spread-config-col-${id}`}><CurveIcon name="broker" size={12} />{id}↗</a>
            {:else}
              <span class="col" data-testid={`spread-config-col-${id}`}>{id}</span>
            {/if}
          {/each}
          <span class="major">{t('phys.spread.cfg.major')}</span>
        </div>
        {#each m.rows as r (r.key)}
          {@const maj = r.majority === null ? t('phys.spread.cfg.tie') : label({ value: r.majority, absent: r.majorityAbsent })}
          <div class="row" style:grid-template-columns={cols} data-testid={`spread-config-${r.key}`}>
            <span class="key" title={r.key}>{r.key}</span>
            {#each r.cells as c (c.broker)}
              <span class="dot" class:on={c.differs} data-broker={c.broker} data-differs={c.differs ? 'true' : 'false'} use:tip={c.differs ? t(r.tie ? 'phys.spread.cfg.dotTie' : 'phys.spread.cfg.dot', { id: c.broker, value: label(c), major: maj }) : ''}>{c.differs ? '●' : '○'}</span>
            {/each}
            <span class="major" title={maj}>{maj}</span>
          </div>
        {/each}
      </div>
      {#if m.identical > 0}
        <p class="muted small" data-testid="spread-configs-others">{tn('phys.spread.cfg.others', m.identical, { n: num(m.identical) })}</p>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .cm h3 {
    font-size: var(--t3);
    margin: 0 0 var(--s2);
  }
  .scroll {
    overflow-x: auto;
  }
  .scroll.long {
    max-height: 22rem;
    overflow: auto;
  }
  .row {
    display: grid;
    gap: var(--s1);
    align-items: center;
    font-size: var(--t2);
    padding: var(--s1) 0;
    min-width: max-content;
  }
  .row.head {
    font-size: var(--t1);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
  }
  .key,
  .major {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .col,
  .dot {
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .col {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: var(--s1);
  }
  .dot {
    color: var(--muted);
  }
  .dot.on {
    color: var(--warn);
  }
  .same,
  .note {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
