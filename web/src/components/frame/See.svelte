<script lang="ts">
  // « Voir »: the way to another view, and nothing changes in Kafka. A light outline, the drawing and the name of the view
  // it leads to (both from the address, see lib/ways.ts), a grey arrow. `row`: a line of the box of Ways, which draws the outline.
  import CurveIcon from '../CurveIcon.svelte';
  import { held } from '../../lib/boldNames';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { arrival, type Way } from '../../lib/ways';

  let { href, onclick, name, more, icon, count, tone, under, testid, title, pressed, row = false }: Way & { row?: boolean } = $props();

  const said = $derived(href ? arrival(href, router.path, t) : undefined);
  // A named object says what it is: the grey of the address is that of the view, not of it.
  const grey = $derived(more ?? (name ? undefined : said?.more));
</script>

{#snippet words()}
  <CurveIcon name={icon ?? said?.icon ?? 'chain'} size={16} testid="way-icon" /><span class="w"
    ><b>{held(name ?? said?.name ?? '')}</b>{#if grey}{' '}<span class="more">{held(grey)}</span>{/if}{#if under?.length}<span class="under"
        >{#each under as u, i (i)}{i ? ', ' : ''}<span class={u.tone}>{held(u.text)}</span>{/each}</span>{/if}</span
  >
  {#if count !== undefined}<span class="n {tone ?? ''}">{typeof count === 'number' ? num(count) : count}</span>{/if}
  <span class="go" aria-hidden="true">↗</span>
{/snippet}

{#if href}
  <a class="see" class:row data-way data-go {href} {onclick} data-testid={testid} use:tip={title}>{@render words()}</a>
{:else}
  <button type="button" class="see" class:row data-way aria-pressed={pressed} {onclick} data-testid={testid} use:tip={title}>{@render words()}</button>
{/if}

<style>
  .see {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    box-sizing: border-box;
    max-width: 100%;
    min-height: 28px;
    height: auto;
    margin: 0;
    padding: 0 var(--s2);
    line-height: 18px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    box-shadow: none;
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    font-weight: 400;
    text-align: left;
    text-decoration: none;
    cursor: pointer;
  }
  .see:hover,
  .see[aria-pressed='true'] {
    background: var(--accent-soft);
    border-color: var(--border-strong);
    text-decoration: none;
  }
  .row {
    display: flex;
    width: 100%;
    padding: var(--s1) var(--s2);
    border: 0;
    border-radius: 0;
    background: none;
  }
  .row:hover {
    filter: none;
  }
  .w {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .row .w {
    flex: 1;
  }
  b {
    font-weight: 600;
  }
  .more,
  .go {
    color: var(--muted);
  }
  .under {
    display: block;
    color: var(--muted);
  }
  .go {
    flex: none;
  }
  .n {
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  @media (max-width: 800px) {
    .see {
      min-height: 40px;
    }
    .row {
      min-height: 44px;
    }
  }
</style>
