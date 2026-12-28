<script lang="ts">
  // The table of the Lag tab: the partitions under the values of the axis and their subtotals, a small bar for what is not read, on one
  // scale, the day of each in a strip of ages. A click chooses the partition, the machine or the member.
  import { untrack } from 'svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { measured } from '../../../lib/boldNames';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';
  import { api, type GroupDetail } from '../../../lib/api';
  import type { LagGridAll } from '../../../lib/api/groups';
  import { trendOf } from '../../../lib/groupAxes';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import { common } from '../../../lib/groupCrowd';
  import { agePaint } from '../../../lib/groupDraw';
  import type { AxisCode } from '../../../lib/groupLagChain';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, list, per, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { periodColumns } from '../../../lib/period';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { zoomable } from '../zoom.svelte';
  import { ageTone, stuckSince } from './detail';
  import { lossOf, net, steady, table, type Col, type HeadLine, type Line, type Loss, type PartLine } from './table';

  let {
    model,
    axis,
    group,
    period,
    live,
    chosen,
    onpick,
    cluster,
    name: groupName,
    at,
    served,
  }: {
    model: GroupModel;
    axis: AxisCode;
    group: GroupDetail;
    /** The period of the foot, as in the address. */
    period: string | null;
    live: boolean;
    /** What the right column shows: its line is lit. */
    chosen: Chosen | null;
    onpick: (c: Chosen) => void;
    cluster: string;
    name: string;
    at: number | undefined;
    /** The reading of a large part; null for another. */
    served: LagGridAll | null;
  } = $props();

  // A large group: the day of its partitions is read when the table opens, and again for another part of it.
  let days = $state.raw(new Map<string, (number | null)[]>());
  let readKey = '';
  const filter = $derived(router.query.get('q')?.trim() || undefined);
  const large = $derived(!!served);
  $effect(() => {
    const [c, n, d, q] = [cluster, groupName, at, filter];
    // Again at each reading of the page; the strips stay while another part of the group is not asked.
    void model.now;
    const key = JSON.stringify([c, n, d, q]);
    if (key !== readKey) days = new Map();
    readKey = key;
    if (!large) return;
    const s = untrack(() => served!);
    const stop = new AbortController();
    const period = { from: s.from * 1000, to: (s.from + s.step * s.hours) * 1000, cols: s.hours };
    api.lagGridAll(c, n, { period, at: d, q, lines: 200, line: 'partition' }, stop.signal).then(
      (r) => {
        const skip = r.hours - untrack(() => model.win.cols);
        days = new Map(r.lines.rows.map((l) => [l.key, l.behind.slice(skip)]));
      },
      () => {},
    );
    return () => stop.abort();
  });

  // What the retention does at the present pace, partition by partition: one reading of the corridor, live only.
  // Read only while the column « Perte à ce rythme » is drawn, and again with each reading of the table.
  let lossShown = $state(false);
  let losses = $state.raw<Map<string, Loss | null> | undefined>(undefined);
  $effect(() => {
    const [c, n, d, shown] = [cluster, groupName, at, lossShown];
    void model.now;
    if (d !== undefined || !shown) {
      losses = undefined;
      return;
    }
    const stop = new AbortController();
    api.groupLosses(c, n, stop.signal).then(
      (r) => (losses = new Map(r.items.map((p) => [partitionKey(p.topic, p.partition), lossOf(p)]))),
      () => {},
    );
    return () => stop.abort();
  });

  let sort = $state<Col>('lag');
  let down = $state(true);
  let open = $state<string | null | undefined>(undefined);
  let all = $state<string | null>(null);
  // Outside a large group every value is open: its head closes it.
  let closed = $state.raw(new Set<string>());
  const cells = $derived(new Map((axis === 'host' ? model.machines.map((m) => [m.host, m.behindCells] as const) : axis === 'member' ? model.members.map((m) => [m.id, m.behindCells] as const) : axis === 'topic' ? model.topics.map((m) => [m.name, m.behindCells] as const) : []).filter(([, c]) => c.some((v) => v !== null))));
  const facts = $derived(table(model, axis, { positions: group.positions ?? [], losses, live, sort, down, closed, crowd: model.crowd ? { open, all, cells } : undefined }));
  const opened = $derived(open === undefined ? facts.lines.find((l) => l.kind === 'head')?.key : open);

  const zoomAt = zoomable();

  // ── sizes
  let width = $state(1100);
  let height = $state(0);
  const HEAD_ROW = 34;
  const narrow = $derived(width < 1100);
  const barW = $derived(narrow ? 40 : 76);
  const dayW = $derived(narrow ? 56 : 104);
  const rowH = $derived(Math.max(28, Math.min(facts.lines.length < 10 ? 44 : 32, Math.floor((height - HEAD_ROW - 1) / Math.max(1, facts.lines.length)))));

  // The words of a value may run over the empty cells that follow its name: they stop where the first figure starts, and fold there.
  let box = $state<HTMLDivElement>();
  let room = $state<number>();
  $effect(() => {
    void columns;
    void facts;
    const lag = box?.querySelector<HTMLElement>('th[data-head="lag"]');
    if (!lag) return;
    const measure = () => (room = Math.max(0, lag.offsetLeft - 20));
    const size = new ResizeObserver(measure);
    lag.parentElement!.querySelectorAll('th').forEach((th) => size.observe(th));
    measure();
    return () => size.disconnect();
  });

  // ── the words
  const multi = $derived(model.topics.length > 1);
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label || t('gd.undeclared')])));
  const stem = $derived(common(model.topics.map((x) => x.name)));
  const short = (topic: string) => topic.replace(/\.v\d+$/, '').split('.').at(-1)!;
  const who = (member: string | null, client: string | null) => (member === null ? t('glag.nobody') : (labels.get(member) ?? client ?? member));
  const stuck = $derived(new Set([...(group.summary.blocked ?? []), ...(group.summary.stalled ?? [])].flatMap((b) => (b.partition === undefined ? [] : [partitionKey(b.topic, b.partition)]))));
  const hours = $derived(period === null ? 24 : Math.round((periodColumns(period).cols * periodColumns(period).step) / 3600));
  const over = $derived(hours > 48 ? t('glag.table.days', { n: Math.round(hours / 24) }) : t('glag.table.hours', { n: hours }));
  const byBroker = $derived(axis === 'broker' || axis === 'broker_rack');
  const stuckSaid = (r: Parameters<typeof stuckSince>[0]) => {
    const since = stuckSince(r, group.summary);
    return since ? t(since.atLeast ? 'glag.detail.stuckAtLeast' : 'glag.detail.stuckSince', { time: when(since.at, model.now) }) : t('glag.detail.stuck');
  };
  const age = (s: number, open: boolean) => (open ? t('glag.top.over', { d: span(s) }) : span(s));
  /** The time left before a loss: whole days are not written with their « 0 h ». */
  function left(s: number) {
    const h = Math.round(s / 3600);
    return s < 86_400 ? span(s) : h % 24 ? span(h * 3600) : t('glag.top.wholeDays', { n: h / 24 });
  }
  const WHY = { live: 'glag.table.liveOnly', past: 'glag.table.pastEnd', erased: 'glag.sign.erased', ageUnknown: 'glag.top.ageUnknown', none: 'glag.table.noMargin' } as const;

  function valueName(h: HeadLine): string {
    const v = h.value;
    if (v === null) return axis === 'broker' ? t('glag.noLeader') : axis === 'broker_rack' || axis === 'client_rack' ? t('glag.noRack') : t('glag.nobody');
    if (axis === 'broker') return t('glag.broker', { id: v });
    if (axis === 'broker_rack' || axis === 'client_rack') return t('glag.rack', { rack: v });
    if (axis === 'member') return who(String(v), h.rows[0].client);
    return String(v);
  }
  /** The state of a value, in words. */
  const stateOf = (h: HeadLine) => {
    const known = h.past ? tn('glag.table.statePast', h.past) : h.late ? tn('glag.table.stateLate', h.rows.length, { late: count(h.late) }) : null;
    const unknown = h.undated ? tn('glag.table.stateUndated', h.undated) : null;
    return [known, unknown].filter(Boolean).join(' · ') || t('glag.state.ok');
  };
  function about(h: HeadLine): string {
    const out: string[] = [];
    if ((axis === 'host' || axis === 'broker') && h.racks.length) out.push(h.racks.length > 1 ? t('glag.racks', { list: list(h.racks) }) : t('glag.rack', { rack: h.racks[0] }));
    // A narrow table has little room over its empty cells: the counts alone.
    if (model.crowd && narrow) return h.late ? t('glag.axis.of', { late: count(h.late), n: count(h.rows.length) }) : tn('glag.partitions', h.rows.length);
    if (axis !== 'topic') out.push(h.late && h.late < h.rows.length ? tn('glag.table.stateLate', h.rows.length, { late: count(h.late) }) : tn('glag.partitions', h.rows.length));
    if (axis !== 'topic' && h.undated) out.push(tn('glag.table.stateUndated', h.undated));
    if (axis !== 'member' && h.members) out.push(tn('glag.table.members', h.members));
    return out.join(' · ');
  }

  // ── the columns
  const LABEL: Record<Col, Parameters<typeof t>[0]> = {
    partition: 'glag.head.partition',
    member: 'glag.head.member',
    machine: 'glag.detail.machine',
    broker: 'glag.table.broker',
    commit: 'glag.detail.position',
    start: 'glag.detail.start',
    end: 'glag.detail.end',
    lag: 'glag.detail.lag',
    readable: 'glag.detail.readable',
    erased: 'glag.detail.erased',
    time: 'glag.detail.age',
    rate: 'glag.table.rate',
    trend: 'glag.table.trend',
    day: 'glag.table.hours',
    margin: 'glag.table.margin',
    loss: 'glag.table.loss',
    last: 'glag.detail.advance',
  };
  const NUMERIC: Col[] = ['commit', 'start', 'end', 'lag', 'readable', 'erased', 'time', 'rate', 'trend', 'margin', 'loss'];
  /** Those a narrow screen does without: the right column says them of the chosen partition. */
  const FOLD: Col[] = ['machine', 'commit', 'start', 'end', 'last'];

  function hint(id: Col, l: Line): string | undefined {
    if (l.kind !== 'part') return undefined;
    const r = l.row;
    if (id === 'partition') {
      const now = r.lagCells.at(-1) ?? null;
      const before = r.lagCells.at(-1 - Math.max(1, Math.round(3600 / model.win.step))) ?? null;
      const trend = now === null || before === null ? 'flat' : trendOf([before, null, null, null, now]);
      return [`${r.topic} · p${r.partition}`, ...(trend === 'flat' ? [] : [t(trend === 'up' ? 'glag.tip.up' : 'glag.tip.down')])].join('\n');
    }
    if (id === 'lag' && r.lag === null) return t('glag.detail.unread');
    if (id === 'time' && !r.past && r.behind === null) return t('glag.top.ageUnknown');
    if (id === 'margin') return l.why ? t(WHY[l.why]) : [l.open ? t('glag.top.atMost') : '', l.bytes ? t('glag.top.bytes') : ''].filter(Boolean).join(' ') || undefined;
    if (id === 'loss') return t('glag.table.lossHint');
    if (id === 'last' && r.lastAdvance === null) return t('glag.detail.noAdvance');
    return undefined;
  }

  // In a large group the last advance is left to the click: all holds without scrolling sideways.
  const columns = $derived(
    facts.columns.filter((id) => !model.crowd || id !== 'last').map(
      (id): Column<Line> => ({
        id,
        label: id === 'day' ? over : t(LABEL[id]),
        sort: id === 'day' ? undefined : id,
        sortTestid: `group-lag-sort-${id}`,
        num: NUMERIC.includes(id),
        fold: id === 'loss' ? 'always' : id === 'last' ? 'wide' : id !== 'trend' && FOLD.includes(id),
        text: () => '',
        hint: (l) => hint(id, l),
      }),
    ),
  );

  // The name of a row is drawn by `name`, the other cells by their column.
  const CELLS: Partial<Record<Col, Column<Line>['cell']>> = { member: memberCell, machine: machineCell, broker: brokerCell, commit: commitCell, start: startCell, end: endCell, lag: lagCell, readable: readableCell, erased: erasedCell, time: timeCell, rate: rateCell, trend: trendCell, day: dayCell, margin: marginCell, loss: lossCell, last: lastCell };

  // ── the choice
  const headKind = $derived(axis === 'host' ? 'host' : axis === 'member' ? 'member' : axis === 'topic' ? 'topic' : null);
  const lit = $derived(!chosen ? undefined : chosen.kind === 'partition' ? chosen.key : chosen.kind === headKind ? `head:${chosen.key}` : undefined);
  const isOpen = (key: string) => (model.crowd ? opened === key : !closed.has(key));
  // In a large group the head opens its partitions, or closes them.
  function fold(key: string) {
    const was = isOpen(key);
    if (model.crowd) open = was ? null : key;
    else closed = new Set(was ? [...closed, key] : [...closed].filter((k) => k !== key));
  }
  function choose(key: string) {
    const l = facts.lines.find((x) => x.key === key);
    if (l?.kind === 'more') all = l.key.slice('more:'.length);
    else if (l?.kind === 'part') onpick({ kind: 'partition', key });
    else if (l?.kind === 'head') {
      // A head that says an object is chosen, and narrowed to at its second click: only its arrow closes it.
      if (headKind && l.value !== null) {
        if (!isOpen(key)) fold(key);
        onpick({ kind: headKind, key: String(l.value) });
      } else fold(key);
    }
  }
  const rowAttrs = (l: Line): Record<string, string> =>
    l.kind === 'more'
      ? { 'data-testid': 'lag-table-more' }
      : l.kind === 'head'
      ? { 'data-testid': 'lag-table-subtotal', 'data-value': String(l.value ?? '') }
      : { 'data-testid': 'group-lag-row', 'data-topic': l.row.topic, 'data-partition': String(l.row.partition), 'data-stuck': String(stuck.has(l.key)) };
  const lost = $derived(model.rows.some((r) => !!r.lost));
