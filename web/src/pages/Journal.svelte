<script lang="ts">
  // The journal of a cluster: its drawing and its table. What a reader is told stays on the page of the journal of audit, filtered on the cluster.
  import type { Snippet } from 'svelte';
  import AuditPage from '../components/audit/AuditPage.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import type { Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import Drawing from './journal/Drawing.svelte';

  let { cluster, base, at, keep, register, screenId, fil, banners }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // The switch of the audit page back to its frieze leads to the drawing, with nothing opened.
  $effect(() => {
    if (router.query.get('as') === 'frieze') router.set({ as: undefined, entry: undefined });
  });
</script>

{#if !clusters.operates(cluster)}
  <AuditPage {cluster} {screenId} {fil} {banners} />
{:else}
  <Drawing {cluster} {base} {at} {keep} {register} {screenId} {fil} {banners} />
{/if}
