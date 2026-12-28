<script lang="ts">
  // The activity of a connector as a table, newest first, or the cells of its recurrence. A line opens its event on the right.
  import Card from '../../components/frame/Card.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import { counts, seenBetween, type JournalKind, type JournalLine } from '../../lib/connectHistory';
  import type { ConnectRecurrence } from '../../lib/api/ecosystem';
  import { dateTime, num, shortDate } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';

  let {
    lines,
    filter,
    onfilter,
    picked,
    onpick,
    quiet = false,
    failing,
  }: {
    lines: JournalLine[];
    filter: JournalKind;
    onfilter: (k: JournalKind) => void;
    picked?: string;
    onpick: (key: string) => void;
    /** The connector ran, with all its tasks, over the whole period: only then is an empty journal told as "it was running". */
    quiet?: boolean;
    /** Milliseconds: the failure still running that began before the period, which holds no event of it. */
    failing?: number;
  } = $props();

  const kinds: JournalKind[] = ['all', 'fail', 'gest', 'chg'];
  const n = $derived(counts(lines));
  const shown = $derived(filter === 'all' ? lines : lines.filter((l) => l.cat === filter));
  const filtres = $derived(kinds.map((k) => ({ id: k, texte: t(`connect.jfilter.${k}`), compte: num(n[k]), on: filter === k, testid: `journal-filter-${k}` })));
  const columns: Column<JournalLine>[] = [
    { id: 'when', label: t('csheet.tab.when'), text: (l) => dateTime(l.at, true), hint: (l) => seenBetween(l) },
    { id: 'what', label: t('csheet.tab.what'), text: (l) => (l.sub ? `${l.title} · ${l.sub}` : l.title) },
    { id: 'who', label: t('csheet.tab.who'), text: (l) => l.author ?? '' },
    { id: 'result', label: t('csheet.tab.result'), text: (l) => l.result?.text ?? '' },
  ];
</script>

{#snippet name(l: JournalLine)}{dateTime(l.at, true)}{/snippet}

<Card testid="connector-journal" {filtres} onfiltre={(id) => onfilter(id as JournalKind)}>
  {#if shown.length}
    <DataTable {columns} rows={shown} cle={(l) => l.key} {name} sort="" down={false} onsort={() => {}} testid="connector-journal-table" rowAttrs={(l) => ({ 'data-testid': 'journal-line', 'data-type': l.type, 'data-cat': l.cat, 'data-by': l.by ?? '', 'data-result': l.result?.kind ?? '' })} choisi={picked} onchoisi={onpick} />
  {:else}
    <p class="muted" data-testid="journal-empty">{filter !== 'all' ? t('connect.j.emptyFilter') : failing !== undefined ? t('connect.j.emptyFailing', { date: dateTime(failing) }) : t(quiet ? 'connect.j.empty' : 'connect.j.emptyNone')}</p>
  {/if}
</Card>
