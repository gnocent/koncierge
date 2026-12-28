<script lang="ts">
  // The right column of the Flow screen under « Que faire ? »: the chosen object, its lines and its ways out (see `detail.ts`).
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api, type Flow, type FlowNode } from '../../lib/api';
  import type { Target } from '../../lib/around';
  import { clusters } from '../../lib/clusters.svelte';
  import { bytes } from '../../lib/format';
  import { stateWord } from '../../lib/groupStateText';
  import { t, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { flowZoom } from '../../lib/zoomOn';
  import type { Lu } from './address';
  import Behind from './Behind.svelte';
  import { detailOf, nodeOf, type Way } from './detail';
  import People from './People.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    flow,
    here,
    lu,
    mute,
    note,
    onlit,
    onclose,
  }: {
    onclose?: () => void;
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    flow: Flow;
    /** The flow as the drawing shows it when it is reduced to brokers. */
    here?: Flow;
    lu: Lu;
    mute: boolean;
    note?: string;
    /** The topics to light in the drawing. */
    onlit: (ids: string[]) => void;
  } = $props();
  const node = $derived(nodeOf(flow, lu));

  // The logical view says neither who coordinates a consumer group nor its members: they are asked apart, at each reading of the flow.
  const group = $derived(lu.kind === 'group' ? lu.name : undefined);
  let read = $state.raw<{ of: string; coordinator?: number; members: FlowNode[] }>({ of: '', members: [] });
  let failed = $state(false);
  let again = $state(0);
  const of = $derived(`${cluster}|${group}|${at ?? ''}`);
  $effect(() => {
    const [c, g, d, key] = [cluster, group, at, of];
    void [flow.at, again];
    if (g === undefined) return;
    const stop = new AbortController();
    api.flow(c, { group: g, view: 'physical', members: '1', people: '1' }, d, stop.signal).then(
      (r) => {
        read = { of: key, coordinator: r.broker_load?.find((b) => b.coordinates > 0)?.id, members: r.members ?? [] };
        failed = false;
      },
      () => {
        if (stop.signal.aborted) return;
        // Figures of an older reading are not left beside those of this one.
        read = { of: key, members: [] };
        failed = true;
      },
    );
    return () => stop.abort();
  });
  const coordinator = $derived(read.of === of ? read.coordinator : undefined);
  const members = $derived(read.of === of ? read.members : []);

  const detail = $derived(detailOf({ flow, here, lu, mute, past: at !== undefined, operates: clusters.operates(cluster), registry: !!clusters.byId(cluster)?.schema_registry, coordinator, words: { t, tn, bytes, state: stateWord } }));
  // Zooming on one keeps the family above it, the search and what is shown of the consumers: the way back up finds them.
  const kept = (names: string[]) => Object.fromEntries(names.flatMap((k) => (router.query.has(k) ? [[k, router.query.get(k)!]] : [])));
  const carried = (w: Way) => (w.path === '/flow' ? kept([...(w.id === 'onlyHim' ? ['family', 'group_family'] : []), 'q', 'trouble', 'unread', 'nature', 'members', 'lag']) : {});
  const href = (w: Way) => keep(`${base}${w.path}`, { ...carried(w), ...w.query });
  // The button that shows the object alone does what a second click does.
  const narrow = (w: Way) => {
    const to = ['family', 'onlyHim', 'onlyFamily'].includes(w.id) ? flowZoom(router.query, lu) : null;
    return to === null ? null : `${router.path}?${to}`;
  };
  // A way that stays on this screen narrows the drawing: a gesture. The others are named by their address, and say in grey what
  // it does not.
  const off = (w: Way) => !!w.off || w.path === '/flow';
  // Already shown alone: nothing to offer.
  const done = (w: Way) => ['family', 'onlyHim', 'onlyFamily'].includes(w.id) && flowZoom(router.query, lu) === null;
  const MORE: Partial<Record<Way['id'], Parameters<typeof t>[0]>> = { late: 'flowp.way.latest', schemas: 'flowp.way.schemas', position: 'flowp.way.worst', messages: 'flowp.way.here' };
  // A topic names the group it leads to: it is not the object of the column.
  const reader = (w: Way) => (w.id === 'group' && lu?.kind === 'topic' ? decodeURIComponent(w.path!.slice('/g/'.length)) : undefined);
  const boxed = $derived<Target | undefined>(lu.kind === 'topic' || lu.kind === 'group' ? { kind: lu.kind, name: lu.name } : lu.kind === 'broker' ? { kind: 'broker', ids: [Number(lu.name)] } : lu.kind === 'rack' ? { kind: 'rack', name: lu.name, ids: (flow.broker_load ?? []).filter((b) => b.rack === lu.name).map((b) => b.id) } : undefined);
  // The box names each consumer group of a topic.
  const rows = $derived((detail?.rows ?? []).filter((r) => !boxed || r.label !== t('flowp.of.readBy')));
  // The box leads to all of them.
  const links = $derived((detail?.ways ?? []).filter((w) => !off(w) && !boxed).map((w) => ({ href: href(w), name: reader(w), more: MORE[w.id] && t(MORE[w.id]!) })));
  // The box does not say where a consumer group stopped: the way to its messages there joins it.
  const extra = $derived((detail?.ways ?? []).filter((w) => w.id === 'messages' && !off(w) && lu.kind === 'group').map((w) => ({ href: href(w), more: t('flowp.way.here') })));
  const actions = $derived((detail?.ways ?? []).filter((w) => off(w) && !done(w)).map((w) => (w.off ? { text: t('flowp.go.messages'), shut: t('flowp.go.messagesOff'), onclick: () => {} } : { text: t(`flowp.go.${w.id}` as Parameters<typeof t>[0]), onclick: () => router.go(narrow(w) ?? href(w)) })));
</script>

{#snippet box()}
  <Around {cluster} target={boxed!} {keep} {at} {extra} />
{/snippet}

{#if detail}
  <div data-testid="flow-detail">
    <ObjectDetail icon={detail.icon} title={detail.title} rows={rows} {links} {actions} around={boxed ? box : undefined} {onclose}>
      {#snippet below()}
        {#if detail!.said}<p class="said">{detail!.said}</p>{/if}
      {/snippet}
      {#snippet after()}
        {#if node}<Behind {flow} {node} {onlit} />{/if}
        <People {members} {mute} />
        {#if group !== undefined && failed}
          <p class="note" data-testid="flow-people-failed">{t('flowp.member.failed')} <button type="button" onclick={() => again++}>{t('flowp.state.retry')}</button></p>
        {/if}
        {#if note}<p class="note">{note}</p>{/if}
      {/snippet}
    </ObjectDetail>
  </div>
{/if}

<style>
  /* In a short window the column holds its ways out side by side, so that the curves stay in sight. */
  @media (max-height: 950px) {
    div :global(dl) {
      row-gap: 0;
    }
  }
  .said {
    margin: var(--s2) 0;
    color: var(--muted);
  }
  .note {
    margin: var(--s3) 0 0;
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
