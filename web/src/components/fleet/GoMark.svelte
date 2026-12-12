<script lang="ts">
  // The way out of a line of the home screen: the pictogram of the tab it arrives on, then ↗. It sits in the link, so that the line
  // says where it goes before it is clicked (the menu of the cluster has the same pictograms).
  import CurveIcon from '../CurveIcon.svelte';
  import { arrival } from '../../lib/fleet';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { cluster, path }: { cluster: string; path: string } = $props();
  const to = $derived(arrival(path));
</script>

<span class="go" data-testid="fleet-go" data-picto={to.picto} use:tip={t('fleet.goto', { tab: t(to.tab), cluster })}>
  <CurveIcon name={to.picto} size={14} testid="fleet-go-picto" /><span aria-hidden="true">↗</span>
</span>

<style>
  .go {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
    color: var(--muted);
  }
</style>
