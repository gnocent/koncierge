<script lang="ts">
  // The journal of a cluster: the page of the journal of audit, filtered on the cluster (see components/audit/AuditPage.svelte).
  import type { Snippet } from 'svelte';
  import AuditPage from '../components/audit/AuditPage.svelte';

  let { cluster, screenId, fil, banners }: { cluster: string; screenId: string; fil?: { label: string; type?: string; href: string }[]; banners?: Snippet } = $props();
</script>

<AuditPage {cluster} {screenId} {fil} {banners} />
