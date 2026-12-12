<script lang="ts">
  // The preview of a purge as one band by partition: the log from its start to its end, what goes (start to the new start) filled, what stays
  // beside it; the three figures stay in text on the line. For a purge up to a group, the position of the group on each partition, and the
  // other groups that the purge catches up with what they lose.
  import type { PurgeView } from '../lib/api';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';

  let { view, rows }: { view: PurgeView; rows: number } = $props();

  const shown = $derived(view.partitions.slice(0, rows));
  // One scale for all the bands: the fullest log.
  const widest = $derived(Math.max(1, ...view.partitions.map((r) => r.end - r.start)));
  const pct = (n: number) => `${Math.max(0, Math.min(100, (n / widest) * 100))}%`;
</script>

<div class="bands" data-testid="plan-purge">
  {#if view.group}<p class="muted small" data-testid="plan-purge-follows">{t('purge.bands.follows', { group: view.group })}</p>{/if}
  {#each shown as r (r.partition)}
    {@const none = r.position === -1}
    <div class="row" data-testid="plan-purge-row" data-partition={r.partition} data-start={r.start} data-to={r.to} data-removed={r.removed} data-position={r.position ?? undefined} data-clamped={r.clamped ?? undefined}>
      <span class="p">{r.partition}</span>
      <span class="track" role="img" aria-label={t('purge.bands.aria', { p: r.partition, start: num(r.start), end: num(r.end), to: num(r.to) })}>
        <i class="gone" style:width={pct(r.removed)}></i><i class="kept" style:width={pct(r.end - r.to)}></i>
      </span>
      <span class="fig mono">
        {num(r.start)} → <b>{num(r.to)}</b> → {num(r.end)} · {t('purge.bands.removed', { n: num(r.removed) })}
        {#if none} · <span class="warn">{t('purge.bands.noPosition')}</span>
        {:else if r.position !== undefined} · {t('purge.col.position')} {num(r.position)}{/if}
        {#if r.clamped} · {t(`purge.clamped.${r.clamped}` as Key)}{/if}
      </span>
    </div>
  {/each}
  {#if view.partitions.length > rows}<p class="muted small">{t('action.moves.others', { n: num(view.partitions.length - rows) })}</p>{/if}
  {#if view.group}
    <div class="caught" data-testid="plan-purge-caught">
      <b>{t('purge.bands.caught')}</b>
      {#each view.caught ?? [] as c (c.group)}<p data-testid={`plan-purge-caught-${c.group}`}>{t('purge.bands.caughtLine', { group: c.group, lost: num(c.lost) })}</p>{:else}<p class="muted">{t('purge.bands.caughtNone')}</p>{/each}
    </div>
  {/if}
</div>

<style>
  .bands {
    display: grid;
    gap: var(--s1);
  }
  .row {
    display: grid;
    grid-template-columns: 2.5rem minmax(6rem, 18rem) 1fr;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .p {
    text-align: right;
    font-family: var(--mono);
  }
  .track {
    display: flex;
    height: 0.7rem;
    background: var(--well);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .gone {
    background: var(--bad);
    opacity: 0.8;
  }
  .kept {
    background: var(--ok);
    opacity: 0.55;
  }
  .fig {
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
  .caught {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .caught p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
