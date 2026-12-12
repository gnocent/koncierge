<script lang="ts">
  // The send (or the stack) picked on the frise, as it went: one line each, in the right-hand column of the screen. The text that went is
  // shown on demand; what was shown is forgotten when another mark is picked.
  import SentDetail from './SentDetail.svelte';
  import type { MessageRecipient, MessageSent } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';
  import { channelName, outcomeOf } from '../../lib/sentFrise';

  let { picked, recipients }: { picked: MessageSent[]; recipients: MessageRecipient[] } = $props();

  let texts = $state<number[]>([]);
  $effect(() => {
    void picked;
    texts = [];
  });
  const say = (k: string, v?: Record<string, string>) => t(k as Key, v);
  const name = (ch: string) => channelName(ch, recipients, say);
</script>

{#each picked as m (m.id)}
  <SentDetail {m} {name} outcome={outcomeOf(m, say)} open={texts.includes(m.id)} ontoggle={() => (texts = texts.includes(m.id) ? texts.filter((x) => x !== m.id) : [...texts, m.id])} />
{/each}
