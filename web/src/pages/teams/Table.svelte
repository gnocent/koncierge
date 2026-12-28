<script lang="ts">
  // The Tableau of the teams: one row for each, what nobody owns among them. A row chooses its team.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { TeamOwnership, Teams } from '../../lib/api/flow';
  import { bytes } from '../../lib/format';
  import { count, list, per } from '../../lib/groupSay';
  import { t, tn, type Key } from '../../lib/i18n';
  import { channelLabel } from '../../lib/alerts';
  import { keyOf, orderTeams, teamCells, type TeamSort } from './table';
  import type { Words } from './top';
  import { topicsAll } from '../../lib/technical';

  let {
    data,
    words,
    picked,
    onpick,
    past,
    stale = false,
  }: {
    data: Teams;
    words: Words;
    /** The key of the chosen team (`-`: nobody's). */
    picked: string | undefined;
    onpick: (key: string) => void;
    /** At a past date the sizes are not kept: no column. */
    past: boolean;
    stale?: boolean;
  } = $props();

  let sort = $state<TeamSort>('lag');
  let down = $state(true);
  const all = $derived([...(data.items ?? []), data.none]);
  const rows = $derived(orderTeams(all, sort, down));
  const cells = $derived(new Map(all.map((o) => [keyOf(o), teamCells(o, { channel: channelLabel, principals: data.principals, rows: all, words, blind: data.reads_unknown })])));
  const cell = (o: TeamOwnership, id: Exclude<TeamSort, 'name'>) => cells.get(keyOf(o))![id];

  /** What the columns do not say, under the pointer. */
  function hint(o: TeamOwnership, id: TeamSort): string | undefined {
    if (id === 'name') return list([...(o.topic_names ?? []), ...(o.group_names ?? [])]) || undefined;
    if (id === 'rate' && o.rate !== undefined && data.summary?.rate) return [o.rate_partial ? t('eq.table.floor') : '', t('eq.d.part', { part: Math.round((o.rate / data.summary.rate) * 100) })].filter(Boolean).join(' ');
    if (id === 'size' && o.bytes !== undefined) return o.bytes_partial ? t('eq.table.floor') : bytes(o.bytes);
    if (id === 'accounts' && o.principals_without_acl) return t('eq.table.withoutAcl', { n: count(o.principals_without_acl) });
    if (id === 'topics') return topicsAll(o.topics, o.technical, tn, count).tip;
    if (id === 'readBy') return o.read_by?.join(', ');
    if (id === 'lag' && o.lag_unknown) return t('eq.table.lagUnknown', { n: count(o.lag_unknown) });
    return undefined;
  }

  const HEAD: [TeamSort, Key, boolean][] = [
    ['name', 'eq.draw.team', false], ['topics', 'eq.d.topics', true], ['groups', 'eq.d.groups', true], ['accounts', 'eq.d.accounts', true],
    ['size', 'eq.table.size', false], ['rate', 'eq.table.rate', false], ['readBy', 'eq.table.readBy', true], ['lag', 'eq.d.lag', false], ['told', 'eq.d.told', false],
  ];
  const columns = $derived<Column<TeamOwnership>[]>(
    HEAD.filter(([id]) => !past || id !== 'size').map(([id, label, num]) => ({
      id, label: t(label), sort: id, num, help: id === 'size' || id === 'rate' ? t('col.barHelp') : undefined,
      text: (o) => (id === 'name' ? o.name : id === 'topics' ? count(topicsAll(o.topics, o.technical, tn, count).n) : cell(o, id).text),
      hint: (o) => hint(o, id),
      cell: id === 'name' || id === 'topics' || id === 'groups' || id === 'accounts' || id === 'readBy' ? undefined : id === 'size' ? sizeCell : id === 'rate' ? rateCell : id === 'lag' ? lagCell : toldCell,
    })),
  );
</script>

{#snippet said(o: TeamOwnership, id: 'size' | 'rate' | 'lag' | 'told')}
  {@const c = cell(o, id)}
  <span class="mini {id} {c.tone ?? ''}">{#if c.bar !== undefined}<span class="track"><span style:width="{c.bar * 100}%"></span></span>{/if}{c.text}</span>
{/snippet}
{#snippet sizeCell(o: TeamOwnership)}{@render said(o, 'size')}{/snippet}
{#snippet rateCell(o: TeamOwnership)}{@render said(o, 'rate')}{/snippet}
{#snippet lagCell(o: TeamOwnership)}{@render said(o, 'lag')}{/snippet}
{#snippet toldCell(o: TeamOwnership)}{@render said(o, 'told')}{/snippet}

<DataTable
  {columns}
  {rows}
  cle={keyOf}
  {sort}
  {down}
  onsort={(key, d) => ((sort = key as TeamSort), (down = d))}
  testid="org-teams"
  rowAttrs={(o) => ({ 'data-testid': 'teams-row', 'data-team': o.name })}
  choisi={picked}
  onchoisi={onpick}
  {stale}
>
  {#snippet name(o)}
    <span class="mini"><svg width="16" height="16" aria-hidden="true"><DrawPicto name={o.name ? 'team' : 'caution'} x={0} y={0} size={16} /></svg><b><Broken text={o.name || t('eq.draw.nobody')} /></b></span>
  {/snippet}
</DataTable>

<style>
  .mini {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .track {
    display: inline-block;
    flex: none;
    width: clamp(28px, 3.5vw, 64px);
    height: 10px;
    background: color-mix(in srgb, var(--muted) 14%, transparent);
    overflow: hidden;
  }
  .track span {
    display: block;
    height: 100%;
  }
  .size .track span {
    background: linear-gradient(color-mix(in srgb, var(--kept) 25%, transparent), color-mix(in srgb, var(--kept) 60%, transparent));
  }
  .rate .track span {
    background: linear-gradient(color-mix(in srgb, var(--series-1) 30%, transparent), color-mix(in srgb, var(--series-1) 70%, transparent));
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .muted {
    color: var(--muted);
  }
</style>
