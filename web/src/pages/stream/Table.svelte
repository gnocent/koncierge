<script lang="ts">
  // The table of one tab of a Streams application: the facts of the drawing, a line each. A click on a line chooses it.
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { sortRows, type Row, type Sheet } from './table';

  let { sheet, id }: { sheet: Sheet; id: string } = $props();

  let picked = $state<string | null>(null);
  let went = $state(false);
  const sort = $derived(picked ?? sheet.sort);
  const down = $derived(picked === null ? sheet.down : went);
  const at = $derived(Math.max(0, sheet.columns.findIndex((c) => c.id === sort)));
  const q = $derived((router.query.get('q') ?? '').trim().toLowerCase());
  const rows = $derived(sortRows(q ? sheet.rows.filter((r) => r.cells.some((c) => c.text.toLowerCase().includes(q))) : sheet.rows, at, down));
  const chosen = $derived(rows.find((r) => r.lu === router.query.get('lu'))?.key);
  const cells = [c0, c1, c2, c3, c4, c5, c6, c7];
  const columns = $derived(
    sheet.columns.map((c, i): Column<Row> => ({ id: c.id, label: t(`sapp.col.${c.id}` as Key), sort: c.id, num: c.num, text: () => '', cell: cells[i] })),
  );
</script>

{#snippet cell(r: Row, i: number)}<span class="cell {r.cells[i].tone ?? ''}" title={r.cells[i].text}>{r.cells[i].text}</span>{/snippet}
{#snippet c0(r: Row)}{@render cell(r, 0)}{/snippet}
{#snippet c1(r: Row)}{@render cell(r, 1)}{/snippet}
{#snippet c2(r: Row)}{@render cell(r, 2)}{/snippet}
{#snippet c3(r: Row)}{@render cell(r, 3)}{/snippet}
{#snippet c4(r: Row)}{@render cell(r, 4)}{/snippet}
{#snippet c5(r: Row)}{@render cell(r, 5)}{/snippet}
{#snippet c6(r: Row)}{@render cell(r, 6)}{/snippet}
{#snippet c7(r: Row)}{@render cell(r, 7)}{/snippet}

<div class="stream-table">
  <DataTable
    {columns}
    {rows}
    name={c0}
    cle={(r) => r.key}
    {sort}
    {down}
    onsort={(k, d) => ((picked = k), (went = d))}
    testid="stream-table-{id}"
    rowAttrs={(r) => ({ 'data-row': r.key })}
    choisi={chosen}
    onchoisi={(key) => router.set({ lu: rows.find((r) => r.key === key)?.lu ?? null }, false)}
  />
</div>

<style>
  .stream-table :global(table.data.dense th),
  .stream-table :global(table.data.dense td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    white-space: nowrap;
  }
  .cell {
    display: inline-block;
    max-width: 18rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .mute {
    color: var(--muted);
  }
</style>
