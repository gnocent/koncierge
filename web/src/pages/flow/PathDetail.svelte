<script lang="ts">
  // The right column of the end to end axis: the chain of the object chosen, or of the whole cluster, under « Que faire ? ».
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { Flow } from '../../lib/api';
  import type { Target } from '../../lib/around';
  import { fitMiddle } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import type { Row } from './detail';
  import type { Lu } from './address';
  import { pathRows } from './pathDetail';

  let {
    cluster,
    name,
    entire,
    at,
    keep,
    flow,
    whole,
    lu,
    mute,
    onnarrow,
    onall,
    onclose,
  }: {
    cluster: string;
    /** What the column speaks of without a choice: the thing shown alone, the text of the filter, or the cluster. */
    name: string;
    /** The drawing is the whole cluster: only the consumer groups that are late are listed. */
    entire: boolean;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The flow reduced to the choice; null while it is being read. */
    flow: Flow | null;
    /** The flow of the drawing, for the brokers of a rack. */
    whole: Flow;
    lu: Lu | null;
    mute: boolean;
    /** « Keep only this path »: undefined when the drawing is already reduced to it. */
    onnarrow?: () => void;
    /** « See the whole cluster again »: undefined when nothing narrows it. */
    onall?: () => void;
    onclose?: () => void;
  } = $props();
  /** A long name is cut in its middle, its whole in the bubble; two that would read the same stay whole. */
  function cut(rows: Row[]): Row[] {
    const seen = new Set<string>();
    return rows.map((r) => {
      if (!r.whole) return r;
      const short = fitMiddle(r.label, 150, '400 13px sans-serif');
      const label = seen.has(short) ? r.label : short;
      seen.add(label);
      return { ...r, label, title: r.label };
    });
  }
  const rows = $derived(flow ? cut(pathRows(flow, mute, { t, tn }, entire && !lu)) : []);
  // A consumer is chosen by its consumer group and its identifier, and called by its name.
  const called = $derived(lu?.kind === 'member' ? ((whole.members ?? []).find((m) => m.id === `m:${lu.name}`)?.name ?? lu.name.split('/').pop()!) : lu?.kind === 'broker' ? t('flowp.broker.name', { n: lu.name }) : lu?.kind === 'rack' ? t('flowp.path.rackName', { name: lu.name }) : (lu?.name ?? ''));
  const boxed = $derived<Target | undefined>(
    lu?.kind === 'topic' || lu?.kind === 'group' ? { kind: lu.kind, name: lu.name } : lu?.kind === 'broker' ? { kind: 'broker', ids: [Number(lu.name)] } : lu?.kind === 'rack' ? { kind: 'rack', name: lu.name, ids: (whole.broker_load ?? []).filter((b) => b.rack === lu.name).map((b) => b.id) } : undefined,
  );
  const actions = $derived([...(onnarrow ? [{ text: t('flowp.path.only'), onclick: onnarrow, testid: 'flow-path-only' }] : []), ...(onall ? [{ text: t('flowp.path.all'), onclick: onall, testid: 'flow-path-all' }] : [])]);
</script>

{#snippet box()}
  <Around {cluster} target={boxed!} {keep} {at} />
{/snippet}

<div data-testid="flow-detail">
  <ObjectDetail icon={lu ? (lu.kind === 'topic' || lu.kind === 'family' ? 'messages' : lu.kind === 'broker' ? 'broker' : lu.kind === 'rack' ? 'rack' : 'people') : 'cluster'} title={lu ? called : name} {rows} links={[]} {actions} around={boxed ? box : undefined} {onclose} />
</div>
