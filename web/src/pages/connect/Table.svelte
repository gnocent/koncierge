<script lang="ts">
  // The table of the list of the connectors. A row chooses its connector; the boxes, when the page gives them, feed the gestures in bulk.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column, type Picks } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { ConnectorItem, ConnectSort } from '../../lib/api/ecosystem';
  import { shortClass } from '../../lib/connect';
  import { rejectsTip } from '../../lib/connectSay';
  import { count, DASH } from '../../lib/groupSay';
  import { t, type Key } from '../../lib/i18n';
  import { waits } from './frame';
  import { rowKey, stateWord } from './say';
  import { COLUMNS, facts, type Col } from './table';

  let {
    items,
    sort,
    onsort,
    picked,
    again,
    onpick,
    picks,
    several = false,
    stale = false,
  }: {
    items: ConnectorItem[];
    /** The sort of the server, `health` without one in the address. */
    sort: ConnectSort;
    onsort: (sort: ConnectSort) => void;
    /** `rowKey` of the one shown in the column: the chosen one, or the first in trouble. */
    picked: string | null;
    /** `rowKey` of the one chosen by a click: the next one opens its page. */
    again: string | null;
    onpick: (c: ConnectorItem) => void;
    /** Absent: no gesture in bulk can be made (read only, a past date, several Connect clusters). */
    picks?: { keys: string[]; onchange: (keys: string[]) => void };
    /** Several Connect clusters: the name of each is under that of its connector. */
    several?: boolean;
    stale?: boolean;
  } = $props();

  const LABEL: Record<Col, Key> = {
    name: 'connect.col.connector', state: 'connect.col.state', type: 'clist.table.way', tasks: 'connect.col.tasks', workers: 'clist.table.workers',
    topics: 'clist.table.topics', lag: 'clist.table.unread', failures: 'connect.col.failures', class: 'clist.table.class', rejects: 'clist.table.rejects',
  };
  const TONE = { FAILED: 'bad', RUNNING: 'ok', PAUSED: undefined, OTHER: undefined } as const;

  function text(id: Col, c: ConnectorItem): string {
    const f = facts(c);
    switch (id) {
      case 'name': return c.name;
      case 'state': return stateWord(c);
      case 'type': return t(c.type === 'sink' ? 'clist.table.out' : 'clist.table.in');
      case 'tasks': return `${count(f.running)} / ${count(f.tasks)}`;
      case 'workers': return f.workers.length ? `${f.workers.join(', ')}${f.moreWorkers ? ` +${f.moreWorkers}` : ''}` : DASH;
      case 'topics': return f.topic === null ? DASH : `${f.topic}${f.moreTopics ? ` +${f.moreTopics}` : ''}`;
      case 'lag': return f.lag === null ? DASH : count(f.lag);
      case 'failures': return count(c.failures_7d);
      case 'class': return shortClass(c.class);
      case 'rejects': return f.rejects === null ? DASH : count(f.rejects);
    }
  }

  const columns = $derived<Column<ConnectorItem>[]>(
    COLUMNS.map((s) => ({
      id: s.id, label: t(LABEL[s.id]), sort: s.sort, num: s.num, fold: s.fold,
      text: (c) => text(s.id, c),
      hint: s.id === 'rejects' ? (c) => rejectsTip(c.dlq, { t }) : undefined,
      tone: s.id === 'state' ? (c) => (waits(c) ? 'warn' : TONE[c.health as keyof typeof TONE]) : s.id === 'lag' ? (c) => (facts(c).lagTone === 'ok' ? undefined : (facts(c).lagTone ?? undefined)) : s.id === 'failures' ? (c) => (c.failures_7d ? 'bad' : undefined) : undefined,
    })),
  );
  const boxes = $derived<Picks<ConnectorItem> | undefined>(picks ? { testid: 'connect-pick', keys: picks.keys, onchange: picks.onchange, name: (c) => c.name } : undefined);
</script>

<DataTable
  {columns}
  rows={items}
  cle={rowKey}
  {sort}
  down={sort !== 'name'}
  onsort={(key) => onsort(key as ConnectSort)}
  testid="connect-table"
  colonnes="connect"
  rowAttrs={(c) => ({ 'data-testid': 'connect-row', 'data-connector': c.name, 'data-connect': c.connect, 'data-state': c.health })}
  choisi={picked ?? undefined}
  zoom={again ? { key: again, name: items.find((i) => rowKey(i) === again)?.name ?? '', open: true } : undefined}
  onchoisi={(key) => { const c = items.find((i) => rowKey(i) === key); if (c) onpick(c); }}
  picks={boxes}
  {stale}
>
  {#snippet name(c)}
    <span class="who"><svg width="16" height="16" aria-hidden="true"><DrawPicto name="plug" x={0} y={0} size={16} /></svg><b><Broken text={c.name} /></b>{#if several}<span class="of">{c.connect}</span>{/if}</span>
  {/snippet}
</DataTable>

<style>
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .of {
    color: var(--muted);
  }
</style>
