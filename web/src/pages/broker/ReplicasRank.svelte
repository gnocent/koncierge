<script lang="ts">
  // The view "Classement" of the replicas of a broker: its topics, biggest first by default, each with a bar of its size, an arrow of what it gained
  // since yesterday and the micro-curve of what the topic is written (the topic's, not the broker's share of it). Read from what the collection kept.
  import { untrack } from 'svelte';
  import { api, type BrokerInside } from '../../lib/api';
  import { bytes, num } from '../../lib/format';
  import { exportName, save, toCSV, toJSON, type Envelope, type Format } from '../../lib/export';
  import { t } from '../../lib/i18n';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { router } from '../../lib/router.svelte';
  import { packets } from '../../lib/topics/series';
  import { tip } from '../../lib/tip';
  import Spark from '../../components/Spark.svelte';

  let { cluster, id, at, onpick }: { cluster: string; id: number; at: number | undefined; /** A topic chosen on its line: the page opens its detail. */ onpick?: (topic: string) => void } = $props();

  type Sort = 'size' | 'growth' | 'name';
  let sort = $state<Sort>('size');
  let desc = $state(true);

  const poll = new Poll();
  let disk = $state.raw<BrokerInside | null>(null);
  let gain = $state.raw<BrokerInside | null>(null);
  let series = $state.raw(new Map<string, { cells: (number | null)[]; from: number; step: number }>());

  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      poll.start(async (signal) => {
        const [r, g] = await Promise.all([api.brokerInside(c, b, { measure: 'disk', at: d }, signal), api.brokerInside(c, b, { measure: 'growth', at: d }, signal).catch(() => null)]);
        if (signal.aborted) return;
        disk = r;
        gain = g;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  interface Row {
    topic: string;
    bytes: number;
    share: number;
    growth: number | undefined;
    estimated: boolean;
  }
  const rows = $derived.by<Row[]>(() => {
    const grew = new Map((gain?.topics ?? []).map((x) => [x.topic, x.growth]));
    const lost = new Map((gain?.shrinking ?? []).map((x) => [x.topic, x.growth]));
    const out = (disk?.topics ?? []).map((x) => ({ topic: x.topic, bytes: x.bytes, share: x.share, growth: grew.get(x.topic) ?? lost.get(x.topic) ?? x.growth, estimated: !!x.estimated || !!disk?.estimated }));
    const dir = desc ? -1 : 1;
    const key = (r: Row) => (sort === 'size' ? r.bytes : r.growth ?? 0);
    return out.sort((a, b) => (sort === 'name' ? dir * a.topic.localeCompare(b.topic) : dir * (key(a) - key(b))) || a.topic.localeCompare(b.topic));
  });
  const top = $derived(Math.max(1, ...rows.map((r) => r.bytes)));

  // The curves of the rows: one `grid` call per packet of topics, never one per row.
  const names = $derived(rows.map((r) => r.topic));
  const win = $derived(router.query.get('win'));
  $effect(() => {
    const [ks, d, w, c] = [names, at, win, cluster];
    if (!ks.length) return;
    const ctl = new AbortController();
    untrack(() => {
      const { cols, step } = periodColumns(w);
      const to = d ?? Date.now();
      Promise.all(packets(ks).map((p) => api.grid(c, 'topic_end', { keys: p }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null))).then((grids) => {
        if (ctl.signal.aborted) return;
        const m = new Map<string, { cells: (number | null)[]; from: number; step: number }>();
        for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { cells: r.cells, from: g!.from, step: g!.step });
        series = m;
      });
    });
    return () => ctl.abort();
  });
  const sMax = $derived(Math.max(0, ...[...series.values()].flatMap((s) => s.cells.map((v) => v ?? 0))));

  const order = (s: Sort) => {
    if (sort === s) desc = !desc;
    else {
      sort = s;
      desc = s !== 'name';
    }
  };
  const arrow = (g: number | undefined) => (g === undefined ? '' : g > 0 ? '▲' : g < 0 ? '▼' : '■');
  const sign = (g: number) => `${g > 0 ? '+' : g < 0 ? '−' : ''}${bytes(Math.abs(g))}`;

  const out = (format: Format) => {
    if (!disk) return;
    const e: Envelope = {
      cluster,
      view: `broker-${id}-ranking`,
      at: at ?? Date.now(),
      filters: { broker: id, sort, order: desc ? 'desc' : 'asc' },
      items: rows.map((r) => ({ topic: r.topic, bytes: r.bytes, share_percent: r.share, growth_bytes: r.growth, estimated: r.estimated })),
    };
    save({ name: exportName(cluster, e.view, e.at, format), blob: new Blob([format === 'csv' ? toCSV(e) : toJSON(e)], { type: format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }) });
  };
</script>

<section class="panel zone" data-anchor="inside" data-testid="broker-rank" data-sort={sort} data-order={desc ? 'desc' : 'asc'}>
  <header>
    <h2>{t('phys.rep.rank.title')}</h2>
    <span class="spacer"></span>
    <button type="button" onclick={() => out('csv')} disabled={!disk} data-testid="broker-rank-csv">{t('phys.rep.rank.csv')}</button>
    <button type="button" onclick={() => out('json')} disabled={!disk} data-testid="broker-rank-json">{t('phys.rep.rank.json')}</button>
  </header>
  {#if !disk}
    {#if poll.status === 'failed'}
      <p class="failed" data-testid="broker-rank-failed">
        {t('inside.failed', { msg: poll.message })}
        <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
      </p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  {:else if !rows.length}
    <p class="muted" data-testid="broker-rank-none">{t('phys.rep.rank.none')}</p>
  {:else}
    <div class="line head" role="row">
      <button type="button" aria-pressed={sort === 'name'} onclick={() => order('name')} data-testid="broker-rank-sort-name">{t('phys.rep.rank.col.topic')}</button>
      <button type="button" aria-pressed={sort === 'size'} onclick={() => order('size')} data-testid="broker-rank-sort-size">{t('phys.rep.rank.col.size')}</button>
      <button type="button" aria-pressed={sort === 'growth'} onclick={() => order('growth')} data-testid="broker-rank-sort-growth">{t('phys.rep.rank.col.growth')}</button>
      <span>{t('phys.rep.rank.col.writes')}</span>
    </div>
    {#each rows as r (r.topic)}
      {@const s = series.get(r.topic)}
      <div class="line" data-testid="broker-rank-row" data-topic={r.topic} data-bytes={r.bytes}>
        <button type="button" class="name" onclick={() => onpick?.(r.topic)} data-testid="broker-rank-pick">{r.topic}</button>
        <span class="bar" use:tip={`${r.estimated ? '≈ ' : ''}${bytes(r.bytes)} · ${num(Math.round(r.share))} %`}><i style:width="{(r.bytes / top) * 100}%"></i></span>
        <span class="grow" class:up={(r.growth ?? 0) > 0} use:tip={r.growth === undefined ? t('phys.rep.rank.noGrowth') : sign(r.growth)} data-testid="broker-rank-growth">{arrow(r.growth)}</span>
        <span use:tip={t('phys.rep.rank.writesOf')}>{#if s}<Spark cells={s.cells} from={s.from} step={s.step} max={sMax} w={72} h={16} testid="broker-rank-spark" />{/if}</span>
      </div>
    {/each}
  {/if}
</section>

<style>
  header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .spacer {
    flex: 1;
  }
  .line {
    display: grid;
    grid-template-columns: minmax(8rem, 1.2fr) minmax(8rem, 2fr) 3rem 6rem;
    align-items: center;
    gap: var(--s3);
    padding: var(--s1) 0;
  }
  .head button {
    justify-self: start;
    font-size: var(--t1);
    text-align: left;
  }
  .head button[aria-pressed='true']::after {
    content: ' ↕';
  }
  .name {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-size: inherit;
    text-align: left;
    cursor: pointer;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .bar {
    display: block;
    height: var(--s2);
    background: var(--surface);
    border-radius: var(--r1);
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent);
    border-radius: var(--r1);
  }
  .grow {
    text-align: center;
    font-size: var(--t1);
    color: var(--muted);
  }
  .grow.up {
    color: var(--warn-ink);
  }
  .failed {
    color: var(--warn-ink);
  }
</style>
