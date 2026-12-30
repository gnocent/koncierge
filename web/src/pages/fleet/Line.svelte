<script lang="ts">
  // One line of the column: a pictogram, a name (cut in the middle on ONE line, whole in the bubble) or a sentence (it wraps), what is
  // said under it, « + n » and the arrow. A link, or a button that unfolds (`onclick`).
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import type { Picto } from '../../lib/pictos';

  interface Props {
    picto: Picto;
    href?: string;
    onclick?: () => void;
    expanded?: boolean;
    /** A name of a cluster or of a subject: one line, cut in the middle. */
    name?: string;
    /** A sentence: it wraps. */
    label?: string;
    sub?: string;
    /** The sentence is red (a severe point). */
    bad?: boolean;
    more?: number;
    title?: string;
    testid?: string;
    go?: string;
  }

  let { picto, href, onclick, expanded, name, label, sub, bad = false, more = 0, title, testid, go = '↗' }: Props = $props();

  let room = $state(0);
  const cut = $derived(name !== undefined && room ? fitMiddle(name, room, '600 13px sans-serif') : (name ?? ''));
  // What is cut to the eye is said whole.
  const said = $derived(name !== undefined && cut !== (title ?? name) ? [title ?? name, sub, more ? `+ ${more}` : ''].filter(Boolean).join(', ') : undefined);
</script>

{#snippet inside()}
  <svg width="17" height="17" viewBox="0 0 24 24" aria-hidden="true"><DrawPicto name={picto} x={0} y={0} size={24} /></svg>
  <span class="w" class:bad bind:clientWidth={room}>
    {#if name !== undefined}<b class="name">{cut}</b>{:else}<span class="label">{label}</span>{/if}
    {#if sub}<small class:bad>{sub}</small>{/if}
  </span>
  {#if more}<span class="n">+ {more}</span>{/if}
  <span class="go" aria-hidden="true">{go}</span>
{/snippet}

{#if href}
  <a {href} title={title ?? name} aria-label={said} data-testid={testid}>{@render inside()}</a>
{:else if onclick}
  <button type="button" aria-expanded={expanded} title={title ?? name} data-testid={testid} {onclick}>{@render inside()}</button>
{:else}
  <div title={title ?? name} data-testid={testid}>{@render inside()}</div>
{/if}

<style>
  a,
  button,
  div {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    box-sizing: border-box;
    min-height: 28px;
    margin: 0;
    padding: var(--s1) var(--s2);
    border: 0;
    border-radius: 0;
    background: none;
    box-shadow: none;
    color: var(--text);
    font-family: inherit;
    font-size: var(--t2);
    line-height: 16px;
    text-align: left;
    text-decoration: none;
    cursor: pointer;
  }
  a:not(:first-child),
  button:not(:first-child),
  div:not(:first-child) {
    border-top: 1px solid var(--border);
  }
  a:hover,
  button:hover {
    background: var(--row-hover);
  }
  .w {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .name {
    display: block;
    overflow: hidden;
    font-weight: 600;
    white-space: nowrap;
  }
  .w.bad .label {
    color: var(--bad-ink);
    font-weight: 600;
  }
  small {
    display: block;
    font-size: var(--t1);
    line-height: 15px;
    color: var(--muted);
  }
  small.bad {
    color: var(--bad-ink);
  }
  .n {
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .go {
    color: var(--muted);
    font-size: var(--t1);
  }
  svg {
    flex: none;
  }
</style>