</script>

{#snippet name(l: Line)}
  {#if l.kind === 'more'}
    <span class="more">{tn('glag.table.more', l.count)}</span>
  {:else if l.kind === 'head'}
    <span class="head">
      <span class="words" title={[axis === 'topic' ? stateOf(l) : '', about(l)].filter(Boolean).join(' · ')}>
        <button type="button" class="mark" data-testid="lag-table-fold" aria-expanded={isOpen(l.key)} aria-label={t('glag.table.toggle', { name: valueName(l) })} onclick={() => fold(l.key)}>{isOpen(l.key) ? '▾' : '▸'}</button>
        <svg width="18" height="18" aria-hidden="true"><Pic name={byBroker ? 'broker' : axis === 'member' ? 'people' : axis === 'topic' ? 'messages' : 'host'} x={0} y={0} size={18} /></svg>
        <b data-testid={axis === 'topic' ? `group-topic-${l.value}` : undefined}>{valueName(l)}</b>
        {#if axis === 'topic'}<span class="said-topic" data-testid="group-topic-said" class:bad={l.past > 0 || l.late > 0}>{stateOf(l)}</span>{/if}
        {#if headKind && l.value !== null && zoomAt({ kind: headKind, key: String(l.value) }, 0, 0)}<span class="glass" use:tip={t('again.again', { name: valueName(l) })}><svg width="20" height="20"><Loupe x={10} y={10} /></svg></span>{/if}
        <span class="muted about">{measured(about(l))}</span>
      </span>
    </span>
  {:else}
    {#if model.crowd}
      <!-- The beginning that all the topics share goes, never more: two topics keep two names. -->
      {#if multi}<b>{l.row.topic.slice(stem.length)}</b>{/if}
      <span class={multi ? 'muted' : 'strong'}>p{l.row.partition}</span>
    {:else}
      <b>{multi ? `${narrow ? short(l.row.topic) : l.row.topic} · ` : ''}p{l.row.partition}</b>
    {/if}
  {/if}
{/snippet}

{#snippet bar(lag: number | null, gone: number | null, late: boolean, strong: boolean, undated: boolean)}
  <span class="mini">
    <svg width={barW} height="10" aria-hidden="true">
      <rect class="track" width={barW} height="10" rx="3" />
      <rect width={Math.min(barW, Math.max(lag ? 2 : 0, (barW * (lag ?? 0)) / facts.most))} height="10" rx="3" fill="url(#gd-{late ? 'late' : undated ? 'missing' : 'ok'})" />
      {#if gone}<rect width={Math.min(barW, (barW * gone) / facts.most)} height="10" rx="3" fill="url(#gd-stuck)" />{/if}
    </svg>
    <span class:bad={late} class:strong>{count(lag)}</span>
  </span>
{/snippet}

{#snippet strip(cells: (number | null)[])}
  {#if cells.some((v) => v !== null)}
    <svg width={dayW} height="12" aria-hidden="true"><Strip paints={cells.map(agePaint)} x0={0} x1={dayW} y={0} h={12} /></svg>
  {:else}
    <span class="muted" title={t(large ? 'glag.table.dayUnread' : 'glag.table.dayNone')}>{DASH}</span>
  {/if}
{/snippet}

{#snippet ageCell(past: string | null, behind: number | null, open: boolean, late: boolean)}
  {#if past}<b class="bad">{past}</b>
  {:else if behind === null}<span class="muted">{DASH}</span>
  {:else}
    {@const tone = ageTone(behind, late)}
    <span class={tone} class:strong={late}>{late ? age(behind, open) : t('glag.state.ok')}</span>
  {/if}
{/snippet}

{#snippet trend(v: number | null, produced: number | null)}
  {#if v === null}<span class="muted">{DASH}</span>
  {:else if steady(v, produced)}{t('glag.detail.trend.stable')}
  {:else}<span class:bad={v > 0} class:ok={v < 0}>{v > 0 ? '↗ +' : '↘ −'}{per(Math.abs(v))} msg/s</span>{/if}
{/snippet}

{#snippet part(id: string, l: PartLine)}
  {@const r = l.row}
  {#if id === 'member'}{who(r.member, r.client)}
  {:else if id === 'machine'}{model.manual ? t('gd.undeclared') : (r.host ?? DASH)}
  {:else if id === 'broker'}{r.leader ?? DASH} <span class="muted">{r.rack ?? ''}</span>
  {:else if id === 'commit'}{count(r.commit)}
  {:else if id === 'start'}{count(l.start)}
  {:else if id === 'end'}{count(r.end)}
  {:else if id === 'lag'}{@render bar(r.lag, r.lost, r.late, r.late, r.undated)}
  {:else if id === 'readable'}<b>{count(r.lag === null ? null : r.lag - (r.lost ?? 0))}</b>
  {:else if id === 'erased'}<b class:bad={!!r.lost}>{count(r.lost)}</b>
  {:else if id === 'time'}{@render ageCell(r.past ? t('glag.state.past') : null, r.behind, r.open, r.late)}
  {:else if id === 'rate'}{per(r.read, facts.rates)} / {per(r.produced, facts.rates)}
  {:else if id === 'trend'}{@render trend(net(r), r.produced)}
  {:else if id === 'day'}{@render strip(days.get(l.key) ?? r.behindCells)}
  {:else if id === 'margin'}{l.margin === null ? DASH : `${l.open ? '≤ ' : ''}${left(l.margin)}`}
  {:else if id === 'loss'}{@render lossSaid(l.loss)}
  {:else if id === 'last'}
    {#if stuck.has(l.key)}<span class="bad">{stuckSaid(r)}</span>
    {:else}{r.lastAdvance === null ? DASH : t('glag.detail.ago', { d: span(Math.max(0, model.now - r.lastAdvance)) })}{/if}
  {/if}
{/snippet}

{#snippet head(id: string, h: HeadLine)}
  {#if id === 'lag'}{@render bar(h.lag, h.lost, h.late > 0, true, h.undated > 0)}
  {:else if id === 'readable'}<b>{count(h.lag === null ? null : h.lag - (h.lost ?? 0))}</b>
  {:else if id === 'erased'}<b class:bad={!!h.lost}>{count(h.lost)}</b>
  {:else if id === 'time'}{@render ageCell(h.past ? tn('glag.table.statePast', h.past) : null, h.behind, h.open, h.late > 0)}
  {:else if id === 'rate'}<b>{per(h.read, facts.rates)} / {per(h.produced, facts.rates)}</b>
  {:else if id === 'trend'}{@render trend(net(h), h.produced)}
  {:else if id === 'day'}{@render strip(h.cells)}
  {:else if id === 'margin'}{#if h.margin !== null}<b>{h.marginOpen ? '≤ ' : ''}{left(h.margin)}</b>{/if}
  {:else if id === 'loss'}{#if h.loss}<b>{@render lossSaid(h.loss)}</b>{/if}
  {/if}
{/snippet}

{#snippet lossSaid(x: Loss | null)}{#if x === null}<span class="muted">{DASH}</span>{:else if x.kind === 'lost'}<span class="bad">{t('glag.loss.lost')}</span>{:else if x.kind === 'at'}{when(x.at, model.now)}{:else}<span class="muted">{t('glag.loss.none')}</span>{/if}{/snippet}
{#snippet lossCell(l: Line)}{#if l.kind === 'head'}{@render head('loss', l)}{:else if l.kind === 'part'}{@render part('loss', l)}{/if}{/snippet}
{#snippet memberCell(l: Line)}{#if l.kind === 'head'}{@render head('member', l)}{:else if l.kind === 'part'}{@render part('member', l)}{/if}{/snippet}
{#snippet machineCell(l: Line)}{#if l.kind === 'head'}{@render head('machine', l)}{:else if l.kind === 'part'}{@render part('machine', l)}{/if}{/snippet}
{#snippet brokerCell(l: Line)}{#if l.kind === 'head'}{@render head('broker', l)}{:else if l.kind === 'part'}{@render part('broker', l)}{/if}{/snippet}
{#snippet commitCell(l: Line)}{#if l.kind === 'head'}{@render head('commit', l)}{:else if l.kind === 'part'}{@render part('commit', l)}{/if}{/snippet}
{#snippet startCell(l: Line)}{#if l.kind === 'head'}{@render head('start', l)}{:else if l.kind === 'part'}{@render part('start', l)}{/if}{/snippet}
{#snippet endCell(l: Line)}{#if l.kind === 'head'}{@render head('end', l)}{:else if l.kind === 'part'}{@render part('end', l)}{/if}{/snippet}
{#snippet lagCell(l: Line)}{#if l.kind === 'head'}{@render head('lag', l)}{:else if l.kind === 'part'}{@render part('lag', l)}{/if}{/snippet}
{#snippet readableCell(l: Line)}{#if l.kind === 'head'}{@render head('readable', l)}{:else if l.kind === 'part'}{@render part('readable', l)}{/if}{/snippet}
{#snippet erasedCell(l: Line)}{#if l.kind === 'head'}{@render head('erased', l)}{:else if l.kind === 'part'}{@render part('erased', l)}{/if}{/snippet}
{#snippet timeCell(l: Line)}{#if l.kind === 'head'}{@render head('time', l)}{:else if l.kind === 'part'}{@render part('time', l)}{/if}{/snippet}
{#snippet rateCell(l: Line)}{#if l.kind === 'head'}{@render head('rate', l)}{:else if l.kind === 'part'}{@render part('rate', l)}{/if}{/snippet}
{#snippet trendCell(l: Line)}{#if l.kind === 'head'}{@render head('trend', l)}{:else if l.kind === 'part'}{@render part('trend', l)}{/if}{/snippet}
{#snippet dayCell(l: Line)}{#if l.kind === 'head'}{@render head('day', l)}{:else if l.kind === 'part'}{@render part('day', l)}{/if}{/snippet}
{#snippet marginCell(l: Line)}{#if l.kind === 'head'}{@render head('margin', l)}{:else if l.kind === 'part'}{@render part('margin', l)}{/if}{/snippet}
{#snippet lastCell(l: Line)}{#if l.kind === 'head'}{@render head('last', l)}{:else if l.kind === 'part'}{@render part('last', l)}{/if}{/snippet}

<div class="lag-table" bind:this={box} bind:clientWidth={width} style:--words={room === undefined ? undefined : `${room}px`}>
  <p class="band">
    <span class="sign age">{t('glag.table.scale', { over })}<Sign kind="scale" />{t('glag.sign.late')}</span>
    <span class="sign" data-testid="group-lag-full">{t('glag.table.full', { v: count(facts.most) })}</span>
    {#if lost}<span class="sign"><Sign kind="stuck" />{t('glag.sign.erased')}</span>{/if}
  </p>
  <div class="rows" style:--row="{rowH}px" bind:clientHeight={height}>
    <DataTable
      columns={columns.map((c) => ({ ...c, cell: CELLS[c.id as Col] }))}
      rows={facts.lines}
      cle={(l) => l.key}
      {name}
      {sort}
      {down}
      onsort={(k, d) => ((sort = k as Col), (down = d))}
      onshown={(ids) => (lossShown = ids.includes('loss'))}
      testid="group-lag-table"
      rowClass={(l) => (l.kind === 'head' ? 'value' : undefined)}
      {rowAttrs}
      choisi={lit}
      onchoisi={choose}
    />
  </div>
</div>

<style>
  .lag-table {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: var(--t2);
  }
  /* The filter of the card is placed at its end. */
  .band {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    min-height: 44px;
    margin: 0;
    width: calc(100% - 11rem);
    padding: 0 var(--s3);
    color: var(--muted);
    font-size: var(--t1);
  }
  .mark {
    padding: 0;
    border: none;
    background: none;
    box-shadow: none;
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    cursor: pointer;
  }
  .glass {
    display: inline-flex;
    cursor: zoom-in;
  }
  @media (max-width: 800px) {
    .mark {
      min-width: 40px;
      min-height: 40px;
    }
  }
  .rows {
    flex: 1 1 auto;
    min-height: 0;
  }
  .rows :global(table.data.dense th),
  .rows :global(table.data.dense td) {
    padding: 0 var(--s1) 0 var(--s2);
    font-size: var(--t2);
    white-space: nowrap;
  }
  .rows :global(table.data.dense th) {
    padding-block: var(--s2);
    font-size: var(--t1);
  }
  .rows :global(table.data.dense td) {
    height: var(--row);
    vertical-align: middle;
  }
  .rows :global(table.data.dense td:first-child) {
    width: auto;
    min-width: 0;
    word-break: normal;
    white-space: nowrap;
  }
  .rows :global(table.data.dense th:last-child),
  .rows :global(table.data.dense td:last-child) {
    padding-right: var(--s3);
  }
  .rows :global(table.data.dense th[data-head='lag']),
  .rows :global(table.data.dense td[data-col='lag']) {
    text-align: left;
  }
  .rows :global(tr.value td) {
    background: linear-gradient(color-mix(in srgb, var(--series-1) 4%, var(--surface)), color-mix(in srgb, var(--series-1) 8%, var(--surface)));
  }
  /* The words of a value may fold on two lines: its row has the room for both. */
  .rows :global(table.data.dense tr.value td) {
    height: max(var(--row), 3.2rem);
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
  /* The words of a value run over the empty cells that follow its name, and do not widen the first column. */
  .head {
    display: block;
    position: relative;
    height: 1.25rem;
  }
  .words {
    position: absolute;
    left: 0;
    top: 50%;
    transform: translateY(-50%);
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: max-content;
    max-width: var(--words, none);
  }
  .words > * {
    flex: none;
  }
  .words > .about,
  .words > .said-topic {
    flex: 0 1 auto;
    min-width: 0;
    white-space: normal;
    line-height: 1.1;
  }
  .mini,
  .sign {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  svg {
    display: block;
    flex: none;
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 11%, var(--surface));
  }
  .muted {
    color: var(--muted);
  }
  .mark {
    color: var(--muted);
  }
  .more {
    color: var(--accent);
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
  .strong {
    font-weight: 700;
  }
  /* A phone has room for the name and the unread: the rest of a value is in its bubble, and the colours of the hours say themselves there too. */
  @media (max-width: 700px) {
    .about,
    .said-topic,
    .sign.age {
      display: none;
    }
  }
</style>
