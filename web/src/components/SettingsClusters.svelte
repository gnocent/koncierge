<script lang="ts">
  // The form of the clusters: a card per cluster (its name, brokers, transport, gestures and guard), and the form of the one that is opened, in
  // foldable groups (clusters/). The section is a list; the settings of a cluster that the form does not draw (the PKCS12 stores, the hosts,
  // the KRaft controllers, the collection, the retention, the families, the access, the simulation) are kept as they are and counted.
  import ClusterCards from './clusters/ClusterCards.svelte';
  import ClusterEditor from './clusters/ClusterEditor.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import { CLUSTER_KNOWN, validateClusters } from '../lib/clusterForm';
  import type { SettingsSection } from '../lib/settings';
  import { formOf, itemPath } from '../lib/settingsForm.svelte';
  import { router } from '../lib/router.svelte';

  let {
    info,
    locked,
    onchange,
    onlost,
    onsee,
  }: {
    info: SettingsSection;
    locked: boolean;
    onchange: () => void;
    onlost: () => void;
    onsee: (version: number) => void;
  } = $props();

  const form = formOf('clusters', { known: CLUSTER_KNOWN, empty: () => [], validate: validateClusters });

  // The cluster that is opened, by its place in the list; the cards when none (or when the list no longer holds it: a draft put away).
  let opened = $state<number | null>(null);
  const at = $derived(opened !== null && opened < form.list('').length ? itemPath('', opened) : null);

  // "+ Add" opens the assistant; "Edit" keeps this editor.
  function add() {
    router.go('/clusters/new');
  }

  function remove() {
    if (opened === null) return;
    form.remove('', opened);
    opened = null;
  }
</script>

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee}>
  {#snippet fields()}
    {#if at !== null}
      <ClusterEditor {form} {at} onback={() => (opened = null)} onremove={remove} />
    {:else}
      <ClusterCards {form} onopen={(i) => (opened = i)} onadd={add} />
    {/if}
  {/snippet}
</SettingsFormPane>
