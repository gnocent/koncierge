<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The families as a table, ten columns. Every family is already read: the sort is made here, and is in the address.
  import Broken from '../../components/frame/Broken.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import { familyCatch } from './catch';
  import { windowHelp } from '../../lib/flow';
  import VolumeBytes from '../../components/VolumeBytes.svelte';
  import { bytes } from '../../lib/format';
  import { familyVolume } from '../../lib/volume';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import { count, DASH, per } from '../../lib/groupSay';
  import { router } from '../../lib/router.svelte';
  import { unitFoot } from '../../lib/unitFoot.svelte';
  import { DAY, oldestOf, says, signed, stillOf, type SaidFamily } from './says';
  import { readOf } from './top';
  import { topicsAll } from '../../lib/technical';

  let {
    families,
    past,
    chosen,
    onpick,
    nextOf,
  }: {
    families: SaidFamily[];
    /** The bytes are not kept in the past. */
    past: boolean;
    chosen: string | undefined;
    onpick: (name: string) => void;
    /** What a second click on a family does, once it is chosen: the magnifying glass. */
    nextOf?: (name: string) => Next | undefined;
  } = $props();

  const words = { t: tk, tn: tnk };
  // What comes in is told in messages or, now only, in bytes: the unit is chosen at the foot.
  const inBytes = $derived(!past && router.query.get('unit') === 'bytes');
  $effect(() => {
    if (past) return;
    const options = [
      { value: 'msg', text: t('fboard.unit.msg') },
      { value: 'bytes', text: t('fboard.unit.bytes') },
    ];
    return unitFoot.declare({ options, value: inBytes ? 'bytes' : 'msg' });
  });
  const asked = $derived(router.query.get('sort') ?? (past ? 'partitions' : 'bytes'));
  // Sorted on what comes in, the sort follows the unit.
  const sort = $derived(asked === 'rate' || asked === 'bytes_rate' ? (inBytes ? 'bytes_rate' : 'rate') : asked);
  const down = $derived(router.query.has('sort') ? router.query.get('dir') === 'desc' : true);

  // What a column is sorted on; undefined: not known, always at the end.
  const KEYS: Record<string, (f: SaidFamily) => number | string | undefined> = {
    name: (f) => f.name,
    team: (f) => f.team,
    topics: (f) => f.topics,
    partitions: (f) => f.partitions,
    bytes: (f) => (past ? undefined : f.bytes),
    grown: (f) => f.grown,
    rate: (f) => f.rate,
    bytes_rate: (f) => f.bytes_rate,
    read: (f) => readOf(f).v ?? undefined,
    groups: (f) => f.groups,
    lag: (f) => (f.readers?.length && f.topic_state !== 'unmeasured' ? oldestOf(f) : undefined),
  };
  const rows = $derived.by(() => {
    const of = KEYS[sort] ?? KEYS.name;
    return [...families].sort((a, b) => {
      const [x, y] = [of(a), of(b)];
      if (x === y) return (sort === 'lag' ? (b.lag ?? 0) - (a.lag ?? 0) : 0) || a.name.localeCompare(b.name);
      if (x === undefined || y === undefined) return x === undefined ? 1 : -1;
      const c = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
      return down ? -c : c;
    });
  });

  // The bars compare the square roots, or the biggest family would leave the others without one.
  const share = (v: number | undefined, of: (f: SaidFamily) => number | undefined) => Math.sqrt((v ?? 0) / Math.max(1, ...rows.map((f) => of(f) ?? 0)));
  const atLeast = (s: string, floor: boolean | undefined) => (floor ? t('fboard.top.atLeast', { v: s }) : s);
  const inText = (f: SaidFamily) => (f.rate === undefined ? t('fboard.says.unmeasured') : atLeast(per(f.rate), f.rate_partial));
  const outText = (f: SaidFamily) => {
    if (!f.readers?.some((r) => !r.stopped)) return DASH;
    const read = readOf(f);
    return read.v === null ? t('fboard.says.unmeasured') : atLeast(per(read.v), read.floor);
  };
  const teamText = (f: SaidFamily) => f.team ?? (f.teams === 0 ? t('fboard.table.noTeam') : f.teams ? tnk('fboard.table.teams', f.teams, { n: count(f.teams) }) : DASH);
  // The bytes of a family are an estimate, and say it (« ≈ », « ≥ » when partial).
  const bytesRate = (f: SaidFamily) => (f.bytes_rate === undefined ? undefined : familyVolume(f).text);

  // The share of the biggest family, said by the bubble of a size.
  const biggest = $derived(Math.max(1, ...rows.map((f) => f.bytes ?? 0)));

  // What the rates are computed over: the window of the flow now, the slices of 5 minutes at a date.
  const over = $derived(windowHelp(past ? 'slice' : 'flux'));
  const columns: Column<SaidFamily>[] = $derived([
    { id: 'name', label: t('fboard.time.family'), sort: 'name', text: (f) => f.name },
    { id: 'team', label: t('fboard.detail.team'), sort: 'team', text: teamText, fold: 'panel' },
    { id: 'topics', label: t('col.topics'), sort: 'topics', text: (f) => count(topicsAll(f.topics, f.technical, tn, count).n), num: true, hint: (f) => topicsAll(f.topics, f.technical, tn, count).tip },
    { id: 'partitions', label: t('col.partitions'), sort: 'partitions', text: (f) => count(f.partitions), num: true, fold: 'wide' },
    { id: 'bytes', label: t('col.size'), sort: 'bytes', help: t('col.barHelp'), text: (f) => (past || !f.bytes ? DASH : bytes(f.bytes)), num: true, hint: (f) => (past || !f.bytes ? undefined : t('fboard.table.sizeTip', { size: bytes(f.bytes), pct: Math.round((100 * f.bytes) / biggest) })), cell: sizeCell },
    { id: 'grown', label: t('fboard.detail.grown', { d: families[0]?.over ?? DAY }), sort: 'grown', text: (f) => (f.grown === undefined ? DASH : stillOf(f) ? t('fboard.stable') : signed(f.grown, bytes)), num: true, fold: true },
    { id: 'produced', label: t(inBytes ? 'fboard.table.inBytes' : 'fboard.table.in'), sort: inBytes ? 'bytes_rate' : 'rate', gesture: 'produced', help: `${over}\n${t('col.barHelp')}`, text: inBytes ? (f) => bytesRate(f) ?? DASH : inText, num: true, hint: inBytes ? inText : bytesRate, cell: inCell },
    { id: 'read', label: t('fboard.table.out'), sort: 'read', gesture: 'read', help: `${t('col.readHelp')}\n${over}\n${t('col.barHelp')}`, text: outText, num: true, cell: outCell },
    { id: 'groups', label: t('fboard.detail.groups'), sort: 'groups', text: (f) => count(f.groups), num: true },
    { id: 'lag', label: t('tboard.axis.lag'), sort: 'lag', text: (f) => (f.readers?.length ? says(f, 'lag', words).big : DASH), num: true, hint: (f) => (f.lag !== undefined && f.readers?.length ? [t('fboard.time.unread', { n: count(f.lag) }), familyCatch(f)].filter(Boolean).join(' · ') : undefined), cell: lagCell },
  ]);
