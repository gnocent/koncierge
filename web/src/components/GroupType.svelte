<script lang="ts">
  // The type of a group as a badge with its pictogram, and its protocol (the assignor) beside it, muted. The names are
  // those of Kafka and are not translated. Decorative pictograms: the word says the same.
  import type { GroupType } from '../lib/api';

  let { type = 'classic', protocol, testid = 'group-type' }: { type?: GroupType; protocol?: string; testid?: string } = $props();
</script>

<span class="kind" data-testid={testid} data-type={type}>
  <span class="badge" data-testid={`${testid}-badge`}>
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      {#if type === 'share'}
        <rect x="1.5" y="5.5" width="5" height="5" rx="1" fill="#54b3fd" class="k" />
        <path d="M6.5 8H10M10 8l3-4.5M10 8l3 0M10 8l3 4.5" fill="none" class="k" stroke-width="1.1" stroke-linecap="round" />
        <circle cx="13.5" cy="3.5" r="1.6" fill="#c28efb" />
        <circle cx="13.5" cy="8" r="1.6" fill="#942e79" />
        <circle cx="13.5" cy="12.5" r="1.6" fill="#048cdc" />
      {:else if type === 'streams'}
        <path d="M1 5c2-3 4 3 7 0s4 3 7 0" fill="none" stroke="#048cdc" stroke-width="1.8" stroke-linecap="round" />
        <path d="M1 11c2-3 4 3 7 0s4 3 7 0" fill="none" stroke="#942e79" stroke-width="1.8" stroke-linecap="round" />
      {:else}
        <circle cx="8" cy="5" r="3" fill="#54b3fd" class="k" />
        <path d="M2.5 14c0-3 2.4-4.6 5.5-4.6s5.5 1.6 5.5 4.6z" class="k paper" stroke-linejoin="round" />
        {#if type === 'consumer'}<circle cx="13" cy="3" r="2" fill="#c28efb" class="k" stroke-width="1" />{/if}
      {/if}
    </svg>
    {type}
  </span>
  {#if protocol}<span class="muted small" data-testid={`${testid}-protocol`}>{protocol}</span>{/if}
</span>

<style>
  .kind {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0 var(--s1);
    white-space: nowrap;
  }
  .badge svg {
    vertical-align: -0.15em;
  }
  /* The outline and the paper follow the theme; the colours of the objects do not. */
  .k {
    stroke: var(--pic-line);
    stroke-width: 1.2;
  }
  .paper {
    fill: var(--pic-paper);
  }
</style>
