<script lang="ts">
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  // The panel of the partitions: a box each with its day up to 60, a cell each beyond; the one pointed says who reads it, and where.
  import type { LogPartition } from '../../../lib/api/messages';
  import type { PartitionInfo, TopicTimeline } from '../../../lib/api/topics';
  import { num, rate, locale } from '../../../lib/format';
  import { AGE_STEPS } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { go, NO_FILTER } from '../../../lib/messages/address';
  import { router } from '../../../lib/router.svelte';
  import { BOXES, paramOf, PER_ROW, typedParts } from './partitions';
  import { dateAt, dayOf, fromDate, shapeOf } from './what';
  import { reading } from '../../../lib/readout';
  import { andBytes } from '../../../lib/volume';
  import { dayRead } from '../../../components/messages/dayRead';

  let { groupsMissing, log, leaders, timeline, chosen, mean, onnone }: {
    /** Some consumer groups did not answer. */
    groupsMissing: boolean;
    log: LogPartition[];
    /** Null while asked. */
    leaders: PartitionInfo[] | null;
    timeline: TopicTimeline | null | false;
    chosen: Set<number>;
    /** The mean size of a message of the topic: the bytes are said beside the rate of a partition. */
    mean?: number;
    /** Nothing ticked: the address cannot say it, the screen holds it. */
    onnone: (none: boolean) => void;
  } = $props();

  const ids = $derived(log.map((p) => p.partition));
  const many = $derived(ids.length > BOXES);
  function set(next: Set<number>) {
    const param = paramOf(next, ids);
    onnone(param === null);
    // An offset belongs to the partition it was said for.
    if (param !== null) router.set({ partition: param, offset: null, around: null, before: null, after: null, until_offset: null, cursor: null, wait: 1 }, false);
  }
  function toggle(p: number) {
    const next = new Set(chosen);
    if (!next.delete(p)) next.add(p);
    set(next);
  }

  let typed = $state('');
  let unknown = $state('');
  function apply() {
    const r = typedParts(typed, leaders ?? ids.map((id) => ({ id, leader: -1 }) as PartitionInfo));
    unknown = 'unknown' in r ? r.unknown : '';
    if ('chosen' in r && r.chosen.length) set(new Set(r.chosen));
  }

  let over = $state<number | null>(null);
  const pointed = $derived(over ?? ids.find((p) => chosen.has(p)) ?? ids[0]);
  const here = $derived(log.find((p) => p.partition === pointed));
  const leader = $derived(leaders?.find((p) => p.id === pointed)?.leader);

  // The rate of each partition over the day, and the most of any step, which all the small curves share.
  const days = $derived(new Map(timeline ? timeline.items.map((i) => [i.partition, dayOf(timeline, new Set([i.partition]))]) : []));
  const top = $derived(Math.max(1, ...(timeline ? timeline.items.flatMap((i) => i.produced.map((v) => v ?? 0)) : [])));
  const rateOf = (p: number) => {
    const d = days.get(p);
    const known = d?.total.filter((v) => v !== null).length ?? 0;
    return d && known ? d.produced / ((known * d.step) / 1000) : null;
  };
  const most = $derived(Math.max(1e-9, ...ids.map((p) => rateOf(p) ?? 0)));
  const lateOf = (p: LogPartition) => (p.groups ?? []).some((g) => (g.behind ?? 0) >= AGE_STEPS[0] * 1000);
  const late = $derived(log.filter(lateOf).length);

  // A curve in a box of 100 by 40, against `top` when one is given: a line from step to step, broken where nothing was collected.
  function curve(p: number, shared?: number) {
    const d = days.get(p);
    if (!d) return [];
    const most = shared ?? Math.max(1, ...d.total.map((v) => v ?? 0));
    const step = 100 / Math.max(1, d.total.length - 1);
    const runs: [number, number][][] = [[]];
    d.total.forEach((v, k) => (v === null ? runs.push([]) : runs[runs.length - 1].push([k * step, 40 - (v / most) * 36])));
    return runs
      .filter((r) => r.length)
      .map((r) => {
        const line = `M${r.map(([x, y]) => `${x.toFixed(1)} ${y.toFixed(1)}`).join('L')}`;
        return { line, area: `${line}L${r[r.length - 1][0].toFixed(1)} 40L${r[0][0].toFixed(1)} 40Z` };
      });
  }
  /** The messages of a partition at the column under the pointer; the click stays that of its box. */
  const read = (p: number) => {
    const d = days.get(p);
    return { n: d?.total.length ?? 0, x0: 0, x1: 100, read: (i: number) => (d ? dayRead(d, `p${p}`)(i) : null) };
  };
  // One decimal below ten, « 1,0 » included: the figures of a column line up.
  const speed = (r: number) => (r < 10 ? r.toLocaleString(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) : rate(r));

  function choose(e: MouseEvent) {
    const d = days.get(pointed);
    if (!d) return;
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const at = dateAt(d, e.clientX - box.left, box.width);
    if (at !== null) router.set({ ...fromDate(at), partition: pointed }, false);
  }
