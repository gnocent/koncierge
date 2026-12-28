<script lang="ts">
  // The table of the Members tab: a line per machine, its members under it, small bars against the fair share, the unread messages of each
  // on one scale, the partitions held. At the foot, the brokers that serve them.
  import { reading } from '../../../lib/readout';
  import { lagReading } from '../lag/read';
  import { pastOnly } from '../../../lib/groupModel';
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { holes, area } from '../../../lib/groupDraw';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { GroupModel, Member, Row } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { count, DASH, kilo, per, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { zoomable } from '../zoom.svelte';
  import { table, type Bar, type Line, type Part } from './table';
  import type { Work } from './work';

  let {
    model,
    whole,
    work,
    choice,
    narrow,
    dated,
    behindEpoch,
    href,
    onpick,
  }: {
    model: GroupModel;
    /** The whole consumer group, when `model` is the part a filter keeps. */
    whole: GroupModel;
    work: Work;
    /** What the right column shows: its line is lit. */
    choice: Chosen | null;
    narrow: boolean;
    /** A consumer protocol group at a past date: neither epoch nor target is known. */
    dated: boolean;
    behindEpoch: Set<string>;
    /** The page of a broker. */
    href: (id: number) => string;
    onpick: (c: Chosen) => void;
  } = $props();

  const facts = $derived(table(model, whole));
  const zoomAt = zoomable();
  // A large group: a line per machine, the one at fault opened on its members; a machine of one member has no head.
  const crowd = $derived(model.crowd);
  const single = $derived(crowd && model.machines.every((m) => m.members.length === 1));
  const rank = (a: { late: number; lag: number | null }, b: { late: number; lag: number | null }) => Number(!!b.late) - Number(!!a.late) || (b.lag ?? 0) - (a.lag ?? 0);
  let toggled = $state<Record<string, boolean>>({});
  const first = $derived([...model.machines].sort(rank)[0]?.host);
  const isOpen = (host: string) => toggled[host] ?? host === first;
  const rows = $derived.by(() => {
    if (!crowd) return facts.lines;
    const members = new Map(facts.lines.flatMap((l) => (l.kind === 'member' ? [[l.member.id, l] as const] : [])));
    const of = (m: { members: Member[] }) => [...m.members].sort(rank).map((q) => members.get(q.id)!);
    if (single) return [...model.members].sort(rank).map((q) => members.get(q.id)!);
    return [...model.machines].sort(rank).flatMap((h) => [facts.lines.find((l) => l.kind === 'host' && l.machine === h)!, ...(isOpen(h.host) ? of(h) : [])]);
  });
  const hostPeak = $derived(Math.max(1000, ...model.machines.flatMap((m) => m.lagCells.map((v) => v ?? 0))));
  const topicsOf = (rows: Row[]) => new Set(rows.map((r) => r.topic)).size;
  const manyTopics = $derived(crowd && model.topics.length > 1);
  const kip = $derived(work.epoch !== null);
  const slow = $derived(new Set(work.slow.map((m) => m.id)));

  // ── sizes: the bars and the curve take what the screen gains or loses; the rows share the height of the card
  let width = $state(1131);
  let height = $state(0);
  /** The head of the table, one line. */
  const HEAD = 34;
  const wider = (w: number) => Math.round(w * Math.max(0.5, 1 + (width - 1131) / 480));
  // Many partitions each: the bars and the headings give way to their list.
  const dense = $derived(model.members.some((m) => m.partitions > 8));
  const short = $derived(narrow || dense);
  // The head of the curves is the longest: it shortens before the last column is pushed out.
  const shortDay = $derived(short || width < 1200);
  const barW = $derived(wider(dense ? 48 : 76));
  const countW = $derived(wider(dense ? 40 : 56));
  const dayW = $derived(wider(dense ? 100 : 140));
  const rowH = $derived(Math.max(32, Math.min(Math.floor((height + 44) / 10), Math.floor((height - HEAD - 1) / Math.max(1, rows.length)))));
  const dayH = $derived(Math.max(20, Math.min(40, Math.round(height / 22))));

  // ── the heads
  const span = $derived(model.win.cols * model.win.step);
  const period = $derived(span > 48 * 3600 ? t('gmembersTab.table.days', { n: Math.round(span / 86400) }) : t('gmembersTab.table.hours', { n: Math.round(span / 3600) }));
  const dayHead = $derived.by(() => {
    const max = kilo(facts.peak);
    const since = when(model.since, model.now);
    if (kip) return model.cut ? t('gmembersTab.table.since', { time: since }) : t('gmembersTab.table.over', { period });
    if (model.cut) return t(shortDay ? 'gmembersTab.table.sinceToShort' : 'gmembersTab.table.sinceTo', { time: since, max });
    return t(shortDay ? 'gmembersTab.table.overToShort' : 'gmembersTab.table.overTo', { period, max });
  });
  const columns = $derived.by(() => {
    const col = (id: string, label: string, cell?: Column<Line>['cell'], help?: string): Column<Line> => ({ id, label, text: () => '', cell, help });
    return [
      col('name', t(crowd && !single ? 'gmembersTab.table.machineMembers' : short ? 'gmembersTab.table.nameShort' : 'gmembersTab.table.name'), undefined, [kip ? '' : t('gmembersTab.head.memberHelp'), dated ? t('group.target.dated') : ''].filter(Boolean).join('\n') || undefined),
      ...(single ? [col('machine', t('gmembersTab.d.machine'), machineCell)] : []),
      ...(crowd && !single ? [] : [col('rack', t('gmembersTab.d.rack'), rackCell)]),
      col('partitions', t('gmembersTab.partitions'), partitionsCell),
      ...(crowd && model.total.late ? [col('late', t('gmembersTab.table.late'), lateCell)] : []),
      col('produced', t(narrow ? 'gmembersTab.table.producedUnit' : 'gmembersTab.d.produced'), producedCell),
      col('read', t(narrow ? 'gmembersTab.table.readUnit' : 'gmembersTab.table.read'), readCell),
      col('lag', t('gmembersTab.d.lag'), lagCell),
      ...(kip ? [col('epoch', t('gmembersTab.head.epoch'), epochCell, t('gmembersTab.top.epochHelp')), col('converge', t('gmembersTab.table.converge'), convergeCell)] : []),
      col('day', crowd ? t('gmembersTab.table.lagPeriod') : dayHead, dayCell),
      manyTopics ? col('topics', t('gmembersTab.table.topics'), topicsCell) : col('held', t('gmembersTab.table.held'), heldCell),
    ];
  });

  // ── the choice
  const keyOf = (r: Row) => partitionKey(r.topic, r.partition);
  const holds = (m: Member, key: string) => [...m.rows, ...(work.gives.get(m.id) ?? [])].some((r) => keyOf(r) === key);
  const chosenLine = $derived.by(() => {
    if (!choice) return undefined;
    if (choice.kind === 'host') return `host:${choice.key}`;
    if (choice.kind === 'member') return choice.key;
    return model.members.find((m) => holds(m, choice.key))?.id;
  });
  const chosenPartition = $derived(choice?.kind === 'partition' ? choice.key : null);
  function choose(key: string) {
    const line = facts.lines.find((l) => l.key === key);
    // The line opens its machine; only its arrow closes it, a second click being the one that shows it alone.
    if (crowd && line?.kind === 'host') toggled[line.machine.host] = true;
    if (line) onpick(line.kind === 'host' ? { kind: 'host', key: line.machine.host } : { kind: 'member', key });
  }
  const rowAttrs = (l: Line): Record<string, string> => (l.kind === 'host' ? { 'data-testid': 'balance-host', 'data-host': l.machine.host } : { 'data-testid': 'balance-member', 'data-member': l.key, ...(l.member.rows.length ? {} : { 'data-idle': '' }) });

  // ── the words of a cell
  const percent = (p: Part) => {
    if (p.percent === null) return '–';
    if (p.little) return t(narrow ? 'gmembersTab.table.littleShort' : 'gmembersTab.table.little');
    return t('gmembersTab.table.percent', { n: count(p.percent) });
  };
  const rates = $derived(Math.max(0, ...model.members.flatMap((m) => [m.produced ?? 0, m.read ?? 0])));
  const flow = (v: number | null) => (v === null || narrow ? per(v, rates) : t('gmembersTab.rate', { v: per(v, rates) }));
  const list = (rows: Row[]) => rows.map((r) => `p${r.partition}`).join(', ');

  // ── the foot
  const most = $derived(Math.max(0, ...model.brokers.map((b) => b.partitions)));
  const served = $derived(
    t(narrow ? 'gmembersTab.table.servedShort' : 'gmembersTab.table.served', {
      brokers: tn('gmembersTab.brokers', model.brokers.length),
      what: work.heavy ? t('gmembersTab.table.heavy', { n: work.heavy.partitions, id: work.heavy.id }) : most > 1 ? t('gmembersTab.table.mostEach', { n: most }) : t('gmembersTab.table.oneEach'),
    }),
  );
  const known = (m: Member) => m.lagCells.filter((v) => v !== null).length;
  const gap = $derived(model.members.some((m) => known(m) > 2 && known(m) < m.lagCells.length));
</script>

{#snippet mini(b: Bar, w: number, paint: string, text: string, bad: boolean, testid: string)}
  <span class="mini" data-testid={testid}>
    <svg width={w} height="18" aria-hidden="true">
      <rect class="track" y="4" width={w} height="10" rx="3" />
      <rect y="4" width={Math.max((b.value ?? 0) > 0 ? 2 : 0, w * Math.min(1, b.fraction))} height="10" rx="3" style:fill="url(#{paint})" />
      {#if b.fair !== null}<rect class="fair" x={w * Math.min(1, b.fair) - 0.9} width="1.8" height="18" />{/if}
    </svg>
    <span class:bad>{text}</span>
  </span>
{/snippet}

{#snippet glass(c: Chosen, said: string)}
  {#if zoomAt(c, 0, 0)}<span class="glass" use:tip={t('again.again', { name: said })}><svg width="20" height="20"><Loupe x={10} y={10} /></svg></span>{/if}
{/snippet}

{#snippet name(l: Line)}
  {#if l.kind === 'host'}
    <span class="who">{#if crowd}<button type="button" class="fold" data-testid="balance-fold" aria-expanded={isOpen(l.machine.host)} aria-label={t('gmembersTab.table.toggle', { name: l.machine.host || '–' })} onclick={() => (toggled[l.machine.host] = !isOpen(l.machine.host))}><i class="mark" class:open={isOpen(l.machine.host)} aria-hidden="true"></i></button>{/if}<svg width="18" height="18" aria-hidden="true"><Pic name="host" x={0} y={0} size={18} /></svg><b><Broken text={l.machine.host || '–'} /></b>{#if crowd}<span class="muted">{l.machine.rack ?? '–'} · {tn('gmembersTab.top.members', l.machine.members.length)}</span>{/if}{@render glass({ kind: 'host', key: l.machine.host }, l.machine.host)}</span>
  {:else}
    <span class="who in">
      <svg width="16" height="16" aria-hidden="true"><Pic name="people" x={0} y={0} size={16} /></svg>
      <span title={`${l.member.client || l.member.label}\n${l.member.id}`}>{l.member.label}</span>
      {#if l.member.leads}<svg width="14" height="14" role="img" aria-label={t('gmembersTab.leader', { member: l.member.client || l.member.label })}><title>{t('gmembersTab.leader', { member: l.member.client || l.member.label })}</title><Pic name="crown" x={0} y={0} size={14} /></svg>{/if}
      {@render glass({ kind: 'member', key: l.key }, l.member.label)}
    </span>
  {/if}
{/snippet}

{#snippet rackCell(l: Line)}
  {#if l.kind === 'member'}{l.member.rack ?? '–'}
  {:else if l.racks > 1}<span class="muted">{tn('gmembersTab.table.racks', l.racks)}</span>
  {:else}{l.machine.rack ?? '–'}{/if}
{/snippet}

{#snippet machineCell(l: Line)}
  {#if l.kind === 'member'}{l.member.host || '–'}{/if}
{/snippet}

{#snippet lateCell(l: Line)}
  {@const n = l.kind === 'host' ? l.machine.late : l.member.late}
  <span class:bad={n > 0}>{count(n)}</span>
{/snippet}

{#snippet topicsCell(l: Line)}
  {count(topicsOf(l.kind === 'host' ? l.machine.rows : l.member.rows))}
{/snippet}

{#snippet partitionsCell(l: Line)}
  {#if l.kind === 'host'}<b>{crowd ? count(l.machine.partitions) : tn('gmembersTab.held', l.machine.partitions)}</b>
  {:else}{@render mini(l.partitions, countW, 'mem-count', count(l.member.partitions), false, 'balance-bar-partitions')}{/if}
{/snippet}

{#snippet producedCell(l: Line)}
  {#if l.kind === 'host' && crowd}<b>{per(l.machine.produced, rates)}</b>
  {:else if l.kind === 'host'}<b>{percent(l.produced)}</b> {t('gmembersTab.table.ofProduced')}
  {:else}{@render mini(l.produced, barW, 'gd-produced', flow(l.member.produced), false, 'balance-bar-rate')}{/if}
{/snippet}

{#snippet readCell(l: Line)}
  {#if l.kind === 'host' && crowd}<b class:bad={l.machine.late > 0}>{per(l.machine.read, rates)}</b>
  {:else if l.kind === 'host'}<b>{percent(l.read)}</b> {t('gmembersTab.table.ofRead')}
  {:else}{@render mini(l.read, barW, 'gd-read-up', flow(l.member.read), slow.has(l.key), 'balance-bar-read')}{/if}
{/snippet}

{#snippet lagCell(l: Line)}
  {#if l.kind === 'member'}{@render mini(l.lag, barW, slow.has(l.key) ? 'gd-late' : 'gd-ok', pastOnly(l.member) ? t('glag.state.past') : count(l.member.lag), slow.has(l.key) || pastOnly(l.member), 'balance-bar-lag')}
  {:else if pastOnly(l.machine)}<b class="bad">{t('glag.state.past')}</b>
  {:else if crowd}<b class:bad={l.machine.late > 0}>{count(l.machine.lag)}</b>
  {:else if facts.late}<b class:bad={l.machine.late > 0}>{percent(l.lag)}</b> {t('gmembersTab.table.ofLag')}
  {:else}<b>{count(l.machine.lag)}</b>{/if}
{/snippet}

{#snippet epochCell(l: Line)}
  {#if l.kind === 'member'}
    {#if behindEpoch.has(l.key)}<b class="bad">{l.member.epoch ?? '–'}</b>
    {:else}<b class="ok">{l.member.epoch === null ? '–' : `${l.member.epoch} ✓`}</b>{/if}
  {/if}
{/snippet}

{#snippet convergeCell(l: Line)}
  {#if l.kind === 'member'}
    {@const gives = work.gives.get(l.key) ?? []}
    {@const waits = work.waits.get(l.key) ?? []}
    {#if gives.length}<b class="bad">{t('gmembersTab.mustGive', { list: list(gives) })}</b>
    {:else if work.unknown.has(l.key)}<span class="muted">{t('gmembersTab.unknownGive')}</span>
    {:else if waits.length}<b>{t('gmembersTab.waitsFor', { list: list(waits) })}</b>
    {:else}{t('gmembersTab.table.done')}{/if}
  {/if}
{/snippet}

{#snippet dayCell(l: Line)}
  {#if l.kind === 'member' || crowd}
    {@const m = l.kind === 'member' ? l.member : l.machine}
    {@const n = m.lagCells.filter((v) => v !== null).length}
    {@const late = l.kind === 'member' ? slow.has(l.key) : l.machine.late > 0}
    {@const peak = l.kind === 'member' ? facts.peak : hostPeak}
    {#if !n}<span class="muted">{m.partitions ? t('gmembersTab.sign.unmeasured') : '–'}</span>
    {:else if n < 3}<span class="muted">{t(m.lag === 0 ? 'gmembersTab.table.recentNone' : 'gmembersTab.table.recent')}</span>
    {:else}
      {@const step = dayW / m.lagCells.length}
      <svg class="day" width={dayW} height={dayH} aria-hidden="true" use:reading={{ n: m.lagCells.length, read: (i) => lagReading(model.win, i, m.lagCells[i]) }}>
        {#each holes(m.lagCells) as h (h.from)}<rect x={h.from * step} width={(h.to - h.from) * step} height={dayH - 2} fill="url(#gd-missing)" />{/each}
        {#each area(m.lagCells, { x0: 0, x1: dayW, base: dayH - 2, k: (dayH - 4) / peak }) as s (s.line)}
          <path d={s.fill} style:fill="url(#{late ? 'gd-unread' : 'gd-ok'})" />
          <path data-curve="lag" d={s.line} fill="none" class={late ? 'late-line' : 'ok-line'} />
        {/each}
      </svg>
    {/if}
  {/if}
{/snippet}

{#snippet heldCell(l: Line)}
  {#if l.kind === 'host'}<span class="muted">{tn('gmembersTab.top.members', l.machine.members.length)}</span>
  {:else if !l.member.rows.length}<span class="muted">{t('gmembersTab.table.none')}</span>
  {:else}
    <span class="held">
      {#each l.member.rows as r (r.key)}
        <button type="button" class:on={keyOf(r) === chosenPartition} aria-pressed={keyOf(r) === chosenPartition} title={t('gmembersTab.pick', { p: r.partition, topic: r.topic })} onclick={() => onpick({ kind: 'partition', key: keyOf(r) })}>p{r.partition}</button>
      {/each}
    </span>
  {/if}
{/snippet}

<div class="members-table" class:crowd class:dense={dense && !crowd} style:--row="{rowH}px" bind:clientWidth={width}>
  <div class="rows" bind:clientHeight={height}>
    <DataTable {columns} {rows} cle={(l) => l.key} {name} sort="" down={false} onsort={() => {}} testid="group-balance" rowClass={(l) => (l.kind === 'host' ? 'host' : undefined)} {rowAttrs} choisi={chosenLine} onchoisi={choose} />
  </div>
  <p class="foot" data-testid="group-brokers">
    <svg width="16" height="16" aria-hidden="true"><Pic name="broker" x={0} y={0} size={16} /></svg>
    <span data-testid="group-brokers-phrase">{served}</span>
    <span class="brokers">
      {#each model.brokers as b (b.id)}
        <a href={href(b.id)} data-testid="group-brokers-link" title={tn('gmembersTab.brokerTip', b.lag ?? 2, { id: b.id, rack: b.rack ?? DASH, held: tn('gmembersTab.held', b.partitions), produced: rated(b, 'produced'), lag: b.lag === null ? DASH : count(b.lag) })}>{b.id} ↗</a>
      {/each}
    </span>
    <span class="sign"><svg width="2" height="16" aria-hidden="true"><rect class="fair" width="1.8" height="16" /></svg>{t('gmembersTab.table.fair')}</span>
    {#if gap}<span class="sign"><svg width="24" height="12" aria-hidden="true"><rect width="24" height="12" rx="3" fill="url(#gd-missing)" /></svg>{t('gmembersTab.sign.unmeasured')}</span>{/if}
  </p>
</div>

<style>
  .members-table {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: var(--t2);
  }
  .rows {
    flex: 1 1 auto;
    min-height: 0;
  }
  .crowd .rows {
    overflow: auto;
  }
  .rows :global(table.data.dense th),
  .rows :global(table.data.dense td) {
    padding: 0 var(--s1) 0 var(--s2);
    font-size: var(--t2);
  }
  .rows :global(table.data.dense th) {
    padding-block: var(--s2);
    white-space: nowrap;
  }
  .rows :global(table.data.dense td) {
    height: var(--row);
    vertical-align: middle;
  }
  .rows :global(table.data.dense td:first-child) {
    width: auto;
    word-break: normal;
    white-space: nowrap;
  }
  .rows :global(table.data.dense td:last-child) {
    white-space: nowrap;
  }
  .dense .rows :global(table.data.dense td:last-child) {
    width: 100%;
    white-space: normal;
  }
  .rows :global(tr.host td) {
    background: linear-gradient(color-mix(in srgb, var(--series-1) 4%, var(--surface)), color-mix(in srgb, var(--series-1) 8%, var(--surface)));
  }
  .rows :global(tr.chosen) {
    outline: none;
  }
  .rows :global(tr.chosen td) {
    background: linear-gradient(color-mix(in srgb, var(--accent) 11%, var(--surface)), color-mix(in srgb, var(--accent) 17%, var(--surface)));
  }
  .rows :global(tr:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .who,
  .mini,
  .sign,
  .foot {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .in {
    padding-left: var(--s4);
  }
  .mark {
    width: 0;
    height: 0;
    border-block: 4px solid transparent;
    border-left: 7px solid var(--muted);
  }
  .fold {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    cursor: pointer;
  }
  .glass {
    display: inline-flex;
    cursor: zoom-in;
  }
  @media (max-width: 800px) {
    .fold {
      min-width: 40px;
      min-height: 40px;
    }
  }
  .mark.open {
    transform: rotate(90deg);
  }
  svg {
    display: block;
    flex: none;
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 11%, var(--surface));
  }
  .fair {
    fill: var(--text);
  }
  .day path[fill='none'] {
    stroke-width: 1.5;
  }
  .late-line {
    stroke: var(--bad);
  }
  .ok-line {
    stroke: var(--ok);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 700;
  }
  .ok {
    color: var(--ok-ink);
  }
  .muted {
    color: var(--muted);
  }
  .held {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
  }
  .held button {
    padding: 0;
    border: none;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    font-weight: inherit;
    line-height: inherit;
  }
  .held button:hover,
  .held button.on {
    color: var(--accent);
  }
  .held button.on {
    font-weight: 700;
  }
  .foot {
    flex: none;
    flex-wrap: wrap;
    min-height: 40px;
    margin: 0;
    padding: var(--s1) var(--s3);
    border-top: 1px solid var(--border);
    color: var(--muted);
  }
  .brokers {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    margin-right: var(--s3);
    font-weight: 600;
  }
</style>
