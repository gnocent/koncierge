<script lang="ts">
  // The changes of the topic as a table: of every partition, or of the one chosen.
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { dateTime } from '../../../lib/format';
  import { DASH } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { ChangeRow } from './table';

  let { rows, onpick }: { rows: ChangeRow[]; onpick: (partition: number) => void } = $props();

  const columns = $derived<Column<ChangeRow>[]>([
    { id: 'at', label: `${t('chrono.since')} ↓`, text: (r) => dateTime(r.at, true) },
    { id: 'partition', label: t('chrono.partition'), text: (r) => (r.partition === null ? DASH : String(r.partition)), num: true },
    { id: 'what', label: t('donnees.act.changes.what'), text: (r) => r.what, cell: what },
  ]);
  function choose(key: string) {
    const p = rows.find((r) => r.key === key)?.partition;
    if (p !== null && p !== undefined) onpick(p);
  }
</script>

{#snippet when(r: ChangeRow)}<span class="when">{dateTime(r.at, true)}</span>{/snippet}
{#snippet what(r: ChangeRow)}<span class="what {r.state}">{r.what}</span>{/snippet}

<DataTable {columns} {rows} cle={(r) => r.key} name={when} sort="" down={false} onsort={() => {}} testid="topic-past-table" rowAttrs={(r) => ({ 'data-testid': 'topic-past-change', 'data-state': r.state })} onchoisi={choose} />

<style>
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .what {
    white-space: normal;
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
</style>
