<script lang="ts">
  // "Qui écrit, qui lit entre les racks" (S-4) of the home (v34 P1 a18): the producers, the brokers set by rack (the racks, at the level of the cluster)
  // and the readers, the ribbons between them as wide as what flows, on one scale. Presentation only: the parent gives the columns (`rackFlowColumns`),
  // nothing is read here. A ribbon of replication is deduced from the placement, never measured: it is dashed, marked « ≈ » and its bubble says so;
  // one without a known rate is thin and marked. A state is told by a word or a stroke, never by the colour alone. A click on a broker opens its card.
  import { rate as shortRate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { rackLinkKey, type RackFlowColumns, type RackFlowLink, type RackFlowNode } from '../../lib/physique/flow';
  import { tip } from '../../lib/tip';

  // `calque`: what the drawing stresses; the other ribbons are dimmed. `onopen`: the card of a broker, as on `ClusterMap`.
  let { cols, calque = $bindable('flow'), onopen }: { cols: RackFlowColumns; calque?: 'flow' | 'replication'; onopen?: (id: number) => void } = $props();

  const calques = ['flow', 'replication'] as const;
  const ROW = 56;
  const HEAD = 22;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;
  const BULGE = 90;

  // The middle column leaves a header above each rack when it is made of brokers.
  const middleTop = $derived.by(() => {
    const m = new Map<string, number>();
    let y = 0;
    let last: string | null = null;
    for (const n of cols.middle) {
      if (cols.zoomed && n.rack !== last) {
        y += HEAD;
        last = n.rack ?? '';
      }
      m.set(n.id, y);
      y += ROW;
    }
    return { top: m, height: y };
  });
  const heads = $derived(cols.zoomed ? cols.racks.map((r) => ({ name: r.name, y: (middleTop.top.get(r.ids[0]) ?? 0) - HEAD })) : []);
  const height = $derived(Math.max(ROW, middleTop.height, cols.producers.length * ROW, cols.readers.length * ROW));
  const edge = (n: number) => (height - n * ROW) / 2;
  const slot = $derived.by(() => {
    const m = new Map<string, { col: number; y: number }>();
    cols.producers.forEach((n, i) => m.set(n.id, { col: 0, y: edge(cols.producers.length) + i * ROW }));
    cols.middle.forEach((n) => m.set(n.id, { col: 1, y: middleTop.top.get(n.id) ?? 0 }));
    cols.readers.forEach((n, i) => m.set(n.id, { col: 2, y: edge(cols.readers.length) + i * ROW }));
    return m;
  });
  const names = $derived(new Map([...cols.producers, ...cols.middle, ...cols.readers].map((n) => [n.id, nodeName(n)])));

  function nodeName(n: RackFlowNode): string {
    if (n.kind === 'broker') return t('phys.rf.broker', { id: n.broker ?? n.name });
    if (n.kind === 'rack') return n.name === '' ? t('phys.rf.noRack') : t('phys.rf.rack', { name: n.name });
    return n.name;
  }

  const geom = (l: RackFlowLink) => {
    const a = slot.get(l.source);
    const b = slot.get(l.target);
    if (!a || !b) return null;
    const y1 = a.y + (ROW - 8) / 2;
    const y2 = b.y + (ROW - 8) / 2;
    if (l.kind === 'replica') {
      const x = X[1] + NODE_W;
      const same = l.source === l.target;
      const d = same ? 10 : 0;
      return { d: `M${x},${y1 - d} C${x + BULGE},${y1 - d} ${x + BULGE},${y2 + d} ${x},${y2 + d}`, mx: x + BULGE * 0.75, my: (y1 + y2) / 2 };
    }
    const x1 = X[a.col] + NODE_W;
    const x2 = X[b.col];
    const m = (x1 + x2) / 2;
    return { d: `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`, mx: m, my: (y1 + y2) / 2 };
  };
  const stroke = (l: RackFlowLink) => (l.unmeasured ? 1 : 1 + l.weight * 11);
  const dim = (l: RackFlowLink) => calque === 'replication' && l.kind !== 'replica';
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
  const facts = (n: RackFlowNode): string => {
    const bits = [n.rate > 0 ? t('phys.rf.rate', { n: shortRate(n.rate) }) : t('phys.rf.stopped')];
    if (n.replication && n.replication > 0) bits.push(`≈ ${t('phys.rf.link.replica')} ${t('phys.rf.rate', { n: shortRate(n.replication) })}`);
    return bits.join(' · ');
  };
  const colTitle = $derived([t('phys.rf.producers'), t('phys.rf.racks'), t('phys.rf.readers')]);
  const replicaLinks = $derived(cols.links.filter((l) => l.kind === 'replica'));
</script>

<div class="flux" data-testid="rack-flow" data-zoomed={cols.zoomed} role="group" aria-label={t('phys.rf.label')}>
  <div class="calques" role="group" aria-label={t('phys.rf.calque')}>
    {#each calques as c (c)}
      <button type="button" class="bloc" aria-pressed={calque === c} onclick={() => (calque = c)} data-testid="rack-flow-calque-{c}">{t(`phys.rf.calque.${c}`)}</button>
    {/each}
  </div>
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
            class:dim={dim(l)}
            stroke-width={stroke(l)}
            vector-effect="non-scaling-stroke"
            data-testid="rack-flow-link"
            data-link={rackLinkKey(l)}
            data-kind={l.kind}
          >
            <title>{title(l)}</title>
          </path>
        {/if}
      {/each}
    </svg>
    {#each heads as h (h.name)}
      <span class="rang" style:left="{X[1] / 10}%" style:top="{h.y}px" data-testid="rack-flow-rack">{h.name === '' ? t('phys.rf.noRack') : t('phys.rf.rack', { name: h.name })}</span>
    {/each}
    {#each replicaLinks as l (rackLinkKey(l))}
      {@const g = geom(l)}
      {#if g}
        <button
          type="button"
          class="bulle"
          class:dim={dim(l)}
          style:left="{g.mx / 10}%"
          style:top="{g.my}px"
          aria-label={title(l)}
          data-testid="rack-flow-deduced"
          use:tip={[t('phys.rf.deduced.tip'), l.unmeasured ? t('phys.rf.unmeasured.tip') : ''].filter(Boolean).join(' ')}
        >{l.unmeasured ? '?' : '≈'}</button>
      {/if}
    {/each}
    {#each [cols.producers, cols.middle, cols.readers] as list, col (col)}
      {#each list as n (n.id)}
        {@const s = slot.get(n.id)}
        {#if s}
          <div class="noeud {n.kind} {n.state ?? ''}" class:stopped={n.rate <= 0} style:left="{X[col] / 10}%" style:top="{s.y}px" style:height="{ROW - 8}px" data-testid="rack-flow-node" data-node={n.id}>
            {#if n.kind === 'broker' && onopen}
              <button type="button" class="choix" aria-label={t('phys.rf.open', { id: n.broker ?? n.name })} onclick={() => onopen?.(n.broker ?? 0)} data-menu-node={`b:${n.broker ?? 0}`} data-testid="rack-flow-broker">
                <b class="nom" use:tip={nodeName(n)}>{nodeName(n)}</b>
                <span class="faits">{facts(n)}</span>
              </button>
            {:else}
              <div class="choix">
                <b class="nom" use:tip={nodeName(n)}>{nodeName(n)}</b>
                <span class="faits">{facts(n)}{#if n.state && n.state !== 'ok'} · <span class="alerte {n.state}">{n.state === 'bad' ? '!!' : '!'}</span>{/if}</span>
                {#if n.kind === 'rack' && n.brokers?.length && onopen}
                  <span class="puces">
                    {#each n.brokers as id (id)}
                      <button type="button" class="puce" aria-label={t('phys.rf.open', { id })} onclick={() => onopen?.(id)} data-menu-node={`b:${id}`} data-testid="rack-flow-broker">{id}</button>
                    {/each}
                  </span>
                {/if}
              </div>
            {/if}
          </div>
        {/if}
      {/each}
    {/each}
  </div>
  <ul class="legende" aria-label={t('phys.rf.legend')} data-testid="rack-flow-legend">
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien produced" stroke-width="3" /></svg>{t('phys.rf.link.produced')}</li>
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien read" stroke-width="3" /></svg>{t('phys.rf.link.read')}</li>
    <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien replica approx" stroke-width="3" /></svg>{t('phys.rf.deduced')}</li>
    {#if cols.hasUnmeasured}
      <li><svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien replica unmeasured" stroke-width="1" /></svg>{t('phys.rf.unmeasured')}</li>
    {/if}
    <li>{t('phys.rf.legend.width')}</li>
  </ul>
</div>

<style>
  .flux {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .calques {
    display: inline-flex;
    align-self: flex-start;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .bloc {
    padding: 0 var(--s2);
    height: 28px;
    border: 0;
    background: var(--surface);
    color: var(--muted);
    font-size: var(--t1);
    cursor: pointer;
  }
  .bloc[aria-pressed='true'] {
    background: var(--accent-soft);
    color: inherit;
    box-shadow: inset 0 -2px 0 var(--accent);
  }
  .bloc:focus-visible,
  .choix:focus-visible,
  .puce:focus-visible,
  .bulle:focus-visible {
    outline: 2px solid var(--accent);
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
  .lien.dim,
  .bulle.dim {
    opacity: 0.25;
  }
  .rang {
    position: absolute;
    width: 26%;
    height: 22px;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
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
  .noeud {
    position: absolute;
    display: flex;
    align-items: center;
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
  .nom,
  .faits {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nom {
    font-size: var(--t2);
    font-weight: 600;
  }
  .faits {
    color: var(--muted);
  }
  .alerte.warn {
    color: var(--warn);
  }
  .alerte.bad {
    color: var(--bad);
  }
  .puces {
    display: flex;
    gap: var(--s1);
    overflow: hidden;
  }
  .puce {
    min-width: 20px;
    height: 18px;
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--accent);
    font-size: var(--t1);
    cursor: pointer;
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
