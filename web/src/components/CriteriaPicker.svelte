<script lang="ts" module>
  import type { CriterionName } from '../lib/api';

  /** A criterion of a plan, switched on or off, its tolerance in percent. */
  export interface PickedCriterion {
    name: CriterionName;
    on: boolean;
    tolerance: number;
  }
</script>

<script lang="ts">
  // The criteria of a rebalance, in their order: a toggle block each, up and
  // down to change the order, its tolerance on notches with an exact entry
  // behind. A criterion switched off keeps its place, greyed; the last one on
  // stays on, a plan evening out nothing being no plan.
  import { t } from '../lib/i18n';
  import StepSlider from './StepSlider.svelte';

  let {
    criteria,
    onchange,
    name,
  }: {
    criteria: PickedCriterion[];
    onchange: (c: PickedCriterion[]) => void;
    /** Names the pieces for the tests: `${name}-${criterion}`, then `-toggle`, `-up`, `-down`, `-tolerance`. */
    name: string;
  } = $props();

  // The usual tolerances, in percent.
  const TOLERANCES = [5, 10, 20, 50];

  const on = $derived(criteria.filter((c) => c.on));
  const rates = $derived(on.some((c) => c.name === 'produced' || c.name === 'read'));
  const label = (c: PickedCriterion) => t(`placement.criterion.${c.name}`);

  function move(i: number, by: number) {
    const next = [...criteria];
    [next[i], next[i + by]] = [next[i + by], next[i]];
    onchange(next);
  }

  function change(i: number, patch: Partial<PickedCriterion>) {
    onchange(criteria.map((c, k) => (k === i ? { ...c, ...patch } : c)));
  }
</script>

<div class="criteria" data-testid={name}>
  <span class="label">{t('placement.criteria')}</span>
  <ol>
    {#each criteria as c, i (c.name)}
      {@const last = c.on && on.length === 1}
      <li class:off={!c.on} data-testid={`${name}-${c.name}`} data-on={c.on} data-rank={c.on ? on.indexOf(c) + 1 : 0}>
        <span class="rank" aria-hidden="true">{c.on ? on.indexOf(c) + 1 : '·'}</span>
        <button type="button" class="block" aria-pressed={c.on} disabled={last} title={last ? t('placement.criterion.last') : undefined} onclick={() => change(i, { on: !c.on })} data-testid={`${name}-${c.name}-toggle`}>
          {label(c)}
        </button>
        <span class="order">
          <button type="button" class="arrow" disabled={i === 0} aria-label={t('placement.criterion.up', { name: label(c) })} onclick={() => move(i, -1)} data-testid={`${name}-${c.name}-up`}>↑</button>
          <button type="button" class="arrow" disabled={i === criteria.length - 1} aria-label={t('placement.criterion.down', { name: label(c) })} onclick={() => move(i, 1)} data-testid={`${name}-${c.name}-down`}>↓</button>
        </span>
        {#if c.on}
          <StepSlider
            label={t('placement.tolerance', { name: label(c) })}
            marks={TOLERANCES}
            value={c.tolerance}
            onchange={(v) => v !== null && change(i, { tolerance: v })}
            words={(v) => t('placement.tolerance.words', { n: v })}
            short={(v) => `${v} %`}
            impossible={(v) => v > 100}
            exact={{ unit: '%' }}
            name={`${name}-${c.name}-tolerance`}
          />
        {/if}
      </li>
    {/each}
  </ol>
  <p class="note" data-testid={`${name}-help`}>{t('placement.criteria.help')}</p>
  {#if rates}<p class="note" data-testid={`${name}-rates`}>{t('placement.criteria.rates')}</p>{/if}
</div>

<style>
  .criteria {
    display: grid;
    gap: 0.2rem;
    flex: 1 1 100%;
    min-width: 0;
  }
  .label {
    font-size: 0.74rem;
    color: var(--muted);
  }
  ol {
    display: grid;
    gap: 0.25rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    grid-template-columns: 1.2rem 9rem auto minmax(0, 1fr);
    align-items: center;
    gap: 0.2rem 0.5rem;
  }
  .rank {
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  li.off .rank {
    color: var(--muted);
  }
  .block {
    height: 1.9rem;
    padding: 0 0.5rem;
    border-radius: 5px;
    font-size: 0.85rem;
    font-weight: 500;
  }
  .block[aria-pressed='true'] {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .block:disabled {
    cursor: not-allowed;
  }
  .order {
    display: inline-flex;
    gap: 2px;
  }
  .arrow {
    width: 1.7rem;
    height: 1.9rem;
    padding: 0;
    font-size: 0.88rem;
  }
  .arrow:disabled {
    opacity: 0.35;
  }
  li :global(.stepper) {
    min-width: 0;
  }
  .note {
    margin: 0;
    font-size: 0.76rem;
    color: var(--muted);
  }
  @media (max-width: 700px) {
    li {
      grid-template-columns: 1.2rem minmax(0, 1fr) auto;
    }
    li :global(.stepper) {
      grid-column: 1 / -1;
    }
  }
</style>
