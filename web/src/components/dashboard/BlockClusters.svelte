<script lang="ts">
  // The body of a block of the form cluster_state: a card per cluster, as the fleet shows it (name, what calls for attention in one
  // sentence, racks and brokers). An unreachable cluster is grey and dated; a cluster the caller no longer sees says only that.
  import type { DashboardClusterRow } from '../../lib/api';
  import { clusterShortNames } from '../../lib/dashboardNames';
  import { diskSpread, fitClusterGrid, minMiniWidth } from '../../lib/dashboardFit';
  import { layoutMiniature } from '../../lib/fleetMiniature';
  import { fitLines, fitMiddle } from '../../lib/fitText';
  import { mainCause } from '../../lib/fleetCause';
  import { isLostState } from '../../lib/fleetSummary';
  import { ageText } from '../../lib/healthText';
  import { t, tn, type PluralKey } from '../../lib/i18n';
  import { issueTitle } from '../../lib/issues';
  import { tip } from '../../lib/tip';
  import ClusterMiniature from '../fleet/ClusterMiniature.svelte';

  let { rows }: { rows: DashboardClusterRow[] } = $props();

  // The worst level that has problems, with its count; none: nothing to report.
  const worstOf = (c: { severe: number; warn: number; info: number; upcoming: number }) =>
    (['severe', 'warn', 'info', 'upcoming'] as const).map((level) => ({ level, n: c[level] })).find((l) => l.n > 0);
  let h = $state(0);
  let w = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('sans-serif');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily;
  });
  // The height read is rounded: one pixel less, so that the border under the last row is never cut.
  const fit = $derived(fitClusterGrid(w, h - 1, rows.length));
  // Padding and border of a card; the heights of its lines.
  const PAD = 8;
  const HEAD = 18;
  const LINE = 17;
  // A card high enough stacks name, sentence, drawing and disks; a lower one keeps the name and the sentence, the drawing beside when wide.
  const stacked = $derived(fit.cardH >= 120);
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
  // The name whole; else its short name, else cut in the middle. The bubble has it whole.
  function nameText(name: string, avail: number): string {
    const font = `600 13px ${family}`;
    if (fitMiddle(name, avail, font) === name) return name;
    return fitMiddle(shorts.get(name) ?? name, avail, font);
  }
  // The drawing of a card in a room of `aw` x `ah`: laid out as wide as the room, never enlarged; none when its names would be too small.
  function miniOf(topology: NonNullable<OkRow['topology']>, aw: number, ah: number) {
    const width = Math.round(Math.max(minMiniWidth(topology), Math.min(aw, 640)));
    // What the racks may take of the height: less their name and margins.
    const room = Math.max(20, ah - 29);
    const height = layoutMiniature(topology, width, undefined, 56, room).height;
    const k = Math.min(1, aw / width, ah / height);
    return k >= 0.85 ? { width, room, w: Math.floor(width * k), h: Math.floor(height * k) } : undefined;
  }
  type OkRow = Extract<DashboardClusterRow, { item: unknown }>;
  function diskRange(r: OkRow): string {
    const d = diskSpread(r.topology);
    if (!d) return '';
    return d.min === d.max ? t('dashboard.disk.same', { p: d.min }) : t('dashboard.disk.range', d);
  }
  const ago = (at?: number) => (at ? ageText(Date.now() - at) : '');
</script>

