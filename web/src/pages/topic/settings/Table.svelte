<script lang="ts">
  // The settings as a table: every one, those of this topic first, and what each does here.
  import Cut from '../../broker/settings/Cut.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { SettingRow } from './table';

  let { rows, chosen, onpick }: { rows: SettingRow[]; chosen: string; onpick: (key: string) => void } = $props();

  const columns = $derived<Column<SettingRow>[]>([
    { id: 'key', label: t('tset.table.setting'), text: (r) => r.key },
    { id: 'value', label: t('tset.table.value'), text: (r) => r.value, cell: value },
    { id: 'def', label: t('tset.table.default'), text: (r) => r.def, cell: standard, fold: true },
    { id: 'from', label: t('tset.table.from'), text: (r) => r.from, cell: from },
    { id: 'here', label: t('tset.table.here'), text: (r) => (r.ok === null ? '' : String(r.ok)), cell: here },
    { id: 'says', label: t('tset.table.does'), text: (r) => r.says, cell: does },
  ]);
</script>

{#snippet name(r: SettingRow)}<b><Cut name={r.key} /></b>{/snippet}
{#snippet value(r: SettingRow)}<span class:strong={r.strong} data-testid="config-readable-{r.key}" use:tip={r.setting.sensitive ? '' : r.setting.value}>{r.value}</span>{/snippet}
{#snippet standard(r: SettingRow)}<span class="muted" data-testid="config-default-{r.key}">{r.def}</span>{/snippet}
{#snippet from(r: SettingRow)}<span class:muted={!r.setting.mine} data-testid="config-origin-{r.key}">{r.from}</span>{/snippet}
{#snippet here(r: SettingRow)}
  {#if r.ok !== null}<svg width="16" height="16"><DrawMark x={8} y={8} r={6.5} state={r.ok ? 'ok' : (r.level ?? 'warn')} label={r.says || r.key} /></svg>{/if}
{/snippet}
{#snippet does(r: SettingRow)}<span class="does {r.level ?? ''}">{r.says}</span>{/snippet}

<div data-testid="config-list">
  <DataTable {columns} {rows} cle={(r) => r.key} {name} sort="" down={false} onsort={() => {}} testid="config-table" rowAttrs={(r) => ({ 'data-testid': `config-entry-${r.key}` })} choisi={chosen} onchoisi={onpick} />
</div>

<style>
  /* The room goes to what a setting does, not to its name. */
  div :global(table.dense td:first-child) {
    width: 0;
    white-space: nowrap;
  }
  div :global(table.dense td:last-child) {
    width: 100%;
    min-width: 24ch;
  }
  .strong {
    font-weight: 600;
  }
  .does {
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
