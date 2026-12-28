<script lang="ts">
  // The drawing of the replicas of a broker: the broker in the middle, a row per topic with the copies it follows on the left and what it
  // leads on the right, and what is left of each row without it.
  import type { Snippet } from 'svelte';
  import type { BrokerReplicas, ReplicaRow, ReplicaSummary, ReplicaTopic } from '../../../lib/api/home';
  import { textWidth } from '../../../lib/fitText';
  import { bytes, pct, rate, timeOfDay } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawFigure from '../../../components/group/draw/DrawFigure.svelte';
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { isNarrowed, luParam, type Address, type Axis } from './address';
  import { chosenOf } from './detail';
  import { allSince, lineOf, order, type TopicLine, partialOf, sumSaid } from './facts';
  import Flank from './Flank.svelte';
  import { columns, exchanges, flank, LINE, MORE_W, layRows, racksOf, ribbons, replicasOf, topicsOf, valueOf, wrapName, type Columns, type Row, type Tile } from './frame';
  import { signed } from './top';

  let { data, id, topics, sums, address, search, old, valuesAt, onpick, opens }: { data: BrokerReplicas; id: number; topics: ReplicaTopic[]; sums: ReplicaSummary; address: Address; search: Snippet; old?: boolean; valuesAt?: number; onpick: (lu: string) => void; opens: (lu: string) => boolean } = $props();

  const lost = $derived(data.state === 'lost');
  const axis = $derived(address.axis);
  const lines = $derived(order(topics.map(lineOf), address.axis));
  const peers = $derived(data.brokers ?? []);
  const racks = $derived([...new Set(peers.map((p) => p.rack))].sort());
  const rack = $derived(peers.find((p) => p.id === id)?.rack ?? '');
  const own = $derived(rackTint(rack, racks));
  const colour = $derived(rackPaint(rack, racks));
  const filtered = $derived(isNarrowed(address));
  const shared = $derived(exchanges(lines, lost));
  const sides = $derived(racksOf(peers, id));

  const family = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const say = (v: number, a: Axis) => (a === 'size' ? bytes(v) : a === 'growth' ? signed(v, bytes) : address.unit ? `≈ ${bytes(v)}/s` : `${rate(v)} msg/s`);
  const share = (v: number) => (v > 0 && v < 0.01 ? '< 1 %' : pct(Math.round(v * 100)));
  const total = $derived(axis === 'size' ? sums.bytes : axis === 'growth' ? sums.growth : sums.rate);
  const lineValue = (l: TopicLine) => (axis === 'size' ? l.size : axis === 'growth' ? l.growth : l.produced);

  // With a replica not measured the sums are floors, and no share of them is said.
  const partial = $derived(partialOf(topics.flatMap((x) => x.replicas), axis));
  const summed = (l: TopicLine, v: number | undefined) => sumSaid(v, partialOf(l.topic.replicas, axis), axis, (n) => say(n, axis));
  const chosen = $derived(chosenOf(data, address.lu, lines, filtered));
  const topicChosen = $derived(address.lu?.kind === 'topic' ? address.lu.name : (chosen?.split('/')[0] ?? null));
  // A partition that nobody leads today: hatched, and no ribbon goes to it.
  const orphan = (r: ReplicaRow) => r.leader === undefined && r.after === 'offline';
  const pick = (topic: string, r: ReplicaRow) => onpick(luParam({ kind: 'partition', topic, partition: r.id })!);

  const hot = (r: ReplicaRow, topic: string) => !filtered && (!!r.apart?.includes(axis) || (axis === 'size' && data.summary.heavy?.topic === topic && data.summary.heavy.partition === r.id));
  const said = (topic: string, r: ReplicaRow) => {
    const v = valueOf(r, axis);
    const role = r.role === 'leader' ? t('brep.draw.leader') : r.leader === undefined ? t('brep.draw.copy') : t('brep.table.copyFrom', { id: r.leader });
    const late = r.role === 'out_of_isr' ? `, ${t('brep.draw.late')}${r.out_since === undefined ? '' : ` ${t('brep.top.lateSince', { time: timeOfDay(r.out_since) })}`}` : r.role === 'adding' ? `, ${t('brep.draw.adding')}` : '';
    return `${topic} p${r.id}, ${role}${late}${orphan(r) ? `, ${t('brep.draw.noLead')}` : ''}, ${v === undefined ? t('brep.draw.unmeasured') : say(v, axis)}`;
  };
  const words = (tile: Tile) => {
    const v = valueOf(tile.r, axis);
    return `${axis === 'growth' && (v ?? 0) < 0 ? '▾' : ''}p${tile.r.id}${tile.w >= 78 && v !== undefined ? ` · ${say(v, axis)}` : ''}`;
  };
  const fill = (r: ReplicaRow, topic: string) => (orphan(r) ? 'url(#gd-shut)' : r.role === 'out_of_isr' ? 'url(#gd-stripe-bad)' : hot(r, topic) ? tint('warn', 'chip') : r.role === 'leader' ? tint(own, 'chip') : 'var(--surface)');
  const stroke = (r: ReplicaRow, topic: string, on: boolean) => (on || r.role === 'adding' ? 'var(--accent)' : r.role === 'out_of_isr' || orphan(r) ? 'var(--bad)' : hot(r, topic) ? 'var(--warn)' : colour);

  /** What is left of the topics of a row without this broker. */
  function verdict(row: Row): { state: 'ok' | 'bad' | 'unknown'; text: string; sub?: string; bubble: string } {
    const all = replicasOf(row);
    const offline = all.filter((r) => r.after === 'offline').length, closed = all.filter((r) => r.after === 'closed').length;
    if (offline) return { state: 'bad', text: String(offline), sub: t('brep.draw.offline'), bubble: t('brep.table.offline', { n: offline }) };
    if (closed) return { state: 'bad', text: String(closed), sub: t('brep.draw.closed'), bubble: t('brep.table.closed', { n: closed }) };
    const left = Math.min(...all.map((r) => r.left));
    const text = tn('brep.draw.left', left, { n: left });
    const unread = (row.line ? [row.line] : row.rest!).some((l) => l.topic.min_isr === undefined);
    return { state: unread ? 'unknown' : 'ok', text, bubble: text };
  }

  const columnName = $derived(t(lost ? `brep.draw.wasTopic.${axis}` : `brep.draw.topic.${axis}`));
