<script lang="ts">
  // The table of In progress: one line per unit, broker away, work and operation to come; a click chooses the line of the column.
  import Broken from '../../../components/frame/Broken.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { DASH } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { headingOf, scopeText } from '../../../lib/operations';
  import { router } from '../../../lib/router.svelte';
  import type { LiveData } from './data.svelte';
  import { pick } from './pick';
  import { rowsOf, type Hour, type Row } from './rows';
  import { luParam } from '../address';

  let { data }: { data: LiveData } = $props();

  const live = $derived(data.live);
  const rows = $derived(live ? rowsOf(live, data.readAt, { t, tn, heading: headingOf, scope: scopeText }) : []);
  const chosen = $derived.by(() => {
    const lu = live && pick(live, router.query.get('lu'));
    return lu ? luParam(lu) : undefined;
  });
  const IDS = ['what', 'state', 'down', 'back', 'synced', 'checked', 'burden', 'by'] as const;
  const CELLS = { state: stateCell, down: downCell, back: backCell, synced: syncedCell, checked: checkedCell };
  const columns = $derived(
    IDS.map((id): Column<Row> => ({
      id,
      label: t(`opb.ta.${id}`),
      text: (r) => (id === 'burden' ? (r.burden ?? DASH) : id === 'by' ? (r.by ?? DASH) : ''),
      cell: CELLS[id as keyof typeof CELLS],
    })),
  );
  const choose = (key: string) => {
    const r = rows.find((x) => x.key === key);
    if (r?.lu) router.set({ op: null, lu: r.lu }, false);
    else if (r?.op !== undefined) router.set({ op: String(r.op), lu: null }, false);
  };
</script>

{#snippet hour(h: Hour | undefined)}{#if h}<span class:ahead={h.ahead}>{h.ahead ? t('opb.d.around', { time: h.text }) : h.text}</span>{:else}<span class="ahead">{DASH}</span>{/if}{/snippet}
{#snippet stateCell(r: Row)}<span class:bad={r.bad}>{r.state}</span>{/snippet}
{#snippet downCell(r: Row)}{@render hour(r.down)}{/snippet}
{#snippet backCell(r: Row)}{@render hour(r.back)}{/snippet}
{#snippet syncedCell(r: Row)}{@render hour(r.synced)}{/snippet}
{#snippet checkedCell(r: Row)}{@render hour(r.checked)}{/snippet}
{#snippet name(r: Row)}<span class="named"><svg width="16" height="16" aria-hidden="true"><DrawPicto name={r.picto} x={0} y={0} size={16} /></svg><b><Broken text={r.what} /></b></span>{/snippet}

<div class="live-table">
  <DataTable
    {columns}
    {rows}
    cle={(r) => r.key}
    {name}
    sort=""
    down={false}
    onsort={() => {}}
    testid="operations-table"
    rowAttrs={(r) => ({ 'data-testid': 'operations-row', 'data-line': r.key })}
    choisi={chosen}
    onchoisi={choose}
  />
</div>

<style>
  .live-table {
    min-width: 0;
    overflow-x: auto;
  }
  .named {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .ahead {
    color: var(--muted);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
