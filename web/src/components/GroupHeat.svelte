<script lang="ts">
  // The lag of the partitions that a group has on a topic, over the period of the band of the time (page of a group, view History):
  // the columns of the period (lib/period.ts), the greatest lag of the partition in each. The colour is the lag in time, the lag
  // over the rate at which the group reads (lib/lagtime.ts): its usual when it is served, the mean of the period otherwise.
  // One topic at a time, the most behind by default, in the address (heat=): a group may read thousands, so the blocks
  // are the few that are most behind, and the one the address names. The 48 partitions that were most late are drawn,
  // the others folded in a row of their own, which says that no other partition goes above it only when all were read.
  import { untrack } from 'svelte';
  import { api, type GroupUsual, type LagGrid } from '../lib/api';
  import { duration, num } from '../lib/format';
  import { delayScale, hourWhen, lastValue, spanWords, zeroScale } from '../lib/heat';
  import { t, tn } from '../lib/i18n';
  import { clockWord } from '../lib/localDate';
  import { lagSeconds, readRef } from '../lib/lagtime';
  import { periodColumns, type Band } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { crossingParams } from '../lib/crossing-places';
  import Blocks from './Blocks.svelte';
  import Icon from './Icon.svelte';
  import Heat, { type HeatBlock, type HeatRow, type Said } from './Heat.svelte';
  import { windowMs } from './TimeBand.svelte';

  let {
    cluster,
    base,
    name,
    at,
    topics,
    usual,
    reads,
    bands,
  }: {
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    topics: string[];
    /** What the group usually reads (served live only), and what it reads now of each topic: the rate its lag is converted at. */
    usual?: GroupUsual;
    reads?: { topic: string; rate?: number }[];
    /** The rebalances of the group over the period, marked over every row (lib/rebalances.ts). */
    bands?: Band[];
  } = $props();

  // The blocks of topics: this many of the most behind.
  const SHOWN = 8;
  // The hours are slow: once a minute is plenty.
  const EVERY_MS = 60_000;

  const poll = new Poll();
  let grid = $state.raw<LagGrid | null>(null);
  let order = $state<'lag' | 'num'>('lag');

  const win = $derived(router.query.get('win'));
  const asked = $derived(router.query.get('heat'));
  const topic = $derived(asked && topics.includes(asked) ? asked : (topics[0] ?? ''));
  const shown = $derived(topics.slice(0, SHOWN).includes(topic) ? topics.slice(0, SHOWN) : [...topics.slice(0, SHOWN - 1), topic]);

  $effect(() => {
    const [c, g, tp, d, w] = [cluster, name, topic, at, win];
    if (!tp) return;
    untrack(() => {
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.lagGrid(c, g, tp, d, signal, { from: to - windowMs(w), to, cols: periodColumns(w).cols, rates: 'read' });
          if (!signal.aborted) grid = r;
        },
        d === undefined,
        EVERY_MS,
      );
    });
    return () => poll.stop();
  });

  // The answer is of the topic asked: between two topics the last one stays in place of a flash.
  const current = $derived(grid && grid.topic === topic ? grid : null);
  const rows = $derived(current?.rows ?? []);
  const peak = $derived(Math.max(0, ...rows.map((r) => r.max), ...(current?.rest?.cells ?? []).map((v) => v ?? 0)));
  const allZero = $derived(!!current && rows.length > 0 && peak === 0);

  // The rate that the lag is converted at: what the group reads of this topic, shared among the partitions it has a lag on.
  const share = $derived.by(() => {
    const total = (reads ?? []).reduce((a, r) => a + (r.rate ?? 0), 0);
    return total > 0 ? (reads?.find((r) => r.topic === topic)?.rate ?? 0) / total : undefined;
  });
  const ref = $derived(current ? readRef({ usual: share === undefined ? undefined : usual, share, period: current.read_rate }) : null);
  const perPartition = $derived(ref && current && current.measured > 0 ? ref.rate / current.measured : 0);
  const scale = $derived(perPartition > 0 && !allZero ? delayScale(perPartition) : zeroScale());

  const oneDecimal = (v: number) => num(Math.round(v * 10) / 10);
  /** A column of the period: «15 min», «2 h». */
  const colWords = (step: number) => (step >= 3600 && step % 3600 === 0 ? `${step / 3600} h` : duration(step * 1000));
  /** Columns without history, as a duration: whole hours from two hours. */
  const lostWords = (n: number) => (n * (current?.step ?? 0) >= 7200 ? `${Math.floor((n * (current?.step ?? 0)) / 3600)} h` : duration(n * (current?.step ?? 0) * 1000));
  const span = $derived(current ? spanWords(current.hours * current.step) : '');

  /** The lag of the latest hour that has a measure: the value at the right of the row. */
  const latest = (cells: (number | null)[]): string | undefined => {
    const v = lastValue(cells);
    return v === undefined ? undefined : t('heat.lag.short', { n: num(v) });
  };

  const blocks = $derived.by<HeatBlock[]>(() => {
    if (!current || !rows.length) return [];
    const sorted = order === 'lag' ? rows : [...rows].sort((a, b) => a.partition - b.partition);
    // Without a rate to divide by there is no lag in time: the rows are grey, with their word. A lag of 0 is a delay of 0 at any rate.
    const known = perPartition > 0 || allZero;
    const na = t('heat.lag.na');
    const list: HeatRow[] = sorted.map((r) => ({ key: `p${r.partition}`, label: `p${r.partition}`, title: t('heat.lag.part', { p: r.partition }), aria: t('heat.lag.row', { p: r.partition }), cells: known ? r.cells : null, na: known ? undefined : na, value: known ? latest(r.cells) : undefined }));
    if (current.rest) {
      list.push({ key: 'rest', label: `+${num(current.rest.count)}`, title: t('heat.lag.foldRow', { n: num(current.rest.count) }), aria: t('heat.lag.foldRow', { n: num(current.rest.count) }), cells: known ? current.rest.cells : null, na: known ? undefined : na, value: known ? latest(current.rest.cells) : undefined, fold: true });
    }
    return [{ key: 'all', rows: list }];
  });

  function describe(row: HeatRow, i: number, v: number): Said {
    const secs = lagSeconds(v, perPartition);
    return { title: row.title, when: hourWhen(current?.from ?? 0, current?.step ?? 3600, i), value: secs === null ? t('heat.lag.value', { v: num(v) }) : t('heat.lag.valueTime', { v: num(v), d: duration(secs * 1000) }) };
  }

  const drawn = $derived(rows.length);
  const unread = $derived(current ? current.partitions - current.read : 0);
  // All the partitions: the table of the crossing of the group and the topic, which gives each its two micro-curves.
  const all = $derived(href(`${base}/g/${enc(name)}/t/${enc(topic)}`, { ...crossingParams('partitions', true), at: router.query.get('at'), win: router.query.get('win') }));
  const choices = $derived(shown.map((tp) => ({ value: tp, text: tp })));
  const orders = $derived([
    { value: 'lag' as const, text: t('heat.lag.orderLag') },
    { value: 'num' as const, text: t('heat.lag.orderNum') },
  ]);
