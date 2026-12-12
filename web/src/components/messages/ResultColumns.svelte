<script lang="ts">
  // The columns of the lines that a person keeps, in this browser: the usual ones, and the headers of the page read (six at most, by topic).
  import { t, type Key } from '../../lib/i18n';
  import { COLUMN_IDS, HEADER_MAX, columns, headerColumns, toggleColumn, toggleHeaderColumn, type ColumnId } from '../../lib/messages/columns.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';

  let { cluster = '', topic = '', names = [] }: { cluster?: string; topic?: string; /** The header names of the messages of the page. */ names?: string[] } = $props();

  const kept = $derived(headerColumns(cluster, topic));
  const full = $derived(kept.length >= HEADER_MAX);
  const choices = $derived<Choice<string>[]>([
    ...COLUMN_IDS.map((id) => ({ value: id as string, text: t(`messages.col.${id}` as Key) })),
    ...[...new Set([...kept, ...names])].map((n) => ({ value: `h:${n}`, key: `h-${n}`, text: n, off: full && !kept.includes(n), why: full && !kept.includes(n) ? t('messages.col.headersMax', { n: HEADER_MAX }) : undefined })),
  ]);
  const taken = $derived([...COLUMN_IDS.filter((id) => columns[id]), ...kept.map((n) => `h:${n}`)]);
  const toggle = (v: string) => (v.startsWith('h:') ? toggleHeaderColumn(cluster, topic, v.slice(2)) : toggleColumn(v as ColumnId));
</script>

<Blocks label={t('messages.cols')} name="result-columns" {choices} values={taken} ontoggle={toggle} />
