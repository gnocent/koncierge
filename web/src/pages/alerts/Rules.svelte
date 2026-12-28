<script lang="ts">
  // The pane of the rules of the cluster: the drawing, or the editor of a rule in its place.
  import AlertRules from '../../components/AlertRules.svelte';
  import type { Snippet } from 'svelte';
  import type { Format, Job } from '../../lib/export';
  import type { Etat } from '../../lib/frame.svelte';
  import { router } from '../../lib/router.svelte';
  import Board from './rules/Board.svelte';
  import { rulesData } from './rules/data.svelte';
  import { exportRules } from './rules/export';

  let {
    cluster,
    exporter = $bindable(),
    canWrite = $bindable(),
    etat = $bindable(),
    column = $bindable(),
  }: {
    cluster: string;
    /** The file of the rules, given to the bar of the screen; none while there is nothing to export. */
    exporter?: ((as: Format, when: number) => Job) | null;
    /** Whether the rules can be written: the bar of the screen shows « Nouvelle règle » then. */
    canWrite?: boolean;
    etat?: Etat;
    column?: Snippet;
  } = $props();

  const data = rulesData(() => cluster);
  const editing = $derived(!!router.query.get('edit') || router.query.get('new') === '1');
  $effect(() => {
    const items = data.view?.items;
    exporter = items?.length ? exportRules(cluster, items) : null;
    canWrite = !!data.view?.can_write;
    return () => ((exporter = null), (canWrite = false));
  });
</script>

<!-- A cluster whose rules cannot be read has no editor: the drawing says why. -->
{#if editing && data.view}
  <AlertRules {cluster} view={data.view} onsaved={data.retry} />
{:else}
  <Board {cluster} {data} bind:etat bind:column />
{/if}