</script>

<DrawDefs />
<DrawBox label={t('brep.view.draw')} minH={420}>
  {#snippet children(w, h)}
    {@const c = columns(w)}
    {@const foot = h - 4}
    {@const laid = layRows(lines, c, axis, foot, (name) => wrapName(name, c.nameW, (s) => textWidth(s, `600 13px ${family()}`)))}
    {@const rows = laid.rows}
    {@const most = Math.max(1e-9, ...rows.map((row) => Math.abs(row.line ? (lineValue(row.line) ?? 0) : 0)))}

    {@const flankOf = { w: c.z, foot, every: !filtered, big: c.big }}
    {@const west = flank(sides, shared.sends, { ...flankOf, x: 14, left: true })}
    {@const east = flank(sides, shared.gets, { ...flankOf, x: w - 14 - c.z, left: false })}
    {@const ways = [...ribbons(west.boxes, shared.sends, rows, { left: true, edge: c.x0, big: c.big }), ...ribbons(east.boxes, shared.gets, rows, { left: false, edge: c.x1, big: c.big })].sort((a, b) => Number(a.late) - Number(b.late))}
    <g class:old>
    {#each ways as way (`${way.points[0].x}/${way.id}/${way.row}`)}
      {@const on = chosen !== null && way.list.some((s) => `${s.topic}/${s.r.id}` === chosen)}
      {@const row = rows[way.row]}
      {@const strong = way.late || (!data.summary.late && topicChosen !== null && topicsOf(row).includes(topicChosen))}
      <DrawFlow points={way.points} tint={way.late ? 'bad' : rackTint(peers.find((p) => p.id === way.id)?.rack, racks)} {strong} {on} bubble={`${row.line ? row.line.topic.topic : tn('brep.draw.others', row.rest!.length, { n: row.rest!.length })} : ${t('brep.draw.broker', { id: way.id })}, ${way.list.length}`} />
      {#if way.late}
        {@const [a, b] = way.points}
        <path class="lag" d="M{a.x} {a.y}C{(a.x + b.x) / 2} {a.y} {(a.x + b.x) / 2} {b.y} {b.x} {b.y}" />
      {/if}
    {/each}
    <Flank side={west} x={14} w={c.z} left {peers} {racks} shared={shared.sends} {lost} font={family()} />
    <Flank side={east} x={w - 14 - c.z} w={c.z} left={false} {peers} {racks} shared={shared.gets} {lost} font={family()} />
    <text class="m" x="14" y="27">{t(lost ? 'brep.draw.copiedFrom' : 'brep.draw.copiesFrom')}</text>
    <text class="m" x={w - 14 - c.z} y="27">{t(lost ? 'brep.draw.takenBy' : 'brep.draw.copiedTo')}</text>
    </g>

    <text x={c.x0 + 2} y="27"><tspan class="b">{t('brep.draw.broker', { id })}</tspan>{#if rack}<tspan class="m">,&#160;</tspan><tspan class="b" style:fill={colour}>{t('brep.draw.rack', { name: rack })}</tspan>{/if}{#if valuesAt !== undefined}<tspan class="m">,&#160;{t('brep.draw.valuesAt', { time: timeOfDay(valuesAt) })}</tspan>{/if}</text>
    <foreignObject x={c.x1 - 190} y="3" width="190" height="34">{@render search()}</foreignObject>
    <g class:old>
    <rect x={c.x0} y="38" width={c.inner} height={foot - 38} rx="14" class="body" />
    <text class="m" x={c.x.copies} y="59">{t(lost ? 'brep.draw.copies' : c.narrow ? 'brep.draw.copies' : 'brep.draw.follows')}</text>
    <text class="m" x={c.x.name} y="59">{columnName}</text>
    <text class="m" x={c.x.state} y="59">{t(lost ? 'brep.draw.without' : 'brep.draw.ifStops')}</text>
    <text class="m" x={c.x.end} y="59" text-anchor="end">{t(lost ? 'brep.draw.led' : 'brep.draw.leads')}</text>

    {#each rows as row, i (row.line?.topic.topic ?? '')}
      {@const mid = row.y + row.h / 2}
      {@const sel = topicChosen !== null && topicsOf(row).includes(topicChosen)}
      {#if sel}
        <rect class="sel" x={c.x0 + 5} y={row.y + 1} width={c.inner - 10} height={row.h - 2} rx="7" />
      {:else if i && !(topicChosen !== null && topicsOf(rows[i - 1]).includes(topicChosen))}
        <path class="rule" d="M{c.x0 + c.pad} {row.y}H{c.x1 - c.pad}" />
      {/if}
      {#if row.line}
        {@const name = row.line.topic.topic}
        {@const late = row.line.topic.replicas.filter((r) => r.role === 'out_of_isr')}
        {@render tiles(row.copies, c.x.copies, mid, c, name, false, row.moreCopies ?? 0)}
        {#if row.leads[0]?.length}
          {@render tiles(row.leads, c.x.leads + 20, mid, c, name, true, row.moreLeads ?? 0)}
          {@const first = row.leads[0][row.leads[0].length - 1]}
          <DrawPicto name="crown" x={c.x.end - first.x - first.w - 18 - (row.moreLeads && row.leads.length === 1 ? MORE_W : 0)} y={mid - (row.leads.length * LINE - 4) / 2 + 3} size={14} />
        {/if}
        {@const two = row.names.length > 1}
        {@const by = mid + (two ? 19.5 : 12.5)}
        {@const lu = `topic:${name}`}
        {@const v = lineValue(row.line)}
        {@const glass = c.x.name + Math.max(...row.names.map((part) => textWidth(part, `600 13px ${family()}`))) + 12}
        <DrawPick label={name} pressed={address.lu?.kind === 'topic' && address.lu.name === name} zoom={opens(lu) ? { x: glass, y: mid - (two ? 8 : 7), name } : undefined} onpick={() => onpick(lu)} data-testid="broker-replicas-name">
          <rect x={c.x.name - 4} y={row.y + 2} width={c.x.state - c.x.name - 12} height={row.h - 4} rx="6" fill="transparent" />
          {#each row.names as part, j (j)}
            <text class="b" x={c.x.name} y={mid - (two ? 10.5 : 2.5) + j * 15} use:tip={part === name || opens(lu) ? undefined : name}>{part}</text>
          {/each}
        {#if late.length}
          {@const since = allSince(late)}
          {@const lead = `${late.length} ${t('brep.draw.late')}`}
          {@const when = since === undefined ? '' : `, ${t('brep.top.lateSince', { time: timeOfDay(since) })}`}
          {@const worth = summed(row.line, v) ?? ''}
          <text class="bad" x={c.x.name} y={by} font-size="12"><tspan class="b">{lead}</tspan>{when}</text>
          <!-- A lag from another day says its date: the weight gives way, the column on the right has it. -->
          {#if textWidth(lead, `600 12px ${family()}`) + textWidth(when, `400 12px ${family()}`) + textWidth(worth, `400 12px ${family()}`) + 8 <= c.x.state - 12 - c.x.name}
            <text class="m" x={c.x.state - 12} y={by} font-size="12" text-anchor="end">{worth}</text>
          {/if}
        {:else}
          {@const bw = c.narrow ? 74 : 92}
          {@const down = (v ?? 0) < 0}
          {@const long = v === undefined ? 0 : Math.max(1.5, (bw * Math.abs(v)) / most)}
          <rect x={c.x.name} y={by - 8} width={bw} height="8" rx="3" class="track" style:fill={v === undefined ? 'url(#gd-missing)' : undefined} />
          {#if v !== undefined && v !== 0}
            <rect x={c.x.name + 0.5} y={by - 7.5} width={long} height="7" rx={Math.min(2.5, long / 2)} fill={down ? 'url(#gd-plain)' : tint(axis === 'produced' ? 'produced' : 'plain', 'bed')} class="bar" class:down />
          {/if}
          <text class="m" x={c.x.name + bw + 9} y={by} font-size="12"
            >{axis === 'produced' && !row.line.topic.replicas.some((r) => r.role === 'leader') ? t('brep.draw.noLeader') : v === undefined || summed(row.line, v) === undefined ? t('brep.draw.unmeasured') : `${down ? '▾ ' : ''}${summed(row.line, v)}${axis === 'growth' || !total || partial ? '' : `, ${share(v / total)}`}`}</text>
        {/if}
        </DrawPick>
      {:else}
        {@const all = row.rest!.flatMap((l) => l.topic.replicas.map((r) => ({ topic: l.topic.topic, r })))}
        <text class="b" x={c.x.name} y={mid + 4.5}>{tn('brep.draw.others', row.rest!.length, { n: row.rest!.length })}</text>
        {@render dots(all.filter((s) => s.r.role !== 'leader'), c.x.copies, c.cw, mid, false)}
        {@render dots(all.filter((s) => s.r.role === 'leader'), c.x.leads + 20, c.lw - 20, mid, true)}
      {/if}
      {@const out = verdict(row)}
      <g use:tip={out.bubble}>
        <DrawMark x={c.x.state + 8} y={mid} state={out.state} label={out.bubble} />
        <text class={out.sub ? 'b bad' : 'm'} x={c.x.state + 20} y={mid + (out.sub ? -1.5 : 4.5)}>{out.text}</text>
        {#if out.sub}<text class="bad" x={c.x.state + 20} y={mid + 13} font-size="12">{out.sub}</text>{/if}
      </g>
    {/each}

    {#if rows.length}
      <path class="end" d="M{c.x0 + c.pad} {laid.bottom}H{c.x1 - c.pad}" />
      <DrawFigure
        x={(c.x0 + c.x1) / 2}
        y={foot - 28 - Math.max(0, Math.min(14, (foot - 58 - laid.bottom) / 2))}
        value={t('brep.draw.stays', { n: sums.stays, total: sums.replicas })}
        words={t(lost ? 'brep.draw.staysLostWhy' : 'brep.draw.staysWhy')}
        level={sums.closed + sums.offline ? 'bad' : undefined}
      />
    {:else if filtered}
      <text class="m" x={(c.x0 + c.x1) / 2} y={foot / 2} text-anchor="middle" data-testid="broker-replicas-filtered-out">{t('brep.filteredOut')}</text>
    {/if}
    </g>
  {/snippet}
</DrawBox>

{#snippet tiles(laidLines: Tile[][], x0: number, mid: number, c: Columns, topic: string, right: boolean, more: number)}
  {@const top = mid - (laidLines.length * LINE - 4) / 2}
  {@const room = right ? c.lw - 20 : c.cw}
  {#each laidLines as line, j (j)}
    {@const end = line.length ? line[line.length - 1].x + line[line.length - 1].w : 0}
    {@const cut = j === laidLines.length - 1 ? more : 0}
    {@const wide = end + (cut ? MORE_W : 0)}
    {#if cut}<text class="m" x={x0 + (right ? room - wide : 0) + end + 5} y={top + j * LINE + 14.8} font-size="12" use:tip={tn('brep.draw.notDrawn', cut, { n: cut })}>+{cut}</text>{/if}
    {#each line as tile (tile.r.id)}
      {@const x = x0 + (right ? room - wide : 0) + tile.x}
      {@const y = top + j * LINE}
      {@const on = chosen === `${topic}/${tile.r.id}`}
      <DrawPick label={said(topic, tile.r)} pressed={on} onpick={() => pick(topic, tile.r)}>
        <g use:tip={said(topic, tile.r)}>
          <rect {x} {y} width={tile.w} height="21" rx="5" fill="var(--surface)" />
          <rect {x} {y} width={tile.w} height="21" rx="5" fill={fill(tile.r, topic)} fill-opacity={lost && !orphan(tile.r) ? 0.45 : 1} stroke={stroke(tile.r, topic, on)} stroke-width={on || tile.r.role === 'out_of_isr' || tile.r.role === 'adding' || hot(tile.r, topic) ? 2 : 1.1} stroke-dasharray={tile.r.role === 'out_of_isr' || tile.r.role === 'adding' || lost ? '3.5 2.5' : undefined} />
          <text class={tile.r.role === 'out_of_isr' ? 'b bad' : tile.r.role === 'leader' || hot(tile.r, topic) ? 'b' : ''} x={x + tile.w / 2} y={y + 14.8} font-size="12" text-anchor="middle">{words(tile)}</text>
        </g>
      </DrawPick>
    {/each}
  {/each}
{/snippet}

{#snippet dots(list: { topic: string; r: ReplicaRow }[], x0: number, room: number, mid: number, right: boolean)}
  {@const per = Math.max(1, Math.floor(room / 12))}
  {@const rowsOf = Math.min(3, Math.ceil(list.length / per))}
  {@const shown = list.length > per * 3 ? per * 3 - 3 : list.length}
  {#if shown < list.length}<text class="m" x={right ? x0 + room - per * 12 : x0 + (per - 3) * 12} y={mid - rowsOf * 6 + 34} font-size="12" use:tip={tn('brep.draw.notDrawn', list.length - shown, { n: list.length - shown })}>+{list.length - shown}</text>{/if}
  {#each list.slice(0, shown) as s, j (`${s.topic}/${s.r.id}`)}
    <rect x={right ? x0 + room - ((j % per) + 1) * 12 + 2 : x0 + (j % per) * 12} y={mid - rowsOf * 6 + Math.floor(j / per) * 12 + 1} width="10" height="10" rx="2.5" fill={orphan(s.r) ? 'url(#gd-shut)' : s.r.role === 'out_of_isr' ? 'url(#gd-stripe-bad)' : s.r.role === 'leader' ? tint(own, 'chip') : 'var(--surface)'} stroke={s.r.role === 'adding' ? 'var(--accent)' : s.r.role === 'out_of_isr' || orphan(s.r) ? 'var(--bad)' : colour} stroke-dasharray={s.r.role === 'adding' ? '3 2' : undefined} use:tip={`${s.topic} p${s.r.id}`} />
  {/each}
  {#if right && list.length}<DrawPicto name="crown" x={x0 + room - Math.min(list.length, per) * 12 - 16} y={mid - 7} size={14} />{/if}
{/snippet}

<style>
  .old {
    opacity: 0.55;
  }
  .lag {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.4;
    stroke-dasharray: 4 4;
  }
  .body {
    fill: url(#gd-body);
    stroke: var(--border-strong);
    stroke-width: 1.5;
  }
  .sel {
    fill: var(--surface);
    fill-opacity: 0.8;
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  .rule {
    stroke: var(--border);
    stroke-width: 0.8;
  }
  .end {
    stroke: var(--border);
  }
  .track {
    fill: color-mix(in srgb, var(--muted) 10%, var(--surface));
  }
  .bar {
    stroke: var(--disk);
  }
  .down {
    stroke: var(--mute);
  }
  foreignObject :global(input) {
    box-sizing: border-box;
    width: 100%;
  }
</style>