</script>

{#snippet bar(part: number, tint: string, said: string)}<span class="mini"><span class="track"><span style:width="{part * 100}%" style:background={tint}></span></span>{said}</span>{/snippet}
{#snippet sizeCell(f: SaidFamily)}{#if past || !f.bytes}{DASH}{:else}{@render bar(share(f.bytes, (x) => x.bytes), 'color-mix(in srgb, var(--kept) 45%, var(--surface))', bytes(f.bytes))}{/if}{/snippet}
{#snippet inCell(f: SaidFamily)}{#if inBytes}<span class="mini"><span class="track"><span style:width="{share(f.rate, (x) => x.rate) * 100}%" style:background="color-mix(in srgb, var(--series-1) 45%, var(--surface))"></span></span><VolumeBytes said={familyVolume(f)} /></span>{:else if f.rate === undefined}<span class="muted">{inText(f)}</span>{:else}{@render bar(share(f.rate, (x) => x.rate), 'color-mix(in srgb, var(--series-1) 45%, var(--surface))', inText(f))}{/if}{/snippet}
{#snippet outCell(f: SaidFamily)}{#if !f.readers?.some((r) => !r.stopped) || readOf(f).v === null}<span class="muted">{outText(f)}</span>{:else}{@render bar(share(f.read, (x) => x.read), 'color-mix(in srgb, var(--series-2) 45%, var(--surface))', outText(f))}{/if}{/snippet}
{#snippet lagCell(f: SaidFamily)}{#if f.readers?.length}{@const s = says(f, 'lag', words)}<span class="lag {s.tone}">{s.big}</span>{:else}<span class="muted">{DASH}</span>{/if}{/snippet}

<DrawDefs />
<div class="table">
  <DataTable {columns} {rows} cle={(f) => f.name} {name} {sort} {down} onsort={(key, desc) => router.set({ sort: key, dir: desc ? 'desc' : 'asc' })} testid="org-families" colonnes="families" choisi={chosen} onchoisi={onpick} zoom={chosen && nextOf?.(chosen) ? { key: chosen, ...nextOf(chosen)! } : undefined} />
</div>
{#snippet name(f: SaidFamily)}<span class="family" title={f.name}><svg width="16" height="16" aria-hidden="true"><DrawPicto name="folder" x={0} y={0} size={16} /></svg><b><Broken text={f.name} /></b></span>{/snippet}

<style>
  /* The chosen row is washed, not framed. */
  .table :global(tr.chosen) {
    outline: none;
    background: var(--accent-soft);
  }
  /* The name takes what it needs, the figures share the rest; a heading of a figure holds on one line. */
  .table :global(table.dense td:first-child) {
    width: 22%;
    word-break: normal;
    overflow-wrap: anywhere;
  }
  .table :global(table.dense th[data-head='grown']),
  .table :global(table.dense td[data-col='grown']) {
    white-space: nowrap;
  }
  .family {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .family svg {
    flex: none;
  }
  .mini {
    display: inline-flex;
    align-items: center;
    justify-content: flex-end;
    gap: var(--s2);
    white-space: nowrap;
  }
  .track {
    display: inline-block;
    width: 3rem;
    height: 0.5rem;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .track span {
    display: block;
    height: 100%;
  }
  .lag {
    font-weight: 600;
    white-space: nowrap;
  }
  .lag.ok {
    color: var(--ok-ink);
  }
  .lag.warn {
    color: var(--warn-ink);
  }
  .lag.bad {
    color: var(--bad-ink);
  }
  .lag.m {
    color: var(--muted);
    font-weight: 400;
  }
</style>
