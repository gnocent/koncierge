<script lang="ts">
  // The left half of the drawing: the heads of its columns, then one line a partition from the broker that serves it (or the member that
  // reads it) to its hours. A late line is named, aged and drawn as an area; the others are thin strips, named together when too thin.
  import { reading } from '../../../lib/readout';
  import { lagReading } from './read';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import DrawObject from '../../../components/group/draw/DrawObject.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';
  import { fitEnd, fitMiddle, textWidth } from '../../../lib/fitText';
  import type { GroupDetail } from '../../../lib/api/groups';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import { trendOf } from '../../../lib/groupAxes';
  import { agePaint, area } from '../../../lib/groupDraw';
  import { BAD_MS } from '../../../lib/groupFacts';
  import type { GroupModel, Row } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { count, hour, kilo, span, when, DASH } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { periodColumns } from '../../../lib/period';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { LagFrame, Line, Name } from './frame';

  let {
    f,
    model,
    group,
    period,
    live,
    picked,
    onpick,
  }: {
    f: LagFrame;
    model: GroupModel;
    group: GroupDetail;
    /** The period of the foot, as in the address. */
    period: string | null;
    live: boolean;
    /** The choice the address holds. */
    picked: Chosen | null;
    onpick: (c: Chosen) => void;
  } = $props();

  const x = $derived(f.x);
  // The words are measured with the font of the page.
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const wide = (text: string, size: number, weight = 400) => textWidth(text, `${weight} ${size}px ${family}`);
  const none = $derived(!model.members.length);
  const client = $derived(f.side === 'client');
  const labels = $derived(new Map(model.members.map((m) => [m.id, m.label || t('gd.undeclared')])));
  const multi = $derived(model.topics.length > 1);
  const who = (r: Row) => (r.member === null ? t('glag.nobody') : (labels.get(r.member) ?? r.client ?? r.member));
  const short = (topic: string) => topic.replace(/\.v\d+$/, '').split('.').at(-1)!;
  const key = (r: Row) => partitionKey(r.topic, r.partition);

  // The partitions that do not advance, with since when (s).
  const blocked = $derived(
    new Map(
      [...(group.summary.blocked ?? []), ...(group.summary.stalled ?? [])].flatMap((b) =>
        b.partition === undefined ? [] : [[partitionKey(b.topic, b.partition), b.since === undefined ? null : b.since / 1000] as const],
      ),
    ),
  );
  const positions = $derived(new Map((group.positions ?? []).map((p) => [partitionKey(p.topic, p.partition), p])));

  const over = $derived.by(() => {
    if (model.cut) return t('glag.over.since', { time: when(model.since, model.now) });
    const hours = period === null ? 24 : Math.round((periodColumns(period).cols * periodColumns(period).step) / 3600);
    return hours > 48 ? t('glag.over.days', { n: Math.round(hours / 24) }) : t('glag.over.hours', { n: hours });
  });
  const lagHead = $derived(t(x.a1 - x.a0 < 200 ? 'glag.head.lagShort' : 'glag.head.lag', { over }));
  const calmNamed = $derived(model.total.late > 0 || f.named);
  const leftHead = $derived(client ? t('glag.head.serves') : model.manual ? t('glag.head.manual') : none ? t('glag.head.member') : calmNamed ? t('glag.head.readers') : t('glag.head.partitions'));

  function said(r: Row): string {
    const p = positions.get(key(r));
    const out = [`${r.topic} · p${r.partition}`, t('glag.tip.broker', { id: r.leader ?? DASH, rack: r.rack ?? DASH }), t('glag.tip.member', { v: who(r) })];
    if (r.host) out.push(t('glag.tip.host', { v: r.host }));
    out.push(t('glag.tip.unread', { v: count(r.lag) }));
    out.push(t('glag.tip.age', { v: r.behind === null ? DASH : r.open ? t('glag.top.over', { d: span(r.behind) }) : span(r.behind) }));
    out.push(t('glag.tip.read', { v: rated(r, 'read') }), t('glag.tip.produced', { v: rated(r, 'produced') }));
    if (live && p?.retention_left_ms !== undefined && p.retention_left_ms !== null) {
      out.push(t('glag.tip.margin', { v: `${p.retention_left_open ? '≤ ' : ''}${span(p.retention_left_ms / 1000)}` }));
    }
    const now = r.lagCells.at(-1) ?? null;
    const before = r.lagCells.at(-1 - Math.max(1, Math.round(3600 / model.win.step))) ?? null;
    const trend = now === null || before === null ? 'flat' : trendOf([before, null, null, null, now]);
    if (trend !== 'flat') out.push(t(trend === 'up' ? 'glag.tip.up' : 'glag.tip.down'));
    if (blocked.has(key(r))) {
      const since = blocked.get(key(r));
      if (since !== null && since !== undefined) out.push(t('glag.tip.blocked', { time: when(since, model.now) }));
    }
    return out.join('\n');
  }

  /** The columns from the moment a partition stopped advancing. */
  const stuckFrom = (r: Row) => {
    if (!blocked.has(key(r))) return r.lagCells.length;
    const since = blocked.get(key(r)) ?? model.win.from;
    return Math.max(0, Math.floor((since - model.win.from) / model.win.step));
  };
  const paints = (l: Line) => {
    const from = stuckFrom(l.row);
    return l.row.behindCells.map((v, i) => (l.state === 'past' ? 'url(#gd-missing)' : i >= from ? 'url(#gd-stuck)' : agePaint(v)));
  };
  const plot = (l: Line) => ({ x0: x.a0, x1: x.a1, base: l.base!, k: f.areaK });
  const stuckArea = (l: Line) => {
    const from = stuckFrom(l.row);
    return area(l.row.lagCells.map((v, i) => (i >= from ? v : null)), plot(l));
  };

  function late(l: Line) {
    const r = l.row;
    const big = l.h > 60;
    const age = none ? kilo(r.lag === null ? null : r.lag - (r.lost ?? 0)) : r.behind === null ? DASH : r.open ? t('glag.top.over', { d: span(r.behind) }) : span(r.behind);
    const low = none ? t(r.lost ? 'glag.row.readable' : 'glag.row.unreadOnly') : r.lag === null ? `${t('glag.row.unreadOnly')} ${DASH}` : tn('glag.row.unread', r.lag);
    const tx = x.p0 + Math.max(40, wide(`p${r.partition}`, 18, 600) + 8);
    const erased = r.lost ? t('glag.row.erased', { v: kilo(r.lost) }) : null;
    return { big, age, low, tx, erased, size: big && !(r.open && !none) ? 18 : 15, paint: none ? undefined : r.behind === null ? 'var(--muted)' : r.behind >= BAD_MS / 1000 ? 'var(--bad-ink)' : 'var(--warn-ink)' };
  }

  const nameOf = (n: Name) => {
    const first = n.rows[0];
    const what = n.state === 'past' ? t('glag.state.pastLog') : n.state === 'ok' ? t('glag.state.ok') : DASH;
    const many = tn('glag.partitions', n.rows.length);
    return {
      y: n.c - n.h / 2 + (n.two ? 14 : 12.5),
      what,
      cls: n.state === 'past' ? 'bad' : n.state === 'ok' ? 'ok' : 'm',
      names: n.partitions ? n.partitions.map((p) => `p${p}`).join(' ') : many,
      many,
      kinds: wide(n.topics.map(short).join(', '), 12) > x.a0 - x.p0 - 8 ? tn('glag.top.topics', n.topics.length) : n.topics.map(short).join(', '),
      said: [many, what, ...n.topics, n.rows.length <= 12 ? n.rows.map((r) => `p${r.partition}`).join(' ') : ''].filter(Boolean).join('\n'),
      key: `${n.state} ${first.key}`,
    };
  };
