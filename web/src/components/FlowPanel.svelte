<script lang="ts">
  // The panel of a node of the flow: its name, its state, three figures, then its menu (« Autres actions ▾ », unfolded as a list on the page Flux): « Dans cet écran » holds « Zoomer ici » on a node that
  // zooms and « Filtrer sur lui », « Ouvrir » the tabs where the same object is seen (their pictogram). A click on a node opens it; the flow is never left
  // by a click on a node.
  import { fullRate } from '../lib/format';
  import type { FlowNode, FlowUpstream, UsualFigure } from '../lib/api';
  import { catchWord, type PanelCurve, type PanelExit } from '../lib/flow';
  import { lookedWords, noUsualWords, ratioWords, slowWords, topicWords } from '../lib/flowgap';
  import { tip } from '../lib/tip';
  import { panelFigures, writeLine } from '../lib/flowpanel';
  import { t } from '../lib/i18n';
  import Info from './Info.svelte';
  import ObjectMenu, { type Entree } from './frame/ObjectMenu.svelte';
  import Spark from './Spark.svelte';
  import SparkPair from './SparkPair.svelte';

  let {
    node,
    title,
    live,
    at,
    zoom,
    filter = null,
    exits,
    curves,
    upstream,
    usualRead,
    gapOff,
    others = 0,
    gapOpen = false,
    ongap,
    left,
    top,
    deplie = false,
    onclose,
  }: {
    node: FlowNode;
    title: string;
    live: boolean;
    /** The date of the flow, ms: what « il y a » counts from. */
    at: number;
    /** Where « Zoomer ici » leads; none for a node that does not zoom. */
    zoom: string | null;
    /** Where « Filtrer sur lui » leads: the same flow, searched on the name of the node. */
    filter?: string | null;
    exits: PanelExit[];
    /** Its curves on the period of the band, the lag first. */
    curves: PanelCurve[];
    /** A group: what upstream of it differs from its usual (live), and its usual read rate, to say why it has none. */
    upstream?: FlowUpstream;
    usualRead?: UsualFigure;
    /** Why the gap upstream is not told (a past date, a comparison); none when it is. */
    gapOff?: string | null;
    /** How many topics the fold of the topic column holds: where a topic that is not drawn went. */
    others?: number;
    gapOpen?: boolean;
    ongap?: () => void;
    /** Where it floats in the chart; none when it is docked in the column on the right. */
    left?: number;
    top?: number;
    /** The actions are unfolded as a list in the panel, with no « Autres actions ▾ » button: the page Flux only, the other flows keep the folded menu. */
    deplie?: boolean;
    onclose: () => void;
  } = $props();

  const figures = $derived(panelFigures(node, live));
  const write = $derived(writeLine(node, live, at));
  const group = $derived(node.kind === 'group');
  const noUsual = $derived(noUsualWords(usualRead));
  const gapTip = $derived(upstream ? (upstream.is_slow ? t('flow.gap.tip', { name: node.name, x: ratioWords(upstream.slow ?? 0), read: fullRate(upstream.read ?? 0), usual: fullRate(upstream.usual ?? 0) }) : t('flow.gap.tipTopics', { name: node.name })) : '');
  const badge = $derived(catchWord(node.catchup));
  // The pictogram of a way out keeps its identifier (the guard of the identifiers reads `testid:`).
  const pictoOf = { testid: 'flow-panel-picto' };
  const ici = $derived<Entree[]>([
    ...(zoom ? [{ key: 'zoom', picto: 'zoom' as const, label: t('flow.panel.zoom'), href: zoom, testid: 'flow-panel-zoom' }] : []),
    ...(filter ? [{ key: 'filter', picto: 'filter' as const, label: t('flow.panel.filter'), href: filter, testid: 'flow-panel-filter' }] : []),
  ]);
  const ouvrir = $derived<Entree[]>(exits.map((x) => ({ key: x.key, picto: x.picto, label: x.label, href: x.href, note: x.note, off: x.off, testid: `flow-panel-exit-${x.key}`, pictoTestid: pictoOf.testid })));
</script>

