<script lang="ts">
  // « Analyser les clés »: the question and what it found. `current`: the partition that the sentence is on.
  import KeysAsk from '../../../components/messages/KeysAsk.svelte';
  import KeysResult from '../../../components/messages/KeysResult.svelte';
  import type { MessageKeys } from '../../../lib/api/messages';

  let { cluster, name, current }: { cluster: string; name: string; current?: number } = $props();

  let only = $state<number | null>(null);
  let result = $state<MessageKeys | null>(null);
</script>

<KeysAsk {cluster} {name} {current} bind:only bind:result open />
{#if result}
  {#key result}<KeysResult {result} onpartition={(p) => (only = p)} />{/key}
{/if}
