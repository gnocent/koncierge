<script lang="ts">
  // An empty screen (v0.59): one sentence and one button at most, centred in the room it is given; an example may follow, smaller. `picto`: what
  // there is none of, over the sentence; without it (a reading under way, a failure), the sentence stays quiet.
  import type { Snippet } from 'svelte';
  import { marks } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import DrawPicto from '../group/draw/DrawPicto.svelte';

  let {
    testid,
    phrase,
    picto,
    action,
    exemple,
  }: {
    testid: string;
    phrase: string;
    picto?: Picto;
    /** A link when it has an `href`, a button otherwise. */
    action?: { texte: string; testid: string; href?: string; onclick?: () => void };
    exemple?: Snippet;
  } = $props();
</script>

<div class="vide" class:rien={picto} data-vide data-testid={testid}>
  {#if picto}<svg class="signe" width="48" height="48" aria-hidden="true"><DrawPicto name={picto} x={0} y={0} size={48} /></svg>{/if}
  <p>{marks(phrase)}</p>
  {#if action?.href}
    <a class="geste" href={action.href} data-testid={action.testid} onclick={action.onclick}>{action.texte}</a>
  {:else if action}
    <button type="button" data-testid={action.testid} onclick={action.onclick}>{action.texte}</button>
  {/if}
  {#if exemple}<div class="exemple">{@render exemple()}</div>{/if}
</div>

<style>
  .vide {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--s3);
    height: 100%;
    min-width: 0;
    padding: var(--s4);
    text-align: center;
  }
  p {
    margin: 0;
    overflow-wrap: anywhere;
    color: var(--muted);
    font-size: var(--t2);
  }
  .rien p {
    color: var(--text);
    font-size: var(--t3);
    font-weight: 600;
  }
  .rien > button,
  .rien > .geste {
    border: 1px solid var(--accent);
    background: var(--accent);
    color: var(--surface);
    font-weight: 600;
  }
  .exemple {
    max-width: 100%;
    color: var(--muted);
    font-size: var(--t1);
  }
  .geste {
    display: inline-block;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    text-decoration: none;
  }
</style>
