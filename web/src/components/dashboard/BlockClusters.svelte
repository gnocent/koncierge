<script lang="ts">
  // The body of a block of the form cluster_state: a row per cluster, as the fleet shows it (miniature, counts by level, main cause,
  // freshness). An unreachable cluster is grey and dated; a cluster the caller no longer sees says only that it is not accessible.
  import type { DashboardClusterRow } from '../../lib/api';
  import { clusterShortNames } from '../../lib/dashboardNames';
  import { fitClusterRow, fitMiniature, fitRows } from '../../lib/dashboardFit';
  import { fitLines, fitMiddle } from '../../lib/fitText';
  import { mainCause } from '../../lib/fleetCause';
  import { isLostState } from '../../lib/fleetSummary';
  import { ageText } from '../../lib/healthText';
  import { t, tn, type PluralKey } from '../../lib/i18n';
  import { issueTitle } from '../../lib/issues';
  import { tip } from '../../lib/tip';
  import ClusterMiniature from '../fleet/ClusterMiniature.svelte';

  let { rows }: { rows: DashboardClusterRow[] } = $props();

  // The worst level that has problems, with its count (the mockup: one pill, the cause under it); none: nothing to report.
  const worstOf = (c: { severe: number; warn: number; info: number; upcoming: number }) =>
    (['severe', 'warn', 'info', 'upcoming'] as const).map((level) => ({ level, n: c[level] })).find((l) => l.n > 0);
  // The rows share the height of the body (pitch = height / rows, 28 px at least, no maximum); the name and the figures grow with the row (12 to 24 px, by steps; the phrase takes the last step when the row is tall).
  // What does not fit is cut from the end and said in a last row « + N autres ».
  const GAP = 4;
  const MIN = 28;
  let h = $state(0);
  let w = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily;
  });
  const ROW_PX = [12, 15, 18, 24, 24];
  const SEC_PX = [12, 13, 15, 18, 24];
  const fit = $derived(fitRows(h, rows.length, MIN, 0));
  const rowH = $derived(Math.max(MIN, fit.pitch) - GAP);
  const size = $derived(rowH < 44 ? 0 : rowH < 60 ? 1 : rowH < 80 ? 2 : rowH < 170 ? 3 : 4);
  // The phrase is shortened to the lines its box has (the box is as high as these lines, so that nothing is hidden by it).
  function lines(node: HTMLElement, p: { text: string; lines: number; font: string }) {
    let cur = p;
    const run = () => (node.textContent = fitLines(cur.text, node.clientWidth, cur.font, cur.lines));
    const ro = new ResizeObserver(run);
    ro.observe(node);
    run();
    return {
      update(n: typeof p) {
        cur = n;
        run();
      },
      destroy: () => ro.disconnect(),
    };
  }
  const shorts = $derived(clusterShortNames(rows.flatMap((r) => ('item' in r ? [r.item.name] : []))));
  // The spread of the disks of a cluster, from the brokers of its drawing when there are, nothing without a measure (a disk at 0 is no measure).
  type OkRow = Extract<DashboardClusterRow, { item: unknown }>;
  function diskRange(r: OkRow): string {
    const fromTopo = (r.topology?.racks ?? []).flatMap((k) => k.hosts.flatMap((h) => h.brokers.filter((b) => b.online && !!b.disk).map((b) => b.disk as number)));
    const d = fromTopo;
    if (!d.length) return '';
    const avg = d.reduce((a, b) => a + b, 0) / d.length;
    return t('dashboard.disk.range', { min: Math.round(Math.min(...d)), max: Math.round(Math.max(...d)), avg: Math.round(avg) });
  }
  // The range is written only when the height the row leaves allows a line more under the phrase, and removed (kept in the bubble of the
  // miniature) when it does not fit the width of its line: a figure is never cut.
  function spareFor(f: ReturnType<typeof fitClusterRow>, hasCause: boolean, hasMini: boolean): number {
    const fs = SEC_PX[size];
    const lineH = fs * 1.25;
    const innerH = Math.max(0, rowH - 10);
    const pillH = lineH + 2;
    const causeH = hasCause ? f.causeLines * lineH : 0;
    if (f.layout === 'one') return innerH - pillH - causeH;
    const botH = innerH - Math.ceil(Math.max(ROW_PX[size] * 1.3, pillH)) - 4;
    if (f.layout === 'two') return botH - causeH;
    return botH - (hasMini ? f.miniH : 0) - (hasCause ? causeH + 4 : 0) - 8;
  }
  let fitted = $state<Record<string, boolean>>({});
  function rangeText(node: HTMLElement, p: { key: string; text: string; font: string }) {
    let cur = p;
    const run = () => {
      const ok = fitMiddle(cur.text, node.clientWidth, cur.font) === cur.text && node.clientWidth > 0;
      node.textContent = ok ? cur.text : '';
      if (fitted[cur.key] !== ok) fitted[cur.key] = ok;
    };
    const ro = new ResizeObserver(run);
    ro.observe(node);
    run();
    return {
      update(n: typeof p) {
        cur = n;
        run();
      },
      destroy: () => ro.disconnect(),
    };
  }
  const ago = (at?: number) => (at ? ageText(Date.now() - at) : '');
