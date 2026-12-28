<script lang="ts">
  // The machines, one panel each, with their members: who they are, their bar, what is produced for them, the machine at the right. Then the
  // partitions without a reader, the move that is held up, and over it all the line of the fair share.
  import { zoomable } from '../zoom.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { rated } from '../../../lib/groupBytes';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import { keepsUp } from '../../../lib/groupFacts';
  import { shareOfLag, type GroupModel, type Member } from '../../../lib/groupModel';
  import { count, DASH, list, part, per } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import Bar from './Bar.svelte';
  import type { Line, MembersFrame, Panel } from './frame';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { Base, Work } from './work';

  const zoomAt = zoomable();
  let {
    f,
    model,
    work,
    base,
    chosen,
    stuck,
    since,
    fresh,
    behindEpoch,
    narrow,
    kept,
    onpick,
  }: {
    f: MembersFrame;
    model: GroupModel;
    work: Work;
    base: Base;
    chosen: Chosen | null;
    stuck: Map<string, import('./frame').Stuck>;
    since: (m: Member) => number | null;
    /** The client ids seen for the first time. */
    fresh: Set<string>;
    behindEpoch: Set<string>;
    narrow: boolean;
    /** What the filter keeps, by key of address; null: all. */
    kept: Set<string> | null;
    onpick: (c: Chosen) => void;
  } = $props();

  // The epoch is the figure at the right of the drawing while the group converges; once it has, the rate comes back.
  const kip = $derived(work.epoch !== null && (work.moves.length > 0 || behindEpoch.size > 0));
  const fair = $derived(work.fair[base]);
  const worth = (m: Member) => (base === 'messages' ? m.produced : m.partitions);
  const most = $derived(Math.max(0, ...model.members.map((m) => m.produced ?? 0)));
  const x = $derived(f.x);
  const nameRoom = $derived(x.s0 - (x.m0 + 44) - 8);
  const valueRoom = $derived(x.h0 - 14 - x.v0);
  const machineRoom = $derived(x.h1 - x.h0 - 6);
  const cut = (text: string, room: number, size = 13, bold = false) => fitMiddle(text, room, `${bold ? 600 : 400} ${size}px sans-serif`);
  const partitions = (rows: { partition: number }[]) => list(rows.map((r) => `p${r.partition}`));

  /** The name, its badges after it, or after the line under it, or in the bubble alone. */
  function who(line: Line, panel: Panel) {
    const m = line.member;
    const sub = line.tired && work.restless ? tn('gmembersTab.left', work.restless.left) : panel.racks.length > 1 ? (m.rack === null ? t('gmembersTab.noRack') : t('gmembersTab.rack', { rack: m.rack })) : base === 'messages' || work.idle ? tn('gmembersTab.held', m.partitions) : t('gmembersTab.reads', { v: per(m.read) });
    const badges = [...(m.instance ? [t('gmembersTab.static')] : []), ...(fresh.has(m.client) ? [t('gmembersTab.newClient')] : [])];
    const wideOf = (b: string) => textWidth(b, '12px sans-serif') + 10;
    const all = badges.reduce((a, b) => a + wideOf(b) + 4, 0);
    const nameWide = textWidth(m.label, '600 15px sans-serif');
    const beside = !badges.length ? false : nameWide + all + 4 <= nameRoom;
    const under = !beside && badges.length > 0 && !f.tight && textWidth(sub, '13px sans-serif') + all + 4 <= nameRoom;
    const label = cut(m.label, beside ? nameRoom - all : nameRoom, 15, true);
    let at = x.m0 + 44 + textWidth(beside ? label : sub, beside ? '600 15px sans-serif' : '13px sans-serif') + 6;
    const placed = (beside || under ? badges : []).map((text) => {
      const b = { text, x: at, w: wideOf(text), y: beside ? line.c - (f.tight ? -5 : 3) : line.c + 15 };
      at += b.w + 4;
      return b;
    });
    const said = [m.leads ? t('gmembersTab.leader', { member: m.client || m.label }) : m.client || m.label, sub, ...badges].join('\n');
    return { label, sub: cut(sub, nameRoom), placed, said };
  }

  function value(line: Line): { a: string; b: string; cls: string; low: string; full: string } {
    const m = line.member;
    const share = fair && worth(m) !== null ? t('gmembersTab.share', { p: part(worth(m)! / fair, 1) }) : DASH;
    let out: { a: string; b: string; cls: string; low: string; said?: string };
    if (kip) {
      const late = behindEpoch.has(m.id);
      const gives = work.gives.get(m.id) ?? [];
      const waits = work.waits.get(m.id) ?? [];
      const b = gives.length ? t('gmembersTab.mustGive', { list: partitions(gives) }) : waits.length ? t('gmembersTab.waitsFor', { list: partitions(waits) }) : work.unknown.has(m.id) ? t('gmembersTab.unknownGive') : t('gmembersTab.upToDate');
      out = { a: m.epoch === null ? DASH : late ? `${m.epoch}` : `${m.epoch} ✓`, b, cls: late ? 'bad' : 'ok', low: 'm' };
    } else if (base === 'messages') {
      const slow = work.slow.includes(m) && m.read !== null;
      const less = slow && keepsUp(m.read, m.produced) === false;
      const b = slow ? t(less ? 'gmembersTab.onlyReads' : 'gmembersTab.readsIt', { v: per(m.read) }) : share;
      out = { a: m.produced === null ? DASH : t('gmembersTab.rate', { v: per(m.produced, most) }), b, cls: '', low: less ? 'b bad' : 'm',
        said: `${rated(m, 'produced')}\n${slow ? t(less ? 'gmembersTab.onlyReads' : 'gmembersTab.readsIt', { v: rated(m, 'read') }) : b}` };
    } else out = { a: tn('gmembersTab.held', m.partitions), b: share, cls: '', low: 'm' };
    return { ...out, full: out.said ?? `${out.a}\n${out.b}` };
  }

  /** The lines of a machine, those that hold in its panel. */
  function machine(panel: Panel) {
    const h = panel.machine;
    const tall = panel.y1 - panel.y0;
    const rack = panel.racks.length === 1 ? t('gmembersTab.rack', { rack: panel.racks[0] }) : panel.racks.length ? tn('gmembersTab.racks', panel.racks.length) : t('gmembersTab.noRack');
    const load = base === 'messages' ? t('gmembersTab.load', { p: h.produced === null || !model.total.produced ? DASH : part(h.produced, model.total.produced) }) : tn('gmembersTab.held', h.partitions);
    const share = model.total.late ? shareOfLag(h, model.total) : null;
    const lag = share !== null && share > 0.01 ? t('gmembersTab.late', { p: part(share, 1) }) : null;
    let facts = [rack, load];
    let extra = lag;
    const block = () => 20 + facts.length * 18 + (extra ? 20 : 0);
    if (block() > tall - 4) facts = extra ? [] : [load];
    if (block() > tall - 4) extra = null;
    const name = h.host || DASH;
    const said = [name, rack, load, ...(lag ? [lag] : [])].join('\n');
    return { name: cut(name, machineRoom - 30, 15, true), facts: facts.map((v) => cut(v, machineRoom)), extra, top: (panel.y0 + panel.y1) / 2 - block() / 2 + 14, said };
  }

  const heading = $derived(kip ? t('gmembersTab.head.epoch') : base === 'messages' ? t('gmembersTab.head.produced') : t('gmembersTab.head.holds'));
  const fairText = $derived(
    fair === null ? '' : base === 'messages' ? t('gmembersTab.fair.messages', { v: per(fair, most) }) : tn('gmembersTab.fair.partitions', fair, { v: Number.isInteger(fair) ? count(fair) : per(fair) }),
  );
  const held = $derived(narrow ? t('gmembersTab.head.heldShort') : t('gmembersTab.head.held'));
  // The words of the fair share take the place of the heading of the bars when they meet.
  const meets = $derived(f.fairX !== null && f.fairX - 8 - textWidth(fairText, '600 13px sans-serif') < x.s0 + textWidth(held, '13px sans-serif') + 12);
  const fairRight = $derived(f.fairX !== null && f.fairX - 8 - textWidth(fairText, '600 13px sans-serif') < x.m0 + 70);
  const bars = $derived(f.machines.flatMap((p) => p.lines));
  const off = (rows: { topic: string; partition: number }[]) => kept !== null && !rows.some((r) => kept.has(partitionKey(r.topic, r.partition)));
  const arrow = (a: MembersFrame['arrows'][number]) => {
    const down = a.y1 > a.y0;
    return `M${a.x0} ${a.y0 + (down ? 2 : -2)}C${a.x0} ${down ? a.y1 - 14 : a.y1 + 14} ${a.x1} ${down ? a.y0 + 14 : a.y0 - 14} ${a.x1} ${a.y1 + (down ? -5 : 5)}`;
  };