</script>

<text class="m" x={x.l0} y="24">{leftHead}</text>
<text class="m" x={x.p0} y="24">{t(client || calmNamed ? 'glag.head.partition' : 'glag.head.state')}</text>
<text class="m" x={x.a0} y="24">{lagHead}</text>

{#each f.lines as l (l.row.key)}
  {@const r = l.row}
  <DrawPick label={`${r.topic} · p${r.partition}`} pressed={picked?.kind === 'partition' && picked.key === key(r)} onpick={() => onpick({ kind: 'partition', key: key(r) })} data-testid="group-lag-line" data-anchor="partition" data-topic={r.topic} data-partition={String(r.partition)} data-state={l.state}>
    <g>
      {#if l.chosen && (l.state === 'late' || picked)}
        {@const pad = Math.min(4, l.h / 8)}
        <rect class="chosen" x={x.p0 - 8} y={l.c - l.h / 2 + pad} width={x.a1 - x.p0 + 16} height={Math.max(2, l.h - 2 * pad)} rx="9" />
      {/if}
      <!-- The names say the partition in a bubble, its curve says each of its columns. -->
      <g use:tip={said(r)}>
      <rect class="hit" x={x.l0} y={l.c - l.h / 2} width={x.a0 - x.l0} height={l.h} />
      {#if l.box}
        {@const v = late(l)}
        {@const bx = x.l1 - x.l0}
        {#if client && l.box.low}
          <rect class="box" x={x.l0} y={l.box.y} width={bx} height={l.box.h} rx="7" />
          <Pic name="broker" x={x.l0 + 6} y={l.c - 6.5} size={13} />
          <text class="b" x={x.l0 + 24} y={l.c + 4.5}>{r.leader ?? DASH}</text>
          <text class="m" x={x.l1 - 8} y={l.c + 4.5} text-anchor="end">{fitEnd(r.rack ?? t('glag.noRack'), bx - 56, '13px sans-serif')}</text>
        {:else if client}
          <DrawObject x={x.l0} y={l.box.y} w={bx} h={l.box.h} icon="broker" title={r.leader === null ? t('glag.noLeader') : t('glag.broker', { id: r.leader })} sub={r.rack ?? t('glag.noRack')} />
        {:else if !none}
          <DrawObject x={x.l0} y={l.box.y} w={bx} h={l.box.h} icon="people" title={who(r)} sub={l.box.low || model.manual ? undefined : (r.host ?? DASH)} size={l.box.low ? 13 : 15} />
        {/if}
        <text class="b" x={x.p0} y={l.c + 6} font-size="18">p{r.partition}</text>
        <text class="b" x={v.tx} y={l.c + (v.big ? -1 : 5)} font-size={v.size} style={v.paint ? `fill: ${v.paint}` : undefined}>{v.age}</text>
        {#if v.big}<text class="m" x={v.tx} y={l.c + 18}>{v.low}</text>{/if}
      {:else}
        {#if f.named && l.h >= 16}
          {#if client}
            <Pic name="broker" x={x.l0 + 2} y={l.c - 6.5} size={13} />
            <text x={x.l0 + 22} y={l.c + 4.5}>{r.leader === null ? t('glag.noLeader') : t('glag.broker', { id: r.leader })}</text>
            <text class="m" x={x.l1} y={l.c + 4.5} font-size="12" text-anchor="end">{fitEnd(r.rack ?? DASH, x.l1 - x.l0 - 90, '12px sans-serif')}</text>
          {:else if !none}
            <Pic name="people" x={x.l0 + 2} y={l.c - 6.5} size={13} />
            <text x={x.l0 + 22} y={l.c + 4.5}>{fitMiddle(who(r), x.l1 - x.l0 - 22, '13px sans-serif')}</text>
          {/if}
          <text class="b" x={x.p0} y={l.c + 4.5}>p{r.partition}</text>
          <text class={l.state === 'past' ? 'bad' : l.state === 'ok' ? 'ok' : 'm'} x={x.p0 + 40} y={l.c + 4.5}>{l.state === 'past' ? t('glag.state.past') : l.state === 'ok' ? t('glag.state.ok') : DASH}</text>
        {/if}
      {/if}
      </g>
      <g use:reading={{ n: r.lagCells.length, x0: x.a0, x1: x.a1, top: l.c - l.h / 2, bottom: l.c + l.h / 2, read: (i) => lagReading(model.win, i, r.lagCells[i], r.behindCells[i]) }}>
      <rect class="hit" x={x.a0} y={l.c - l.h / 2} width={x.a1 - x.a0} height={l.h} />
      {#if l.box}
        {@const v = late(l)}
        <AgedArea cells={r.lagCells} ages={r.behindCells} {...plot(l)} curve="lag" />
        {#each stuckArea(l) as s (s.line)}<path d={s.fill} fill="url(#gd-stuck)" opacity="0.7" />{/each}
        {#if r.lost}
          {#each area(r.lostCells, plot(l)) as s (s.line)}<path d={s.fill} fill="url(#gd-stuck)" />{/each}
          {#if v.big && v.erased}
            <rect class="plate" x={x.a0 + 7} y={l.base! - 18} width={wide(v.erased, 13, 600) + 14} height="16" rx="5" />
            <text class="b bad" x={x.a0 + 14} y={l.base! - 5.5}>{v.erased}</text>
          {/if}
        {/if}
        <line class="base" x1={x.a0} x2={x.a1} y1={l.base} y2={l.base} />
      {:else if l.strip}
        <Strip paints={paints(l)} x0={x.a0} x1={x.a1} y={l.strip.y} h={l.strip.h} r={f.named ? 4 : Math.min(3, l.h / 4)} />
      {/if}
      </g>
    </g>
  </DrawPick>
{/each}

{#each f.names as n (`${n.state} ${n.rows[0].key}`)}
  {@const v = nameOf(n)}
  <g use:tip={v.said}>
    {#if !client}
      <text class="b" x={x.l0} y={v.y}>{fitMiddle(v.names, x.l1 - x.l0 - (multi ? 80 : 0), '600 13px sans-serif')}{#if multi}<tspan class="m" dx="8" font-size="12" style="font-weight: 400">{fitMiddle(v.kinds, 72, '12px sans-serif')}</tspan>{/if}</text>
      {#if n.two && !none && !model.manual}<text class="m" x={x.l0} y={v.y + 17}>{tn('glag.readBy', n.members)}</text>{/if}
      <text class={v.cls} x={x.p0} y={v.y}>{v.what}</text>
    {:else if !n.two}
      <text class="b" x={x.p0} y={v.y}>{v.names}</text>
    {:else}
      <Pic name="broker" x={x.l0} y={n.c - 11} size={20} />
      <text class="b" x={x.l0 + 28} y={n.c + 4}>{tn('glag.brokers', n.brokers)}</text>
      <text class="b" x={x.p0} y={v.y}>{v.many}</text>
      <text class={v.cls} x={x.p0} y={v.y + 17}>{v.what}</text>
      {#if multi}<text class="m" x={x.p0} y={v.y + 33} font-size="12">{v.kinds}</text>{/if}
    {/if}
  </g>
{/each}

<style>
  .hit {
    fill: transparent;
  }
  .chosen {
    pointer-events: none;
    fill: color-mix(in srgb, var(--accent) 4%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .plate {
    fill: var(--surface);
  }
  .base {
    stroke: var(--border-strong);
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
