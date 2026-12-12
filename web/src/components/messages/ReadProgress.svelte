<script lang="ts">
  // A reading in progress: how far each partition is (messages gone through, then found), the budget it runs against, and the
  // way out that keeps what was found. Counts and sizes only: no message is shown before the reading gives its page.
  import type { ReadProgress } from '../../lib/api';
  import { bytes, duration, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  /** What a reading goes through at most, and for how long (the server's budget); the figures are told against them. */
  const SCAN_BUDGET = 200_000;
  const TIME_BUDGET_MS = 5000;

  let { progress, limit, onstop, stopping }: { progress: ReadProgress | null; limit: number; onstop: () => void; stopping: boolean } = $props();

  const kept = $derived(progress?.kept ?? 0);
  const parts = $derived(progress?.partitions ?? []);
</script>

<div class="running" role="status" data-testid="messages-running">
  <p class="line">
    <b>{t('messages.run.title')}</b> <span class="muted small" use:tip={t('messages.run.help')}>?</span>
    {#if progress}
      <span data-testid="messages-run-time">{t('messages.run.time', { s: duration(progress.elapsed_ms), budget: duration(TIME_BUDGET_MS) })}</span>
      <span data-testid="messages-run-scanned">{t('messages.run.scanned', { n: num(progress.scanned), budget: num(SCAN_BUDGET) })}</span>
      <span data-testid="messages-run-kept">{t('messages.run.kept', { n: num(kept), limit: num(limit) })}</span>
      <span data-testid="messages-run-bytes">{t('messages.run.bytes', { size: bytes(progress.bytes) })}</span>
    {:else}
      <span class="muted">{t('common.loading')}</span>
    {/if}
    <span class="spacer"></span>
    <button type="button" class="act" onclick={onstop} disabled={stopping} data-testid="messages-stop">{t('messages.run.stop', { n: num(kept) })}</button>
  </p>
  {#if parts.length}
    <ol class="parts" data-testid="messages-run-parts" aria-label={t('messages.run.parts')}>
      {#each parts as p (p.partition)}
        <li class:done={p.done} data-testid={`messages-run-part-${p.partition}`}>
          <b>{p.partition}</b>
          <span>{num(p.scanned)} · {num(p.kept)}</span>
          {#if p.done}<span class="muted small">{t('messages.run.done')}</span>{/if}
        </li>
      {/each}
    </ol>
  {/if}
</div>

<style>
  .running {    display: grid;    gap: var(--s1);    margin: var(--s1) 0;    padding: var(--s2) var(--s2);    border: 1px solid var(--accent-ring);    border-radius: var(--r2);    background: color-mix(in srgb, var(--accent) 6%, var(--surface));    font-size: var(--t1);  }
  .running p {    margin: 0;  }
  .line {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);    font-variant-numeric: tabular-nums;  }
  .parts {    display: flex;    flex-wrap: wrap;    gap: var(--s1);    margin: 0;    padding: 0;    list-style: none;  }
  .parts li {    display: flex;    align-items: baseline;    gap: var(--s1);    padding: 0 var(--s2);    border: 1px solid var(--border);    border-radius: var(--r1);    background: var(--surface);    font-size: var(--t1);    font-variant-numeric: tabular-nums;  }
  .parts li.done {    background: var(--layer);  }
  .small {    font-size: var(--t1);  }
</style>
