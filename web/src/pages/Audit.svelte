<script lang="ts">
  // The Audit (/audit): drawn, or its lines; the same for one platform access (?platform=) and "Mes actions" (?mine=1). Who operates no
  // cluster has no drawing to read (but a super administrator, that of an access): components/audit/AuditPage.svelte says so.
  import AuditPage from '../components/audit/AuditPage.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { translate } from './audit/address';
  import Board from './audit/Board.svelte';

  let { screenId }: { screenId: string } = $props();

  // An older address says the same in today's words.
  $effect.pre(() => {
    const former = translate(router.query);
    if (former) router.set(former);
  });
  const lines = $derived(!(router.query.has('platform') && session.info?.super) && router.query.get('mine') !== '1' && ((clusters.loaded && !clusters.list.some((c) => clusters.operates(c.id))) || (!clusters.loaded && !!clusters.error)));
</script>

{#if lines}
  <AuditPage {screenId} />
{:else}
  <Board {screenId} />
{/if}
