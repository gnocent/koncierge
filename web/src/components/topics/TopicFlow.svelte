<script lang="ts">
  // "Qui écrit, qui lit" (S-1) of a topic (v34 D2 b21): the producers, the partitions (the topic alone beyond PARTS_MAX, six) and the groups that
  // read, the ribbons between them as wide as what flows; each node has its facts and, when the series are given, its micro-curve. The
  // parent gives the columns (`topicFlowColumns`): nothing is asked here. A ribbon from a producer to a partition is a share, never a
  // measure: it is dashed and the bubble says so. The level of a node is told by its word and its edge, never by the colour alone.
  import { producedWords, readWords } from '../../lib/flow';
  import { duration } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { tip } from '../../lib/tip';
  import { around, calqueWeights, linkKey, linkState, shortcutOf, topicOf, type Calque, type LinkState, type TopicFlowColumns, type TopicFlowNode } from '../../lib/topics/flow';
  import Spark from '../Spark.svelte';

  // `picked`: the id of the node chosen (a click chooses it, a second one lets it go); the parent shows its detail with `FlowPanel`.
  // `base`: the path of the cluster, for the shortcuts of a node.
  let { cols, base = '', picked = $bindable(null), onpick }: { cols: TopicFlowColumns; base?: string; picked?: string | null; onpick?: (node: TopicFlowNode | null) => void } = $props();

  let calque = $state<Calque>('messages');
  const calques: Calque[] = ['messages', 'lag'];
  const weights = $derived(calqueWeights(cols, calque));
  const lit = $derived(picked ? around(cols, picked) : null);
  const states: LinkState[] = ['ok', 'warn', 'bad', 'approx', 'stopped'];
  const stateOf = (l: TopicFlowColumns['links'][number]) => linkState(l);
  const choose = (n: TopicFlowNode) => {
    picked = picked === n.id ? null : n.id;
    onpick?.(picked ? n : null);
  };

  const ROW = 56;
  const HEAD = 28;
  const W = 1000;
  // The three columns, in thousandths of the width: the left edge and the width of each.
  const X = [0, 370, 740] as const;
  const NODE_W = 260;

  const columns = $derived([cols.producers, cols.middle, cols.groups]);
  const rows = $derived(Math.max(1, ...columns.map((c) => c.length)));
  const height = $derived(rows * ROW);
  const top = (col: number, i: number) => ((rows - columns[col].length) * ROW) / 2 + i * ROW;
  const where = $derived.by(() => {
    const m = new Map<string, { col: number; i: number }>();
    columns.forEach((c, col) => c.forEach((n, i) => m.set(n.id, { col, i })));
    return m;
  });
  const names = $derived(new Map(columns.flat().map((n) => [n.id, n.name])));

  const path = (source: string, target: string): string => {
    const a = where.get(source);
    const b = where.get(target);
    if (!a || !b) return '';
    const x1 = X[a.col] + NODE_W;
    const x2 = X[b.col];
    const y1 = top(a.col, a.i) + ROW / 2;
    const y2 = top(b.col, b.i) + ROW / 2;
    const m = (x1 + x2) / 2;
    return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
  };
  const stroke = (weight: number) => 1 + weight * 11;
  const lagWords = (n: number) => tn('flow.lag', n);

  const title = $derived([
    t('donnees.flow.producers'),
    cols.folded ? t('donnees.flow.topic') : `${t('donnees.flow.partitions')} (${cols.middle.length})`,
    `${t('donnees.flow.groups')} (${cols.groups.length})`,
  ]);

  const stateWord = (s: TopicFlowNode['state']) => (s ? t(`donnees.flow.state.${s}`) : '');
  const facts = (n: TopicFlowNode): string => {
    if (calque === 'lag' && n.kind === 'group') return lagWords(n.lag ?? 0);
    if (n.kind === 'group') return n.rate > 0 ? readWords(n.rate) : t('donnees.flow.stopped.read');
    return n.rate > 0 ? producedWords(n.rate) : t('donnees.flow.stopped.write');
  };
  const label = (n: TopicFlowNode): string => {
    if (n.kind === 'partition') return t('donnees.flow.partName', { name: n.name });
    if (n.kind === 'topic') return `${n.name} · ${t('donnees.flow.partsOf', { n: cols.partitions })}`;
    return n.name;
  };
  const curve = (n: TopicFlowNode) => (n.kind === 'group' ? n.series.read : n.series.produced);
  const note = (n: TopicFlowNode): string => {
    const bits: string[] = [];
    if (n.kind === 'group') {
      if (n.delay !== undefined && n.delay > 0) bits.push(t('donnees.flow.delay', { d: duration(n.delay * 1000) }));
      if (n.state && n.state !== 'ok') bits.push(stateWord(n.state));
    }
    return bits.join(' · ');
  };
  const linkTitle = (l: TopicFlowColumns['links'][number]): string => {
    const base = t('donnees.flow.link', { source: names.get(l.source) ?? '', target: names.get(l.target) ?? '', rate: l.kind === 'read' ? readWords(l.rate) : producedWords(l.rate) });
    const lag = l.kind === 'read' ? lagWords(l.lag) : '';
    return [base, t(`donnees.flow.link.state.${stateOf(l)}`), lag, l.prorata ? t('donnees.flow.prorata') : '', l.approx ? t('donnees.flow.link.approx') : ''].filter(Boolean).join(' · ');
  };
  const hasProrata = $derived(cols.links.some((l) => l.prorata));
</script>

