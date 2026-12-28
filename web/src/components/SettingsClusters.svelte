<script lang="ts">
  // The clusters: drawn, a box each by environment, and the form of the one the address opens (`edit`), in
  // foldable groups (clusters/). The section is a list; the settings of a cluster that the form does not draw (the PKCS12 stores, the hosts,
  // the KRaft controllers, the collection, the retention, the families, the access, the simulation) are kept as they are and counted.
  import { untrack } from 'svelte';
  import Boxes from '../pages/settings/Boxes.svelte';
  import ClusterSide from '../pages/settings/ClusterSide.svelte';
  import { addressOf, clusterFacts, moves } from '../pages/settings/facts';
  import { panel } from '../pages/settings/panel.svelte';
  import ClusterEditor from './clusters/ClusterEditor.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import { CLUSTER_KNOWN, validateClusters } from '../lib/clusterForm';
  import type { SettingsSection } from '../lib/settings';
  import { formOf, itemPath } from '../lib/settingsForm.svelte';
  import { t } from '../lib/i18n';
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

  // The cluster that is opened, by its place in the list: the identifier of the address is read once, as it can be changed in the form.
  let opened = $state<number | null>(null);
  const at = $derived(opened !== null && opened < form.list('').length ? itemPath('', opened) : null);
  const edit = $derived(addressOf(router.query).edit);

  $effect(() => {
    const id = edit;
    const loaded = !!form.loaded;
    untrack(() => {
      if (id === null) opened = null;
      else if (loaded && at === null) {
        const found = (form.list('') as { id?: unknown }[]).findIndex((c) => String(c.id) === id);
        if (found >= 0) opened = found;
        else router.set({ edit: null });
      }
    });
  });

  function open(i: number) {
    opened = i;
    router.set({ edit: String((form.list('') as { id?: unknown }[])[i]?.id || i + 1), lu: null });
  }
  const back = () => router.set({ edit: null });

  function remove() {
    if (opened === null) return;
    form.remove('', opened);
    back();
  }

  const facts = $derived(at === null ? null : clusterFacts(form.get(at)));
  // Against the saved version, found by its identifier: a cluster removed before it shifts the places.
  const saved = $derived((Array.isArray(form.loaded?.value) ? form.loaded.value.map(clusterFacts) : []).find((c) => c.id === facts?.id));
  const how = $derived(form.checked?.would_apply?.find((w) => w.key === info.key)?.apply ?? info.apply);

  $effect(() => {
    panel.editing = facts ? { name: facts.name, env: facts.env } : undefined;
    return () => (panel.editing = undefined);
  });
  // Removing stands beside the views of the panel, shut under the same condition as the fields.
  $effect(() => {
    if (at === null || !form.loaded || form.verified || form.saved) return;
    panel.tools = tools;
    return () => (panel.tools = undefined);
  });
  $effect(() => {
    if (at === null) return;
    panel.side = side;
    // The boxes may have put their own detail there already.
    return () => untrack(() => panel.side === side && (panel.side = undefined));
  });
</script>

{#snippet tools()}
  <button type="button" class="remove" disabled={info.read_only || locked} title={t('settings.form.clusters.removeNote')} onclick={remove} data-testid="settings-cluster-remove">{t('settings.form.clusters.remove')}</button>
{/snippet}

{#snippet side()}
  {#if at !== null && facts}
    <ClusterSide
      cluster={facts}
      moves={saved ? moves(saved, facts) : []}
      {at}
      readOnly={info.read_only || locked}
      reason={info.reason}
      editing={{ how, next: form.next, back: form.verified || form.saved ? undefined : back }}
    />
  {/if}
{/snippet}

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee}>
  {#snippet drawing()}
    <Boxes {form} {info} readOnly={info.read_only || locked} onopen={open} />
  {/snippet}
  {#snippet fields()}
    {#if at !== null}
      <ClusterEditor {form} {at} />
    {/if}
  {/snippet}
</SettingsFormPane>

<style>
  .remove {
    color: var(--bad-ink);
  }
</style>
