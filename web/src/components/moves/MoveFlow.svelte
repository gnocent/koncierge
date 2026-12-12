<script lang="ts">
  // v34 P4b u6: "D'où vers où" (S-5) of a job. The brokers that send on the left, those that receive on the right, one ribbon per pair as thick as what is left to
  // copy and filled as far as what is copied (a bubble says the partitions, the rest and the share done). A node is a link to its broker. Presentation only:
  // the parent gives the pairs read from the store (`moveFlow`). When the cluster is silent the ribbons are frozen (dashed): they show the last capture.
  import CurveIcon from '../CurveIcon.svelte';
  import { bytes, dateTime, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { NEW_COPY, type MoveFlowModel, type MoveFlowNode, type MoveFlowRibbon } from '../../lib/physique/moveflow';
  import { tip } from '../../lib/tip';

  let { flow, brokerHref, dropped = 0, silent }: { flow: MoveFlowModel; brokerHref: (id: number) => string; dropped?: number; silent?: number } = $props();

  const ROW = 48;
  const SHOWN = 12;
  const W = 1000;
  const NODE = 280;
  const rows = $derived(Math.max(flow.sources.length, flow.targets.length, 1));
  const height = $derived(rows * ROW);
  const mid = (i: number, n: number) => ((rows - n) * ROW) / 2 + i * ROW + ROW / 2;
  const at = (nodes: MoveFlowNode[], id: number) => nodes.findIndex((n) => n.id === id);
  const geom = (r: MoveFlowRibbon) => {
    const y1 = mid(at(flow.sources, r.from), flow.sources.length);
    const y2 = mid(at(flow.targets, r.to), flow.targets.length);
    const [x1, x2] = [NODE, W - NODE];
    const m = (x1 + x2) / 2;
    return { d: `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`, x1, x2 };
  };
  const stroke = (r: MoveFlowRibbon) => 3 + r.width * 22;
  const name = (id: number) => (id === NEW_COPY ? t('phys.moves.flow.newCopy' as Key) : t('phys.moves.flow.broker' as Key, { id }));
  const title = (r: MoveFlowRibbon) =>
    t('phys.moves.flow.ribbon' as Key, { from: name(r.from), to: name(r.to), n: num(r.partitions), left: bytes(r.left), part: num(Math.round(r.part * 100)) });
  const scroll = $derived(rows > SHOWN);
</script>

<div class="flow" data-testid="move-flow" data-frozen={silent !== undefined ? 'true' : 'false'}>
  {#if silent !== undefined}
    <p class="muted small" data-testid="move-flow-silent">{t('phys.moves.flow.silent' as Key, { time: dateTime(silent) })}</p>
  {/if}
  {#if flow.ribbons.length}
    <div class="scroll" class:big={scroll} data-testid="move-flow-scroll">
      <div class="draw" style:height="{height}px">
        <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            {#each flow.ribbons as r (`${r.from}-${r.to}`)}
              {@const g = geom(r)}
              <linearGradient id="mf-{r.from}-{r.to}" gradientUnits="userSpaceOnUse" x1={g.x1} x2={g.x2} y1="0" y2="0">
                <stop offset="0" class="on" />
                <stop offset={r.part} class="on" />
                <stop offset={r.part} class="off" />
                <stop offset="1" class="off" />
              </linearGradient>
            {/each}
          </defs>
          {#each flow.ribbons as r (`${r.from}-${r.to}`)}
            {@const g = geom(r)}
            <path d={g.d} class="ribbon" class:frozen={silent !== undefined} class:done={r.done} stroke="url(#mf-{r.from}-{r.to})" stroke-width={stroke(r)} vector-effect="non-scaling-stroke"
              data-testid="move-flow-ribbon-{r.from}-{r.to}" data-part={r.part.toFixed(2)} data-left={r.left} aria-label={title(r)}><title>{title(r)}</title></path>
          {/each}
        </svg>
        {#each [flow.sources, flow.targets] as list, side (side)}
          {#each list as n, i (n.id)}
            <div class="node" class:right={side === 1} style:top="{mid(i, list.length) - (ROW - 8) / 2}px" style:height="{ROW - 8}px" data-side={side === 0 ? 'from' : 'to'}>
              {#if n.id === NEW_COPY}
                <span class="inner" data-testid="move-flow-node-new"><b class="nm">{name(n.id)}</b><span class="facts">{t('phys.moves.flow.send' as Key, { n: bytes(n.left) })}</span></span>
              {:else}
                <a class="inner" href={brokerHref(n.id)} data-testid="move-flow-node-{n.id}{side === 1 ? '-to' : ''}" use:tip={t('phys.moves.flow.open' as Key, { id: n.id })}>
                  <CurveIcon name="broker" size={16} />
                  <b class="nm">{name(n.id)}</b>
                  <span class="facts">{side === 0 ? t('phys.moves.flow.send' as Key, { n: bytes(n.left) }) : t('phys.moves.flow.receive' as Key, { n: bytes(n.left) })}</span>
                  <span aria-hidden="true">↗</span>
                </a>
              {/if}
            </div>
          {/each}
        {/each}
      </div>
    </div>
    <p class="legend muted small" data-testid="move-flow-legend">{t('phys.moves.flow.legend' as Key)}{#if dropped > 0} · {t('phys.moves.flow.dropped' as Key, { n: num(dropped) })}{/if}</p>
  {:else}
    <p class="muted" data-testid="move-flow-empty">{t('phys.moves.flow.none' as Key)}</p>
  {/if}
</div>

<style>
  .flow {
    min-width: 0;
  }
  .scroll.big {
    max-height: calc(12 * 48px);
    overflow-y: auto;
  }
  .draw {
    position: relative;
  }
  svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
  }
  .ribbon {
    fill: none;
    opacity: 0.9;
  }
  .ribbon.frozen {
    stroke-dasharray: 6 4;
  }
  stop.on {
    stop-color: var(--accent);
  }
  stop.off {
    stop-color: var(--border-strong);
  }
  .node {
    position: absolute;
    left: 0;
    width: 28%;
    box-sizing: border-box;
  }
  .node.right {
    left: auto;
    right: 0;
  }
  .inner {
    display: flex;
    align-items: center;
    gap: var(--s2);
    height: 100%;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    min-width: 0;
    box-sizing: border-box;
  }
  a.inner:hover {
    background: var(--row-hover);
  }
  .nm {
    font-size: var(--t2);
    white-space: nowrap;
  }
  .facts {
    flex: 1;
    min-width: 0;
    overflow-wrap: normal;
    line-height: 1.2;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend {
    margin: var(--s2) 0 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
