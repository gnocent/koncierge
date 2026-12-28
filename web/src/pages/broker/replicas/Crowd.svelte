<script lang="ts">
  // The drawing of the replicas of a broker that holds a crowd of topics: a row per family, a square per replica, its copies on the left
  // and what it leads on the right; a ribbon per rack and per row, and a red one from the broker that the late copies are taken from.
  import type { Snippet } from 'svelte';
  import type { BrokerReplicas, ReplicaRow, ReplicaSummary, ReplicaTopic } from '../../../lib/api/home';
  import { fitMiddle } from '../../../lib/fitText';
  import { bytes, num, rate, timeOfDay } from '../../../lib/format';
  import { rackPaint, rackTint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawFigure from '../../../components/group/draw/DrawFigure.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { isNarrowed, luParam, type Address, type Axis } from './address';
  import { depthOf, familiesOf, layCrowd, outcomeOf, squaresOf, type CrowdRow } from './crowd';
  import { lineOf, sumSaid } from './facts';
  import Flank from './Flank.svelte';
  import { columns, exchanges, flank, racksOf, type Shared } from './frame';
  import { signed } from './top';

  let { data, id, topics, sums, address, search, old, valuesAt, onpick, opens }: { data: BrokerReplicas; id: number; topics: ReplicaTopic[]; sums: ReplicaSummary; address: Address; search: Snippet; old?: boolean; valuesAt?: number; onpick: (lu: string) => void; opens: (lu: string) => boolean } = $props();

  const lost = $derived(data.state === 'lost');
  const axis = $derived(address.axis);
  const peers = $derived(data.brokers ?? []);
  const racks = $derived([...new Set(peers.map((p) => p.rack))].sort());
  const rack = $derived(peers.find((p) => p.id === id)?.rack ?? '');
  const colour = $derived(rackPaint(rack, racks));
  const filtered = $derived(isNarrowed(address));
  const shared = $derived(exchanges(topics.map(lineOf), lost));
  const sides = $derived(racksOf(peers, id));
  const families = $derived(familiesOf(topics, axis));
  const depth = $derived(depthOf(topics.flatMap((x) => x.replicas), axis));
  const familyOf = $derived(new Map(topics.map((x) => [x.topic, x.family])));
  const leads = $derived(families.reduce((a, f) => a + f.leads.length, 0));
  const copies = $derived(families.reduce((a, f) => a + f.copies.length, 0));
  const lu = $derived(address.lu);
  const topicName = $derived(lu?.kind === 'partition' ? lu.topic : lu?.kind === 'topic' ? lu.name : null);
  const chosen = $derived(lu?.kind === 'family' ? lu.name : topicName === null ? null : (familyOf.get(topicName) ?? null));

  const font = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const say = (v: number, a: Axis) => (a === 'size' ? bytes(v) : a === 'growth' ? signed(v, bytes) : address.unit ? `≈ ${bytes(v)}/s` : `${rate(v)} msg/s`);
  const nameOf = (row: CrowdRow) => (row.rest === undefined ? row.family.name : tn('brep.draw.otherFamilies', row.rest, { n: num(row.rest) }));
  const under = (row: CrowdRow) => {
    const f = row.family, v = f[axis];
    const part = !!f.partial[axis];
    const sum = sumSaid(v, part, axis, (n) => say(n, axis)) ?? (part ? t('brep.draw.unmeasured') : '');
    return `${num(f.leads.length + f.copies.length)}${sum ? `, ${sum}` : ''}`;
  };

  /** What is left of a row without this broker. */
  function verdict(row: CrowdRow): { state: 'ok' | 'bad' | 'unknown'; text: string; sub?: string; bubble: string } {
    const { offline, closed, left } = outcomeOf([...row.family.leads, ...row.family.copies]);
    if (offline) return { state: 'bad', text: num(offline), sub: t('brep.draw.offline'), bubble: t('brep.table.offline', { n: offline }) };
    if (closed) return { state: 'bad', text: num(closed), sub: t('brep.draw.closed'), bubble: t('brep.table.closed', { n: closed }) };
    const text = tn('brep.draw.left', left, { n: left });
    return { state: row.family.unread ? 'unknown' : 'ok', text, bubble: text };
  }

  function places(c: ReturnType<typeof columns>) {
    const pad = 12, stop = c.narrow ? 84 : 96, room = c.inner - pad * 2 - stop - 24;
    const nw = Math.round(room * (c.narrow ? 0.3 : 0.33)), cw = Math.round((room - nw) * 0.64), lw = room - nw - cw;
    const x = c.x0 + pad;
    return { pad, nw, cw, lw, copies: x, name: x + cw + 12, state: x + cw + 12 + nw, leads: c.x1 - pad - lw, end: c.x1 - pad };
  }

  type Side = ReturnType<typeof flank>;
  /** One ribbon per rack and per row; the ribbons of a rack are side by side on its edge, in the order of the rows. */
  function rackWays(side: Side, list: Map<number, Shared[]>, rows: CrowdRow[], o: { left: boolean; from: number; edge: number; skipLate: boolean }) {
    const rowOf = new Map(rows.flatMap((row, i) => (row.rest === undefined ? [[row.family.name, i] as const] : [])));
    const other = rows.findIndex((row) => row.rest !== undefined);
    const zones = sides.flatMap((r) => {
      const ids = new Set(r.brokers.map((b) => b.id));
      const boxes = side.boxes.filter((b) => ids.has(b.id));
      if (!boxes.length) return [];
      const per = rows.map(() => 0);
      for (const b of boxes)
        for (const s of list.get(b.id) ?? []) if (!(o.skipLate && s.r.role === 'out_of_isr')) per[rowOf.get(familyOf.get(s.topic) ?? '') ?? other] += 1;
      return [{ rack: r.name, per, mid: (Math.min(...boxes.map((b) => b.cy - b.h / 2)) + Math.max(...boxes.map((b) => b.cy + b.h / 2))) / 2 }];
    });
    const most = Math.max(1, ...zones.flatMap((z) => z.per));
    const wide = (n: number) => Math.max(1.5, (30 * n) / most);
    return zones.flatMap((z, j) => {
      let y = z.mid - z.per.reduce((a, n) => a + (n ? wide(n) + 2 : 0), 0) / 2;
      return z.per.flatMap((n, i) => {
        if (!n) return [];
        const row = rows[i], w = wide(n);
        const at = { x: o.from, y: y + w / 2, w }, mid = { x: o.edge, y: row.y + row.h / 2 + (j - (zones.length - 1) / 2) * Math.min(row.rest === undefined ? 7 : 34, row.h / 4), w };
        y += w + 2;
        return [{ key: `${o.left}/${z.rack}/${i}`, rack: z.rack, points: o.left ? [at, mid] : [mid, at], bubble: `${nameOf(row)} : ${t('brep.draw.rack', { name: z.rack })}, ${num(n)}` }];
      });
    });
  }

  /** The red ribbons: from the one broker the late copies are taken from to each row that lags. */
  function lateWays(side: Side, rows: CrowdRow[], edge: number) {
    const box = side.boxes.find((b) => b.id === data.summary.late_source);
    const total = rows.reduce((a, r) => a + r.family.late, 0);
    if (!box || !total) return [];
    const k = (box.h - 4) / total;
    let y = box.cy - (box.h - 4) / 2;
    return rows.flatMap((row, i) => {
      const n = row.family.late;
      if (!n) return [];
      const w = Math.max(1.4, Math.min(9, n * k));
      const from = { x: box.x + box.w, y: y + (n * k) / 2, w };
      y += n * k;
      return [{ i, points: [from, { x: edge, y: row.y + row.h / 2, w }], bubble: `${nameOf(row)} : ${num(n)} ${t('brep.draw.late')}` }];
    });
  }
</script>

<DrawDefs />
<DrawBox label={t('brep.view.draw')} minH={480}>
  {#snippet children(w, h)}
    {@const c = columns(w)}
    {@const x = places(c)}
    {@const foot = h - 4}
    {@const laid = layCrowd(families, x.cw, x.lw, foot - 58 - 70)}
    {@const rows = laid.rows}
    {@const flankOf = { w: c.z, foot, every: !filtered, big: c.big }}
    {@const west = flank(sides, shared.sends, { ...flankOf, x: 14, left: true })}
    {@const east = flank(sides, shared.gets, { ...flankOf, x: w - 14 - c.z, left: false })}
    {@const red = data.summary.late_source === undefined ? [] : lateWays(west, rows, c.x0)}
    <g class:old>
    {#each [...rackWays(west, shared.sends, rows, { left: true, from: 14 + c.z, edge: c.x0, skipLate: red.length > 0 }), ...rackWays(east, shared.gets, rows, { left: false, from: w - 14 - c.z, edge: c.x1, skipLate: false })] as way (way.key)}
      <DrawFlow points={way.points} tint={rackTint(way.rack, racks)} strong={false} on={false} bubble={way.bubble} />
    {/each}
    {#each red as way (way.i)}
      {@const [a, b] = way.points}
      <DrawFlow points={way.points} tint="bad" strong on={false} bubble={way.bubble} />
      <path class="lag" d="M{a.x} {a.y}C{(a.x + b.x) / 2} {a.y} {(a.x + b.x) / 2} {b.y} {b.x} {b.y}" />
    {/each}
    <Flank side={west} x={14} w={c.z} left {peers} {racks} shared={shared.sends} {lost} font={font()} />
    <Flank side={east} x={w - 14 - c.z} w={c.z} left={false} {peers} {racks} shared={shared.gets} {lost} font={font()} />
    </g>
    <text class="m" x="14" y="27">{t(lost ? 'brep.draw.copiedFrom' : 'brep.draw.copiesFrom')}</text>
    <text class="m" x={w - 14 - c.z} y="27">{t(lost ? 'brep.draw.takenBy' : 'brep.draw.copiedTo')}</text>

    <text x={c.x0 + 2} y="27"><tspan class="b">{t('brep.draw.broker', { id })}</tspan>{#if rack}<tspan class="m">,&#160;</tspan><tspan class="b" style:fill={colour}>{t('brep.draw.rack', { name: rack })}</tspan>{/if}<tspan class="m">, {laid.per > 1 ? tn('brep.crowd.squareOf', laid.per, { n: laid.per }) : t('brep.crowd.square')}{valuesAt === undefined ? '' : `, ${t('brep.draw.valuesAt', { time: timeOfDay(valuesAt) })}`}</tspan></text>
    <foreignObject x={c.x1 - 190} y="3" width="190" height="34">{@render search()}</foreignObject>
    <rect x={c.x0} y="38" width={c.inner} height={foot - 38} rx="14" class="body" />
    <text class="m" x={x.copies} y="59">{tn('brep.crowd.copies', copies, { n: num(copies) })}</text>
    <text class="m" x={x.name} y="59">{t('brep.draw.family')}</text>
    <text class="m" x={x.state} y="59">{t(lost ? 'brep.draw.without' : 'brep.draw.ifStops')}</text>
    <text class="m" x={x.end} y="59" text-anchor="end">{tn('brep.top.leaders', leads, { n: num(leads) })}</text>

    <g class:old>
    {#each rows as row, i (row.rest === undefined ? row.family.name : '')}
      {@const mid = row.y + row.h / 2}
      {@const sel = row.rest === undefined && chosen === row.family.name}
      {#if sel}
        <rect class="sel" x={c.x0 + 5} y={row.y + 1} width={c.inner - 10} height={row.h - 2} rx="7" />
      {:else if i}
        <path class="rule" d="M{c.x0 + x.pad} {row.y}H{c.x1 - x.pad}" />
      {/if}
      {@render squares(row.family.copies, x.copies, x.cw, mid, laid, false)}
      {@render squares(row.family.leads, x.leads, x.lw, mid, laid, true)}
      {#if row.rest === undefined}
        {@const picked = luParam({ kind: 'family', name: row.family.name })!}
        <DrawPick label="{row.family.name}, {under(row)}" pressed={sel} zoom={opens(picked) ? { x: x.name + x.nw - 14, y: mid - 8, name: row.family.name } : undefined} onpick={() => onpick(picked)}>
          <rect x={x.name - 4} y={row.y + 2} width={x.nw} height={row.h - 4} rx="6" fill="transparent" />
          {@render named(row, x, mid, opens(picked) ? 24 : 0)}
        </DrawPick>
      {:else}
        {@render named(row, x, mid)}
      {/if}
      {@const out = verdict(row)}
      <g use:tip={out.bubble}>
        <DrawMark x={x.state + 8} y={mid} state={out.state} label={out.bubble} />
        <text class={out.sub ? 'b bad' : 'm'} x={x.state + 20} y={mid + (out.sub ? -1.5 : 4.5)}>{out.text}</text>
        {#if out.sub}<text class="bad" x={x.state + 20} y={mid + 13} font-size="12">{out.sub}</text>{/if}
      </g>
    {/each}
    </g>

    {#if rows.length}
      <path class="end" d="M{c.x0 + x.pad} {laid.bottom}H{c.x1 - x.pad}" />
      <DrawFigure
        x={(c.x0 + c.x1) / 2}
        y={foot - 28}
        value={t('brep.draw.stays', { n: num(sums.stays), total: num(sums.replicas) })}
        words={t(lost ? 'brep.draw.staysLostWhy' : 'brep.draw.staysWhy')}
        level={sums.closed + sums.offline ? 'bad' : undefined}
      />
    {:else if filtered}
      <text class="m" x={(c.x0 + c.x1) / 2} y={foot / 2} text-anchor="middle" data-testid="broker-replicas-filtered-out">{t('brep.filteredOut')}</text>
    {/if}
  {/snippet}
</DrawBox>

{#snippet named(row: CrowdRow, x: ReturnType<typeof places>, mid: number, glass = 0)}
  {@const late = row.family.late}
  {@const full = nameOf(row)}
  {@const short = fitMiddle(full, x.nw - 8 - glass, `600 13px ${font()}`)}
  <text class="b" x={x.name} y={mid - 3.5} use:tip={short === full ? undefined : full}>{short}</text>
  {#if late}
    <text class="b bad" x={x.name} y={mid + 13} font-size="12">{x.nw < 170 ? `${num(late)} ${t('brep.draw.late')}` : t('brep.crowd.lateOf', { n: num(late), total: num(row.family.leads.length + row.family.copies.length) })}</text>
  {:else}
    <text class="m" x={x.name} y={mid + 13} font-size="12">{under(row)}</text>
  {/if}
{/snippet}

{#snippet squares(list: ReplicaRow[], x0: number, room: number, mid: number, laid: { q: number; per: number }, right: boolean)}
  {@const q = laid.q}
  {@const side = q - (q > 6 ? 1.6 : 1.1)}
  {@const each = squaresOf(list, axis, laid.per)}
  {@const per = Math.max(1, Math.floor(room / q))}
  {@const top = mid - (Math.ceil(each.length / per) * q) / 2}
  {#each each as s, j (j)}
    {@const shutOff = s.r.leader === undefined && s.r.after === 'offline'}
    {@const blank = !!s.unknown && !shutOff && !s.late}
    <!-- Nobody leads it: close hatching. Behind: red hatching. A broker gone: pale and dashed, what it held. -->
    <rect x={right ? x0 + room - ((j % per) + 1) * q : x0 + (j % per) * q} y={top + Math.floor(j / per) * q} width={side} height={side} rx={q > 6 ? 1.5 : 1} use:tip={blank ? t('brep.draw.unmeasured') : undefined} fill={shutOff ? 'url(#gd-shut)' : s.late ? 'url(#gd-stripe-bad)' : blank ? 'url(#gd-missing)' : colour} fill-opacity={shutOff || s.late || blank ? 1 : depth(s.r) * (s.r.role === 'leader' ? 0.95 : 0.6) * (lost ? 0.45 : 1)} stroke={shutOff || s.late ? 'var(--bad)' : blank ? 'var(--border-strong)' : lost ? colour : undefined} stroke-width={shutOff || s.late ? 1 : blank || lost ? 0.8 : undefined} stroke-dasharray={lost && !shutOff ? '2 1.5' : undefined} />
  {/each}
{/snippet}

<style>
  .old {
    opacity: 0.55;
  }
  .lag {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.2;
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
  foreignObject :global(input) {
    box-sizing: border-box;
    width: 100%;
  }
</style>
