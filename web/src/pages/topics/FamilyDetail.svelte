<script lang="ts">
  // The family chosen on the map, in the right column: what its topics hold, then the box of its links.
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { bytes } from '../../lib/format';
  import { count, DASH } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { familySum, type SaidFact } from './says';

  let { name, topics, whole, filtered, cluster, keep, at }: {
    name: string;
    /** Those of the family among the lines read. */
    topics: SaidFact[];
    /** The lines read are all those of the list: else the figures of the family are not known. */
    whole: boolean;
    /** Filters keep some of its topics only: the figures are of those, and say so. */
    filtered: boolean;
    cluster: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    at: number | undefined;
  } = $props();

  const rows = $derived.by(() => {
    if (!whole) return [];
    const size = familySum(topics, 'size').v;
    return [
      { label: t('tboard.detail.partitions'), value: count(topics.reduce((a, r) => a + r.partitions, 0)) },
      { label: t('tboard.detail.size'), value: size === undefined ? DASH : `${topics.some((r) => r.size_partial || r.bytes === undefined) ? '≥ ' : ''}${bytes(size)}` },
    ];
  });
</script>

<ObjectDetail icon="folder" title={name} sub={filtered && whole ? tn('tboard.detail.kept', topics.length, { n: count(topics.length) }) : undefined} {rows} links={[]}>
  {#snippet around()}
    <Around {cluster} target={{ kind: 'family', name }} {keep} {at} />
  {/snippet}
</ObjectDetail>
