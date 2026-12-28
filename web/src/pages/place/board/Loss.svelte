<script lang="ts">
  // The « If it stops » block of an object, under its figures.
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import { pictos } from '../../../lib/pictos';
  import { t } from '../../../lib/i18n';
  import type { LossLine } from './loss';

  let { lines, machine = false }: { lines: LossLine[]; /** A machine is feminine in French. */ machine?: boolean } = $props();
</script>

<div class="loss" data-testid="board-loss">
  <b>{t(machine ? 'pb.loss.titleMachine' : 'pb.loss.title')}</b>
  {#each lines as l (l.id)}
    <p class={l.tone} data-testid={`board-loss-${l.id}`}>
      {#if l.id === 'leaders'}<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" aria-hidden="true">{@html pictos.crown}</svg>
      {:else}<svg class="mark" width="15" height="15" viewBox="0 0 15 15"><DrawMark x={7.5} y={7.5} r={6.5} state={l.tone || 'unknown'} label={l.text} /></svg>{/if}
      <span>{l.text}</span>
    </p>
  {/each}
</div>

<style>
  .loss {
    margin: var(--s3) 0;
    font-size: var(--t2);
  }
  p {
    display: flex;
    gap: var(--s2);
    align-items: center;
    margin: var(--s1) 0 0;
  }
  svg {
    flex: none;
  }
  svg:not(.mark) :global(.k) {
    stroke: var(--pic-line);
  }
  svg:not(.mark) :global(.w) {
    fill: var(--pic-paper);
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
