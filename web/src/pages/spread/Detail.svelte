<script lang="ts">
  import type { Way } from '../../lib/ways';
  // The broker of the column: what sets it apart beside what its neighbours hold, the partitions it comes from, and the ways out.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api, type ConfigGaps, type ReplicaSummary } from '../../lib/api';
  import { bytes, fullRate, num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { enc, href, router } from '../../lib/router.svelte';
  import { COLUMNS, counted, evolutionQuery, gapText, isFlow, measureWord, range, type Column, type Line, type SpreadFacts } from './facts';

  let {
    facts,
    line,
    onclose,
    gaps,
    cluster,
    base,
    at,
    keep,
    ontop,
    say,
  }: {
    facts: SpreadFacts;
    line: Line;
    gaps: ConfigGaps | null;
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** Told the topic of the heaviest partition of the broker once read. */
    ontop?: (id: number, topic: string | undefined) => void;
    say: (m: Column, v: number | undefined) => string;
    /** Gives the column back; absent when nothing was chosen. */
    onclose?: () => void;
  } = $props();

  const gone = $derived(line.state === 'lost' || line.state === 'fenced');
  // What it stands out on; a broker in the norm says all it holds.
  const shown = $derived.by(() => {
    const out = COLUMNS.filter((m) => line.cells[m]?.out);
    return out.length ? out : COLUMNS.filter((m) => line.cells[m]);
  });
  const measure = $derived(facts.worst?.id === line.id ? facts.worst.measure : shown[0]);
  const by = $derived(measure === 'disk' ? ('size' as const) : measure === 'cpu' || (measure && isFlow(measure)) ? ('rate' as const) : undefined);

  const floor = (m: Column) => (line.cells[m]?.partial ? t('spreadScreen.floor', { v: say(m, line.cells[m]!.value) }) : say(m, line.cells[m]?.value));
  const rows = $derived.by(() => {
    if (gone) {
      return [
        ...(line.lost_since ? [{ label: t('spreadScreen.detail.since'), value: timeOfDay(line.lost_since) }] : []),
        { label: t('spreadScreen.detail.machine'), value: line.machine },
      ];
    }
    const of = measure ? range(counted(facts.racks.flatMap((r) => r.lines), measure)) : undefined;
    const value = measure ? line.cells[measure]?.value : undefined;
    const gap = of && value !== undefined && line.state === 'ok' ? gapText(value, of.mean) : undefined;
    const around = of && measure
      ? [
          { label: t('spreadScreen.detail.mean'), value: say(measure, of.mean), testid: 'spread-mean' },
          { label: t('spreadScreen.detail.range'), value: t('spreadScreen.detail.rangeText', { min: say(measure, of.min), max: say(measure, of.max) }), testid: 'spread-range' },
          ...(gap ? [{ label: t('spreadScreen.detail.gap'), value: gap, testid: 'spread-gap' }] : []),
        ]
      : [];
    return [...shown.map((m) => {
      const median = facts.cols.find((c) => c.id === m)?.measure?.median;
      return { label: t(`spreadScreen.col.${m}`), value: median === undefined ? floor(m) : `${floor(m)} (${say(m, median)})`, whole: false };
    }), ...around];
  });
  const habit = $derived(measure ? line.cells[measure]?.habit : undefined);

  let top = $state.raw<NonNullable<ReplicaSummary['top']>>([]);
  $effect(() => {
    const [c, id, what, d] = [cluster, line.id, gone ? undefined : by, at];
    top = [];
    if (!what) return;
    const stop = new AbortController();
    api.brokerReplicas(c, id, { at: d, brief: true, top: 3, by: what }, stop.signal).then(
      (r) => {
        top = (r.summary.top ?? []).filter((p) => p.by === (what === 'size' ? 'size' : 'produced')).slice(0, 3);
        ontop?.(id, top[0]?.topic);
      },
      () => {},
    );
    return () => stop.abort();
  });
  const most = $derived(Math.max(...top.map((p) => p.value)));

  // The longest word of a name tells it in the column; the whole name when two topics would read alike.
  const word = (topic: string) => topic.split('.').reduce((a, w) => (w.length > a.length ? w : a), '');
  const short = (topic: string) => (top.some((p) => p.topic !== topic && word(p.topic) === word(topic)) ? topic : word(topic));

  const keys = $derived(
    (gaps?.gaps ?? []).flatMap((g) =>
      g.differ.filter((p) => p.broker === line.id).map((p) => ({ key: g.key, value: p.absent ? t('spreadScreen.detail.unset') : p.value, usual: g.majority_absent || !g.majority ? t('spreadScreen.detail.unset') : g.majority })),
    ),
  );

  const links = $derived.by(() => {
    // The broker and its replicas are said by the box under the column.
    if (gone) return [{ href: keep(`${base}/m/${enc(line.machine)}`) }];
    const out: Way[] = [];
    if (keys.length) out.push({ href: keep(`${base}/checks`, { control: 'broker_config_differs' }) });
    if (measure) out.push({ href: href(base, { at: router.query.get('at'), win: router.query.get('win'), ...evolutionQuery(measure) }), more: t('spreadScreen.detail.evolution') });
    return out;
  });
  const actions = $derived(!gone && facts.worst?.id === line.id && at === undefined ? [{ text: t('spreadScreen.detail.rebalance'), onclick: () => router.go(keep(`${base}/moves`)) }] : []);
</script>

{#snippet below()}
  {#if habit && measure}<p class="note">{tn('spreadScreen.detail.habit', habit.days, { v: say(measure, habit.value) })}</p>{/if}
  {#if top.length}
    <div data-testid="spread-from">
      <h5>{t('spreadScreen.detail.from')}</h5>
      <p class="note">{t(`spreadScreen.detail.top.${by ?? 'rate'}`)}</p>
      {#each top as p (`${p.topic}-${p.partition}`)}
        <p class="from">
          <span class="name" use:tip={p.topic}>{short(p.topic)}</span><span>p{p.partition}</span>
          <span><i style:width="{(p.value / most) * 100}%"></i></span>
          <b>{by === 'size' ? bytes(p.value) : t('spreadScreen.detail.msg', { v: fullRate(p.value) })}</b>

        </p>
      {/each}
    </div>
  {/if}
  {#each keys as k (k.key)}
    <p class="key"><b>{k.key}</b><span class="note">{t('spreadScreen.detail.elsewhere', { v: k.value, usual: k.usual })}</span></p>
  {/each}
{/snippet}

{#snippet box()}
  <Around {cluster} target={{ kind: 'broker', ids: [line.id] }} {keep} {at} extra={links} testids={{ replicasTestid: 'spread-open-replicas' }} />
{/snippet}

<div data-testid="spread-detail">
  <ObjectDetail icon="broker" title={gone ? t('spreadScreen.detail.lost', { id: line.id }) : t('spreadScreen.fig.broker', { id: line.id })} {rows} links={[]} {actions} {below} around={box} {onclose} closeTestid="spread-detail-close" />
</div>

<style>
  h5 {
    margin: var(--s3) 0 0;
    font-size: var(--t2);
  }
  .note {
    display: block;
    margin: var(--s1) 0 var(--s2);
    color: var(--muted);
  }
  .from {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto 40px auto;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s1);
  }
  .name {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .from b {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .from i {
    display: block;
    height: 6px;
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 18%, var(--surface)), color-mix(in srgb, var(--warn) 55%, var(--surface)));
    border-top: 1px solid var(--warn);
  }
  .key {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
</style>
