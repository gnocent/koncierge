<script lang="ts">
  // The table of History: one line per intervention of the four origins, the newest first; what has a detail opens it.
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { count, DASH, span, when } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { Row } from './rows';

  let { rows, now, chosen, href, onpick }: {
    rows: Row[];
    now: number;
    chosen?: string | undefined;
    onpick: (id: string) => void;
    /** Nothing for what was done outside: there is no detail of it. */
    href: (r: Row) => string | undefined;
  } = $props();

  let sort = $state('start');
  let down = $state(true);

  const lasted = (r: Row) => (r.to ?? now) - r.from;
  const progress = (r: Row) => (r.total === undefined ? DASH : t('opb.d.of', { left: count(r.done ?? 0), of: count(r.total) }));
  const VALUES: Record<string, (r: Row) => string | number> = {
    start: (r) => r.from,
    origin: (r) => t(`opb.h.origin.${r.origin}`),
    duration: lasted,
    state: (r) => r.state.words,
    by: (r) => r.by ?? '',
  };
  const sorted = $derived.by(() => {
    const of = VALUES[sort]!;
    return [...rows].sort((a, b) => {
      const [x, y] = [of(a), of(b)];
      return (typeof x === 'number' ? x - (y as number) : x.localeCompare(y as string)) * (down ? -1 : 1);
    });
  });
  const col = (id: string, text: (r: Row) => string, more: Partial<Column<Row>> = {}): Column<Row> => ({ id, label: t(`opb.h.col.${id}` as Parameters<typeof t>[0]), text, ...(VALUES[id] ? { sort: id } : {}), ...more });
  const columns = $derived([
    // The first column is the name of the row.
    col('what', (r) => r.what),
    col('start', (r) => when(r.from / 1000, now / 1000)),
    col('origin', (r) => t(`opb.h.origin.${r.origin}`), { fold: 'panel' }),
    col('duration', (r) => span(lasted(r) / 1000), { num: true }),
    col('state', () => '', { cell: state }),
    col('progress', progress, { fold: true }),
    col('by', (r) => r.by ?? t('opb.d.unknown'), { fold: true }),
  ]);
  const PICTOS = { declared: 'operations', job: 'reassign', seen: 'broker', outside: 'journal' } as const;
</script>

{#snippet what(r: Row)}
  {@const to = href(r)}
  {@const picto = PICTOS[r.origin]}
  <span class="what">
    <svg width="16" height="16" aria-hidden="true"><DrawPicto name={picto} x={0} y={0} size={16} /></svg>
    {#if to}<a data-go href={to} data-testid="operations-row-open"><b><Broken text={r.what} /></b></a>{:else}<b><Broken text={r.what} /></b>{/if}
  </span>
{/snippet}
{#snippet state(r: Row)}<span class={r.state.level}>{r.state.words}</span>{/snippet}

{#if rows.length}
  <div class="past-table">
    <DataTable
      {columns}
      name={what}
      rows={sorted}
      cle={(r) => r.id}
      {sort}
      {down}
      onsort={(k, d) => ((sort = k), (down = d))}
      testid="operations-table"
      rowAttrs={(r) => ({ 'data-testid': 'operations-row', 'data-origin': r.origin })}
      choisi={chosen}
      onchoisi={onpick}
    />
  </div>
{:else}
  <p class="muted" data-testid="operations-table-empty">{t('operation.tab.empty')}</p>
{/if}

<style>
  .past-table {
    min-width: 0;
    overflow-x: auto;
  }
  .what {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  /* On a phone the table scrolls sideways: a word of the name is never cut. */
  .what b {
    overflow-wrap: normal;
    word-break: normal;
  }
  .what a {
    color: inherit;
    text-decoration: none;
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
</style>
