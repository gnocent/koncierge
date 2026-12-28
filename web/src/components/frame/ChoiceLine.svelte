<script lang="ts" module>
  import type { Forme } from '../../lib/choiceLine';

  export type Vue = { forme: Forme; id: string; testid: string; off?: boolean; why?: string };
</script>

<script lang="ts">
  // The one line of choice of a screen (v0.59): on the left the axis (`Blocks`, the tag of each block carries its answer), on the right
  // the view (`ViewSwitch`, named), always Drawing, Time, Table. A half with a single choice is left out; with neither, no line. An axis
  // that cannot be taken says so in its choice (`off`, `why`). Where the line is too narrow for one row, words leave one after the other: the
  // question, the answer of the chosen axis (the drawing gives it), then every answer.
  import type { Snippet } from 'svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ViewSwitch from './ViewSwitch.svelte';
  import { choiceHalves } from '../../lib/choiceLine';
  import { t } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';

  let {
    name,
    lead,
    before,
    question,
    axes,
    axe,
    onaxe,
    vues,
    vue,
    onvue,
  }: {
    /** Names the line and its axes for the tests: `${name}-line`, `${name}-${axis}`. */
    name: string;
    /** A word at the head of the line and the choices that follow it, before the question (`Flow [End to end] by`): an axis of its own, read with the others. */
    lead?: string;
    before?: Choice<string>[];
    /** The question the axes answer, said at the head of the line; a snippet when a part of it is a control. */
    question?: string | Snippet;
    axes?: Choice<string>[];
    axe?: string;
    onaxe?: (v: string) => void;
    vues?: Vue[];
    vue?: string;
    onvue?: (id: string) => void;
  } = $props();

  const PICTOS: Record<Forme, Picto> = { drawing: 'drawing', time: 'curve', table: 'table' };

  const halves = $derived(choiceHalves(axes, vues));
  const isBefore = $derived(!!before?.some((c) => c.value === axe));
  let line = $state<HTMLDivElement | null>(null);
  // Words leave only where that brings the line back to one row: on a phone, where it takes two anyway, they stay.
  $effect(() => {
    const el = line;
    if (!el) return;
    let frame = 0;
    const oneRow = () => {
      const parts = [...el.children, ...el.querySelectorAll('[role="group"] button')].map((c) => c.getBoundingClientRect()).filter((r) => r.height);
      return Math.max(...parts.map((r) => r.top)) < Math.min(...parts.map((r) => r.bottom));
    };
    const fit = () => {
      frame = 0;
      delete el.dataset.terse;
      for (const step of ['1', '2', '3']) {
        if (oneRow()) return;
        el.dataset.terse = step;
      }
      if (!oneRow()) delete el.dataset.terse;
    };
    const later = () => (frame ||= requestAnimationFrame(fit));
    const size = new ResizeObserver(later);
    size.observe(el);
    const content = new MutationObserver(later);
    content.observe(el, { childList: true, subtree: true, characterData: true });
    return () => {
      cancelAnimationFrame(frame);
      size.disconnect();
      content.disconnect();
    };
  });

  const items = $derived(halves.views.map((v) => ({ id: v.id, titre: t(`frame.view.${v.forme}`), picto: PICTOS[v.forme], testid: v.testid, off: v.off, why: v.why })));
</script>

{#if halves.axes.length || items.length || before?.length}
  <div class="choiceline" data-anchor="mesure" data-testid="{name}-line" bind:this={line}>
    {#if lead && before?.length}<span class="question words">{lead}</span><Blocks {name} label={lead} choices={before} value={isBefore ? axe : null} onchange={onaxe} bare />{/if}
    {#if question}<span class="question" class:words={typeof question === 'string'} class:joins={!!before?.length}>{#if typeof question === 'string'}{question}{:else}{@render question()}{/if}</span>{/if}
    {#if halves.axes.length}<Blocks {name} label={typeof question === 'string' ? question : t('frame.axis.label')} choices={halves.axes} value={isBefore ? null : axe} onchange={onaxe} bare />{/if}
    {#if items.length}<span class="side"><ViewSwitch {items} valeur={vue ?? ''} onchange={(id) => onvue?.(id)} noms /></span>{/if}
  </div>
{/if}

<style>
  .choiceline {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
    min-height: 34px;
    min-width: 0;
  }
  .question {
    font-size: var(--t3);
    font-weight: 600;
  }
  /* The word between the choices before the question and the axes: it joins them, it opens nothing. */
  .question.joins {
    color: var(--muted);
    font-size: var(--t2);
    font-weight: 400;
  }
  .side {
    display: inline-flex;
    margin-left: auto;
  }
  /* An axis reads on one line, its answer beside its name: the blocks of the line are flat, the chosen one underlined. */
  .choiceline :global(.blocks) {
    gap: var(--s1);
  }
  .choiceline :global(.block),
  .choiceline :global(.block.tagged) {
    flex-direction: row;
    align-items: baseline;
    gap: var(--s2);
    height: 30px;
    padding: 0 var(--s2);
    border-color: transparent;
    background: none;
    box-shadow: none;
    font-size: var(--t2);
    line-height: 28px;
    white-space: nowrap;
  }
  .choiceline :global(.block .tag) {
    font-size: var(--t1);
    font-weight: 400;
  }
  .choiceline:global([data-terse]) .question.words,
  .choiceline:global([data-terse='2']) :global(.block[aria-pressed='true'] .tag),
  .choiceline:global([data-terse='3']) :global(.block .tag) {
    display: none;
  }
  .choiceline :global(.block[aria-pressed='true']) {
    background: var(--accent-soft);
    color: var(--accent);
    box-shadow: inset 0 -2px 0 var(--accent);
  }
</style>
