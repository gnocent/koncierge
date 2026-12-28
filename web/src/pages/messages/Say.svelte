<script lang="ts">
  // The sentence: pieces one opens, one panel at a time under the sentence. Escape and a click outside close it, the focus goes back
  // to the piece. What the pieces say and what their panels hold is the screen's.
  import { tick, type Snippet } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { fit, type Piece } from './say';

  let {
    pieces,
    cost,
    go,
    off = false,
    why,
    bubble,
    testid = 'messages-read',
    open = $bindable(''),
    ongo,
    panel,
  }: {
    pieces: (Piece & { icon: Picto })[];
    /** What the reading costs, two lines; `bubble` says more about it. */
    cost: [string, string];
    go: string;
    off?: boolean;
    /** Why the button is off. */
    why?: string;
    bubble?: string;
    testid?: string;
    open?: string;
    ongo: () => void;
    panel: Snippet<[string]>;
  } = $props();

  const STRONG = '600 15px sans-serif';
  const SMALL = '12px sans-serif'; // the size of `small`, and of the cost
  const COST = '600 12px sans-serif';
  const measure = (text: string, strong: boolean) => textWidth(text, strong ? STRONG : SMALL);
  const BUTTON = 2 * 16 + 2 + 8;

  let width = $state(0);
  let root: HTMLElement;
  const said = $derived(
    fit(pieces, width || Infinity, Math.max(textWidth(cost[0], COST), measure(cost[1], false)) + measure(go, true) + BUTTON, measure),
  );

  async function close(back: boolean) {
    const id = open;
    open = '';
    if (!back || !id) return;
    await tick();
    root.querySelector<HTMLElement>(`[data-piece="${id}"]`)?.focus();
  }
  function keys(e: KeyboardEvent) {
    // Ctrl+Enter reads, from any field of a panel.
    if (e.key === 'Enter' && e.ctrlKey && !off) return ongo();
    if (e.key !== 'Escape' || !open) return;
    e.stopPropagation();
    void close(true);
  }
  // Asked of the path of the event: a panel that redraws on the click has already dropped its target from the page.
  const outside = (e: PointerEvent) => {
    if (open && !e.composedPath().includes(root)) void close(false);
  };
</script>

<svelte:window onpointerdown={outside} />

<!-- svelte-ignore a11y_no_static_element_interactions (Escape only, the pieces are buttons) -->
<div class="sentence" bind:this={root} onkeydown={keys}>
  <div class="say" class:tight={said.tight} class:wrap={!said.fits} bind:clientWidth={width} role="group" aria-label={t('mread.say.label')} data-testid="messages-say">
    {#each said.pieces as p (p.id)}
      {#if p.lead}<span>{p.lead}</span>{/if}
      <button type="button" class="piece" data-anchor="phrase" class:on={open === p.id} aria-expanded={open === p.id} title={p.tip ?? (p.shown === p.title ? undefined : p.title)} data-piece={p.id} data-testid={`messages-say-${p.id}`} onclick={() => (open = open === p.id ? '' : p.id)}>
        {#if !said.bare}<CurveIcon name={p.icon as Picto} size={18} testid="messages-say-icon" />{/if}
        <span><b>{p.shown}</b><small>{p.sub}</small></span>
        <svg viewBox="0 0 10 6" width="10" height="6" aria-hidden="true"><path d={open === p.id ? 'M1 5l4-4 4 4' : 'M1 1l4 4 4-4'} /></svg>
      </button>
    {/each}
    <!-- The cost and the button stay together, at the right, on a second line too. -->
    <span class="ending" data-anchor="lire">
    <span class="cost" title={bubble} data-testid={testid === 'messages-read' ? 'messages-cost' : undefined}><b>{cost[0]}</b><small>{cost[1]}</small></span>
    <button type="button" class="go" disabled={off} title={off ? why : t('mread.say.logged')} onclick={ongo} data-testid={testid}>{go}</button>
    </span>
  </div>
  {#if open}
    <div class="panel" data-testid={`messages-panel-${open}`}>{@render panel(open)}</div>
  {/if}
</div>

<style>
  .sentence {
    position: relative;
    min-width: 0;
  }
  .say {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-height: 64px;
    padding: 0 var(--s2) 0 var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t3);
    white-space: nowrap;
  }
  .say.tight {
    gap: var(--s1);
  }
  .tight .piece {
    gap: var(--s1);
    padding: 0 var(--s1);
  }
  .say.wrap {
    flex-wrap: wrap;
    padding-block: var(--s2);
  }
  .piece {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-height: 46px;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  .piece.on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .piece svg {
    flex: none;
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.8;
  }
  b,
  small {
    display: block;
  }
  b {
    font-size: var(--t3);
    font-weight: 600;
  }
  small {
    font-size: var(--t1);
    color: var(--muted);
  }
  .ending {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-left: auto;
  }
  .tight .ending {
    gap: var(--s1);
  }
  .cost {
    text-align: right;
  }
  .cost b {
    font-size: var(--t1);
  }
  .go {
    min-height: 46px;
    padding: 0 var(--s4);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: var(--accent);
    color: var(--accent-ink, #fff);
    font-weight: 600;
  }
  .go:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .panel {
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    right: 0;
    z-index: 20;
    max-height: 70vh;
    overflow: auto;
    padding: var(--s3);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: var(--surface);
    box-shadow: var(--shadow);
  }
</style>