</script>

{#snippet day(p: number, shared: number | undefined)}
  {#each curve(p, shared) as run (run.line)}
    <path class="area" d={run.area} /><path class="line" d={run.line} data-curve="produced" />
  {/each}
{/snippet}

<div class="parts">
  <div class="row">
    <button type="button" class="block" aria-pressed={chosen.size === ids.length} onclick={() => set(new Set(ids))} data-testid="messages-parts-all">{chosen.size === ids.length ? '✓ ' : ''}{t('mread.pick.all')}</button>
    <button type="button" class="block" aria-pressed={!chosen.size} onclick={() => set(new Set())} data-testid="messages-parts-none">{t('mread.pick.none')}</button>
    <label class="find"><svg width="15" height="15" aria-hidden="true"><DrawPicto name="magnifier" x={0} y={0} size={15} /></svg>
      <input autocomplete="off" bind:value={typed} placeholder={t('mread.pick.ph')} aria-label={t('mread.pick.ph')} onkeydown={(e) => e.key === 'Enter' && !e.ctrlKey && (e.preventDefault(), apply())} data-testid="messages-parts-typed" />
    </label>
    <span class="muted">{t(many ? 'mread.pick.cells' : 'mread.pick.boxes')}</span>
    {#if unknown}<span class="bad" role="alert" data-testid="messages-parts-unknown">{t('mread.pick.unknown', { what: unknown })}</span>{/if}
    {#if late}<span class="late">{tn('mread.pick.late', late)}</span>{/if}
  </div>

  <div class="body">
    {#if many}
      <div class="grid" style:--per={PER_ROW} data-testid="messages-parts-grid">
        {#each log as p, i (p.partition)}
          {#if i % PER_ROW === 0}<span class="rank muted">p{p.partition}</span>{/if}
          <button type="button" class="cell" class:late={lateOf(p)} class:on={p.partition === pointed} aria-pressed={chosen.has(p.partition)} aria-label={`p${p.partition}`} title={`p${p.partition}${rateOf(p.partition) === null ? '' : ` · ${andBytes(`${speed(rateOf(p.partition)!)} msg/s`, rateOf(p.partition), mean)}`}`} style:--k={`${Math.round(8 + 62 * ((rateOf(p.partition) ?? 0) / most))}%`} onfocus={() => (over = p.partition)} onpointerenter={() => (over = p.partition)} onclick={() => toggle(p.partition)} data-testid={`messages-part-${p.partition}`}></button>
        {/each}
      </div>
    {:else}
      <div class="boxes" data-testid="messages-parts-boxes">
        {#each ids as p (p)}
          {@const r = rateOf(p)}
          <button type="button" class="box" class:on={p === pointed} aria-pressed={chosen.has(p)} onfocus={() => (over = p)} onpointerenter={() => (over = p)} onclick={() => toggle(p)} data-testid={`messages-part-${p}`}>
            <span class="tick" aria-hidden="true">{chosen.has(p) ? '✓' : ''}</span><b>p{p}</b><span class="muted rate">{r === null ? '—' : speed(r)}</span>
            <svg viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true" use:reading={read(p)}>{@render day(p, top)}</svg>
          </button>
        {/each}
      </div>
    {/if}

    {#if here}
      <aside data-testid="messages-part-pointed">
        <p class="head"><b>p{pointed}</b><span class="muted">{leader === undefined || leader < 0 ? '' : t('mread.pick.broker', { n: leader })}</span></p>
        <p class="muted">{here.start === undefined || here.end === undefined ? '—' : tn('mread.pick.messages', here.end - here.start, { n: num(here.end - here.start) })}{rateOf(pointed) === null ? '' : `, ${andBytes(`${speed(rateOf(pointed)!)} msg/s`, rateOf(pointed), mean)}`}</p>
        {#if days.get(pointed)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (the date field of the other panel says the same by the keyboard) -->
          <svg class="big" viewBox="0 0 100 40" preserveAspectRatio="none" onclick={choose} use:reading={read(pointed)}>{@render day(pointed, undefined)}</svg>
          <p class="muted small">{t('mread.pick.day')}</p>
        {/if}
        <p><b>{t('mread.pick.where')}</b></p>
        {#if groupsMissing}<p class="muted small" data-testid="messages-groups-missing">{t('mread.top.groupsMissing')}</p>{/if}
        {#each (here.groups ?? []).slice(0, 3) as g (g.group)}
          <div class="group">
            <b><svg width="16" height="16" aria-hidden="true"><DrawPicto name="people" x={0} y={0} size={16} /></svg> {g.group}</b>
            <span class:bad={(g.behind ?? 0) >= AGE_STEPS[1] * 1000} class:warn={(g.behind ?? 0) >= AGE_STEPS[0] * 1000}>{t('mread.pick.lag', { n: g.lag === undefined ? '–' : num(g.lag) })}</span>
            <button type="button" class="link" onclick={() => go(pointed!, g.offset, NO_FILTER)}>{t('mread.pick.readThere')}</button>
          </div>
        {:else}
          <p class="muted">{t('mread.pick.nobody')}</p>
        {/each}
      </aside>
    {/if}
  </div>
</div>

<style>
  .parts {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .find {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .find input {
    border: 0;
    background: none;
  }
  .row input {
    width: 17rem;
  }
  .block {
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
  }
  .block[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  span.late {
    margin-left: auto;
    padding: var(--s1) var(--s3);
    border: 1.6px solid var(--bad);
    border-radius: var(--r2);
  }
  .body {
    display: flex;
    align-items: stretch;
    gap: var(--s3);
  }
  .boxes,
  .grid {
    flex: 1;
    min-width: 0;
    display: grid;
    align-content: start;
  }
  .boxes {
    grid-template-columns: repeat(auto-fill, minmax(min(118px, 100%), 1fr));
    gap: var(--s2);
  }
  .box {
    display: grid;
    grid-template-columns: auto auto 1fr;
    align-items: center;
    gap: var(--s1) var(--s2);
    min-height: 84px;
    padding: var(--s2) var(--s2) var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  .box.on {
    border: 2px solid var(--accent);
  }
  .box svg {
    grid-column: 1 / -1;
    width: 100%;
    height: 44px;
  }
  .rate {
    text-align: right;
  }
  .tick {
    width: 14px;
    height: 14px;
    border: 1.4px solid var(--accent);
    border-radius: var(--r1);
    background: var(--accent-soft);
    color: var(--accent);
    font-size: var(--t1);
    line-height: 12px;
    text-align: center;
  }
  .grid {
    grid-template-columns: auto repeat(var(--per), minmax(0, 1fr));
    grid-auto-rows: 24px;
    gap: var(--s1);
  }
  .rank {
    grid-column: 1;
    padding-right: var(--s1);
    font-size: var(--t1);
    text-align: right;
  }
  .cell {
    min-width: 0;
    min-height: 0;
    padding: 0;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--series-1) var(--k), var(--surface));
  }
  .cell[aria-pressed='false'] {
    border-style: dashed;
    background: var(--surface);
  }
  .cell.late {
    border: 2.4px solid var(--bad);
  }
  .cell.on {
    border: 3px solid var(--accent);
  }
  .area {
    fill: var(--series-1);
    fill-opacity: 0.28;
  }
  .line {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.4;
    vector-effect: non-scaling-stroke;
  }
  aside {
    flex: none;
    width: 290px;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 2px solid var(--accent);
    border-radius: var(--r2);
    background: var(--accent-soft);
  }
  .head {
    display: flex;
    justify-content: space-between;
  }
  .big {
    width: 100%;
    height: 70px;
    cursor: pointer;
  }
  .group {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    overflow-wrap: anywhere;
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-weight: 600;
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad);
  }
  .small {
    font-size: var(--t1);
  }
  p {
    margin: 0;
  }
  @media (max-width: 900px) {
    .body {
      flex-direction: column;
    }
    aside {
      width: auto;
    }
    .grid {
      --per: 25;
      grid-auto-rows: 18px;
      gap: 0;
    }
  }
</style>
