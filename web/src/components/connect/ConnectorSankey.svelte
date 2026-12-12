<script lang="ts">
  // v34 C5.12, S-6: the flow of a connector, drawn from `connectorSankey`. A source: the system outside, the connector, the topics it writes; a sink:
  // the topics it reads, the connector, the system outside. The ribbons are as thick as the rate (one scale for all), the lag of a sink is a colour
  // and also a word and a mark (never the colour alone), a topic with no series is dashed and says so. A long name is cut in its middle and the whole
  // one is in the bubble. Presentation only: nothing is read here. Geometry and tokens of the sankey of a group.
  import { middleCut } from '../../lib/connect';
  import { rate as shortRate, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { ConnectorSankey } from '../../lib/connectorSankey';
  import { tip } from '../../lib/tip';

  let { sankey, picked, onpick }: { sankey: ConnectorSankey; picked?: string | null; onpick?: (name: string) => void } = $props();

  const ROW = 56;
  const W = 1000;
  const X = [0, 370, 740] as const;
  const NODE_W = 260;
  const CUT = 30;

  const source = $derived(sankey.type === 'source');
  const topics = $derived(sankey.topics);
  const height = $derived(Math.max(ROW, topics.length * ROW));
  const mid = $derived(height / 2);
  const yTopic = (i: number) => (height - topics.length * ROW) / 2 + i * ROW + ROW / 2;
  const top = $derived(Math.max(0, ...topics.map((x) => x.rate ?? 0)));
  const stroke = (r: number) => (top > 0 ? 1 + (r / top) * 11 : 1);
  const total = $derived(sankey.connector.rate);
  const curve = (x1: number, y1: number, x2: number, y2: number) => `M${x1},${y1} C${(x1 + x2) / 2},${y1} ${(x1 + x2) / 2},${y2} ${x2},${y2}`;
  const externalName = $derived(sankey.external || t('connector.sk.externalUnknown'));
  // The topics are on the right of a source, on the left of a sink.
  const topicX = $derived(source ? X[2] : X[0]);
  const heads = $derived(source ? [t('connector.sk.external'), t('connector.sk.connector'), t('connector.sk.topicsWritten')] : [t('connector.sk.topicsRead'), t('connector.sk.connector'), t('connector.sk.external')]);

  const ratePart = (r?: number) => (r === undefined ? '' : source ? t('connector.sk.rateWritten', { n: shortRate(r) }) : t('connector.sk.rateRead', { n: shortRate(r) }));
  const totalPart = $derived(total === undefined ? '' : t(source ? 'connector.sk.rateTotalApprox' : 'connector.sk.rateTotal', { n: shortRate(total) }));
  const lagPart = (x: (typeof topics)[number]) => (source || !x.measured ? '' : x.lag === undefined ? t('connector.sk.lagUnread') : x.lag > 0 ? t('connector.sk.lag', { n: num(x.lag) }) : t('connector.sk.noLag'));
  const facts = (x: (typeof topics)[number]) => (x.measured ? [ratePart(x.rate), lagPart(x)] : [t('connector.sk.noSeries')]).filter(Boolean).join(' · ');
  const linkTitle = (x: (typeof topics)[number]) => {
    const [a, b] = source ? [sankey.connector.name, x.name] : [x.name, sankey.connector.name];
    return [t('connector.sk.link', { source: a, target: b }), ratePart(x.rate) || t('connector.sk.noSeries'), lagPart(x)].filter(Boolean).join(' · ');
  };
</script>

<div class="flux" data-testid="connector-sankey" data-type={sankey.type} role="group" aria-label={t('connector.sk.label')}>
  <div class="entetes">
    {#each heads as h, i (i)}
      <span class="entete" style:left="{X[i] / 10}%">{h}</span>
    {/each}
  </div>
  {#if topics.length === 0}
    <p class="note" data-testid="connector-sankey-empty">{t('connector.sk.empty')}</p>
  {:else}
    <div class="dessin" style:height="{height}px">
      <svg viewBox="0 0 {W} {height}" preserveAspectRatio="none" aria-hidden="true">
        {#each topics as x, i (x.name)}
          <path
            d={source ? curve(X[1] + NODE_W, mid, X[2], yTopic(i)) : curve(X[0] + NODE_W, yTopic(i), X[1], mid)}
            class="lien {x.state}"
            class:mute={!x.measured}
            stroke-width={x.measured ? stroke(x.rate ?? 0) : 1}
            vector-effect="non-scaling-stroke"
            data-testid="connector-sankey-link"
            data-link={x.name}
          ><title>{linkTitle(x)}</title></path>
        {/each}
        <path d={source ? curve(X[0] + NODE_W, mid, X[1], mid) : curve(X[1] + NODE_W, mid, X[2], mid)} class="lien ok" stroke-width={total !== undefined && top > 0 ? 12 : 1} vector-effect="non-scaling-stroke" data-testid="connector-sankey-link" data-link="external"></path>
      </svg>
      {#each topics as x, i (x.name)}
        <div class="noeud {x.state}" class:stopped={!x.measured} style:left="{topicX / 10}%" style:top="{yTopic(i) - (ROW - 8) / 2}px" style:height="{ROW - 8}px" data-testid="connector-sankey-topic" data-node={x.name} data-measured={x.measured} data-picked={picked === x.name}>
          <button type="button" class="choix" aria-pressed={picked === x.name} onclick={() => onpick?.(x.name)} data-testid="connector-sankey-pick" data-menu-node={`t:${x.name}`}>
            <b class="nom" use:tip={x.name}>{middleCut(x.name, CUT)}</b>
            <span class="faits">{facts(x)}{#if x.state === 'warn'} · <span class="alerte warn">!</span>{/if}</span>
          </button>
        </div>
      {/each}
      <div class="noeud self" style:left="{X[1] / 10}%" style:top="{mid - (ROW - 8) / 2}px" style:height="{ROW - 8}px" data-testid="connector-sankey-connector">
        <div class="choix">
          <b class="nom" use:tip={sankey.connector.name}>{middleCut(sankey.connector.name, CUT)}</b>
          <span class="faits">{totalPart}</span>
        </div>
      </div>
      <div class="noeud ext" style:left="{(source ? X[0] : X[2]) / 10}%" style:top="{mid - (ROW - 8) / 2}px" style:height="{ROW - 8}px" data-testid="connector-sankey-external">
        <div class="choix">
          <b class="nom" use:tip={externalName}>{middleCut(externalName, CUT)}</b>
          <span class="faits">{totalPart}</span>
        </div>
      </div>
    </div>
    {#if sankey.rest.length > 0}
      <p class="note" data-testid="connector-sankey-rest">{tn('connector.sk.rest', sankey.rest.length)}</p>
    {/if}
    <p class="note">{t('connector.sk.scale')}</p>
    {#if sankey.approx}<p class="note">{t('connector.sk.approx')}</p>{/if}
  {/if}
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
    stroke: var(--ok);
    stroke-opacity: 0.45;
  }
  .lien.warn {
    stroke: var(--warn);
    stroke-opacity: 0.6;
  }
  .lien.mute {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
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
  .noeud.self {
    border-color: var(--accent);
  }
  .noeud.ext {
    border-left-color: var(--border-strong);
  }
  .noeud.warn {
    border-left-color: var(--warn);
  }
  .noeud.stopped {
    border-left-color: var(--muted);
    border-left-style: dashed;
    background: var(--surface-2);
  }
  button.choix {
    margin: 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t1);
    text-align: left;
    align-self: stretch;
    cursor: pointer;
  }
  .noeud[data-picked='true'] {
    border-color: var(--accent);
    background: var(--surface-2);
  }
  .choix {
    display: flex;
    flex: 1;
    flex-direction: column;
    justify-content: center;
    min-width: 0;
  }
  .nom,
  .faits {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .faits {
    color: var(--muted);
  }
  .alerte.warn {
    color: var(--warn);
    font-weight: 600;
  }
  .note {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