</script>

{#if topics.length}
  <section class="panel zone heat" aria-label={t('heat.lag.title')} data-testid="group-heat" data-topic={topic}>
    <header>
      <h2>{t('heat.lag.title')}</h2>
      <span class="muted small">{t('heat.lag.note', { clock: clockWord(), step: colWords(current?.step ?? periodColumns(win).step), span: span || spanWords(periodColumns(win).cols * periodColumns(win).step) })}</span>
    </header>
    <div class="bar">
      <Blocks label={t('heat.lag.topic')} {choices} value={topic} onchange={(v) => router.set({ heat: v === topics[0] ? null : v })} name="heat-topic" note={topics.length > shown.length ? t('heat.lag.moreTopics', { shown: shown.length, total: num(topics.length) }) : undefined} />
      <Blocks label={t('heat.lag.order')} choices={orders} value={order} onchange={(v) => (order = v)} name="heat-order" />
    </div>
    {#if poll.status === 'failed' && !current}
      <p class="muted none" data-testid="heat-error">{t('common.error', { msg: poll.message })}</p>
    {:else if !current}
      <p class="muted loading none">{t('common.loading')}</p>
    {:else if !rows.length}
      <p class="muted none" data-testid="heat-none">{t('heat.lag.none', { n: num(current.partitions) })}</p>
    {:else}
      {#if allZero}<p class="msg" data-testid="heat-zero">{t('heat.lag.zero', { n: num(current.measured) })}</p>{/if}
      <Heat
        {blocks}
        {scale}
        {bands}
        from={current.from}
        step={current.step}
        hours={current.hours}
        label={t('heat.lag.label', { topic })}
        legend={t('heat.lag.legend')}
        {describe}
        noHistoryText={(n) => t('heat.noHistory.span', { d: lostWords(n) })}
        testid="heat-lag"
        valueRem={6.5} />
      <p class="muted small said" data-testid="heat-said">
        {t('heat.lag.said', { shown: num(drawn), total: num(current.measured), span })}
        {#if current.rest}
          {current.complete ? t('heat.lag.foldAll', { n: num(current.rest.count) }) : t('heat.lag.foldPart', { n: num(current.rest.count), read: num(current.read), total: num(current.partitions) })}
        {/if}
        {#if !current.complete}<span data-testid="heat-partial">{t('heat.lag.partial', { read: num(current.read), total: num(current.partitions), unread: num(unread) })}</span>{/if}
        {#if ref && perPartition > 0}
          <span data-testid="heat-ref" data-source={ref.source}>{t(ref.source === 'usual' ? 'heat.lag.refUsual' : 'heat.lag.refMean', { rate: oneDecimal(ref.rate), per: oneDecimal(perPartition) })}</span>
        {:else}
          <span data-testid="heat-ref">{t('heat.lag.noRate')}</span>
        {/if}
        {#if current.partitions > current.measured}{tn('heat.lag.unmeasured', current.partitions - current.measured)}{/if}
        <a href={all} data-testid="heat-all"><Icon name="list" size={13} /> {t('heat.lag.all')}</a>
      </p>
    {/if}
  </section>
{/if}

<style>
  .heat header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .bar {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0 var(--s2);
  }
  .msg {
    margin: var(--s1) 0;
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--glass);
    font-size: var(--t1);
  }
  .said {
    margin: var(--s2) 0 0;
  }
  .none {
    margin: var(--s1) 0;
  }
</style>
