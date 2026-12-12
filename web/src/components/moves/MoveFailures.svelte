<script lang="ts">
  // The failures of a finished job, by reason, above the list of its partitions: the sentence, how many, the text of the broker
  // folded; a click keeps the partitions of that reason in the list below, a second one lets them all back.
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { itemTold } from '../../lib/refusals';

  let { failures, total, picked, pick }: { failures: { error: string; n: number }[]; total: number; picked: string | undefined; pick: (error: string | undefined) => void } = $props();
</script>

<div class="failures" data-testid="move-failures">
  <b>{tn('refusal.failures', total)}</b>
  <ol class="rg">
    {#each failures as f (f.error)}
      {@const told = itemTold(f.error)}
      <li data-testid="move-failure" data-error={f.error}>
        <div class="rh">
          <button class="pick" aria-pressed={picked === f.error} title={t('refusal.failuresPick')} onclick={() => pick(picked === f.error ? undefined : f.error)} data-testid="move-failure-pick">{told.phrase}</button>
          <span class="hb" aria-hidden="true"><i class="b" style:width={`${Math.max(4, (f.n / Math.max(total, 1)) * 100)}%`}></i></span>
          <span class="num">{num(f.n)}</span>
        </div>
        {#if told.orig}
          <details class="orig"><summary>{t('refusal.original')}</summary><pre>{told.orig}</pre></details>
        {/if}
      </li>
    {/each}
  </ol>
</div>

<style>
  .failures {
    margin: 0 0 var(--s2);
  }
  .rg {
    list-style: none;
    margin: var(--s1) 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .rg > li {
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s1) var(--s2);
    background: var(--surface);
    font-size: var(--t1);
  }
  .rh {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 9rem auto;
    gap: var(--s1) var(--s2);
    align-items: center;
  }
  .pick {
    all: unset;
    cursor: pointer;
    text-align: left;
  }
  .pick:hover,
  .pick[aria-pressed='true'] {
    text-decoration: underline;
  }
  .pick:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .hb {
    height: 0.5rem;
    border-radius: var(--r1);
    background: var(--tile-border);
    overflow: hidden;
  }
  .b {
    display: block;
    height: 100%;
    background: var(--bad);
  }
  .num {
    font-variant-numeric: tabular-nums;
  }
  .orig {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  @media (max-width: 640px) {
    .rh {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .hb {
      display: none;
    }
  }
</style>
