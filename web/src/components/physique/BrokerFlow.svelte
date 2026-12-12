<script lang="ts">
  // "Ce qui passe par le broker" (S-3, v34 P2 b14), the local sankey of the fiche of a broker: on the left the producers of the topics it leads and
  // the neighbours that copy into it, in the middle the broker, on the right the groups that read from it and the neighbours that copy from it.
  // Presentation only: the parent gives the columns (`brokerFlowColumns`) and, when it has them, the curves of the nodes (`FlowCurve`, by node id,
  // in the columns of `from` and `step`); nothing is read here. All the ribbons share one scale: the widest is the thickest. A ribbon of
  // replication is deduced from the placement, never measured: dashed, marked « ≈ », its bubble says so; one without a known rate is thin
  // and marked. A state is told by a word or a stroke, never by the colour alone.
  import FlowNodeTip, { type TipRow } from '../FlowNodeTip.svelte';
  import { rate as shortRate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { FlowCurve } from '../../lib/api/flow';
  import { rackLinkKey, type BrokerFlowColumns, type RackFlowLink, type RackFlowNode } from '../../lib/physique/flow';
  import { tip } from '../../lib/tip';

  let { cols, curves = {}, from = 0, step = 0, onselect }: { cols: BrokerFlowColumns; curves?: Record<string, FlowCurve>; from?: number; step?: number; onselect?: (n: RackFlowNode) => void } = $props();

  // A node is 48 px high: under the 64 px of the rule of the curves (v34 A7), so no curve on it; its card has them.
  const ROW = 76;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;

  const left = $derived([...cols.producers, ...cols.inbound]);
  const right = $derived([...cols.readers, ...cols.outbound]);
  const height = $derived(Math.max(ROW, left.length * ROW, right.length * ROW));
  const edge = (n: number) => (height - n * ROW) / 2;
  // One table of slots per column: a broker that sends its replication in and takes it out stands in both, under one id.
  const slot = $derived.by(() => {
    const at = (list: RackFlowNode[], col: number) => new Map(list.map((n, i) => [n.id, { col, y: edge(list.length) + i * ROW }]));
    return [at(left, 0), at([cols.self], 1), at(right, 2)] as const;
  });
  // The curves share one scale, so that two nodes are compared by the eye.
  const top = $derived(Math.max(0, ...Object.values(curves).flatMap((c) => c.cells ?? []).map((v) => v ?? 0)));

  const nodeName = (n: RackFlowNode): string => (n.kind === 'broker' ? t('phys.rf.broker', { id: n.broker ?? n.name }) : n.name);
  const names = $derived(new Map([...left, cols.self, ...right].map((n) => [n.id, nodeName(n)])));
  const geom = (l: RackFlowLink) => {
    // A link enters the broker from the left or leaves it to the right.
    const a = l.source === cols.self.id ? slot[1].get(l.source) : slot[0].get(l.source);
    const b = l.target === cols.self.id ? slot[1].get(l.target) : slot[2].get(l.target);
    if (!a || !b) return null;
    const y1 = a.y + (ROW - 8) / 2;
    const y2 = b.y + (ROW - 8) / 2;
    const x1 = X[a.col] + NODE_W;
    const x2 = X[b.col];
    const m = (x1 + x2) / 2;
    return { d: `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`, mx: m, my: (y1 + y2) / 2 };
  };
  const stroke = (l: RackFlowLink) => (l.unmeasured ? 1 : 1 + l.weight * 11);
  const word = (l: RackFlowLink) => (l.unmeasured ? t('phys.rf.unmeasured') : l.stopped ? t('phys.rf.stopped') : t('phys.rf.rate', { n: shortRate(l.rate) }));
  const title = (l: RackFlowLink): string =>
    [
      t('phys.rf.link', { source: names.get(l.source) ?? '', target: names.get(l.target) ?? '', rate: word(l) }),
      t(`phys.rf.link.${l.kind}`),
      l.kind === 'replica' ? t('phys.rf.deduced') : '',
      l.kind === 'replica' ? t('phys.rf.copies', { n: l.partitions }) : '',
      l.outOfSync > 0 ? t('phys.rf.outOfSync', { n: l.outOfSync }) : '',
    ]
      .filter(Boolean)
      .join(' · ');
  // The ribbon of a node with the broker, by its side: on the left a node feeds the broker (it is the source), on the right it takes from it (it is the
  // target). A neighbour standing on both sides has one ribbon on each, never the other's.
  const linkOf = (n: RackFlowNode, col: number) =>
    col === 0 ? cols.links.find((k) => k.source === n.id && k.target === cols.self.id) : col === 2 ? cols.links.find((k) => k.target === n.id && k.source === cols.self.id) : undefined;
  // What a node carries toward or from the broker: the rate of its ribbon with the broker.
  const facts = (n: RackFlowNode, col: number): string => {
    const l = linkOf(n, col);
    if (!l) return n.rate > 0 ? t('phys.rf.rate', { n: shortRate(n.rate) }) : t('phys.rf.stopped');
    return `${l.kind === 'replica' ? '≈ ' : ''}${word(l)}`;
  };
  // The card of the node hovered or focused (v34 A7): the node draws its name and its key figure, the rest (the facts, the curve, the state)
  // stands here, with no click. Escape closes it until the pointer or the focus goes to another node.
  let hover = $state<{ id: string; col: number; x: number; y: number; side: 'left' | 'right' } | null>(null);
  let closed = $state<string | null>(null);
  function enter(e: Event, n: RackFlowNode, col: number) {
    const el = (e.currentTarget as HTMLElement).closest('[data-testid="broker-flow-node"]') as HTMLElement | null;
    const box = el?.parentElement;
    if (!el || !box) return;
    const right = el.offsetLeft + el.offsetWidth + 6;
    const onLeft = right + 240 > box.clientWidth;
    closed = null;
    hover = { id: n.id, col, x: onLeft ? el.offsetLeft - 6 : right, y: Math.max(0, el.offsetTop - 8), side: onLeft ? 'left' : 'right' };
  }
  const leave = () => (hover = null);
  const card = $derived.by(() => {
    if (!hover || closed === hover.id + hover.col) return null;
    const n = (hover.col === 0 ? left : hover.col === 2 ? right : [cols.self]).find((k) => k.id === hover!.id);
    if (!n) return null;
    const self = hover.col === 1;
    const l = linkOf(n, hover.col);
    const c = curves[n.id];
    const rows: TipRow[] = [];
    if (self && cols.self.replication) rows.push({ value: `≈ ${t('phys.rf.link.replica')} ${t('phys.rf.rate', { n: shortRate(cols.self.replication) })}` });
    if (l) rows.push({ value: title(l) });
    if (n.state && n.state !== 'ok') rows.push({ label: t('flow.card.state'), value: n.state === 'bad' ? '!!' : '!' });
    const sparks = c?.cells && step > 0 ? [{ label: t(hover.col === 0 ? 'flow.card.produced' : 'flow.card.read'), cells: c.na ? [] : c.cells, from, step, max: top, na: c.na }] : [];
    return { id: n.id, name: nodeName(n), key: self ? t('phys.bf.in', { n: shortRate(n.rate) }) : facts(n, hover.col), rows, sparks, x: hover.x, y: hover.y, side: hover.side, clickable: !!onselect && !self };
  });
  const replicaLinks = $derived(cols.links.filter((l) => l.kind === 'replica'));
  const colTitle = $derived([t('phys.bf.before'), t('phys.bf.self'), t('phys.bf.after')]);
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape' && hover) closed = hover.id + hover.col; }} />

<div class="flux" data-anchor="flow" data-testid="broker-flow" role="group" aria-label={t('phys.bf.label')}>
  <div class="entetes">
    {#each colTitle as h, i (i)}
      <span class="entete" style:left="{X[i] / 10}%">{h}</span>
    {/each}
  </div>
  <div class="dessin" style:height="{height}px">
    <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
      {#each cols.links as l (l.kind + rackLinkKey(l))}
        {@const g = geom(l)}
        {#if g}
          <path
            d={g.d}
            class="lien {l.kind}"
            class:approx={l.kind === 'replica'}
            class:unmeasured={l.unmeasured}
            class:stopped={l.stopped}
            stroke-width={stroke(l)}
            vector-effect="non-scaling-stroke"
            data-testid="broker-flow-link"
            data-link={rackLinkKey(l)}
            data-kind={l.kind}
          >
            <title>{title(l)}</title>
          </path>
        {/if}
      {/each}
    </svg>
    {#each replicaLinks as l (rackLinkKey(l))}
      {@const g = geom(l)}
      {#if g}
        <button
          type="button"
          class="bulle"
          style:left="{g.mx / 10}%"
          style:top="{g.my}px"
          aria-label={title(l)}
          data-testid="broker-flow-deduced"
          use:tip={[t('phys.rf.deduced.tip'), l.unmeasured ? t('phys.rf.unmeasured.tip') : ''].filter(Boolean).join(' ')}
        >{l.unmeasured ? '?' : '≈'}</button>
      {/if}
    {/each}
    {#each [left, [cols.self], right] as list, col (col)}
      {#each list as n (n.id)}
        {@const s = slot[col].get(n.id)}
        {@const c = curves[n.id]}
        {#if s}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div onpointerenter={(e) => enter(e, n, col)} onpointerleave={leave} onfocusin={(e) => enter(e, n, col)} onfocusout={leave} class="noeud {n.kind} {n.state ?? ''}" class:self={col === 1} class:stopped={n.rate <= 0 && col !== 1} style:left="{X[col] / 10}%" style:top="{s.y}px" style:height="{ROW - 8}px" data-testid="broker-flow-node" data-node={n.id}>
            {#if onselect && col !== 1}
              <button type="button" class="choix" onclick={() => onselect?.(n)}>
                <b class="nom">{nodeName(n)}</b>
                <span class="faits">{facts(n, col)}{#if n.state && n.state !== 'ok'} · <span class="alerte {n.state}">{n.state === 'bad' ? '!!' : '!'}</span>{/if}</span>
              </button>
            {:else}
              <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
              <div class="choix" tabindex="0" role="group" aria-label={nodeName(n)}>
                <b class="nom">{nodeName(n)}</b>
                <span class="faits">{col === 1 ? t('phys.bf.in', { n: shortRate(cols.self.rate) }) : facts(n, col)}{#if n.state && n.state !== 'ok'} · <span class="alerte {n.state}">{n.state === 'bad' ? '!!' : '!'}</span>{/if}</span>
              </div>
            {/if}
          </div>
        {/if}
      {/each}
    {/each}
    {#if card}
      <FlowNodeTip sparkId="broker-flow-spark" clickable={card.clickable} id={card.id} name={card.name} key={card.key} rows={card.rows} sparks={card.sparks} x={card.x} y={card.y} side={card.side} />
    {/if}
  </div>
  <ul class="legende" aria-label={t('phys.rf.legend')} data-testid="broker-flow-legend">
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien produced" stroke-width="3" /></svg>{t('phys.rf.link.produced')}</li>
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien read" stroke-width="3" /></svg>{t('phys.rf.link.read')}</li>
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien replica approx" stroke-width="3" /></svg>{t('phys.rf.deduced')}</li>
    {#if cols.hasUnmeasured}
      <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien replica unmeasured" stroke-width="1" /></svg>{t('phys.rf.unmeasured')}</li>
    {/if}
    <li>{t('phys.bf.scale')}</li>
  </ul>
</div>

<style>
  .flux {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .entetes {
    position: relative;
    height: 22px;
  }
  .entete {
    position: absolute;
    top: 0;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .dessin {
    position: relative;
    min-width: 0;
  }
  .dessin > svg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
  }
  .lien {
    fill: none;
    stroke: var(--muted);
    stroke-opacity: 0.35;
  }
  .lien.produced {
    stroke: var(--accent);
    stroke-opacity: 0.4;
  }
  .lien.read {
    stroke: var(--ok);
    stroke-opacity: 0.45;
  }
  .lien.replica {
    stroke: var(--muted);
    stroke-opacity: 0.55;
  }
  .lien.approx {
    stroke-dasharray: 6 4;
  }
  .lien.unmeasured {
    stroke-dasharray: 1 4;
    stroke-opacity: 0.8;
  }
  .lien.stopped {
    stroke-dasharray: 2 5;
    stroke-opacity: 0.4;
  }
  .bulle {
    position: absolute;
    transform: translate(-50%, -50%);
    width: 18px;
    height: 18px;
    padding: 0;
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    background: var(--surface);
    color: inherit;
    font-size: var(--t1);
    line-height: 1;
    cursor: help;
  }
  .bulle:focus-visible,
  .choix:focus-visible {
    outline: 2px solid var(--accent);
  }
  .noeud {
    position: absolute;
    display: flex;
    align-items: center;
    gap: var(--s2);
    box-sizing: border-box;
    width: 26%;
    min-width: 0;
    padding: 0 var(--s2);
    overflow: hidden;
    border: 1px solid var(--border);
    border-left: 4px solid var(--ok);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .noeud.producers {
    border-left-color: var(--accent);
  }
  .noeud.self {
    border-color: var(--accent);
  }
  .noeud.warn {
    border-left-color: var(--warn);
  }
  .noeud.bad {
    border-left-color: var(--bad);
  }
  .noeud.stopped {
    border-left-style: dashed;
  }
  .choix {
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
    height: 100%;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    text-align: left;
  }
  button.choix {
    cursor: pointer;
  }
  /* The name goes to the next line (3 at most, cut only as a last resort); the card gives it whole. */
  .nom {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 3;
    -webkit-line-clamp: 3;
    overflow: hidden;
    overflow-wrap: anywhere;
    font-size: var(--t2);
    font-weight: 600;
    line-height: 1.15;
  }
  .faits {
    overflow: hidden;
    white-space: nowrap;
    color: var(--muted);
  }
  .alerte.warn {
    color: var(--warn);
  }
  .alerte.bad {
    color: var(--bad);
  }
  .legende {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legende li {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
</style>
