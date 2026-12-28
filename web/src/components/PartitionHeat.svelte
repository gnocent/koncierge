<script lang="ts">
  // What each partition of a topic produced over the period of the band (v28): a row a partition, the columns of the period
  // (`periodColumns`), the rate in msg/s read by `grid`, each row on its own scale B (the cruising rate around the median of the row).
  // A topic of many partitions draws the 48 busiest and folds the others in one row. A row leads to its partition by its label.
  import { untrack } from 'svelte';
  import { api, type Grid } from '../lib/api';
  import { rateWords } from '../lib/flow';
  import { andBytes } from '../lib/volume';
  import { duration, num } from '../lib/format';
  import { cruiseScale, hourWhen, median, spanWords } from '../lib/heat';
  import { t, tn } from '../lib/i18n';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Rate from './Rate.svelte';
  import Heat, { type HeatBlock, type HeatRow, type Said } from './Heat.svelte';

  let {
    cluster,
    topic,
    keys,
    label: named,
    at,
    win,
    href,
    size,
  }: {
    /** The mean size of the messages of the topic: the bytes are said beside each rate. */
    size?: number;
    cluster: string;
    /** The partitions of this topic, or ... */
    topic?: string;
    /** ... the partitions named (`topic/partition`, the first the busiest, 200 at most), as the inside of a broker asks: a row is `topic · partition`, none is folded. */
    keys?: string[];
    /** What the grid is, in the words of its label (the topic by default). */
    label?: string;
    at: number | undefined;
    win: string | null;
    /** Where a partition opens. */
    href: (partition: number, topic: string) => string;
  } = $props();

  // The rows drawn at most, as in the other heatmaps; the rates are read at 1 min, once a minute is enough.
  const ROWS = 48;
  const EVERY_MS = 60_000;

  const poll = new Poll();
  let grid = $state.raw<Grid | null>(null);

  $effect(() => {
    const [c, tp, ks, d, w] = [cluster, topic, keys, at, win];
    untrack(() => {
      grid = null;
      const { cols, step } = periodColumns(w);
      if (ks && !ks.length) return;
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.grid(c, 'end', ks ? { keys: ks } : { topic: tp ?? '' }, to - cols * step * 1000, to, cols, d, signal);
          if (!signal.aborted) grid = r;
        },
        d === undefined,
        EVERY_MS,
      );
    });
    return () => poll.stop();
  });

  const mean = (cells: (number | null)[]) => {
    const v = cells.filter((x): x is number => x !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) / v.length : 0;
  };
  const parts = $derived(
    (grid?.rows ?? []).map((r) => ({ n: Number(r.key.slice(r.key.lastIndexOf('/') + 1)), topic: r.key.slice(0, r.key.lastIndexOf('/')), key: r.key, cells: r.cells, now: r.now ?? null })),
  );
  // Up to 48 rows, by number; beyond, the 48 busiest, the busiest first. Keys named: in the order given, none folded.
  const drawn = $derived(
    keys
      ? [...parts].sort((a, b) => keys.indexOf(a.key) - keys.indexOf(b.key))
      : parts.length <= ROWS
        ? [...parts].sort((a, b) => a.n - b.n)
        : [...parts].sort((a, b) => mean(b.cells) - mean(a.cells) || a.n - b.n).slice(0, ROWS),
  );
  const rest = $derived(parts.filter((p) => !drawn.includes(p)));
  // The maximum of the others in each column.
  const folded = $derived(
    rest.length
      ? Array.from({ length: grid?.cols ?? 0 }, (_, i) => {
          const v = rest.map((p) => p.cells[i]).filter((x): x is number => x !== null);
          return v.length ? Math.max(...v) : null;
        })
      : null,
  );

  const rowScale = (cells: (number | null)[]) => {
    const med = median(cells);
    return cruiseScale(med, t('pheat.median', { v: rateWords(med) }));
  };
  // The legend is read on a row: its middle says that the median is the one of the row.
  const scale = $derived(cruiseScale(0, t('pheat.medianRow')));
  // The median of each row, which the bubble of a cell compares the cell with.
  const medians = $derived(new Map<string, number>([...drawn.map((p) => [`p${keys ? p.key : p.n}`, median(p.cells)] as const), ['rest', median(folded ?? [])]]));

  // The greatest present figure of the folded rows, as their cells are the greatest of each column.
  const foldedNow = $derived.by(() => {
    const v = rest.map((p) => p.now).filter((x): x is number => x !== null);
    return v.length ? Math.max(...v) : null;
  });

  const rowOf = (key: string, label: string, title: string, aria: string, cells: (number | null)[], now: number | null, extra: Partial<HeatRow> = {}): HeatRow => {
    const measured = cells.some((v) => v !== null);
    return { key, label, title, aria, cells: measured ? cells : null, now, na: measured ? undefined : t('heat.noData'), value: now === null ? undefined : andBytes(rateWords(now), now, size), scale: measured ? rowScale(cells) : undefined, ...extra };
  };
  const blocks = $derived.by<HeatBlock[]>(() => {
    if (!grid || !parts.length) return [];
    const list = drawn.map((p) => {
      const named = keys ? t('inside.keyLabel', { topic: p.topic, p: p.n }) : '';
      return rowOf(`p${keys ? p.key : p.n}`, keys ? named : t('pheat.partLabel', { p: p.n }), keys ? named : t('pheat.part', { p: p.n }), keys ? named : t('pheat.row', { p: p.n }), p.cells, p.now, { href: href(p.n, p.topic) });
    });
    if (folded) list.push(rowOf('rest', tn('pheat.others', rest.length), t('pheat.fold', { n: num(rest.length) }), t('pheat.fold', { n: num(rest.length) }), folded, foldedNow, { fold: true }));
    return [{ key: 'all', rows: list }];
  });

  function describe(row: HeatRow, i: number, v: number): Said {
    const med = medians.get(row.key) ?? 0;
    const gap = med > 0 ? `${v >= med ? '+' : '−'}${num(Math.round((Math.abs(v - med) / med) * 100))} %` : '';
    return { title: row.title, when: hourWhen(grid?.from ?? 0, grid?.step ?? 3600, i), value: `${andBytes(rateWords(v), v, size)}${gap ? ` · ${t('pheat.gap', { gap })}` : ''}` };
  }
  // 7 and 15 days: the series by partition are kept 72 h, so the first columns have nothing.
  const long = $derived(win === '7d' || win === '15d');
  const measured = $derived(parts.some((p) => p.cells.some((v) => v !== null)));