</script>

{#snippet nameOf(name: string, avail: number)}
  <!-- Whole when it fits; otherwise the short name in bold then the whole name faded, cut at its end; with no short name, the whole name cut at its end. The bubble has it whole. -->
  <!-- A name that is cut keeps to the room measured for it: left to its own width, it would push the level and the phrase out of the row. -->
  {@const short = shorts.get(name)}
  {@const whole = fitMiddle(name, avail, `600 ${ROW_PX[size]}px ${family}`) === name}
  <span class="name" class:two={!whole && !!short} style:max-width={whole ? undefined : `${Math.floor(avail)}px`} use:tip={name}>{#if whole}{name}{:else if short}<b>{short}</b><span class="full">{name}</span>{:else}{name}{/if}</span>
{/snippet}

<div class="rows" bind:this={box} bind:clientHeight={h} bind:clientWidth={w} data-size={size} data-testid="dashboard-clusters">
  {#each rows.slice(0, fit.shown) as r}
    {#if 'inaccessible' in r}
      <div class="row grey" style:height="{rowH}px" data-testid="dashboard-cluster-row" data-state="inaccessible"><span class="muted">{t('dashboard.state.inaccessible')}</span></div>
    {:else if isLostState(r.item.state)}
      <div class="row grey" style:height="{rowH}px" data-testid="dashboard-cluster-row" data-state="unreachable">
        {@render nameOf(r.item.name, Math.max(60, w * 0.4))}
        <span class="muted cut" use:tip={r.item.last_contact ? t('dashboard.state.unreachable', { ago: ago(r.item.last_contact) }) : t(`fleet.state.${r.item.state}` as never)}>{r.item.last_contact ? t('dashboard.state.unreachable', { ago: ago(r.item.last_contact) }) : t(`fleet.state.${r.item.state}` as never)}</span>
      </div>
    {:else}
      {@const cause = mainCause(r.lines)}
      {@const worst = worstOf(r.item.counts)}
      {@const pillText = worst ? tn(`fleet.pill.${worst.level}` as PluralKey, worst.n) : t('fleet.pill.none')}
      {@const causeText = cause ? issueTitle(cause) : ''}
      {@const freshText = r.item.last_contact ? t('dashboard.state.fresh', { ago: ago(r.item.last_contact) }) : t(`fleet.state.${r.item.state}` as never)}
      {@const range = diskRange(r)}
      {@const f = fitClusterRow(w, rowH, { nameLen: r.item.name.length, pillLen: pillText.length, causeLen: causeText.length, freshLen: r.item.last_contact ? 0 : freshText.length, hasMini: !!r.topology, size }, r.topology ? (aw, ah) => fitMiniature(r.topology!, aw, ah) : undefined)}
      {@const roomy = !!range && spareFor(f, !!causeText, !!r.topology) >= SEC_PX[size] * 1.25 + 2}
      {@const inBubble = !!range && !(roomy && fitted[r.item.name])}
      <div class="row" data-layout={f.layout} style:height="{rowH}px" data-testid="dashboard-cluster-row" data-state="ok">
        <div class="top">
          {@render nameOf(r.item.name, f.nameAvail)}
          <span class="pill" data-testid="dashboard-cluster-level" data-level={worst?.level ?? 'ok'}>{pillText}</span>
          <span class="fresh muted" class:late={!r.item.last_contact} use:tip={freshText}>{#if r.item.last_contact}<i aria-hidden="true"></i><span class="sr">{freshText}</span>{:else}{freshText}{/if}</span>
        </div>
        <div class="bot">
          {#if r.topology}<span class="mini" style:width="{f.miniW}px" style:height="{f.miniH}px" use:tip={inBubble ? range : ''}><ClusterMiniature topology={r.topology} width={f.miniWidth} gauges diskTarget={r.disk_target} /></span>{/if}
          <div class="txt">
            {#if causeText}<span class="cause muted" style:-webkit-line-clamp={f.causeLines} style:max-height="{Math.ceil(f.causeLines * SEC_PX[size] * 1.25)}px" use:tip={causeText} use:lines={{ text: causeText, lines: f.causeLines, font: `${SEC_PX[size]}px ${family}` }}></span>{/if}
            {#if roomy}<span class="range muted" data-testid="dashboard-cluster-disk" use:rangeText={{ key: r.item.name, text: range, font: `${SEC_PX[size]}px ${family}` }}></span>{/if}
          </div>
        </div>
      </div>
    {/if}
  {/each}
  {#if fit.more > 0}<div class="row rest" style:height="{rowH}px" data-testid="dashboard-more">{t('dashboard.more', { n: fit.more })}</div>{/if}
</div>

<style>
  .rows {
    display: flex;
    flex-direction: column;
    flex: 1;
    gap: var(--s1);
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  .row {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    padding: var(--s1) var(--s2);
    box-sizing: border-box;
    font-size: var(--t1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .grey {
    opacity: 0.55;
  }
  .name {
    flex: 0 1 10ch;
    min-width: 0;
    font-weight: 600;
  }
  /* The whole name needs four characters of room at least: with less it goes to a second line, which the height of one line hides (no sliver of a letter). */
  .name.two {
    display: flex;
    flex-wrap: wrap;
    column-gap: var(--s1);
    align-items: baseline;
    max-height: 1lh;
  }
  .name b {
    flex: none;
  }
  .name .full {
    flex: 1 1 4ch;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    font-weight: 400;
    color: var(--muted);
  }
  .name,
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cut {
    min-width: 0;
  }
  /* The text grows with the row, by the steps of the scale of sizes. */
  .rows[data-size='1'] .row {
    font-size: var(--t3);
  }
  .rows[data-size='2'] .row {
    font-size: var(--t4);
  }
  .rows[data-size='3'] .row {
    font-size: var(--t5);
  }
  .rows[data-size='1'] .pill,
  .rows[data-size='1'] .cause,
  .rows[data-size='1'] .fresh {
    font-size: var(--t2);
  }
  .rows[data-size='2'] .pill,
  .rows[data-size='2'] .cause,
  .rows[data-size='2'] .fresh {
    font-size: var(--t3);
  }
  .rows[data-size='3'] .pill,
  .rows[data-size='3'] .cause,
  .rows[data-size='3'] .fresh {
    font-size: var(--t4);
  }
  .rows[data-size='4'] .row {
    font-size: var(--t5);
  }
  .rows[data-size='4'] .pill,
  .rows[data-size='4'] .fresh {
    font-size: var(--t4);
  }
  .rows[data-size='4'] .cause {
    font-size: var(--t5);
  }
  .rest {
    color: var(--muted);
    border-style: dashed;
  }
  .top,
  .bot {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .top {
    flex: none;
  }
  .top .name {
    flex: 1 1 auto;
  }
  .bot {
    flex: 1;
    min-height: 0;
  }
  .row[data-layout='two'] {
    flex-direction: column;
    align-items: stretch;
    gap: var(--s1);
  }
  .row[data-layout='stack'] {
    flex-direction: column;
    align-items: stretch;
    gap: var(--s1);
  }
  .row[data-layout='stack'] .bot {
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
  }
  .row[data-layout='stack'] .mini {
    align-self: center;
  }
  /* The phrase has the width of the row, not of its own text: it is shortened from the room it really has. */
  .row[data-layout='stack'] .cause {
    flex: none;
    align-self: stretch;
    text-align: center;
  }
  /* One line: the parts sit in a grid, the level over the phrase, the miniature and the freshness as high as the row. */
  .row[data-layout='one'] {
    display: grid;
    grid-template-columns: auto auto minmax(0, 1fr) auto;
    grid-template-rows: auto auto auto;
    grid-template-areas: 'name mini pill fresh' 'name mini cause fresh' 'name mini range fresh';
    align-content: center;
    column-gap: var(--s2);
  }
  .row[data-layout='one'] .top,
  .row[data-layout='one'] .bot {
    display: contents;
  }
  .row[data-layout='one'] .name {
    grid-area: name;
  }
  .row[data-layout='one'] .mini {
    grid-area: mini;
    align-self: center;
  }
  .row[data-layout='one'] .pill {
    grid-area: pill;
    justify-self: start;
    align-self: end;
  }
  .row[data-layout='one'] .cause {
    grid-area: cause;
    align-self: start;
  }
  .row[data-layout='one'] .txt {
    display: contents;
  }
  .row[data-layout='one'] .range {
    grid-area: range;
    align-self: start;
  }
  .row[data-layout='one'] .fresh {
    grid-area: fresh;
    justify-self: end;
  }
  .txt {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }
  .txt .cause {
    flex: none;
  }
  .row[data-layout='stack'] .txt {
    flex: none;
    align-self: stretch;
  }
  .range {
    display: block;
    white-space: nowrap;
    overflow: hidden;
    line-height: 1.25;
    font-size: inherit;
  }
  .rows[data-size='1'] .range { font-size: var(--t2); }
  .rows[data-size='2'] .range { font-size: var(--t3); }
  .rows[data-size='3'] .range { font-size: var(--t4); }
  .rows[data-size='4'] .range { font-size: var(--t5); }
  .row[data-layout='stack'] .range { text-align: center; }
  .cause {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    overflow: hidden;
    min-width: 0;
    flex: 1;
    line-height: 1.25;
    overflow-wrap: anywhere;
  }
  .pill {
    line-height: 1.25;
  }
  .fresh {
    flex: none;
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .fresh i {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: radial-gradient(circle at 35% 30%, color-mix(in srgb, var(--ok) 55%, white), var(--ok));
    box-shadow: 0 0 0 1px color-mix(in srgb, var(--ok) 40%, transparent);
  }
  .fresh.late {
    color: var(--bad-ink);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  /* The miniature is drawn at the size of the text of the fleet page and scaled as a whole: it does not take the size of the row. */
  .mini {
    flex: none;
    overflow: hidden;
    display: block;
    font-size: var(--t1);
  }
  .mini :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }
  .pill {
    display: inline-flex;
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--ok);
    white-space: nowrap;
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--ok) 12%, var(--surface)));
  }
  .pill[data-level='severe'] {
    border-color: var(--bad);
    color: var(--bad-ink);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--bad) 16%, var(--surface)));
  }
  .pill[data-level='warn'] {
    border-color: var(--warn);
    color: var(--warn-ink);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--warn) 16%, var(--surface)));
  }
  .pill[data-level='info'],
  .pill[data-level='upcoming'] {
    border-color: var(--border-strong);
  }
</style>
