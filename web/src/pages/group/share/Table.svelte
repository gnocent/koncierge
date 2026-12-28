<script lang="ts">
  // The table of a share group: the oldest partition first, the forty worst before « Tout afficher ». A click chooses the line.
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import type { GroupDetail } from '../../../lib/api/groups';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, list, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { ageState } from './frame';
  import { membersUnknown, SHOWN, shareTable, type ShareLine, type Sort } from './table';

  let { model, group, chosen, onpick }: { model: GroupModel; group: GroupDetail; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  let sort = $state<Sort>('age');
  let down = $state(true);
  let all = $state(false);
  const lines = $derived(shareTable(model, group, sort, down));
  const byTopic = $derived(!model.rows.length);
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label])));
  const several = $derived(new Set(lines.map((l) => l.topic)).size > 1);
  const tone = (l: ShareLine) => (l.lag === 0 ? 'ok' : ageState(l.age) === 'unknown' ? '' : ageState(l.age));
  const age = (l: ShareLine) => (l.lag === 0 ? t('gshare.top.upToDate') : l.age === null ? DASH : t(l.open ? 'gshare.top.over' : 'gshare.top.age', { d: span(l.age) }));
  const readers = (l: ShareLine) => (!l.readers.length ? t(membersUnknown(group) ? 'gshare.top.unmeasured' : 'gshare.table.nobody') : l.readers.length > 3 ? tn('gshare.top.members', l.readers.length, { n: count(l.readers.length) }) : list(l.readers.map((id) => labels.get(id) ?? id)));

  const columns = $derived<Column<ShareLine>[]>(
    [
      { id: 'partition', label: t(byTopic ? 'gshare.table.topic' : 'gshare.table.partition'), sort: 'partition', text: (l: ShareLine) => l.key },
      { id: 'lag', label: t('gshare.day.waits'), sort: 'lag', num: true, text: (l: ShareLine) => count(l.lag), cell: lagCell },
      { id: 'age', label: t('gshare.table.oldest'), sort: 'age', num: true, text: age, cell: ageCell },
      { id: 'produced', label: t('gshare.table.produced'), sort: 'produced', num: true, text: (l: ShareLine) => (l.produced === null ? DASH : per(l.produced)) },
      { id: 'start', label: t('gshare.table.start'), help: t('group.share.startHelp'), num: true, text: (l: ShareLine) => count(l.start) },
      { id: 'end', label: t('gshare.table.end'), num: true, text: (l: ShareLine) => count(l.end) },
      { id: 'broker', label: t('gshare.table.broker'), text: (l: ShareLine) => (l.leader === null ? DASH : [l.leader, l.rack].filter(Boolean).join(', ')) },
      { id: 'readers', label: t('gshare.table.readers'), text: readers },
    ].filter((c) => !byTopic || ['partition', 'lag', 'age', 'readers'].includes(c.id)),
  );
  const lit = $derived(!chosen || chosen.kind === 'host' ? undefined : chosen.key);
  const choose = (key: string) => onpick(byTopic ? { kind: 'topic', key } : { kind: 'partition', key });
</script>

{#snippet lagCell(l: ShareLine)}<b class={tone(l)}>{count(l.lag)}</b>{/snippet}
{#snippet ageCell(l: ShareLine)}<span class={tone(l)}>{age(l)}</span>{/snippet}
{#snippet name(l: ShareLine)}
  {#if l.partition === null}<b><Broken text={l.topic} /></b>{:else}<b>p{l.partition}</b>{#if several} <span class="muted">{l.topic}</span>{/if}{/if}
{/snippet}

<div class="share-table">
  <DataTable
    {columns}
    rows={all ? lines : lines.slice(0, SHOWN)}
    cle={(l) => (l.partition === null ? l.topic : partitionKey(l.topic, l.partition))}
    {name}
    {sort}
    {down}
    onsort={(k, d) => ((sort = k as Sort), (down = d))}
    testid="group-share-table"
    choisi={lit}
    onchoisi={choose}
  />
  {#if !all && lines.length > SHOWN}
    <button type="button" onclick={() => (all = true)} data-testid="group-share-table-all">{t('gshare.table.all', { n: count(lines.length) })}</button>
  {/if}
</div>

<style>
  .share-table {
    height: 100%;
    min-height: 0;
    overflow: auto;
    font-size: var(--t2);
  }
  button {
    margin: var(--s2) var(--s3);
  }
  .muted {
    color: var(--muted);
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