<div class="grid" bind:this={box} bind:clientHeight={h} bind:clientWidth={w} style:grid-template-columns="repeat({fit.cols}, minmax(0, 1fr))" data-testid="dashboard-clusters">
  {#each rows.slice(0, fit.shown) as r}
    {@const inner = fit.cardW - 2 * PAD}
    {#if 'inaccessible' in r}
      <div class="card grey" style:height="{fit.cardH}px" data-testid="dashboard-cluster-row" data-state="inaccessible"><span class="muted">{t('dashboard.state.inaccessible')}</span></div>
    {:else if isLostState(r.item.state)}
      {@const lost = r.item.last_contact ? t('dashboard.state.unreachable', { ago: ago(r.item.last_contact) }) : t(`fleet.state.${r.item.state}` as never)}
      <div class="card grey" style:height="{fit.cardH}px" data-testid="dashboard-cluster-row" data-state="unreachable">
        <span class="name" use:tip={r.item.name}>{nameText(r.item.name, inner)}</span>
        <span class="muted cut" use:tip={lost}>{lost}</span>
      </div>
    {:else}
      {@const cause = mainCause(r.lines)}
      {@const worst = worstOf(r.item.counts)}
      {@const pillText = worst ? tn(`fleet.pill.${worst.level}` as PluralKey, worst.n) : t('fleet.pill.none')}
      {@const causeText = cause ? issueTitle(cause) : ''}
      {@const freshText = r.item.last_contact ? t('dashboard.state.fresh', { ago: ago(r.item.last_contact) }) : t(`fleet.state.${r.item.state}` as never)}
      {@const range = diskRange(r)}
      {@const side = !stacked && inner >= 380}
      {@const beside = side && r.topology ? miniOf(r.topology, inner * 0.5, fit.cardH - 2 * PAD) : undefined}
      <!-- With no drawing beside it the card says its disks on a last line: a low card then cuts the cause to one line, and keeps its air. -->
      {@const causeLines = stacked || fit.cardH >= (range && !beside ? 102 : 90) ? 2 : fit.cardH >= 66 ? 1 : 0}
      {@const used = 2 * PAD + HEAD + LINE + (causeText ? causeLines * LINE : 0)}
      {@const roomy = stacked && !!range && fit.cardH - used >= 90}
      {@const mini = stacked && r.topology ? miniOf(r.topology, inner, fit.cardH - used - (roomy ? LINE : 0) - 8) : beside}
      {@const showRange = !!range && (mini ? roomy : fit.cardH >= PAD + 2 + HEAD + LINE + (causeText ? causeLines * LINE : 0) + 4 + LINE)}
      <div class="card" class:side={side && !!mini} data-layout={stacked ? 'stack' : 'one'} style:height="{fit.cardH}px" data-testid="dashboard-cluster-row" data-state="ok" use:tip={showRange ? '' : range}>
        <div class="txt">
          <div class="top">
            <span class="name" use:tip={r.item.name}>{nameText(r.item.name, (side && mini ? inner - mini.w - 8 : inner) - (r.item.last_contact ? 16 : 120))}</span>
            <span class="fresh muted" class:late={!r.item.last_contact} use:tip={freshText}>{#if r.item.last_contact}<i aria-hidden="true"></i><span class="sr">{freshText}</span>{:else}{freshText}{/if}</span>
          </div>
          <span class="verdict" data-testid="dashboard-cluster-level" data-level={worst?.level ?? 'ok'} use:tip={causeLines ? '' : causeText}>{pillText}</span>
          {#if causeText && causeLines}<span class="cause muted" style:max-height="{causeLines * LINE}px" use:tip={causeText} use:lines={{ text: causeText, lines: causeLines, font: `13px ${family}` }}></span>{/if}
        </div>
        {#if mini && r.topology}<span class="mini" style:width="{mini.w}px" style:height="{mini.h}px"><ClusterMiniature topology={r.topology} width={mini.width} room={mini.room} diskTarget={r.disk_target} /></span>{/if}
        {#if showRange}<span class="range muted cut" class:under={!!mini} data-testid="dashboard-cluster-disk" use:tip={range}>{range}</span>{/if}
      </div>
    {/if}
  {/each}
  {#if fit.more > 0}<div class="card rest" style:height="{fit.cardH}px" data-testid="dashboard-more">{t('dashboard.more', { n: fit.more })}</div>{/if}
</div>

<style>
  .grid {
    display: grid;
    flex: 1;
    gap: var(--s1);
    align-content: start;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  .card {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
    min-width: 0;
    padding: 0 var(--s2);
    box-sizing: border-box;
    overflow: hidden;
    font-size: var(--t2);
    line-height: 17px;
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .card.side {
    flex-direction: row;
    justify-content: space-between;
    align-items: center;
    gap: var(--s2);
  }
  .grey {
    opacity: 0.55;
  }
  .rest {
    color: var(--muted);
    border-style: dashed;
  }
  .txt {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .side .txt {
    flex: 1;
  }
  .top {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .name {
    flex: 1;
    min-width: 0;
    font-weight: 600;
  }
  .name,
  .cut,
  .verdict {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cause {
    display: block;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  .verdict {
    color: var(--ok-ink);
  }
  .verdict[data-level='severe'] {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .verdict[data-level='warn'] {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .verdict[data-level='info'],
  .verdict[data-level='upcoming'] {
    color: var(--text);
  }
  .fresh {
    flex: none;
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    font-size: var(--t1);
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
  .mini {
    flex: none;
    align-self: center;
    display: block;
    overflow: hidden;
  }
  .range {
    text-align: left;
    font-size: var(--t1);
  }
  /* Under the small drawing, the line is centred with it; alone, it follows the name and the phrase. */
  .range.under {
    text-align: center;
  }
</style>
