<script lang="ts">
  // The journal of audit of all the clusters the caller operates (/audit), of one platform access (?platform=, the link of its line in the
  // settings) or "Mes actions" (?mine=1): see components/audit/AuditPage.svelte.
  import AuditPage from '../components/audit/AuditPage.svelte';

  let { screenId }: { screenId: string } = $props();
</script>

<AuditPage {screenId} />
