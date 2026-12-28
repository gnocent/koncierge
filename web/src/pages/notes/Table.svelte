<script lang="ts">
  // By object: each topic and consumer group and what is written of it. By subject and by keyword: the notes.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import type { BoardNote } from '../../lib/api/flow';
  import { count, date } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';
  import { second, type GridObject } from './grid';
  import { noteRows, sortRows } from './table';
  import type { Words } from './top';

  let {
    notes,
    objects,
    all,
    words,
    opened,
    chosen,
    onnote,
    onobject,
  }: {
    /** The notes listed; absent: the objects are. */
    notes?: BoardNote[];
    objects: GridObject[];
    /** Every object of the board: what a note speaks of. */
    all: GridObject[];
    words: Words;
    opened: number | null;
    chosen: string | null;
    onnote: (id: number) => void;
    onobject: (o: GridObject) => void;
  } = $props();

  const noteRow = { testid: 'note-row' };
  const STEP = 100;
  let limit = $state(STEP);
  let sort = $state('');
  let down = $state(false);
  const onsort = (s: string, d: boolean) => ([sort, down] = [s, d]);

  const about = $derived(all.reduce((m, o) => (o.notes?.forEach((id) => m.set(id, [...(m.get(id) ?? []), o.name])), m), new Map<number, string[]>()));
  const speaks = (n: BoardNote) => {
    const [first, ...rest] = about.get(n.id) ?? [];
    return first === undefined ? t('fi.table.noObject') : rest.length ? `${first} +${count(rest.length)}` : first;
  };
  const subject = (n: BoardNote) => n.cluster || n.team || t('fi.shelf.general');
  const stateOf = (n: BoardNote) => (n.stale ? (n.stale.kind === 'gone' ? t(`fi.table.goneState.${n.stale.object}`) : t('fi.table.moved')) : t('fi.table.upToDate'));

  const noteColumns: Column<BoardNote>[] = [
    { id: 'note', label: t('fi.table.note'), sort: 'note', text: (n) => n.title },
    { id: 'subject', label: t('fi.table.subject'), sort: 'subject', text: subject, fold: 'panel' },
    { id: 'about', label: t('fi.table.about'), text: speaks, hint: (n) => about.get(n.id)?.join(', '), fold: true },
    { id: 'keywords', label: t('fi.table.keywords'), text: (n) => n.keywords.join(', '), fold: 'wide' },
    { id: 'updated', label: t('fi.table.updated'), sort: 'updated', text: (n) => date(n.updated), fold: 'panel' },
    { id: 'state', label: t('fi.table.state'), sort: 'state', text: stateOf, tone: (n) => (n.stale ? 'warn' : 'ok') },
  ];
  const level = (o: GridObject) => (o.kind === 'gone' ? t('fi.table.gone') : o.level === 'calm' ? '' : t(`fi.row.${o.level}`));
  const written = (o: GridObject) => (o.notes?.length ? `${count(o.notes.length)}${o.told === 'stale' ? `, ${t('fi.key.stale')}` : ''}` : t('fi.table.noNote'));
  const objectColumns: Column<GridObject>[] = [
    { id: 'object', label: t('fi.table.object'), sort: 'object', text: (o) => o.name },
    { id: 'level', label: t('fi.table.level'), sort: 'level', text: level, tone: (o) => (o.level === 'alert' ? 'bad' : o.level === 'critical' ? 'warn' : o.level === 'unread' ? 'unk' : undefined) },
    { id: 'note', label: t('fi.table.note'), sort: 'note', text: written, tone: (o) => (o.told === 'stale' ? 'warn' : o.told === 'none' && o.level === 'alert' ? 'bad' : undefined) },
    { id: 'team', label: t('fi.table.team'), sort: 'team', text: (o) => o.team ?? '–', fold: 'panel' },
    { id: 'since', label: t('fi.table.since'), sort: 'since', text: (o) => (o.level === 'alert' ? second(o, words.t) : ''), fold: true },
  ];

  const noteValue: Record<string, (n: BoardNote) => string | number> = { note: (n) => n.title, subject, updated: (n) => n.updated, state: (n) => (n.stale ? 0 : 1) };
  const objectValue: Record<string, (o: GridObject) => string | number | undefined> = {
    object: (o) => o.name,
    level: (o) => ['alert', 'critical', 'unread', 'calm'].indexOf(o.level),
    note: (o) => o.notes?.length ?? 0,
    team: (o) => o.team,
    since: (o) => o.since,
  };
  const listedNotes = $derived(notes && (noteValue[sort] ? sortRows(noteRows(notes), noteValue[sort], down) : noteRows(notes)));
  const listedObjects = $derived(objectValue[sort] ? sortRows(objects, objectValue[sort], down) : objects);
  const left = $derived((listedNotes ?? listedObjects).length - limit);
</script>

{#snippet noteName(n: BoardNote)}<span class="name"><CurveIcon name="note" size={16} /> <b title={n.title} data-testid="note-link">{n.title}</b></span>{/snippet}
{#snippet objectName(o: GridObject)}<span class="name"><CurveIcon name={o.kind === 'group' ? 'people' : 'queue'} size={16} /> <b title={o.name} class:gone={o.kind === 'gone'}><Broken text={o.name} /></b></span>{/snippet}

{#if listedNotes}
  <DataTable columns={noteColumns} rows={listedNotes.slice(0, limit)} cle={(n) => String(n.id)} name={noteName} rowAttrs={(n) => ({ 'data-testid': noteRow.testid, 'data-id': String(n.id) })} {sort} {down} {onsort} testid="notes-table" choisi={opened === null ? undefined : String(opened)} onchoisi={(k) => onnote(Number(k))} />
{:else}
  <DataTable
    columns={objectColumns}
    rows={listedObjects.slice(0, limit)}
    cle={(o) => `${o.kind}:${o.name}`}
    name={objectName}
    {sort}
    {down}
    {onsort}
    testid="notes-objects"
    choisi={chosen ?? undefined}
    onchoisi={(k) => {
      const o = listedObjects.find((x) => `${x.kind}:${x.name}` === k);
      if (o) onobject(o);
    }}
  />
{/if}
{#if left > 0}<button type="button" class="more" onclick={() => (limit += STEP)} data-testid="notes-table-more">{t('fi.table.more', { n: count(left) })}</button>{/if}

<style>
  .name {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    overflow-wrap: anywhere;
  }
  .gone {
    text-decoration: line-through;
  }
  .more {
    align-self: flex-start;
    margin: var(--s2) var(--s3);
  }
</style>