<div class="fpanel" class:docked={left === undefined} style:left={left === undefined ? undefined : `${left}px`} style:top={top === undefined ? undefined : `${top}px`} role="dialog" aria-label={title} data-testid="flow-panel" data-node={node.id}>
  <div class="head">
    <b class="title" data-testid="flow-panel-title">{title}</b>
    {#if badge}<span class="badge {node.state ?? ''}" data-testid="flow-panel-state">{badge}</span>{/if}
    <span class="spacer"></span>
    <button class="x" aria-label={t('flow.panel.close')} onclick={onclose} data-testid="flow-panel-close">×</button>
  </div>
  <div class="figures">
    {#each figures as f (f.key)}
      <div data-testid={`flow-panel-${f.key}`}><b>{f.value}</b><span>{f.label}</span></div>
    {/each}
  </div>
  {#if write}
    <p class="write" data-testid="flow-panel-write">{write.text} <Info text={write.help} /></p>
  {/if}
  {#each curves as c (c.key)}
    <div class="curve" data-testid={`flow-panel-curve-${c.key}`}>
      <span class="cap">{t(c.intake ? 'flow.panel.curve.pair' : `flow.panel.curve.${c.key}`)}{#if c.partial} · {t('flow.panel.curve.partial', { n: c.partial.n, of: c.partial.of })}{/if}</span>
      {#if c.intake}
        <SparkPair read={c.cells} intake={c.intake} from={c.from} step={c.step} w={200} h={40} fmt={c.fmt} msgBytes={c.msgBytes} intakeBytes={c.intakeBytes} testid={`flow-panel-spark-${c.key}`} />
        <div class="key" data-testid="flow-panel-pair-key">
          <span><i class="k in"></i>{t('flow.pair.produced')}</span><span><i class="k rd"></i>{t('flow.pair.read')}</span><span><i class="k wide"></i>{t('flow.pair.widening')}</span>
        </div>
      {:else}
        <Spark cells={c.cells} from={c.from} step={c.step} w={200} h={40} na={c.na} fmt={c.fmt} msgBytes={c.msgBytes} bytesFloor={c.bytesFloor} testid={`flow-panel-spark-${c.key}`} />
        {#if c.intakeNa}<span class="note" data-testid="flow-panel-intake-na">{c.intakeNa}</span>{/if}
      {/if}
      <div class="axis"><span>{t('flow.panel.curve.from')}</span><span>{t(live ? 'flow.panel.curve.now' : 'flow.panel.curve.end')}</span></div>
    </div>
  {/each}
  {#if group}
    <div class="gap" data-testid="flow-panel-gap-block">
      {#if gapOff}
        <button class="gapbtn" disabled use:tip={gapOff} data-testid="flow-panel-gap">{t('flow.gap.button')}</button>
      {:else if upstream}
        <button class="gapbtn" aria-pressed={gapOpen} onclick={() => ongap?.()} use:tip={gapTip} data-testid="flow-panel-gap">{t('flow.gap.button')}</button>
        {#if gapOpen}
          <div class="gaptext" data-testid="flow-panel-gap-text">
            {#if slowWords(upstream)}<p>{slowWords(upstream)}</p>{/if}
            {#if upstream.topics?.length}
              <p>{t('flow.gap.upstream')}</p>
              <ul>
                {#each upstream.topics as x (x.name)}<li data-testid={`flow-panel-gap-topic-${x.name}`} data-drawn={x.drawn}>{topicWords(x, others)}</li>{/each}
              </ul>
            {:else}
              <p data-testid="flow-panel-gap-none">{t('flow.gap.none')}</p>
            {/if}
            <p class="muted" data-testid="flow-panel-gap-below">{lookedWords(upstream)}</p>
          </div>
        {/if}
      {:else if noUsual}
        <p class="muted" data-testid="flow-panel-gap-nousual">{noUsual}</p>
      {/if}
    </div>
  {/if}
  <div class="exits"><ObjectMenu {ici} {ouvrir} cle={node.id} titre={title} testid="flow-panel-menu" {deplie} /></div>
</div>

<style>
  .gap {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .gap p {
    margin: var(--s1) 0;
  }
  .gap ul {
    margin: var(--s1) 0 var(--s1) var(--s3);
    padding: 0;
  }
  .gapbtn[aria-pressed='true'] {
    border-color: var(--accent);
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-top: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .k {
    display: inline-block;
    width: 0.8rem;
    height: 0.4rem;
    margin-right: var(--s1);
    vertical-align: 0.05rem;
  }
  .k.in {
    border-top: 2px dashed var(--muted);
    height: 0;
  }
  .k.rd {
    border-top: 2px solid var(--series-1);
    height: 0;
  }
  .k.wide {
    background: color-mix(in srgb, var(--bad) 40%, transparent);
  }
  .write {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .note {
    display: block;
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  .fpanel {
    position: absolute;
    z-index: 30;
    width: 300px;
    max-width: 100%;
    padding: var(--s2) var(--s3) var(--s2);
    background: color-mix(in srgb, var(--panel) 97%, transparent);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    box-shadow: 0 10px 26px color-mix(in srgb, var(--text) 20%, transparent);
    font-size: var(--t1);
    line-height: 1.3;
  }
  /* In the column on the right: it takes the width of the column, under its title. */
  .fpanel.docked {
    position: static;
    width: auto;
    padding: 0;
    background: none;
    border: 0;
    box-shadow: none;
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .title {
    font-size: var(--t2);
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badge {
    flex: none;
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
    color: var(--muted);
  }
  .badge.ok {
    color: var(--ok-ink, var(--text));
  }
  .badge.warn {
    color: var(--warn-ink);
  }
  .badge.bad {
    color: var(--bad-ink);
  }
  .x {
    padding: 0 var(--s1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t3);
    line-height: 1;
  }
  .figures {
    display: flex;
    gap: var(--s4);
    margin: var(--s2) 0 var(--s2);
  }
  .figures div {
    display: flex;
    flex-direction: column;
    line-height: 1.2;
    min-width: 0;
  }
  .figures b {
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .figures span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .curve {
    padding: var(--s1) 0 var(--s1);
    border-top: 1px solid var(--border);
  }
  .curve .cap {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
    margin-bottom: var(--s1);
  }
  .axis {
    display: flex;
    justify-content: space-between;
    width: 200px;
    max-width: 100%;
    font-size: var(--t1);
    color: var(--muted);
    margin-top: 0;
  }
  .exits {
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
</style>
