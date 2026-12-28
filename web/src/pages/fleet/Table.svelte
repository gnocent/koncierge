<script lang="ts">
  // The fleet as a table: ten columns, all sorted in place.
  import { faults, tableState, type Morning } from './detail';
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { Fold } from '../../lib/tablePick';
  import type { FleetBlock, FleetItem } from '../../lib/api/home';
  import { count, DASH, part, per } from '../../lib/groupSay';
  import { t, type Key } from '../../lib/i18n';
  import { clusterLevel } from '../../lib/level';
  import { enc, href } from '../../lib/router.svelte';
  import { SORTS, type Dir, type Sort } from './address';
  import { noPoint, point, problems, sayAt, statePoint, type Words } from './says';
  import { rows, sorted, type Row } from './table';

  interface Props {
    items: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    chosen: string | null;
    words: Words;
    morning: Morning;
    sort: Sort | null;
    dir: Dir | null;
    onsort: (sort: string, desc: boolean) => void;
    onpick: (id: string | null) => void;
    /** The cluster the address chooses: a second click on it enters it. */
    asked: string | null;
  }

  let { items, blocks, chosen, words, morning, sort, dir, onsort, onpick, asked }: Props = $props();

  const list = $derived(sorted(rows(items, blocks), sort, dir));
  const said = (c: FleetItem) => {
    const lost = statePoint(c, words);
    const all = [...(lost ? [lost] : []), ...problems(blocks[c.id]?.lines ?? []).map((l) => point(l, words))];
    const fault = faults(c, blocks[c.id]?.summary ?? c.summary, morning, problems(blocks[c.id]?.lines ?? []), words);
    return tableState(c, all.map((p) => p.text), fault, words) ?? noPoint(c, words) ?? t('park.table.ok');
  };
  const or = (v: number | undefined, say: (v: number) => string) => (v === undefined ? DASH : say(v));
  const TEXT: Record<Sort, (r: Row) => string> = {
    name: (r) => r.c.name,
    env: (r) => t(`home.environment.${r.c.environment || 'none'}` as Key),
    state: (r) => said(r.c),
    produced: (r) => or(r.produced, per),
    read: (r) => or(r.read, per),
    disks: (r) => or(r.disks, (v) => part(v, 1)),
    racks: (r) => or(r.racks, (n) => (n ? count(n) : t('park.table.norack'))),
    brokers: (r) => or(r.brokers, (n) => (r.down ? t('park.table.up', { up: n - r.down, n }) : count(n))),
    topics: (r) => or(r.topics, count),
    groups: (r) => or(r.groups, count),
    version: (r) => r.version ?? DASH,
    read_at: (r) => (r.c.state === 'never' ? t('park.table.never') : or(r.readAt, sayAt)),
  };
  const NUM: Sort[] = ['produced', 'read', 'disks', 'racks', 'brokers', 'topics', 'groups', 'read_at'];
  // What leaves first when the card is narrow: the column of the chosen cluster still says it.
  const FOLD: Partial<Record<Sort, Fold>> = { read_at: 'wide', env: 'panel', topics: 'panel', version: true };
  const columns = $derived<Column<Row>[]>(
    SORTS.filter((id) => id !== 'name').map((id) => ({
      id, label: t(`park.table.${id}`), sort: id, text: TEXT[id], num: NUM.includes(id), fold: FOLD[id],
      tone: id === 'state' ? (r: Row) => ({ ok: 'ok', warn: 'warn', bad: 'bad', mute: 'unk' })[r.c.failing_since && clusterLevel(r.c).niveau === 'ok' ? 'mute' : clusterLevel(r.c).niveau] : undefined,
    })),
  );
  const nameColumn = $derived<Column<Row>>({ id: 'name', label: t('park.table.cluster'), sort: 'name', text: TEXT.name });
</script>

{#snippet name(r: Row)}
  <span class="who">
    <svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true"><DrawPicto name="cluster" x={0} y={0} size={24} /></svg>
    <b title={r.c.name}><Broken text={r.c.name} /></b>
    <a href={href(`/c/${enc(r.c.id)}`)} data-testid={`fleet-enter-${r.c.id}`} aria-label={`${t('park.detail.enter')} ${r.c.name}`}>↗</a>
  </span>
{/snippet}

<DataTable
  columns={[nameColumn, ...columns]}
  rows={list}
  cle={(r) => r.c.id}
  {name}
  sort={sort ?? 'state'}
  down={dir === 'desc'}
  {onsort}
  testid="fleet-table"
  rowAttrs={(r) => ({ 'data-testid': `fleet-table-row-${r.c.id}` })}
  choisi={chosen ?? undefined}
  onchoisi={onpick}
  zoom={asked && list.some((r) => r.c.id === asked) ? { key: asked, name: list.find((r) => r.c.id === asked)!.c.name, open: true } : undefined}
/>

<style>
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .who b {
    font-weight: 600;
  }
  .who a {
    text-decoration: none;
  }
</style>
