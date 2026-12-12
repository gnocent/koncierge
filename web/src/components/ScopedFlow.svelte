<script lang="ts">
  // The flow of the cluster zoomed on a group, or on a group and a topic (the first tab of the page of a group and of the crossing): the
  // `FlowChart` of the page Flux with the detail of the consumers on, its curves over the period of the band, and the node chosen opening its
  // panel in place. The caller says where « Zoomer ici » and the ways out of a node lead; the clicks stay here, none leaves the tab.
  import { untrack } from 'svelte';
  import { api, type Flow, type FlowNode, type GroupUsual } from '../lib/api';
  import { nodeName, type PanelExit, type RateWindow } from '../lib/flow';
  import { gapOff } from '../lib/flowgap';
  import { panelCurves } from '../lib/flowpanel';
  import { t } from '../lib/i18n';
  import { crossingParams } from '../lib/crossing-places';
  import { crossing, enc } from '../lib/router.svelte';
  import { periodColumns } from '../lib/period';
  import { Poll } from '../lib/poll.svelte';
  import FlowChart from './FlowChart.svelte';

  let {
    cluster,
    base,
    keep,
    scope,
    at,
    win,
    testid = 'scoped-flow',
    panel = true,
    selected = $bindable(null),
  }: {
    cluster: string;
    base: string;
    /** Builds a link that keeps the date and the window. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** What the flow is zoomed on: a group, and a topic when it is the crossing. */
    scope: { group: string; topic?: string };
    at: number | undefined;
    win: string | null;
    testid?: string;
    /** The panel of the node selected opens under it; false when the page shows it elsewhere (the column on the right, with `panelProps`). */
    panel?: boolean;
    /** The node whose panel is open. */
    selected?: string | null;
  } = $props();

  const poll = new Poll();
  let flow = $state.raw<Flow | null>(null);
  let gapOpen = $state(false);
  const asked = $derived(JSON.stringify([cluster, scope, at ?? null, win]));
  $effect(() => {
    const [c, s, d, w] = JSON.parse(asked) as [string, typeof scope, number | null, string | null];
    untrack(() => {
      const { cols, step } = periodColumns(w);
      poll.start(
        async (signal) => {
          const to = d ?? Date.now();
          const r = await api.flow(c, { ...s, members: '1', series: '1', cols: String(cols), from: String(to - cols * step * 1000), to: String(to) }, d ?? undefined, signal);
          if (signal.aborted) return;
          flow = r;
        },
        d === null,
      );
    });
    selected = null;
    return () => poll.stop();
  });
  const { group } = $derived(scope);
  const topicOfPartition = (n: FlowNode) => n.id.slice(3, n.id.lastIndexOf('/'));
  /** Where « Zoomer ici » leads: from the flow of a group, a topic opens its crossing (and stays in its flow); nothing else zooms. */
  const zoom = (n: FlowNode): string | null => (n.kind === 'topic' && !scope.topic ? keep(crossing(cluster, group, n.name), crossingParams('flow', true)) : null);
  /** The ways out of a node: the tabs where the same object is seen. A member leads to its partitions and to its machine. */
  function exits(n: FlowNode): PanelExit[] {
    const exit = (key: string, picto: PanelExit['picto'], label: string, href: string): PanelExit => ({ key, picto, label, href });
    switch (n.kind) {
      case 'topic':
        return [exit('topics', 'cylinder', t('flow.exit.topics'), keep(`${base}/t/${enc(n.name)}`))];
      case 'member': {
        // The crossing of the group with the first topic the member reads, its partitions only; without any, the members of the group.
        const topic = scope.topic ?? n.assigned?.[0]?.slice(0, n.assigned[0].lastIndexOf('/'));
        const id = n.id.slice(n.id.indexOf('/') + 1);
        return [
          exit('parts', 'flow', t('flow.exit.memberParts'), topic ? keep(crossing(cluster, group, topic), { view: 'partitions', member: id || undefined }) : keep(`${base}/g/${enc(group)}`, { view: 'members', sub: 'messages' })),
          exit('machine', 'cluster', t('flow.exit.memberMachine'), keep(`${base}/flow`, { group, view: 'physical', members: '1' })),
        ];
      }
      case 'partition': {
        const tp = topicOfPartition(n);
        return [
          exit('partition', 'cylinder', t('flow.exit.partition'), keep(`${base}/t/${enc(tp)}`, { tab: 'activity', view: 'curves', partition: n.name })),
          exit('around', 'messages', t('flow.exit.around'), keep(`${base}/messages`, { topic: tp, partition: n.name, group })),
        ];
      }
    }
    return [];
  }
  const href = (n: FlowNode): string => zoom(n) ?? exits(n)[0]?.href ?? keep(scope.topic ? crossing(cluster, group, scope.topic) : `${base}/g/${enc(group)}`);
  const trouble = (n: FlowNode): string => zoom(n) ?? keep(`${base}/g/${enc(group)}`, { view: 'members', sub: 'messages' });
  /** What `FlowPanel` takes for the node `id`, for the page that rents it a place in the column on the right; null when the flow has no such node. */
  export function panelProps(id: string | null) {
    if (!flow || !id) return null;
    const node = [flow.groups, flow.topics, flow.members, flow.brokers, flow.producers, flow.scope].flatMap((l) => l ?? []).find((n) => n.id === id);
    if (!node) return null;
    return {
      node,
      title: nodeName(node, flow),
      live: flow.live,
      at: flow.at,
      zoom: zoom(node),
      exits: exits(node),
      curves: panelCurves(flow, node),
      upstream: flow.upstream?.[node.id],
      usualRead: (flow.usual?.[node.id] as GroupUsual | undefined)?.read,
      gapOff: gapOff(flow),
      others: flow.topics?.find((n) => n.id === 'others:topics')?.count ?? 0,
      gapOpen,
      ongap: () => (gapOpen = !gapOpen),
    };
  }
  const over: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
</script>

<div class="scoped" data-testid={testid}>
  {#if flow && (flow.links ?? []).length}
    <FlowChart {flow} {href} {trouble} animate={true} {over} {zoom} {exits} {panel} bind:selected bind:gapOpen />
  {:else if flow}
    <p class="muted none" data-testid={`${testid}-none`}>{t('flow.noLink')}</p>
  {:else if poll.status === 'failed'}
    <p class="banner warn" data-testid={`${testid}-error`}>{t('common.error', { msg: poll.message })}</p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</div>
