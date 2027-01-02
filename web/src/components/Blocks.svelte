<script lang="ts" module>
  /** One block: what it says, a tag under it (current, minimum), why it is off. */
  export interface Choice<T> {
    value: T;
    /** Names the block for the tests in place of its value, an empty one say. */
    key?: string;
    /** The whole identifier of the block when the host states it (the guard of the identifiers reads it there); else `${name}-${key ?? value}`. */
    testid?: string;
    text: string;
    tag?: string;
    tagTestid?: string;
    /** The bubble of the tag. */
    tagTip?: string;
    /** Cannot be taken, for the reason in why. */
    off?: boolean;
    why?: string;
    /** Past a guardrail: it can be taken, and says so. */
    beyond?: boolean;
    /** Still there but out of use (deleted softly): it can be taken, and is drawn apart. */
    gone?: boolean;
    /** The whole text of a block whose text is cut when long (a machine's address), in a bubble. */
    title?: string;
    /** A small orange square marks the block (a measure that comes from an agent). */
    mark?: boolean;
  }
</script>

<script lang="ts" generics="T extends string | number">
  import { tip } from '../lib/tip';
  // One value among a few, as toggle blocks: a click takes one, the others go.
  // The blocks that cannot be taken stay in view, switched off, the reason said
  // in a bubble; what is chosen is said in words beside them.
  let {
    label,
    choices,
    value = null,
    values,
    onchange,
    ontoggle,
    said,
    note,
    name,
    bare = false,
  }: {
    label: string;
    choices: Choice<T>[];
    value?: T | null;
    /** Several at once: the blocks taken, and a click toggles one (ontoggle) in place of choosing it. */
    values?: T[];
    onchange?: (v: T) => void;
    ontoggle?: (v: T) => void;
    /** The value chosen, in words. */
    said?: string;
    /** A fact about the blocks, in a sentence (a count, a cut); why a block is off goes in its `why`, a bubble. */
    note?: string;
    /** Names the blocks for the tests: `${name}-${value}`. */
    name: string;
    /** The label is only for the screen readers: the blocks stand under a heading that says what they are. */
    bare?: boolean;
  } = $props();

  const aria = (c: Choice<T>) => [c.text, c.tag, c.why].filter(Boolean).join(', ');
</script>

{#snippet block(c: Choice<T>)}
  <button
    type="button"
    class="block"
    class:beyond={c.beyond}
    class:gone={c.gone}
    class:clipped={!!c.title}
    title={c.title}
    class:tagged={!!c.tag}
    aria-pressed={values ? values.includes(c.value) : value === c.value}
    aria-label={aria(c)}
    disabled={c.off}
    data-testid={c.testid ?? `${name}-${c.key ?? c.value}`}
    onclick={() => (values ? ontoggle?.(c.value) : onchange?.(c.value))}
  >
    {#if c.mark}<span class="mark" aria-hidden="true"></span>{/if}<span class="text">{c.text}</span>
    {#if c.tag}<span class="tag" data-testid={c.tagTestid} title={c.tagTip}>{c.tag}</span>{/if}
  </button>
{/snippet}

<div class="choice" data-testid={name}>
  {#if !bare}<span class="label">{label}</span>{/if}
  <div class="line">
    <div class="blocks" role="group" aria-label={label}>
      {#each choices as c (c.value)}
        <!-- A block switched off says why in a bubble, carried by a host that stays under the pointer: a disabled button gets none.
             The host takes the focus too (the bubble opens on it) and is named by the block alone: the bubble is its description. -->
        {#if c.off && c.why}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <span class="host" role="group" aria-label={c.text} tabindex="0" use:tip={c.why}>{@render block(c)}</span>
        {:else}
          {@render block(c)}
        {/if}
      {/each}
    </div>
    {#if said}<output class="words" class:warn={choices.find((c) => c.value === value)?.beyond} data-testid={`${name}-words`}>{said}</output>{/if}
  </div>
  {#if note}<p class="note" data-testid={`${name}-note`}>{note}</p>{/if}
</div>

<style>
  .choice {
    display: grid;
    gap: 0.15rem;
    min-width: 0;
  }
  .label {
    font-size: var(--t1);
    color: var(--muted);
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.8rem;
  }
  .blocks {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
  }
  /* Square, large, a number each: the step cannot be missed. */
  .block {
    display: inline-flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-width: 2.2rem;
    height: 1.9rem;
    padding: 0 0.5rem;
    border-radius: 5px;
    font-size: 0.88rem;
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    line-height: 1.1;
  }
  .block.clipped {
    max-width: 14rem;
  }
  .block.clipped .text {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .block.tagged {
    height: 2.5rem;
  }
  .tag {
    font-size: var(--t1);
    font-weight: 500;
    color: var(--muted);
  }
  .block[aria-pressed='true'] {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .block[aria-pressed='true'] .tag {
    color: inherit;
  }
  .block.beyond {
    border-style: dashed;
    border-color: var(--warn);
  }
  .block.gone:not([aria-pressed='true']) {
    border-style: dashed;
    color: var(--muted);
  }
  .block:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }
  /* The host takes the pointer in place of the switched off block (a disabled button gets no mouse event), and the cursor says no. */
  .host {
    display: inline-flex;
    cursor: not-allowed;
  }
  .host > .block:disabled {
    pointer-events: none;
  }

  .words {
    font-size: 0.9rem;
    font-weight: 600;
  }
  .words.warn {
    color: var(--warn-ink);
  }
  .note {
    margin: 0;
    font-size: 0.76rem;
    color: var(--muted);
  }
  .mark {
    display: inline-block;
    width: 0.5rem;
    height: 0.5rem;
    margin-right: 0.3rem;
    border-radius: 1px;
    background: linear-gradient(135deg, #fdba74, #ea580c);
  }
</style>