</script>

<text class="m" x={x.b0} y="24">{t('gmembersTab.head.broker')}</text>
<text class="m" x={x.b1} y="24" text-anchor="end">{t('gmembersTab.head.partitions')}</text>
<text class="m" x={x.m0} y="24" use:tip={kip ? '' : t('gmembersTab.head.memberHelp')}>{t('gmembersTab.head.member')}</text>
{#if !meets}<text class="m" x={x.s0} y="24">{held}</text>{/if}
<text class="m" x={x.v0} y="24" class:help={kip} use:tip={kip ? t('gmembersTab.top.epochHelp') : ''}>{heading}</text>

{#each f.machines as panel (panel.machine.host)}
  {@const info = machine(panel)}
  <rect class="panel" class:late={panel.late} x={x.m0} y={panel.y0} width={x.h1 - x.m0} height={panel.y1 - panel.y0} rx="10" />
  <line class="rule" class:late={panel.late} x1={x.h0 - 10} x2={x.h0 - 10} y1={panel.y0 + 8} y2={panel.y1 - 8} />
  {@const host = panel.machine.host}
  <DrawPick label={host || DASH} pressed={chosen?.kind === 'host' && chosen.key === host} zoom={zoomAt({ kind: 'host', key: host }, x.h1 - 2, panel.y0 + 6)} onpick={() => onpick({ kind: 'host', key: host })}>
  <g use:tip={info.said} class:off={off(panel.lines.flatMap((l) => l.parts.map((p) => p.row)))}>
    <rect class="hit" class:on={chosen?.kind === 'host' && chosen.key === host} x={x.h0 - 6} y={panel.y0 + 2} width={x.h1 - x.h0 + 4} height={panel.y1 - panel.y0 - 4} rx="6" />
    <Pic name="host" x={x.h0} y={info.top - 14} size={22} />
    <text class="b" x={x.h0 + 30} y={info.top + 2} font-size="15">{info.name}</text>
    {#each info.facts as fact, i (i)}<text class="m" x={x.h0} y={info.top + 24 + i * 18}>{fact}</text>{/each}
    {#if info.extra}<text class="b bad" x={x.h0} y={info.top + 26 + info.facts.length * 18} font-size="15">{info.extra}</text>{/if}
  </g>
  </DrawPick>
  {#each panel.lines as line, i (line.member.id)}
    {@const m = line.member}
    {@const w = who(line, panel)}
    {@const v = value(line)}
    {@const mid = line.c}
    {@const faded = off(line.parts.map((p) => p.row))}
    {#if i && !line.gives && !line.tired && !panel.lines[i - 1].gives}
      <line class="rule" class:late={panel.late} x1={x.m0 + 12} x2={x.h0 - 20} y1={line.y0} y2={line.y0} />
    {/if}
    {#if line.gives || line.tired}
      <rect class="flag" class:tired={line.tired} x={x.m0 + 6} y={line.y0 + (f.tight ? 2 : 5)} width={x.h0 - 21 - x.m0} height={line.y1 - line.y0 - (f.tight ? 4 : 10)} rx="8" />
    {/if}
    <DrawPick label={m.label} pressed={chosen?.kind === 'member' && chosen.key === m.id} zoom={zoomAt({ kind: 'member', key: m.id }, x.m0 + 10, line.y0 + 8)} onpick={() => onpick({ kind: 'member', key: m.id })}>
      <g use:tip={w.said} class:off={faded}>
        <rect class="hit" class:on={chosen?.kind === 'member' && chosen.key === m.id} x={x.m0 + 6} y={line.y0 + 3} width={x.s0 - x.m0 - 10} height={line.y1 - line.y0 - 6} rx="6" />
        <Pic name="people" x={x.m0 + 12} y={mid - 12} size={24} />
        {#if m.leads}<Pic name="crown" x={x.m0 + 9} y={mid - (f.tight ? 17 : 23)} size={13} />{/if}
        <text class="b" x={x.m0 + 44} y={f.tight ? mid + 5 : mid - 3} font-size="15">{w.label}</text>
        {#if !f.tight}<text class={line.tired ? 'b tired' : 'm'} x={x.m0 + 44} y={mid + 15}>{w.sub}</text>{/if}
        {#each w.placed as b (b.text)}
          <rect class="badge" x={b.x} y={b.y - 12} width={b.w} height="16" rx="4" />
          <text class="m" x={b.x + 5} y={b.y} font-size="12">{b.text}</text>
        {/each}
      </g>
    </DrawPick>
    <Bar {f} {line} layer="under" {stuck} now={model.now} since={since(m)} {fair} value={worth(m)} {kept} {onpick} />
    <g use:tip={v.full} class:off={faded}>
      <text class="b {v.cls}" x={x.v0} y={f.tight ? mid + 5 : mid - 3} font-size="15">{cut(v.a, valueRoom, 15, true)}</text>
      {#if !f.tight}<text class={v.low} x={x.v0} y={mid + 15}>{cut(v.b, valueRoom, 13, v.low !== 'm')}</text>{/if}
    </g>
  {/each}
{/each}

{#if f.orphans}
  {@const o = f.orphans}
  {@const said = `${tn('gmembersTab.orphans', o.rows.length)} : ${list(o.rows.map((r) => `p${r.partition}`))}`}
  <g use:tip={said} class:off={off(o.rows)}>
    <rect class="orphans" x={x.m0} y={o.y0} width={x.h1 - x.m0} height={o.y1 - o.y0} rx="10" />
    <rect x={x.s0} y={o.y0 + 6} width={x.s1 - x.s0} height={o.y1 - o.y0 - 12} rx="5" fill="url(#gd-stuck)" opacity="0.55" />
    <text class="b bad" x={x.m0 + 12} y={(o.y0 + o.y1) / 2 + 5}>{cut(tn('gmembersTab.orphans', o.rows.length), x.s0 - x.m0 - 18, 13, true)}</text>
    <text class="b" x={x.v0} y={(o.y0 + o.y1) / 2 + 5}>{cut(list(o.rows.map((r) => `p${r.partition}`)), x.h1 - x.v0 - 8, 13, true)}</text>
  </g>
{/if}

<g class="over">
  <defs>
    <marker id="mem-arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="5" markerHeight="5" orient="auto"><path class="head" d="M0 0L10 5L0 10z" /></marker>
  </defs>
  {#if f.fairX !== null}
    <line class="halo" x1={f.fairX} x2={f.fairX} y1="14" y2={f.foot + 4} />
    <line class="fair" x1={f.fairX} x2={f.fairX} y1="14" y2={f.foot + 4} data-testid="group-members-fair" />
    <text class="b" x={fairRight ? f.fairX + 8 : f.fairX - 8} y="24" text-anchor={fairRight ? 'start' : 'end'}>{fairText}</text>
  {/if}
  {#each f.arrows as a (`${a.move.row.key}`)}
    <path class="move" d={arrow(a)} marker-end="url(#mem-arrow)" />
  {/each}
</g>
{#each bars as line (line.member.id)}
  <Bar {f} {line} layer="over" {stuck} now={model.now} since={since(line.member)} {fair} value={worth(line.member)} {kept} {onpick} />
{/each}

<style>
  .help {
    text-decoration: underline dotted;
  }
  .panel {
    fill: url(#mem-back);
    stroke: var(--border-strong);
  }
  .panel.late {
    fill: url(#mem-back-late);
    stroke: var(--bad);
    stroke-width: 2;
  }
  .rule {
    stroke: var(--border-strong);
  }
  .rule.late {
    stroke: color-mix(in srgb, var(--bad) 30%, var(--surface));
  }
  .flag {
    fill: url(#mem-back-late);
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .flag.tired {
    fill: url(#mem-back-tired);
    stroke: var(--warn);
  }
  .hit {
    fill: transparent;
  }
  .off {
    opacity: 0.25;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  text.tired {
    fill: var(--warn-ink);
  }
  text.ok {
    fill: var(--ok-ink);
  }
  .badge {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .orphans {
    fill: color-mix(in srgb, var(--bad) 6%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .over {
    pointer-events: none;
  }
  .halo {
    stroke: var(--surface);
    stroke-width: 4;
    opacity: 0.7;
  }
  .fair {
    stroke: var(--text);
    stroke-width: 1.75;
  }
  .move {
    fill: none;
    stroke: var(--bad);
    stroke-width: 3;
  }
  .head {
    fill: var(--bad);
  }
</style>
