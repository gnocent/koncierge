<script lang="ts">
  // The history as a table: one line for each object, kind and way of ending. A click on a line, or on its name, chooses its latest
  // episode; a click on a head sorts on it.
  import Broken from '../../../components/frame/Broken.svelte';
  import { measured } from '../../../lib/boldNames';
  import Glyph from '../../../components/lanes/Glyph.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { alertAddress, outcomeOf } from '../../../lib/alerts';
  import type { AlertEpisode } from '../../../lib/api';
  import { t, tk, tn } from '../../../lib/i18n';
  import { dateTime, duration } from '../../../lib/format';
  import { enc, router } from '../../../lib/router.svelte';
  import { atTime } from '../now/top';
  import { issueOf, lasted, seenBy, sortLines, tableLines, type Line, type LineSort } from './rows';

  let { cluster, publicUrl, episodes, all, now, past, chosen, onchoose, zoom }: { zoom?: { key: string; name: string }; cluster: string; publicUrl: string; episodes: AlertEpisode[]; all: AlertEpisode[]; now: number; past: boolean; chosen?: number; onchoose: (e: AlertEpisode) => void } = $props();

  const words = { t, tn, tk };
  type Key = Parameters<typeof t>[0];
  let sort = $state<LineSort>('issue');
  let down = $state(true);
  const lines = $derived(sortLines(tableLines(episodes, all, now, words), sort, down));
  const picked = $derived(lines.find((l) => l.e.id === chosen));

  const taken = (l: Line) => l.e.taken?.by ?? (l.e.closed || past ? '–' : t('apast.nobody'));
  const column = (id: LineSort, text: (l: Line) => string | number, more: Partial<Column<Line>> = {}): Column<Line> => ({ id, label: t(`apast.col.${id}`), sort: id, sortTestid: `alert-sort-${id}`, text, ...more });
  const columns = $derived<Column<Line>[]>([
    column('object', (l) => l.name),
    column('measure', (l) => l.measure, { cell: measureCell }),
    column('severity', (l) => t(`events.severity.${l.e.severity}` as Key), { cell: severityCell }),
    column('times', (l) => l.times, { num: true }),
    column('opened', (l) => atTime(l.e.opened, now), { hint: (l) => lasted(l.e, now, { at: dateTime, for: duration }, words) }),
    column('issue', (l) => issueOf(l.e, now, past, words), { cell: issueCell, hint: (l) => `${t('apast.fact.seen')} : ${seenBy(l.e, words)}` }),
    column('taken', taken),
    column('follows', (l) => l.follows, { cell: followsCell }),
  ]);

  // Written apart: the check of the identifiers reads this form.
  const row = { testid: 'alert-history-row' };
  // Ctrl, Meta, Shift and the middle button keep the real link.
  const plain = (ev: MouseEvent) => !(ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.button !== 0);
</script>

{#snippet name(l: Line)}
  <a class="name" href={`/c/${enc(cluster)}/alerts?view=history&a=${l.e.id}`} title={alertAddress(publicUrl, location.origin, l.e.cluster, l.e.id)} onclick={(ev) => plain(ev) && (ev.preventDefault(), onchoose(l.e))} data-testid="alert-history-link"><Broken text={l.name} /></a>
{/snippet}
{#snippet issueCell(l: Line)}
  <span class:open={!l.e.closed} data-testid="alert-outcome">{issueOf(l.e, now, past, words)}</span>
{/snippet}

{#snippet followsCell(l: Line)}
  {l.follows}
  {#if l.e.root}
    <a href={`/c/${enc(cluster)}/alerts?view=history&a=${l.e.root}`} title={t('al.link.root')} onclick={(ev) => plain(ev) && (ev.preventDefault(), router.set({ a: l.e.root! }))} data-testid="alert-history-linked">{t('al.hist.linked')} ↗</a>
  {/if}
{/snippet}

{#snippet measureCell(l: Line)}
  <span class="measure">{measured(l.measure)}</span>
{/snippet}
{#snippet severityCell(l: Line)}
  <svg width="12" height="12" aria-hidden="true" style="margin-right: var(--s1)"><Glyph tone={l.e.severity === 'severe' ? 'bad' : 'warn'} x={6} y={6} r={4.5} /></svg>
  {t(`events.severity.${l.e.severity}` as Key)}
{/snippet}

<DataTable
  {columns}
  rows={lines}
  cle={(l) => String(l.e.id)}
  {name}
  {sort}
  {down}
  onsort={(k, d) => ([sort, down] = [k as LineSort, d])}
  testid="alert-history-table"
  rowAttrs={(l) => ({ 'data-testid': row.testid, 'data-id': String(l.e.id), 'data-outcome': outcomeOf(l.e) })}
  choisi={picked ? String(picked.e.id) : undefined}
  {zoom}
  onchoisi={(k) => onchoose(lines.find((l) => String(l.e.id) === k)!.e)}
/>

<style>
  /* On one line where there is room; the name keeps the rest. */
  .measure {
    display: inline-block;
    min-width: 12em;
    max-width: 26em;
    white-space: normal;
  }
  @media (min-width: 1300px) {
    .measure {
      width: max-content;
    }
  }
  .name {
    color: inherit;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .open {
    color: var(--bad-ink);
    font-weight: 600;
  }
</style>
