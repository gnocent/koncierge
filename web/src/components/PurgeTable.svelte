<script lang="ts">
  // The preview of a purge as a table, one line by partition: where the log starts, where it will start, where it ends, what goes.
  // Same figures as the bands, for sorting the eye by column; the band drawing stays the first view.
  import type { PurgeView } from '../lib/api';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';

  let { view, rows }: { view: PurgeView; rows: number } = $props();
</script>

{#if view.group}<p class="muted" data-testid="plan-purge-follows">{t('purge.bands.follows', { group: view.group })}</p>{/if}
<table class="data dense" data-testid="plan-purge-table">
  <thead>
    <tr>
      <th class="num">{t('messages.partition')}</th>
      <th class="num">{t('purge.col.start')}</th>
      <th class="num">{t('purge.col.to')}</th>
      <th class="num">{t('purge.col.end')}</th>
      <th class="num">{t('purge.col.removed')}</th>
      {#if view.group}<th class="num">{t('purge.col.position')}</th>{/if}
      <th>{t('purge.col.bound')}</th>
    </tr>
  </thead>
  <tbody>
    {#each view.partitions.slice(0, rows) as r (r.partition)}
      <tr data-testid="plan-purge-table-row" data-partition={r.partition} data-removed={r.removed} data-position={r.position ?? undefined} data-clamped={r.clamped ?? undefined}>
        <td class="num">{r.partition}</td>
        <td class="num mono">{num(r.start)}</td>
        <td class="num mono">{num(r.to)}</td>
        <td class="num mono">{num(r.end)}</td>
        <td class="num mono">{num(r.removed)}</td>
        {#if view.group}<td class="num mono">{#if r.position === -1}<span class="warn">{t('purge.bands.noPosition')}</span>{:else if r.position !== undefined}{num(r.position)}{/if}</td>{/if}
        <td class="muted">{#if r.clamped}{t(`purge.clamped.${r.clamped}` as Key)}{/if}</td>
      </tr>
    {/each}
  </tbody>
</table>
{#if view.partitions.length > rows}<p class="muted">{t('action.moves.others', { n: num(view.partitions.length - rows) })}</p>{/if}
{#if view.group}
  <div class="caught" data-testid="plan-purge-caught">
    <b>{t('purge.bands.caught')}</b>
    {#each view.caught ?? [] as c (c.group)}<p data-testid={`plan-purge-caught-${c.group}`}>{t('purge.bands.caughtLine', { group: c.group, lost: num(c.lost) })}</p>{:else}<p class="muted">{t('purge.bands.caughtNone')}</p>{/each}
  </div>
{/if}

<style>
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
</style>
