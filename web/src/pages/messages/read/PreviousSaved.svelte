<script lang="ts">
  // « Lectures précédentes » in the tab of the saved readings: the same readings of this tab. Picking one goes to the reader, which
  // brings it back without reading; one made under another masking is dropped and said here.
  import LastReads from '../../../components/messages/LastReads.svelte';
  import { api } from '../../../lib/api';
  import { lastReads, type KeptRead } from '../../../lib/messages/lastReads.svelte';
  import { router } from '../../../lib/router.svelte';

  let { cluster, name }: { cluster: string; name: string } = $props();

  const kept = $derived(lastReads.of(cluster, name));
  let gone = $state(false);

  async function pick(k: KeptRead) {
    const now = await api.topicMasking(cluster, name).catch(() => null);
    gone = !now || JSON.stringify(now) !== k.masking;
    if (gone) return lastReads.drop(cluster, name, k.at);
    lastReads.want(k);
    router.set({ mode: null, saved: null }, false);
  }
</script>

<LastReads reads={kept} current={undefined} {gone} onpick={pick} />
