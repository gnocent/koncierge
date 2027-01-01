<script lang="ts">
  // The balance of a bulk, line by line: what became of each connector, and the retry of the refused ones as one prepared gesture (never alone).
  // It is shown where the bulk ran under the name of its author, and from the request that was approved, where the author finds it.
  import type { BulkResult } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { middleCut } from '../../lib/connect';

  let {
    at,
    res,
    approvedBy,
    approvedAt,
    onretry,
    onclose,
    shut = '',
  }: {
    at: number;
    res: BulkResult;
    /** Who approved the request, and when, when the bulk ran from an approval. */
    approvedBy?: string;
    approvedAt?: number;
    onretry: (names: string[]) => void;
    /** Without it, the balance has no close button. */
    onclose?: () => void;
    /** When not empty, the retry is closed and this is why; absent, the retry is open. */
    shut?: string;
  } = $props();

  const refused = $derived(res.items.filter((i) => i.outcome === 'refused'));
  const lines = $derived(res.items.filter((i) => i.outcome !== 'done'));
  const why = (i: BulkResult['items'][number]) =>
    i.outcome === 'refused'
      ? t('connect.outcome.refused', { why: tk(`connect.refused.${i.reason ?? 'error'}`, {}, t('connect.refused.error')) + (i.status ? t('connect.refused.status', { status: i.status }) : '') })
      : i.outcome === 'skipped'
        ? t('connect.outcome.skipped', { why: tk(`connect.skip.${i.reason ?? ''}`, {}, '').replace(/^sauté\s: |^skipped: /, '') })
        : t(`connect.outcome.${i.outcome}` as Key);
</script>

<section class="panel balance" data-testid="bulk-result">
  <h3 data-testid="bulk-result-head">
    {t('connect.bulk.result', { at: dateTime(at, true), text: tn(`connect.bulk.done.${res.op}`, res.done) })}
    {#if approvedBy}<span class="muted small" data-testid="bulk-result-approved">{' · '}{t('connect.bulk.approvedBy', { user: approvedBy, date: approvedAt ? dateTime(approvedAt, true) : '' })}</span>{/if}
  </h3>
  <ul>
    {#each lines as i (i.connector)}
      <li data-testid="bulk-result-line" data-connector={i.connector} data-outcome={i.outcome}>
        <span class="mono" title={i.connector}>{middleCut(i.connector, 40)}</span>
        <span class:bad={i.outcome === 'refused'} class:muted={i.outcome === 'skipped'}>{why(i)}</span>
      </li>
    {/each}
    {#if res.done}
      <li class="muted" data-testid="bulk-result-done">{tn('connect.bulk.doneOthers', res.done)}</li>
    {/if}
  </ul>
  {#if refused.length}
    <button type="button" class="act" disabled={!!shut} aria-disabled={shut ? 'true' : undefined} title={shut || undefined} onclick={() => onretry(refused.map((r) => r.connector))} data-testid="bulk-retry">{tn('connect.bulk.retry', refused.length)}</button>
    {#if shut}<span class="muted small" data-testid="bulk-retry-shut">{shut}</span>{/if}
  {/if}
  {#if res.unknown}<p class="muted small" data-testid="bulk-unknown-help">{t('connect.bulk.unknownHelp')}</p>{/if}
  {#if onclose}<button type="button" class="link" onclick={onclose} data-testid="bulk-result-close">{t('connect.bulk.close')}</button>{/if}
</section>

<style>
  .small {
    font-size: var(--t1);
  }
  .link {
    background: none;
    border: 0;
    color: var(--accent);
    cursor: pointer;
    padding: 0;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    font-style: inherit;
    line-height: inherit;
  }
  .balance {
    margin: 0 0 var(--s2);
    padding: var(--s2) var(--s2);
  }
  .balance h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .balance ul {
    margin: 0 0 var(--s1);
    padding: 0;
    list-style: none;
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .balance li {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
