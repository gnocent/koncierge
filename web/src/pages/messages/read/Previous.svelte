<script lang="ts">
  // « Lectures précédentes »: the last readings of the topic, kept in this tab (see `lastReads`). Bringing one back reads nothing, after the
  // masking of the topic was asked again: a reading is not shown under other rules than its own.
  import { onMount, untrack } from 'svelte';
  import LastReads from '../../../components/messages/LastReads.svelte';
  import { api, type MessagePage } from '../../../lib/api';
  import { addressOfRequest, restate } from '../../../lib/messages/address';
  import { lastReads, type KeptRead } from '../../../lib/messages/lastReads.svelte';
  import type { ReadRequest, Reader } from '../../../lib/messages/reader.svelte';

  // The readings are kept as they are made; they are shown in the menu of « what to read », when it is open (`host`).
  let { cluster, name, reader, group, host, onbrought }: { cluster: string; name: string; reader: Reader; group: string | undefined; host: HTMLElement | undefined; onbrought: () => void } = $props();

  function into(node: HTMLElement, place: HTMLElement) {
    place.appendChild(node);
  }

  const kept = $derived(lastReads.of(cluster, name));
  let gone = $state(false);

  $effect(() => {
    const done = reader.done;
    const page = reader.page;
    if (done && page) untrack(() => void (kept.some((k) => k.at === done.at) || keep(done, page)));
  });

  /** A reading whose masking cannot be had is not kept: it could not be judged later. */
  async function keep(done: { request: ReadRequest; at: number }, page: MessagePage) {
    const [c, n] = [cluster, name];
    const masking = await api.topicMasking(c, n).catch(() => null);
    if (!masking) return;
    lastReads.add({ at: done.at, cluster: c, topic: n, request: done.request, page, masking: JSON.stringify(masking) });
    gone = false;
  }

  async function bringBack(k: KeptRead) {
    const now = await api.topicMasking(cluster, name).catch(() => null);
    gone = !now || JSON.stringify(now) !== k.masking;
    if (gone) return lastReads.drop(cluster, name, k.at);
    reader.restore(k.request, k.page, k.at);
    restate(addressOfRequest(k.request, group), {});
    onbrought();
  }

  onMount(() => {
    const wanted = lastReads.take(cluster, name);
    if (wanted) void bringBack(wanted);
  });
</script>

{#if host && (kept.length || gone)}
  <div class="previous" use:into={host}>
    <LastReads reads={kept} current={reader.done?.at} {gone} onpick={bringBack} />
  </div>
{/if}

<style>
  .previous {
    margin-top: var(--s3);
  }
</style>
