<script lang="ts">
  // The plan of a gesture saved as a CSV file, in the browser: a line for every partition of the topics of the plan (the position of the plan for
  // those it moves, the one the group holds for the others), the file that the tools of Kafka read with --from-file. The button, or the reason
  // why this plan cannot be exported (cut to its first rows, one that erases positions, a partition with no position).
  import { api, type OffsetChange, type Position } from '../lib/api';
  import { save } from '../lib/export';
  import { planCsv, planFileName } from '../lib/groupGestures';
  import { t } from '../lib/i18n';

  let { cluster, group, changes, total }: { cluster: string; group: string; changes: OffsetChange[]; total?: number } = $props();

  // The positions the group holds, read from the last collection: all of them, or the file would lack partitions.
  let current = $state.raw<Position[] | null | undefined>(undefined);
  $effect(() => {
    const [c, g] = [cluster, group];
    const ctrl = new AbortController();
    current = undefined;
    api
      .group(c, g, undefined, ctrl.signal)
      .then((d) => (current = (d.positions ?? []).length >= d.positions_total ? (d.positions ?? []) : null))
      .catch(() => !ctrl.signal.aborted && (current = null));
    return () => ctrl.abort();
  });

  const csv = $derived(planCsv(changes, total, current ?? []));
  // What the plan is refused for by itself says its own reason; without the positions the file is not offered, and says so once it is known.
  const refused = $derived.by(() => {
    if ('refused' in csv && csv.refused !== 'unknown') return csv.refused;
    if (current === null) return 'unread';
    if (current === undefined) return null;
    return 'refused' in csv ? 'unknown' : null;
  });
  const ready = $derived('text' in csv && !!current);
  const download = () => ready && 'text' in csv && save({ name: planFileName(group), blob: new Blob([csv.text], { type: 'text/csv;charset=utf-8' }) });
</script>

<span class="export" data-testid="plan-export">
  <button type="button" class="link" disabled={!ready} onclick={download} data-testid="plan-export-button">{t('action.export.button')}</button>
  {#if refused && refused !== 'empty'}
    <span class="muted small" data-testid="plan-export-refused" data-why={refused}>{t(`action.export.${refused}` as 'action.export.cut')}</span>
  {/if}
</span>

<style>
  .export {
    display: inline-flex;
    gap: 0.5rem;
    align-items: baseline;
    flex-wrap: wrap;
  }
  .small {
    font-size: 0.78rem;
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
    text-decoration: underline;
  }
  .link:disabled {
    color: var(--muted);
    cursor: not-allowed;
    text-decoration: none;
  }
</style>