<div class="flux" data-anchor="flow" data-testid="topic-flow-s1" data-folded={cols.folded} role="group" aria-label={t('donnees.flow.label')}>
  <div class="calques" role="group" aria-label={t('donnees.flow.calque')}>
    {#each calques as c (c)}
      <button type="button" class="bloc" aria-pressed={calque === c} onclick={() => (calque = c)} data-testid="topic-flow-calque-{c}">{t(`donnees.flow.calque.${c}`)}</button>
    {/each}
  </div>
  <div class="entetes">
    {#each title as h, i (i)}
      <span class="entete" style:left="{X[i] / 10}%">
        {h}
        {#if i === 1 && hasProrata}
          <button type="button" class="info" aria-label={t('donnees.flow.prorata.tip')} data-testid="topic-flow-prorata" use:tip={t('donnees.flow.prorata.tip')}>i</button>
        {/if}
      </span>
    {/each}
  </div>
  <div class="dessin" style:height="{height}px">
    <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
      {#each cols.links as l (linkKey(l))}
        <path
          d={path(l.source, l.target)}
          class="lien {l.kind} {l.state} {stateOf(l)}"
          class:prorata={l.prorata}
          class:stopped={l.stopped}
          class:dim={lit && !lit.links.has(linkKey(l))}
          stroke-width={stroke(weights.get(linkKey(l)) ?? 0)}
          vector-effect="non-scaling-stroke"
          data-testid="topic-flow-link"
          data-link={linkKey(l)}
          data-state={stateOf(l)}
        >
          <title>{linkTitle(l)}</title>
        </path>
      {/each}
    </svg>
    {#each columns as list, col (col)}
      {#each list as n, i (n.id)}
        {@const c = curve(n)}
        {@const short = shortcutOf(n)}
        <div class="noeud {n.kind} {n.state ?? ''}" class:stopped={n.rate <= 0} class:dim={lit && !lit.nodes.has(n.id)} style:left="{X[col] / 10}%" style:top="{top(col, i)}px" style:height="{ROW - 8}px" data-testid="topic-flow-node" data-node={n.id}>
          <button type="button" class="choix" aria-pressed={picked === n.id} aria-label={t('donnees.flow.pick', { name: label(n) })} onclick={() => choose(n)} data-testid="topic-flow-pick">
            <b class="nom" use:tip={label(n)}>{label(n)}</b>
            <span class="faits">{facts(n)}{#if note(n)} · <span class="alerte {n.state}">{note(n)}</span>{/if}</span>
            {#if c && cols.from !== undefined && cols.step !== undefined}
              <Spark cells={c.cells ?? []} from={cols.from} step={cols.step} w={96} h={14} na={c.na ? t(`donnees.flow.na.${c.na}`) : undefined} testid="topic-flow-spark" />
            {/if}
          </button>
          <a class="raccourci" href={keep(`${base}${short.path}`)} aria-label={t(`donnees.flow.shortcut.${short.key}`, { name: short.key === 'group' ? n.name : topicOf(n) })} data-testid="topic-flow-shortcut" data-shortcut={short.key}>↗</a>
        </div>
      {/each}
    {/each}
  </div>
  <ul class="legende" aria-label={t('donnees.flow.legend')} data-testid="topic-flow-legend">
    {#each states as st (st)}
      <li data-state={st}>
        <svg width="28" height="8" viewBox="0 0 28 8" aria-hidden="true"><line x1="0" y1="4" x2="28" y2="4" class="lien {st}" stroke-width="3" /></svg>
        {t(`donnees.flow.link.state.${st}`)}
      </li>
    {/each}
  </ul>
  {#if cols.seriesUnavailable}<p class="avis" data-testid="topic-flow-noseries">{t('donnees.flow.noSeries')}</p>{/if}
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
    height: 28px;
  }
  .entete {
    position: absolute;
    top: 0;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .info {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 16px;
    height: 16px;
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 600;
    padding: 0;
    background: none;
    color: inherit;
    cursor: help;
  }
  .info:focus-visible {
    outline: 2px solid var(--accent);
  }
  .dessin {
    position: relative;
    min-width: 0;
  }
  /* The drawing only: the swatches of the legend keep their own size. */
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
  .lien.ok {
    stroke: var(--ok);
  }
  .lien.warn {
    stroke: var(--warn);
    stroke-opacity: 0.6;
  }
  .lien.bad {
    stroke: var(--bad);
    stroke-opacity: 0.7;
  }
  .lien.prorata {
    stroke-dasharray: 6 4;
  }
  .lien.stopped {
    stroke-dasharray: 2 5;
    stroke-opacity: 0.5;
  }
  .lien.approx {
    stroke-dasharray: 10 3 2 3;
  }
  .noeud {
    position: absolute;
    display: flex;
    align-items: center;
    box-sizing: border-box;
    width: 26%;
    min-width: 0;
    padding: 0 var(--s1) 0 var(--s2);
    overflow: hidden;
    border: 1px solid var(--border);
    border-left: 4px solid var(--ok);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .noeud.producers,
  .noeud.topic {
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
    cursor: pointer;
  }
  .choix:focus-visible,
  .raccourci:focus-visible,
  .bloc:focus-visible {
    outline: 2px solid var(--accent);
  }
  .noeud:has(.choix[aria-pressed='true']) {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent);
  }
  .noeud.dim,
  .lien.dim {
    opacity: 0.3;
  }
  .raccourci {
    flex: none;
    padding: 0 var(--s1);
    color: var(--accent);
    text-decoration: none;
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
  .avis {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
