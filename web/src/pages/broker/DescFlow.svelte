<script lang="ts">
  // The flow of a broker (Description pane): one reading of the flow of the collection (never of the cluster), at the first draw of the pane and again
  // with the date and the window; its nodes carry their curves over the period of the band. The node clicked hands its detail to the column on the right.
  import { untrack, type Snippet } from 'svelte';
  import { api, type Flow, type FlowNode } from '../../lib/api';
  import type { FlowCurve } from '../../lib/api/flow';
  import { keep } from '../../lib/links';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { brokerFlowColumns, type RackFlowNode } from '../../lib/physique/flow';
  import { panelCurves } from '../../lib/flowpanel';
  import { enc, router } from '../../lib/router.svelte';
  import { t } from '../../lib/i18n';
  import BrokerFlow from '../../components/physique/BrokerFlow.svelte';
  import FlowPanel from '../../components/FlowPanel.svelte';

  let {
    id,
    cluster,
    at,
    onside,
  }: {
    id: number;
    cluster: string;
    at: number | undefined;
    /** Hands the detail of the node clicked in the flow to the column on the right (none: nothing is open). */
    onside?: (detail: Snippet | undefined) => void;
  } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const win = $derived(router.query.get('win'));
  // Folded behind its title until opened; the opening is in the address (`flow=1`). Folded, the flow of the collection is not read.
  const open = $derived(router.query.get('flow') === '1');
  const toggle = (e: Event) => {
    e.preventDefault();
    // The address is replaced, not pushed: the page keeps its scroll and the history is not filled by each fold.
    router.set({ flow: open ? null : '1' });
  };
  let flow = $state.raw<Flow | null>(null);
  let flowOf = '';
  const poll = new Poll();
  $effect(() => {
    const [c, b, d, w, o] = [cluster, id, at, win, open];
    if (!o) {
      untrack(() => {
        poll.stop();
        picked = null;
      });
      return;
    }
    untrack(() => {
      if (flowOf !== `${c}|${b}|${d ?? ''}|${w ?? ''}`) flow = null;
      flowOf = `${c}|${b}|${d ?? ''}|${w ?? ''}`;
      const { cols, step } = periodColumns(w);
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.flow(c, { view: 'physical', replication: '1', broker: String(b), series: '1', cols: String(cols), from: String(to - cols * step * 1000), to: String(to) }, d, signal);
          if (!signal.aborted) flow = r;
        },
        d === undefined,
      );
    });
    return () => untrack(() => poll.stop());
  });
  const cols = $derived(brokerFlowColumns(flow, id));
  // A producer or a neighbour on the left produces; what is on the right reads: each takes the curve of its side first.
  const curves = $derived.by(() => {
    const out: Record<string, FlowCurve> = {};
    if (!cols || !flow) return out;
    const [p, r] = [flow.produced_series ?? {}, flow.read_series ?? {}];
    for (const n of [...cols.producers, ...cols.inbound]) if (p[n.id] ?? r[n.id]) out[n.id] = (p[n.id] ?? r[n.id])!;
    for (const n of [...cols.readers, ...cols.outbound]) if (r[n.id] ?? p[n.id]) out[n.id] = (r[n.id] ?? p[n.id])!;
    return out;
  });
  let picked = $state<string | null>(null);
  const chosen = $derived(cols && picked ? ([...cols.producers, ...cols.inbound, ...cols.readers, ...cols.outbound].find((n) => n.id === picked) ?? null) : null);
  // Another broker, another date: the node open does not follow.
  $effect(() => {
    void [cluster, id, at];
    untrack(() => (picked = null));
  });
  const select = (n: RackFlowNode) => (picked = picked === n.id ? null : n.id);
  const zoomOf = (n: FlowNode): string | null => (n.kind === 'broker' && n.id !== `b:${id}` ? keep(`${base}/b/${n.name}`, { at: at === undefined ? undefined : String(at), win: win ?? undefined }) : null);
  const filterOf = (n: FlowNode): string | null => (n.kind === 'group' || n.kind === 'producers' ? keep(`${base}/flow`, { q: n.name }) : null);
  const exitsOf = (n: FlowNode) => (n.kind === 'group' ? [{ key: 'groups', picto: 'people' as const, label: t('flow.exit.groups'), href: keep(`${base}/g/${enc(n.name)}`) }] : []);
  $effect(() => {
    onside?.(chosen && flow ? detail : undefined);
  });
  $effect(() => () => onside?.(undefined));
</script>

{#snippet detail()}
  {#if chosen && flow}
    <FlowPanel
      node={chosen.node}
      title={chosen.kind === 'broker' ? t('phys.rf.broker', { id: chosen.broker ?? chosen.name }) : chosen.name}
      live={flow.live}
      at={flow.at}
      zoom={zoomOf(chosen.node)}
      filter={filterOf(chosen.node)}
      exits={exitsOf(chosen.node)}
      curves={panelCurves(flow, chosen.node)}
      onclose={() => (picked = null)}
    />
  {/if}
{/snippet}

<details class="panel bloc" {open} aria-label={t('phys.bf.label')} data-testid="broker-flow-block">
  <summary data-testid="broker-flow-toggle" onclick={toggle}>
    <h2>{t('phys.bf.label')}</h2>
    <span class="hint" data-testid="broker-flow-hint">{t('phys.bf.hint')}</span>
  </summary>
  {#if open}
    {#if cols}
      <BrokerFlow {cols} {curves} from={flow?.series_from ?? 0} step={flow?.series_step ?? 0} onselect={select} />
    {:else if poll.status === 'failed' && !flow}
      <p class="muted" data-testid="broker-flow-error">{t('phys.fv.error', { msg: poll.message })}</p>
    {:else if !flow}
      <p class="muted" data-testid="broker-flow-loading">{t('phys.fv.loading')}</p>
    {:else}
      <p class="muted" data-testid="broker-flow-empty">{t('phys.fv.empty')}</p>
    {/if}
  {/if}
</details>

<style>
  .bloc {
    margin-bottom: var(--s3);
    padding: var(--s2) var(--s3);
    min-width: 0;
  }
  summary {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    cursor: pointer;
  }
  h2 {
    display: inline;
    margin: 0;
    font-size: var(--t2);
  }
  /* One line: the hint gives way by an ellipsis, it never pushes the block to two lines. */
  .hint {
    flex: 1 1 0;
    min-width: 0;
    overflow: hidden;
    font-size: var(--t1);
    color: var(--muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  details[open] > summary {
    margin-bottom: var(--s2);
  }
</style>
