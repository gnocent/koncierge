<script lang="ts">
  // The members with a static instance that are probably gone (v32, lot B3b, figure 8c): their partitions are kept until the end of the session
  // delay, so no rebalance comes. When no member is judged for want of the delay, the sentence says why instead of saying nothing.
  import type { StaticGone } from '../../lib/api';
  import { staticGonePhrase, staticReasonPhrase } from '../../lib/groupSuite';

  let { gone, reason, now }: { gone?: StaticGone[]; reason?: string; now: number } = $props();

  const why = $derived(gone?.length ? '' : staticReasonPhrase(reason));
</script>

{#each gone ?? [] as g (g.member)}
  <div class="banner warn" data-testid="group-static-gone" data-instance={g.instance}>{staticGonePhrase(g, now)}</div>
{/each}
{#if why}<p class="muted small" data-testid="group-static-unknown">{why}</p>{/if}
