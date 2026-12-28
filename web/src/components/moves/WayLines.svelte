<script lang="ts">
  // Named objects as the lines of one box of ways, five at most before a fold.
  import Ways from '../frame/Ways.svelte';
  import { tn } from '../../lib/i18n';
  import type { Way } from '../../lib/ways';

  let { ways }: { ways: Way[] } = $props();

  const SHOWN = 5;
  let open = $state(false);
  // A long topic name breaks after its separators, not in the middle of a word.
  const shown = $derived((open ? ways : ways.slice(0, SHOWN)).map((w) => ({ ...w, name: w.name?.replace(/[._-]/g, '$&\u200b') })));
</script>

<Ways ways={shown} />
{#if ways.length > SHOWN}
  <button type="button" class="fold" aria-expanded={open} onclick={() => (open = !open)}>{open ? tn('movesp.fold.less', ways.length - SHOWN) : tn('movesp.fold.more', ways.length - SHOWN)}</button>
{/if}

<style>
  .fold {
    justify-self: start;
    align-self: flex-start;
    margin: var(--s1) 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t2);
  }
</style>