</script>

<figure class="cmp" data-testid="partition-heat" data-rows={drawn.length} data-others={rest.length}>
  <figcaption>
    <CurveIcon name="messages" />
    <span><Rate gesture="produced" text={t('pheat.title')} /></span>
    <span class="muted small">{#if grid}{t('pheat.note', { step: duration(grid.step * 1000), span: spanWords(grid.cols * grid.step) })}{/if}</span>
  </figcaption>
  {#if poll.status === 'failed' && !grid}
    <p class="muted none">{t('common.error', { msg: poll.message })}</p>
  {:else if !grid}
    <p class="muted loading none">{t('common.loading')}</p>
  {:else if !measured}
    <p class="muted none" data-testid="partition-heat-none">{t('curve.none')}</p>
  {:else}
    <Heat
      {blocks}
      {scale}
      from={grid.from}
      step={grid.step}
      hours={grid.cols}
      label={named ?? t('pheat.label', { topic: topic ?? '' })}
      legend={t('pheat.legend')}
      valueSaid={t('pheat.said')}
      {describe}
      noHistoryText={(n) => `${t('pheat.noHistory', { d: duration(n * grid!.step * 1000) })}${long ? ` · ${t('pheat.kept')}` : ''}`}
      testid="heat-partitions"
      labelRem={keys ? 14 : 6.5}
      valueRem={6.2} />
    <p class="muted small said" data-testid="partition-heat-said">
      {rest.length ? t('pheat.some', { drawn: num(drawn.length), total: num(parts.length) }) : tn('pheat.all', parts.length)}
      {#if rest.length}{t('pheat.foldSaid', { n: num(rest.length) })}{/if}
    </p>
  {/if}
</figure>

<style>
  .cmp {
    margin: 0;
    min-width: 0;
  }
  figcaption {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
    font-weight: 600;
    font-size: var(--t2);
  }
  figcaption .muted {
    font-weight: 400;
  }
  .said {
    margin: var(--s2) 0 0;
  }
  .none {
    margin: var(--s1) 0;
  }
</style>
