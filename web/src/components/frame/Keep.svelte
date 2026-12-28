<script lang="ts">
  // « Garder un œil » (alert, pin, annotate): a drawing and a word, without an outline, side by side.
  import CurveIcon from '../CurveIcon.svelte';
  import PinButton from '../dashboard/PinButton.svelte';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { arrival, type Pin, type Way } from '../../lib/ways';

  let { items = [], pin }: { items?: Way[]; pin?: Pin | Pin[] } = $props();
</script>

{#snippet words(w: Way)}
  {@const said = w.href ? arrival(w.href, router.path, t) : undefined}
  <CurveIcon name={w.icon ?? said?.icon ?? 'chain'} size={16} testid="keep-icon" />{w.name ?? said?.name}
{/snippet}

<p class="keep" data-keep>
  {#each items as w, i (i)}
    {#if w.href}
      <a data-go href={w.href} onclick={w.onclick} data-testid={w.testid} use:tip={w.title}>{@render words(w)}</a>
    {:else}
      <button type="button" onclick={w.onclick} data-testid={w.testid} use:tip={w.title}>{@render words(w)}</button>
    {/if}
  {/each}
  {#each pin ? [pin].flat() : [] as p (p.testid)}<PinButton block={p.block} testid={p.testid} name={p.name} keep />{/each}
</p>

<style>
  .keep {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    margin: var(--s2) 0 0;
  }
  a,
  button {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    min-height: 24px;
    height: 24px;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 500;
    text-decoration: none;
    cursor: pointer;
  }
  a:hover,
  button:hover {
    color: var(--accent);
    text-decoration: none;
  }
  @media (max-width: 800px) {
    a,
    button {
      min-height: 40px;
      height: 40px;
    }
  }
</style>
