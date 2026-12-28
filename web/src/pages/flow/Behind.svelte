<script lang="ts">
  // Under the chosen object: its curves over the period of the foot and, for a consumer group, what upstream of it differs from its usual.
  // While that is told, the topics it names are lit in the drawing.
  import { fullRate } from '../../lib/format';
  import Info from '../../components/Info.svelte';
  import Spark from '../../components/Spark.svelte';
  import SparkPair from '../../components/SparkPair.svelte';
  import type { Flow, FlowNode } from '../../lib/api/flow';
  import { gapNodes, gapOff, lookedWords, noUsualWords, ratioWords, slowWords, topicWords } from '../../lib/flowgap';
  import { panelCurves } from '../../lib/flowpanel';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { flow, node, onlit }: { flow: Flow; node: FlowNode; onlit: (ids: string[]) => void } = $props();

  const curves = $derived(panelCurves(flow, node));
  const group = $derived(node.kind === 'group');
  const off = $derived(gapOff(flow));
  const up = $derived(flow.upstream?.[node.id]);
  const noUsual = $derived(noUsualWords((flow.usual?.[node.id] as { read?: Parameters<typeof noUsualWords>[0] } | undefined)?.read));
  const why = $derived(up ? (up.is_slow ? t('flow.gap.tip', { name: node.name, x: ratioWords(up.slow ?? 0), read: fullRate(up.read ?? 0), usual: fullRate(up.usual ?? 0) }) : t('flow.gap.tipTopics', { name: node.name })) : '');
  const others = $derived(flow.topics?.find((n) => n.kind === 'others')?.count ?? 0);

  // Told for one object: another choice starts folded.
  let asked = $state<string | undefined>(undefined);
  const open = $derived(asked === node.id && !off && !!up);
  $effect(() => {
    onlit(open ? [...gapNodes(up).keys()] : []);
    return () => onlit([]);
  });
</script>

{#each curves as c (c.key)}
  <div class="curve" data-testid={`flow-panel-curve-${c.key}`}>
    <span class="cap">{t(c.intake ? 'flow.panel.curve.pair' : `flow.panel.curve.${c.key}`)}{#if c.partial}{' · '}{t('flow.panel.curve.partial', { n: c.partial.n, of: c.partial.of })}{/if}</span>
    {#if c.intake}
      <SparkPair read={c.cells} intake={c.intake} from={c.from} step={c.step} w={220} h={40} fmt={c.fmt} msgBytes={c.msgBytes} intakeBytes={c.intakeBytes} testid={`flow-panel-spark-${c.key}`} />
      <div class="key" data-testid="flow-panel-pair-key">
        <span><i class="k in"></i>{t('flow.pair.produced')}</span><span><i class="k rd"></i>{t('flow.pair.read')}</span><span><i class="k wide"></i>{t('flow.pair.widening')}</span>
      </div>
    {:else}
      <Spark cells={c.cells} from={c.from} step={c.step} w={220} h={40} na={c.na} fmt={c.fmt} msgBytes={c.msgBytes} bytesFloor={c.bytesFloor} testid={`flow-panel-spark-${c.key}`} />
      {#if c.intakeNa}<span class="note" data-testid="flow-panel-intake-na">{c.intakeNa}</span>{/if}
    {/if}
    <div class="axis"><span>{t('flow.panel.curve.from')}</span><span>{t(flow.live ? 'flow.panel.curve.now' : 'flow.panel.curve.end')}</span></div>
  </div>
{/each}
{#if group}
  <div class="gap" data-testid="flow-panel-gap-block">
    {#if off}
      <span use:tip={off}><button type="button" disabled data-testid="flow-panel-gap">{t('flow.gap.button')}</button></span> <Info text={off} />
    {:else if up}
      <button type="button" aria-pressed={open} onclick={() => (asked = open ? undefined : node.id)} use:tip={why} data-testid="flow-panel-gap">{t('flow.gap.button')}</button>
      {#if open}
        <div data-testid="flow-panel-gap-text">
          {#if slowWords(up)}<p>{slowWords(up)}</p>{/if}
          {#if up.topics?.length}
            <p>{t('flow.gap.upstream')}</p>
            <ul>
              {#each up.topics as x (x.name)}<li data-testid={`flow-panel-gap-topic-${x.name}`} data-drawn={x.drawn}>{topicWords(x, others)}</li>{/each}
            </ul>
          {:else}
            <p data-testid="flow-panel-gap-none">{t('flow.gap.none')}</p>
          {/if}
          <p class="muted" data-testid="flow-panel-gap-below">{lookedWords(up)}</p>
        </div>
      {/if}
    {:else if noUsual}
      <p class="muted" data-testid="flow-panel-gap-nousual">{noUsual}</p>
    {/if}
  </div>
{/if}

<style>
  .curve {
    padding: var(--s2) 0 0;
    border-top: 1px solid var(--border);
    margin-top: var(--s2);
  }
  .cap,
  .note,
  .key,
  .axis {
    display: block;
    color: var(--muted);
    font-size: var(--t1);
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .axis {
    display: flex;
    justify-content: space-between;
    max-width: 220px;
  }
  .k {
    display: inline-block;
    width: 0.8rem;
    height: 0.4rem;
    margin-right: var(--s1);
  }
  .k.in {
    height: 0;
    border-top: 2px dashed var(--muted);
  }
  .k.rd {
    height: 0;
    border-top: 2px solid var(--series-1);
  }
  .k.wide {
    background: color-mix(in srgb, var(--bad) 40%, transparent);
  }
  .gap {
    margin-top: var(--s2);
  }
  .gap p {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .gap ul {
    margin: var(--s1) 0 var(--s1) var(--s3);
    padding: 0;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  button[aria-pressed='true'] {
    border-color: var(--accent);
  }
</style>
