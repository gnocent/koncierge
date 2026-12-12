<script lang="ts">
  // "Ce que la perte du broker touche" (BR-14, v34 P3a c18), the sankey of the Impact block: on the left the broker, in the middle the topics it
  // exposes (only when a group names its topics), on the right the groups concerned. Presentation only: the parent gives the result of `impactFlow`
  // (nothing is read here, no clock). One scale for the ribbons; what has no count read is drawn at the minimal width, dotted, and says so.
  // A group links to its own page, with the same address as the list of v33.
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { IMPACT_BROKER, type Impact, type ImpactNode } from '../../lib/physique/impact';
  import { enc, href, router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';

  let { flow, broker, cluster }: { flow: Impact; broker: number; cluster: string } = $props();

  const ROW = 36;
  const W = 1000;
  const NODE_W = 260;
  const groupHref = (name: string) => href(`/c/${enc(cluster)}/g/${enc(name)}`, { at: router.query.get('at'), win: router.query.get('win') });

  const midTopics = $derived(flow.topics.length > 0);
  const X = $derived({ b: 0, t: 370, g: 740 });
  const colX = (id: string) => (id === IMPACT_BROKER ? X.b : id.startsWith('topic') ? X.t : X.g);
  const height = $derived(Math.max(ROW, flow.topics.length * ROW, flow.groups.length * ROW));
  const edge = (n: number) => (height - n * ROW) / 2;
  const topY = (list: ImpactNode[], id: string) => edge(list.length) + list.findIndex((n) => n.id === id) * ROW;
  const centre = (id: string) => {
    if (id === IMPACT_BROKER) return edge(1) + (ROW - 8) / 2;
    const list = id.startsWith('topic') ? flow.topics : flow.groups;
    return topY(list, id) + (ROW - 8) / 2;
  };
  const path = (from: string, to: string) => {
    const x1 = colX(from) + NODE_W;
    const x2 = colX(to);
    const y1 = centre(from);
    const y2 = centre(to);
    const m = (x1 + x2) / 2;
    return `M${x1},${y1} C${m},${y1} ${m},${y2} ${x2},${y2}`;
  };
  const stroke = (weight: number, thin: boolean) => (thin ? 1 : 1 + weight * 11);

  const facts = (n: ImpactNode): string => {
    const parts = n.partitions === null ? t('phys.if.parts.none') : tn('phys.if.parts', n.partitions);
    if (n.kind === 'topic') return [parts, n.offline ? t('phys.if.offline', { n: num(n.offline) }) : '', n.underMinIsr ? t('phys.if.underMin', { n: num(n.underMinIsr) }) : ''].filter(Boolean).join(' · ');
    if (n.kind === 'others') return n.partitions === null ? '' : tn('phys.if.parts', n.partitions);
    const lag = n.lagKnown === undefined ? '' : n.lagKnown ? t('phys.if.lag', { n: num(n.lag ?? 0) }) : t('phys.if.lag.unknown');
    const now = n.now === undefined ? '' : n.now >= 0 ? t('phys.if.now', { b: n.now }) : t('phys.if.gone');
    return [n.partitions === null && n.now !== undefined ? '' : parts, n.coordinator ? t('phys.if.coordinator') : '', lag, now].filter(Boolean).join(' · ');
  };
  const name = (n: ImpactNode) => (n.kind !== 'others' ? n.name : n.id === 'topic-others' ? tn('phys.if.others.topics', n.count) : tn('phys.if.others.groups', n.count));
  // The broker carries the partitions it leads, as the sum of what is read (the topics, or the groups when no topic is exposed); none read: said, never a zero.
  const led = $derived.by(() => {
    const read = (flow.topics.length ? flow.topics : flow.groups).map((n) => n.partitions).filter((x): x is number => x !== null);
    return read.length ? read.reduce((a, b) => a + b, 0) : null;
  });
  const ledSaid = $derived(led === null ? t('phys.if.parts.none') : tn('phys.if.parts', led));
  const colTitle = $derived([t('phys.if.col.topics'), t('phys.if.col.groups')]);
</script>

<div class="flux" data-anchor="impact-flow" data-testid="impact-flow" data-mode={flow.mode} role="group" aria-label={t('phys.if.label')}>
  {#if flow.empty}
    <p class="vide muted" data-testid="impact-flow-empty">{t('phys.if.empty')}</p>
  {:else}
    <div class="entetes">
      {#if midTopics}<span class="entete" style:left="{X.t / 10}%">{colTitle[0]}</span>{/if}
      <span class="entete" style:left="{X.g / 10}%">{colTitle[1]}</span>
    </div>
    <div class="dessin" style:height="{height}px">
      <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
        {#each flow.links as l (`${l.from}>${l.to}`)}
          {@const pair = l.from !== IMPACT_BROKER && l.to.startsWith('group')}
          <path d={path(l.from, l.to)} class="lien" class:thin={l.thin} stroke-width={stroke(l.weight, l.thin)} vector-effect="non-scaling-stroke" data-testid="impact-flow-link" data-link={`${l.from}>${l.to}`}>
            <title>{pair ? t('phys.if.pair.tip') : l.thin ? t('phys.if.thin.tip') : ''}</title>
          </path>
        {/each}
      </svg>
      <div class="noeud self" style:left="{X.b / 10}%" style:top="{edge(1)}px" style:height="{ROW - 8}px" data-testid="impact-flow-node" data-node="broker">
        <div class="choix">
          <b class="nom" use:tip={t('phys.rf.broker', { id: broker })}>{t('phys.rf.broker', { id: broker })}</b>
          <span class="faits" data-testid="impact-flow-broker-led" use:tip={ledSaid}>{ledSaid}</span>
        </div>
      </div>
      {#each flow.topics as n, i (n.id)}
        <div class="noeud" class:autres={n.kind === 'others'} style:left="{X.t / 10}%" style:top="{edge(flow.topics.length) + i * ROW}px" style:height="{ROW - 8}px" data-testid="impact-flow-node" data-node={n.id}>
          <div class="choix">
            <b class="nom" use:tip={name(n)}>{name(n)}</b>
            <span class="faits" use:tip={facts(n)}>{facts(n)}</span>
          </div>
        </div>
      {/each}
      {#each flow.groups as n, i (n.id)}
        <div class="noeud" class:autres={n.kind === 'others'} style:left="{X.g / 10}%" style:top="{edge(flow.groups.length) + i * ROW}px" style:height="{ROW - 8}px" data-testid="impact-flow-node" data-node={n.id}>
          <div class="choix">
            <b class="nom" use:tip={name(n)}>{name(n)}</b>
            <span class="faits" use:tip={facts(n)}>{facts(n)}</span>
          </div>
          {#if n.kind === 'group'}
            <a href={groupHref(n.name)} use:tip={t('impact.openGroup', { group: n.name })} aria-label={t('impact.openGroup', { group: n.name })} data-testid="impact-flow-group"><CurveIcon name="people" size={14} testid="impact-flow-group-picto" /><span aria-hidden="true">↗</span></a>
          {/if}
        </div>
      {/each}
    </div>
    <ul class="legende" data-testid="impact-flow-legend">
      <li>{t('phys.if.scale')}</li>
    </ul>
  {/if}
</div>

<style>
  .flux {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .vide {
    margin: 0;
    font-size: var(--t2);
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
    stroke: var(--accent);
    stroke-opacity: 0.4;
  }
  .lien.thin {
    stroke-dasharray: 1 4;
    stroke-opacity: 0.8;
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
    border-left: 4px solid var(--accent);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .noeud.self {
    border-color: var(--accent);
  }
  .noeud.autres {
    border-left-style: dashed;
    border-left-color: var(--muted);
  }
  .choix {
    display: flex;
    flex: 1;
    align-items: baseline;
    gap: var(--s2);
    min-width: 0;
  }
  .nom,
  .faits {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    line-height: 1.15;
  }
  .nom {
    flex: 0 1 auto;
    max-width: 60%;
    font-size: var(--t2);
    font-weight: 600;
  }
  .faits {
    flex: 1 1 0;
    min-width: 0;
    color: var(--muted);
  }
  .noeud a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    text-decoration: none;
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
</style>
