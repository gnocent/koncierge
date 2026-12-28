<script lang="ts">
  // The table of the Flow tab of a connector: a line a topic and reader, with what waits and when it starts to be erased.
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { ageTone } from '../../../lib/connectSay';
  import { count, per } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc } from '../../../lib/router.svelte';
  import { blocked } from './facts';
  import { delayWord, lossDate } from './say';
  import { COLUMNS, delaySaid, readersHidden, rowsOf, sortRows, type Col, type Row } from './table';

  let { connector, base, stale = false }: { connector: Connector; base: string; /** What is shown was read before: nothing of it is green. */ stale?: boolean } = $props();

  const FILTERED = 12;
  const kind = $derived(connector.type === 'sink' ? 'sink' as const : 'source' as const);
  let chosen = $state<{ col: Col; down: boolean } | null>(null);
  const sort = $derived(chosen ?? { col: 'oldest' as Col, down: true });
  let text = $state('');
  const topics = $derived(connector.flows?.length ?? 0);
  const needle = $derived(topics > FILTERED ? text.trim().toLowerCase() : '');
  const rows = $derived(sortRows(rowsOf(connector).filter((r) => r.topic.toLowerCase().includes(needle)), sort.col, sort.down));
  const hidden = $derived(readersHidden(connector));
  const missing = $derived((connector.flows ?? []).some((f) => f.readers_partial));

  const unreadWord = () => t('cflow.loss.unread');
  function loss(r: Row): string {
    const l = r.loss;
    if (!l) return r.known || r.unread === 0 ? '–' : unreadWord();
    if (l.lost) return t('cflow.loss.lost');
    if (l.ms !== undefined) return lossDate(l, connector.at / 1000, { t, tn });
    if (l.reason === 'no_retention') return t(l.bytes_too ? 'cflow.loss.noDate' : 'cflow.loss.never');
    if (l.reason === 'compacted') return t('cflow.loss.never');
    return l.reason === 'age_unknown' ? t('cflow.loss.ageUnknown') : unreadWord();
  }
  function word(col: Col, r: Row): string {
    switch (col) {
      case 'topic': return r.topic;
      case 'produced': return r.produced === null ? unreadWord() : per(r.produced);
      case 'reader': return r.group ?? (r.none ? t('cflow.table.nobody') : unreadWord());
      case 'read': return r.none ? '–' : r.read === null ? unreadWord() : blocked(r) ? t('cflow.loss.nothing') : per(r.read);
      case 'unread': return r.unread === null ? unreadWord() : count(r.unread);
      case 'oldest': return r.none ? '–' : delayWord(r, { t, tn });
      case 'loss': return loss(r);
    }
  }
  function tone(col: Col, r: Row): string | undefined {
    if (col === 'loss') return r.loss?.lost || (r.loss?.ms !== undefined && r.loss.ms < 86_400_000) ? 'bad' : undefined;
    const late = r.health === 'warn' || r.health === 'bad' ? r.health : ageTone(r.oldest);
    if (col === 'oldest') {
      const is = delaySaid(r);
      return is === 'late' ? (late === 'warn' ? 'warn' : 'bad') : is === 'upToDate' && !stale ? 'ok' : undefined;
    }
    if (col === 'read' && blocked(r)) return 'bad';
    return col === 'unread' && r.unread && late !== 'ok' ? (late ?? undefined) : undefined;
  }
  const label = (col: Col): Key => (kind === 'source' && (col === 'topic' || col === 'produced' || col === 'oldest') ? `cflow.col.source.${col}` : `cflow.col.${col}`);
  const NUMERIC: Col[] = ['produced', 'read', 'unread', 'oldest', 'loss'];
  const columns = $derived<Column<Row>[]>(COLUMNS[kind].map((id) => ({
    id,
    label: t(label(id)),
    sort: id,
    num: NUMERIC.includes(id),
    text: (r: Row) => word(id, r),
    tone: (r: Row) => tone(id, r),
    hint: id === 'loss' ? (r: Row) => (r.loss?.bytes_too ? t('cflow.loss.bytesToo') : undefined) : undefined,
    cell: id === 'reader' ? readerCell : undefined,
  })));
</script>

{#snippet name(r: Row)}<a href={keep(`${base}/t/${enc(r.topic)}`)} data-testid="connector-flow-topic">{r.topic} ↗</a>{/snippet}
{#snippet readerCell(r: Row)}
  {#if r.group}<a class:own={r.own} href={keep(`${base}/g/${enc(r.group)}`)}>{r.group}</a>
  {:else}<span class="muted">{word('reader', r)}</span>{/if}
{/snippet}

{#if topics > FILTERED}
  <div class="tools">
    <input type="search" placeholder={t('cflow.table.filter')} aria-label={t('cflow.table.filter')} bind:value={text} data-testid="connector-flow-filter" />
  </div>
{/if}
{#if connector.readers_cut}<p class="muted note">{tn('cflow.table.cut', topics, { shown: count(topics - connector.readers_cut) })}</p>{/if}
{#if hidden}<p class="muted note">{tn('cflow.table.readersHidden', hidden)}</p>{/if}
{#if missing}<p class="muted note">{t('cflow.table.partial')}</p>{/if}
{#if topics}
  <div class="scroll" class:stale>
    <DataTable {columns} {rows} cle={(r) => r.key} {name} sort={sort.col} down={sort.down} onsort={(k, d) => (chosen = { col: k as Col, down: d })} testid="connector-flow-table" />
  </div>
{:else}
  <p class="muted note" data-testid="connector-no-topics">{t('connect.noTopics')}</p>
{/if}

<style>
  .scroll {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
  }
  /* A head on two or three lines takes the height of the rows. */
  .scroll :global(th) {
    white-space: nowrap;
  }
  .stale {
    filter: grayscale(1);
  }
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .tools {
    margin: 0 0 var(--s1);
  }
  .own {
    font-weight: 700;
  }
</style>
