<script lang="ts">
  // What a request changes, the same thing twice: today, and after. Partitions are squares, a log or a retention one bar shared by weight.
  // `compact`: the line of a list, without boxes.
  import type { Change, Side } from '../../pages/approvals/shape';
  import { t } from '../../lib/i18n';

  let { change, done = false, compact = false }: { change: Change; done?: boolean; compact?: boolean } = $props();
</script>

{#snippet state(side: Side, caption: string, after: boolean)}
  <div class="side" class:bad={side.bad} class:after={after && !done}>
    {#if !compact}<span class="cap">{caption}</span>{/if}
    <b class="big">{side.big}</b>
    {#if !compact && side.sub}<span class="sub">{side.sub}</span>{/if}
    {#if side.cells.length}
      <span class={side.grid ? 'grid' : 'bar'} aria-hidden="true">
        {#each side.cells as [kind, weight], i (i)}
          {#if weight > 0}<i class={kind} style={side.grid ? undefined : `flex-grow: ${weight}`}></i>{/if}
        {/each}
      </span>
    {/if}
  </div>
{/snippet}

<div class="change" class:compact>
  {@render state(change.before, t('aps.change.today'), false)}
  <span class="arrow" aria-hidden="true">➜</span>
  {@render state(change.after, t(done ? 'aps.change.done' : 'aps.change.after'), true)}
</div>

<style>
  .change {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    align-items: stretch;
    gap: var(--s2);
  }
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .side.after {
    border-style: dashed;
  }
  .side.bad {
    border-color: var(--bad);
  }
  .compact .side {
    padding: 0;
    border: 0;
    gap: var(--s1);
    justify-content: center;
    font-size: var(--t2);
  }
  .cap,
  .sub {
    font-size: var(--t2);
    color: var(--muted);
  }
  .big {
    font-size: var(--t4);
  }
  .compact .big {
    font-size: var(--t2);
  }
  .bad .big {
    color: var(--bad-ink);
  }
  .arrow {
    align-self: center;
    color: var(--gesture);
  }
  .bar {
    display: flex;
    gap: var(--s1);
    height: 2rem;
    margin-top: auto;
  }
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-top: auto;
  }
  .compact .bar {
    height: 0.75rem;
  }
  i {
    flex-basis: 0;
    min-width: 2px;
    border: 1px solid;
    border-radius: var(--r1);
  }
  .grid i {
    flex: none;
    width: 1.1rem;
    height: 1.1rem;
  }
  .compact .grid i {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: var(--r1);
  }
  .disk {
    border-color: var(--disk);
    background: linear-gradient(color-mix(in srgb, var(--disk) 16%, var(--surface)), color-mix(in srgb, var(--disk) 45%, var(--surface)));
  }
  .read {
    border-color: var(--series-2);
    background: linear-gradient(color-mix(in srgb, var(--series-2) 16%, var(--surface)), color-mix(in srgb, var(--series-2) 45%, var(--surface)));
  }
  .late {
    border-color: var(--bad);
    background: linear-gradient(color-mix(in srgb, var(--warn) 20%, var(--surface)), color-mix(in srgb, var(--bad) 45%, var(--surface)));
  }
  .cut {
    border-color: var(--bad);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--bad) 55%, var(--surface)) 0 2px, var(--surface) 2px 5px);
  }
  .new {
    border: 1px dashed var(--gesture);
    background: var(--surface);
  }
  .none {
    border: 1px dashed var(--border-strong);
    background: transparent;
  }
</style>
