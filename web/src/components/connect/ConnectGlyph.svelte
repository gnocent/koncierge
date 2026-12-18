<script lang="ts">
  // The little drawings of the history of a connector, in colours, as in the legend of the frise: a gesture made through Koncierge (a
  // person), a change that no gesture of Koncierge explains (a triangle), a relapse or a gesture that Connect refused (a red disc),
  // a configuration (a cog), a worker that changed (two workers and an arrow). Decorative: the line beside it says the same in words.
  import type { MarkIcon } from '../../lib/connectHistory';

  let { name, size = 16 }: { name: MarkIcon; size?: number } = $props();
</script>

<svg class="glyph" viewBox="0 0 24 24" width={size} height={size} fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true" data-icon={name}>
  {#if name === 'claim'}
    <circle class="k" cx="12" cy="7.5" r="4" fill="#5b63e8" />
    <path class="k" d="M3.8 21c0-4.6 3.6-7.4 8.2-7.4s8.2 2.8 8.2 7.4z" fill="#8b5cf6" />
  {:else if name === 'caution'}
    <path class="k" d="M12 3.2 21.2 19.6H2.8Z" fill="#f0bf63" />
    <path stroke="#262e5e" stroke-width="1.8" d="M12 9.5V14" />
    <circle cx="12" cy="16.9" r="1.1" fill="#262e5e" stroke="none" />
  {:else if name === 'severe'}
    <circle class="k" cx="12" cy="12" r="8.5" style="fill: var(--bad)" />
    <path stroke="#fff" stroke-width="2" d="M12 7.5v5.5" />
    <circle cx="12" cy="16.4" r="1.2" fill="#fff" stroke="none" />
  {:else if name === 'gear'}
    <circle class="k" cx="12" cy="12" r="6.2" fill="#a975e0" />
    <circle class="k w" cx="12" cy="12" r="2.4" />
    <path class="k" d="M12 2.8v3M12 18.2v3M2.8 12h3M18.2 12h3M5.5 5.5l2.1 2.1M16.4 16.4l2.1 2.1M18.5 5.5l-2.1 2.1M7.6 16.4l-2.1 2.1" />
  {:else}
    <rect class="k" x="1.2" y="5" width="7.6" height="14" rx="2" fill="#5b63e8" />
    <rect class="k" x="15.2" y="5" width="7.6" height="14" rx="2" fill="#4f6ef0" />
    <path class="k" d="M9.4 10.2H12.4V7.6L16.2 12L12.4 16.4V13.8H9.4Z" fill="#e062b8" />
  {/if}
</svg>

<style>
  .glyph {
    display: inline-block;
    flex: none;
    vertical-align: middle;
  }
  .glyph :global(.k) {
    stroke: var(--pic-line);
  }
  .glyph :global(.w) {
    fill: var(--pic-paper);
  }
</style>
