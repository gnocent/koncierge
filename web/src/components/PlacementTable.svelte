<script lang="ts">
  // The preview of a placement as a table, one line by broker: replicas, what arrives and leaves, data, leaders and disk,
  // before and after, with the marks the map puts on a tile (lost, emptied, left out by a ceiling, disk past the objective or the limit).
  // It says all that the map says; the map stays the first view.
  import { bytes, num, pct } from '../lib/format';
  import { t } from '../lib/i18n';

  export interface PlacementLine {
    id: number;
    replicas: number;
    replicas_after: number;
    leaders: number;
    leaders_after: number;
    in: number;
    out: number;
    bytes: number;
    bytes_after: number;
    /** The disk in whole percents, -1 when the plan does not say. */
    disk: number;
    disk_after: number;
    /** The broker the plan leaves alone. */
    same: boolean;
    lost: boolean;
    capped: boolean;
    /** The leaders of a broker all go elsewhere (balance of the leaders). */
    away: boolean;
  }

  let { lines, diskNear, diskLimit }: { lines: PlacementLine[]; diskNear: number; diskLimit: number } = $props();

  const disk = (l: PlacementLine) => (l.disk_after < 0 ? '—' : l.disk === l.disk_after ? pct(l.disk_after) : `${pct(l.disk)} → ${pct(l.disk_after)}`);
</script>

<table class="data dense" data-testid="plan-placement-table">
  <thead>
    <tr>
      <th>{t('placement.table.broker')}</th>
      <th class="num">{t('placement.replicas')}</th>
      <th class="num">{t('placement.table.moves')}</th>
      <th class="num">{t('placement.table.data')}</th>
      <th class="num">{t('placement.leadersWord')}</th>
      <th class="num">{t('placement.table.disk')}</th>
    </tr>
  </thead>
  <tbody>
    {#each lines as l (l.id)}
      <tr class:same={l.same} data-testid={`plan-placement-row-${l.id}`} data-broker={l.id} data-moved={!l.same}>
        <td class="mono">
          {l.id}
          {#if l.lost}<span class="tag bad" data-testid={`preview-lost-${l.id}`}>{t('placement.table.lost')}</span>{/if}
          {#if l.replicas > 0 && l.replicas_after === 0}<span class="tag bad" data-testid={`preview-emptied-${l.id}`}>{t('placement.table.emptied')}</span>{/if}
          {#if l.away}<span class="tag" data-testid={`preview-away-${l.id}`}>{t('placement.tile.away')}</span>{/if}
          {#if l.capped}<span class="tag warn" data-testid={`preview-capped-${l.id}`}>{t('placement.cap.tile')}</span>{/if}
          {#if l.same}<span class="tag muted">{t('placement.key.same')}</span>{/if}
        </td>
        <td class="num mono">{num(l.replicas)} → {num(l.replicas_after)}</td>
        <td class="num mono">
          {#if l.in}<span class="plus" data-testid={`preview-in-${l.id}`}>+{num(l.in)} {t('placement.arrive')}</span>{/if}
          {#if l.out}<span class="minus" data-testid={`preview-out-${l.id}`}>−{num(l.out)} {t('placement.leave')}</span>{/if}
          {#if !l.in && !l.out}—{/if}
        </td>
        <td class="num mono">{l.bytes === l.bytes_after ? bytes(l.bytes) : `${bytes(l.bytes)} → ${bytes(l.bytes_after)}`}</td>
        <td class="num mono">{num(l.leaders)} → {num(l.leaders_after)}</td>
        <td class="num mono" data-testid={`preview-disk-${l.id}`}>
          {disk(l)}
          {#if l.disk_after > diskLimit}
            <span class="tag bad" data-testid={`preview-disk-limit-${l.id}`}>{t('placement.table.disk.full', { pct: pct(diskLimit) })}</span>
          {:else if l.disk_after >= diskNear}
            <span class="tag warn" data-testid={`preview-disk-near-${l.id}`}>{t('placement.table.disk.near', { pct: pct(diskNear) })}</span>
          {/if}
        </td>
      </tr>
    {/each}
  </tbody>
</table>
<p class="key muted small" data-testid="plan-placement-table-key">{t('placement.disk.objective', { pct: pct(diskNear) })} · {t('placement.disk.limit', { pct: pct(diskLimit) })}</p>

<style>
  tr.same {
    opacity: 0.65;
  }
  .tag {
    margin-left: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .tag.bad {
    color: var(--bad-ink);
  }
  .tag.warn {
    color: var(--warn-ink);
  }
  .tag.muted {
    font-weight: 400;
  }
  .plus {
    color: var(--ok-ink, inherit);
    margin-right: var(--s1);
  }
</style>
