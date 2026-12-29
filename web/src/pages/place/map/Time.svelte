<script lang="ts">
  // The measures of the map over the window of the foot: one line per broker, in its rack, on one scale.
  import { untrack } from 'svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import TimeMarks from '../../../components/group/draw/TimeMarks.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import type { DiskItem } from '../../../lib/api/health';
  import { fitMiddle } from '../../../lib/fitText';
  import { bytes, pct } from '../../../lib/format';
  import { rackTint, TINTS, timeAxis } from '../../../lib/groupDraw';
  import { count, date, hour } from '../../../lib/groupSay';
  import { t, tnk } from '../../../lib/i18n';
  import { reading, span } from '../../../lib/readout';
  import { prefs } from '../../../lib/prefs.svelte';
  import { nextSaid } from '../../../lib/again.svelte';
  import { tip } from '../../../lib/tip';
  import type { BoardAxis, Read } from '../board/address';
  import type { Facts } from '../board/facts';
  import type { BoardGrids } from '../board/read.svelte';
  import { cpuNow, diskGrowth, latest } from '../board/tiles';
  import { floorSign } from './top';
  import WorkBandsNote from '../../../components/operations/WorkBandsNote.svelte';
  import { WorkBandsRead } from '../../../lib/workBandsRead.svelte';
  import { moments, series, timeLayout, type TimeKind, type TimeRow } from './time';
  import type { Writes } from '../../../lib/api/writes';
  import { brokerLine, duration, habitSaid, type WriteWords } from '../../../lib/writes/said';
  import { writeColumn } from './writeTime';

  interface Props { cluster: string; at: number | undefined; facts: Facts; grids: BoardGrids; unit: 'bytes' | 'msgs'; axis: BoardAxis; disks: DiskItem[] | null; q: string; width: number; height: number; writes?: Writes | null; chosen: Read | null; /** The chosen broker that a second click opens. */ open?: Read | null; onchoose: (read: Read) => void }
  let { cluster, at, facts, grids, unit, axis, disks, q, width, height, writes = null, chosen, open = null, onchoose }: Props = $props();

  const d = $derived(timeLayout({ facts, grids, axis, unit, width, height, q, writes }));
  const names = $derived(facts.racks.map((r) => r.name));
  const window_ = $derived.by(() => {
    const g = grids.rates ?? grids.replicas ?? grids.diskRatio;
    return g ? { from: g.from, now: g.from + g.cols * g.step } : null;
  });
  // The work of the window (operations, restarts seen, jobs of Koncierge), as moments on the hours.
  const work = new WorkBandsRead();
  const width_ = $derived(window_ ? window_.now - window_.from : 0);
  $effect(() => {
    const [c, d, s] = [cluster, at, width_];
    if (!s) return;
    untrack(() => work.start(c, d, s * 1000));
    return () => work.stop();
  });
  const offset = (s: number) => (prefs.zone === 'utc' ? 0 : -new Date(s * 1000).getTimezoneOffset());
  const clock = (x0: number, x1: number) => window_ && timeAxis({ ...window_, x0, x1, offsetMin: offset, past: at !== undefined && Date.now() / 1000, short: window_.now - window_.from < 20 * 3600 });

  const words: WriteWords = { t: (k, v) => t(k as never, v), tn: (k, n, v) => tnk(k as never, n, v) };
  const writeOf = $derived(new Map((writes?.brokers ?? []).map((b) => [b.id, b])));
  /** The axis Write ends a line with the duration and a phrase; a broker empty or mute says so. */
  const writeEnds = (id: number): { value: string; more: string; warn: boolean } => {
    const w = writeOf.get(id);
    if (!w || !writes) return { value: '–', more: '', warn: false };
    if (w.state === 'empty') return { value: '', more: t('wr.time.empty'), warn: false };
    if (w.state === 'silent') return { value: '', more: t('wr.time.mute'), warn: false };
    const line = brokerLine(w, writes, words);
    const more = w.state === 'high' ? habitSaid(w.mean_ms, w.usual_ms, w.state, writes.limit_ms, words) : line.text;
    return { value: duration(w.mean_ms) ?? '–', more: w.state === 'unknown' ? t('wr.time.unmeasured') : more, warn: line.warn };
  };
  const emptyWrite = (row: TimeRow) => axis === 'write' && writeOf.get(row.b.id)?.state === 'empty';
  const part = (v: number | null) => (v === null ? '–' : pct(v * 100));
  const last = (row: TimeRow) => (row.b.lost ? null : cpuNow(row.b, grids));
  /** What ends a line: the value of now, and beside it what goes with it. */
  const ends = ({ b }: TimeRow, row: TimeRow): [string, string] => {
    if (b.lost) return [t('pb.tile.lost'), b.lot?.lost_since === undefined ? '' : t('pb.time.since', { h: window_ && b.lot.lost_since / 1000 < window_.from ? date(b.lot.lost_since / 1000) : hour(b.lot.lost_since / 1000) })];
    if (axis === 'write') {
      const e = writeEnds(b.id);
      return [e.value, e.more];
    }
    if (axis === 'disk') {
      const taken = disks?.find((x) => x.scope === 'broker' && x.name === String(b.id))?.taken_day;
      const grows = diskGrowth(taken, b.map.disk_total);
      return [part(b.cells.disk?.value ?? null), grows === null ? '' : t('pb.time.perDay', { v: `${grows >= 0 ? '+' : '−'} ${bytes(Math.abs(grows))}` })];
    }
    if (axis === 'leaders') return [tnk('pb.leaders', b.map.leaders, { n: count(b.map.leaders) }), tnk('pb.time.replicas', b.map.replicas, { n: count(b.map.replicas) })];
    if (axis === 'load') {
      const memory = grids.memory?.rows.find((r) => r.key === `${b.machine}|memory_used_ratio|`)?.now ?? null;
      return [part(last(row)), memory === null ? '' : t('pb.time.memory', { p: part(memory) })];
    }
    const [made, read] =
      unit === 'msgs' ? [latest(grids.rates, `${b.id}|messages_in`), latest(grids.rates, `${b.id}|messages_out`)]
      : [b.cells.bytes_in?.value ?? null, b.cells.bytes_out?.value ?? null];
    const say = (v: number) => (axis === 'flow' && unit === 'bytes' ? bytes(v) : count(v));
    // A rate of bytes that is a floor says so, as the tile does.
    const bytesOf = axis === 'flow' && unit === 'bytes';
    return [made === null ? '–' : (bytesOf ? floorSign(b, 'bytes_in') : '') + say(made), read === null ? '' : t('pb.time.read', { v: (bytesOf ? floorSign(b, 'bytes_out') : '') + say(read) })];
  };

  // Under the pointer: the column of the window on the line of one broker.
  const colours: Record<TimeKind, string> = { up: TINTS.produced, down: TINTS.read, disk: 'var(--accent)', leaders: 'var(--accent)', replicas: 'var(--border-strong)', cpu: 'var(--muted)', mem: 'var(--border-strong)' };
  const named = (kind: TimeKind) =>
    kind === 'up' ? t('pb.tile.written')
    : kind === 'down' ? t('pb.tile.readReq')
    : t(({ disk: 'pb.legend.held', leaders: 'pb.legend.lead', replicas: 'pb.legend.followAll', cpu: 'pb.legend.cpu', mem: 'pb.legend.memory' } as const)[kind]);
  const written = (v: number) =>
    axis === 'disk' || axis === 'load' ? pct(v * 100)
    : axis === 'leaders' ? count(v)
    : unit === 'msgs' ? t('pb.msgRate', { v: count(v) })
    : t('pb.rate', { v: bytes(v) });
  const grid = $derived(grids.rates ?? grids.replicas ?? grids.diskRatio);
  const lineRead = (row: TimeRow) => {
    const { b } = row;
    // What a disk gains a day has no room beside its line when the racks stand side by side.
    const gain = axis === 'disk' ? ends(row, row)[1] : '';
    if (axis === 'write' && row.write && d.plan) {
      const { lines } = row.write, plan = d.plan;
      return {
        n: Math.max(1, lines.cols.length),
        read: (i: number) => {
          const c = writeColumn(lines, i);
          return {
            when: span((plan.from + i * plan.step) * 1000, plan.step * 1000),
            lines: [
              { key: 'total', colour: 'var(--series-1)', name: t('wr.time.write'), value: c?.total != null ? duration(c.total) : null },
              { key: 'step', colour: 'var(--warn)', name: t('wr.time.longest'), value: c?.step && c.stepMs != null ? t('wr.time.longestIs', { step: t(`wr.step.${c.step}`), ms: duration(c.stepMs) ?? '' }) : null },
              { key: 'bytes', colour: 'var(--disk)', name: t('wr.time.written'), value: c?.bytes != null ? t('pb.rate', { v: bytes(c.bytes) }) : null },
            ],
            more: `${t('pb.tile.name', { id: b.id })} · ${b.machine}`,
          };
        },
      };
    }
    const of = series(b, grids, axis, unit);
    return {
      n: Math.max(1, ...of.map(([, cells]) => cells.length)),
      read: (i: number) => {
        if (!grid) return null;
        const lines = of.map(([kind, cells]) => {
          const v = cells[i];
          const floored = axis === 'flow' && unit === 'bytes' && (kind === 'up' || kind === 'down') && !!grids.rates?.rows.find((r) => r.key === `${b.id}|${kind === 'up' ? 'bytes_in' : 'bytes_out'}`)?.partial?.includes(i);
          const about = floored ? '≥ ' : (kind === 'up' && b.cells.bytes_in?.estimated) || (kind === 'down' && b.cells.bytes_out?.estimated) ? '≈ ' : '';
          return { key: kind, colour: colours[kind], name: named(kind), value: v === null || v === undefined ? null : about + written(v) };
        });
        return { when: span((grid.from + i * grid.step) * 1000, grid.step * 1000), lines, more: `${t('pb.tile.name', { id: b.id })} · ${b.machine}${axis === 'flow' && unit === 'bytes' && (b.cells.bytes_in?.estimated || b.cells.bytes_out?.estimated) ? ` · ${t('pb.table.estimated')}` : ''}${gain ? ` · ${gain}` : ''}${axis === 'disk' ? ` · ${t('pb.time.peak')}` : ''}` };
      },
    };
  };

  const legend = $derived.by(() => {
    const items: { kind: string; text: string }[] =
      axis === 'write' ? [{ kind: 'wstep', text: t('wr.time.duration') }, { kind: 'wwarn', text: t('wr.time.fault') }, { kind: 'wbytes', text: t('wr.time.bytes') }]
      : axis === 'disk' ? [{ kind: 'disk', text: t('pb.legend.held') }, { kind: 'full', text: t('pb.time.full') }]
      : axis === 'leaders' ? [{ kind: 'leaders', text: t('pb.legend.lead') }, { kind: 'replicas', text: t('pb.legend.followAll') }]
      : axis === 'load' ? [{ kind: 'cpu', text: t('pb.legend.cpu') }, { kind: 'mem', text: t('pb.legend.memory') }]
      : [
          { kind: 'up', text: t('pb.time.up') },
          { kind: 'down', text: t('pb.time.down') },
          { kind: 'hot', text: t('pb.legend.hot') },
          { kind: '', text: t(d.wavy ? 'pb.time.scale' : 'pb.time.dark') },
        ];
    let x = 14;
    return items.map((it) => {
      const at = x;
      x += 22 + it.text.length * 7 + 26;
      return { ...it, x: at };
    }).filter((it) => it.x + 22 + it.text.length * 7 <= width);
  });

  const picked = (id: number) => chosen?.kind === 'broker' && chosen.name === String(id);
  const press = (id: number) => (e: KeyboardEvent) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onchoose({ kind: 'broker', name: String(id) }));
</script>

<DrawDefs />
<svg {width} height={d.height} viewBox="0 0 {width} {d.height}" data-testid="board-time">
  {#if axis === 'write'}<defs><linearGradient id="wt-step" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.44" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.72" /></linearGradient><linearGradient id="wt-warn" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--warn)" stop-opacity="0.34" /><stop offset="1" stop-color="var(--warn)" stop-opacity="0.72" /></linearGradient><linearGradient id="wt-bytes" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--disk)" stop-opacity="0.46" /><stop offset="1" stop-color="var(--disk)" stop-opacity="0.14" /></linearGradient></defs>{/if}
  {#if facts.brokers.length > 14}
    <text x="14" y="27"><tspan class="b">{tnk('pb.brokers', d.shown, { n: count(d.shown) })}</tspan>, {t('pb.time.line')}</text>
  {/if}
  {#if !d.shown}<text class="m" x={width / 2} y={height / 2} text-anchor="middle">{t('pb.crowd.none')}</text>{/if}
  {#each d.columns as c, i (i)}
    {#each c.racks as r (r.name)}
      {@const tint = rackTint(r.name, names)}
      <Zone x={c.x} y={r.y} w={c.w} h={r.h} {tint} icon={d.headed ? 'rack' : undefined} title={d.headed ? fitMiddle(t('pb.rack', { name: r.name }), c.w - 50, '600 13px sans-serif') : undefined} edge={d.headed ? 'top' : 'left'} />
      {#if !d.headed}
        <DrawPicto name="rack" x={c.x + 14} y={r.y + 10} size={16} />
        <text class="b" x={c.x + 36} y={r.y + 23}>{fitMiddle(r.name, c.x0 - c.x - 110, '600 13px sans-serif')}<title>{r.name}</title></text>
      {/if}
      {#each r.rows as row (row.b.id)}
        {@const [value, more] = ends(row, row)}
        {@const y = row.cy - row.h / 2}
        {@const warn = axis === 'write' && writeEnds(row.b.id).warn}
        {@const left = d.headed ? c.x + 5 : c.x0 - 78}
        <g style:--rack={TINTS[tint]} data-testid={`board-time-row-${row.b.id}`} use:reading={{ ...lineRead(row), x0: c.x0, x1: c.x1 }}>
          {#if row.tone || row.b.lost || picked(row.b.id)}
            <rect class="frame {row.tone}" class:lost={row.b.lost} class:on={picked(row.b.id)} x={left} y={y + 0.5} width={c.x + c.w - 5 - left} height={row.h - 1} rx="5" />
          {/if}
          <text class:b={row.tone || picked(row.b.id)} class:small={!d.wavy} x={c.x0 - 12} y={row.cy + 4.5} text-anchor="end">{d.headed ? row.b.id : t('pb.tile.name', { id: row.b.id })}</text>
          {#if row.full !== undefined}<line class="ceil" x1={c.x0} x2={c.x1} y1={row.full} y2={row.full} />{/if}
          {#if row.write}
            <line class="base" x1={c.x0} x2={c.x1} y1={row.write.base} y2={row.write.base} />
            {#each row.write.bytes as s, k (k)}<path class="bytes" d={s.area} fill="url(#wt-bytes)" /><path class="line bytes" d={s.line} />{/each}
            <g data-testid={`board-time-stack-${row.b.id}`} data-amber={row.write.stack.some((s) => s.amber) ? '1' : '0'}>
              {#each row.write.stack as s, k (k)}<path d={s.area} fill={s.amber ? 'url(#wt-warn)' : 'url(#wt-step)'} stroke="none" /><path class="line {s.amber ? 'amber' : 'step'}" d={s.line} />{/each}
            </g>
          {/if}
          {#each row.stripes as s, k (k)}<rect class="stripe {s.kind}" x={s.x} y={s.y} width={s.w} height={s.h} opacity={s.opacity} />{/each}
          {#each row.shapes as s, k (k)}<path class="area {s.kind}" d={s.area} /><path class="line {s.kind}" data-curve={s.kind} d={s.line} />{/each}
          {#if row.blind !== undefined}<rect x={c.x0} y={y + 2} width={row.blind - c.x0} height={Math.max(2, row.h - 4)} fill="url(#gd-missing)" opacity="0.6"><title>{t('pb.time.unmeasured')}</title></rect>{/if}
          {#if row.gone !== undefined && row.gone < c.x1}<rect x={row.gone} y={y + 2} width={c.x1 - row.gone} height={Math.max(2, row.h - 4)} fill="url(#gd-missing)" />
          {:else if row.unmeasured && !emptyWrite(row)}
            <rect x={c.x0} y={y + 2} width={c.x1 - c.x0} height={Math.max(2, row.h - 4)} fill="url(#gd-missing)" opacity="0.6"><title>{t('pb.time.unmeasured')}</title></rect>
          {/if}
          <text class="end {row.b.lost ? 'bad' : warn ? 'warn' : row.tone || (d.headed ? 'm' : 'b')}" class:small={!d.wavy} x={c.x1 + 10} y={row.cy + 4.5}>{value}</text>
          {#if !d.headed && more && axis === 'write'}<text class={warn ? 'warn' : 'm'} class:small={!d.wavy} x={c.x1 + 70} y={row.cy + 4.5}>{fitMiddle(more, c.x + c.w - 12 - (c.x1 + 70), `${d.wavy ? 13 : 12}px sans-serif`)}</text>
          {:else if !d.headed && more}<text class="m" x={c.x + c.w - 12} y={row.cy + 4.5} text-anchor="end">{more}</text>{/if}
          <rect class="pick" x={c.x + 3} y={y} width={c.w - 6} height={row.h} role="button" tabindex="0" aria-label={t('pb.time.pick', { id: row.b.id })} onclick={() => onchoose({ kind: 'broker', name: String(row.b.id) })} onkeydown={press(row.b.id)} />
          {#if open?.kind === 'broker' && open.name === String(row.b.id)}<g use:tip={nextSaid({ name: t('pb.tile.name', { id: row.b.id }), open: true })}><Loupe x={c.x + c.w - 3} y={y + 2} onclick={() => onchoose({ kind: 'broker', name: String(row.b.id) })} /></g>{/if}
        </g>
      {/each}
    {/each}
    {@const sinceX = d.since?.(c)}
    {#if sinceX != null}
      <line class="since" data-testid="board-time-since" x1={sinceX} x2={sinceX} y1={(c.racks[0]?.y ?? 0) + 2} y2={d.low + 4} />
      <text class="warn" data-testid="board-time-since-hour" x={sinceX} y={d.low + 23} text-anchor={sinceX > c.x1 - 40 ? 'end' : 'middle'}>{hour((d.sinceMs ?? 0) / 1000)}</text>
    {/if}
    {@const axisAll = clock(c.x0, c.x1)}
    <!-- The date of the slowness goes first: an hour too close to it is left out, « now » as well. -->
    {@const axisOf = axisAll && sinceX != null ? { ...axisAll, hours: axisAll.hours.filter((h) => Math.abs(h.x - sinceX) >= 46), ...(c.x1 - sinceX < 110 ? { past: '' } : {}) } : axisAll}
    {#if axisOf}<TimeMarks axis={axisOf} y={d.low + 20} />{/if}
    {#each window_ ? moments(work.bands, window_.from, window_.now, c.x0, c.x1) : [] as m, k (k)}
      <rect class="veil" x={m.x} y={c.racks[0]?.y ?? 0} width={m.w} height={d.low - (c.racks[0]?.y ?? 0)} />
      <a href={m.href} data-testid="board-time-moment" aria-label={m.title}><rect class="moment" x={m.x} y={d.low} width={m.w} height="7" rx="2" /><title>{m.title}</title></a>
    {/each}
  {/each}
  {#each legend as it (it.kind)}
    <g transform="translate({it.x} {d.height - 13})">
      {#if it.kind === 'wstep' || it.kind === 'wwarn' || it.kind === 'wbytes'}<rect class="sw {it.kind}" y="-10" width="18" height="11" rx="3" fill="url(#{it.kind === 'wstep' ? 'wt-step' : it.kind === 'wwarn' ? 'wt-warn' : 'wt-bytes'})" />
      {:else if it.kind === 'up' || it.kind === 'down'}<rect class="sw {it.kind}" y="-10" width="18" height="11" rx="3" fill="url(#gd-{it.kind === 'up' ? 'produced' : 'read'})" />
      {:else if it.kind === 'hot'}<rect class="frame warn" x="1" y="-10" width="18" height="10" rx="3" />
      {:else if it.kind === 'full'}<line class="ceil" x1="0" x2="20" y1="-4" y2="-4" />
      {:else if it.kind}<path class="line {it.kind}" d="M0 -4h20" />{/if}
      <text x={it.kind ? 25 : 0} y="0">{it.text}</text>
    </g>
  {/each}
  {#if d.plan}<text class="m" data-testid="board-time-scale" x={width - 14} y={d.height - 13} text-anchor="end">{t('wr.time.scale', { ms: duration(d.plan.scale) ?? '' })}</text>{/if}
</svg>
<WorkBandsNote read={work} />

<style>
  svg {
    display: block;
  }
  svg :global(text) {
    font-size: var(--t2);
    fill: var(--text);
  }
  text.small {
    font-size: var(--t1);
  }
  .b {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
  text.bad {
    fill: var(--bad);
    font-weight: 600;
  }
  text.warn {
    fill: var(--warn-ink);
    font-weight: 600;
  }
  .frame {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1.5;
  }
  .frame.warn {
    stroke: var(--warn);
  }
  .frame.bad,
  .frame.lost {
    stroke: var(--bad);
  }
  .frame.lost {
    stroke-dasharray: 4 3;
  }
  .frame.on {
    stroke: var(--accent);
  }
  .line {
    fill: none;
    stroke-width: 1.4;
  }
  .line.up {
    stroke: var(--series-1);
  }
  .line.down {
    stroke: var(--series-2);
  }
  .line.disk {
    stroke: var(--accent);
  }
  .line.leaders {
    stroke: var(--rack, var(--accent));
  }
  .line.replicas,
  .line.mem {
    stroke: var(--border-strong);
  }
  .line.cpu {
    stroke: var(--muted);
  }
  .area.up {
    fill: url(#gd-produced);
  }
  .area.down {
    fill: url(#gd-read);
  }
  .area.disk {
    fill: color-mix(in srgb, var(--accent) 24%, transparent);
  }
  .area.leaders {
    fill: color-mix(in srgb, var(--rack) 32%, transparent);
  }
  .area.replicas,
  .area.cpu {
    fill: color-mix(in srgb, var(--muted) 18%, transparent);
  }
  .area.mem {
    fill: none;
  }
  .base {
    stroke: var(--border-strong);
    stroke-width: 0.8;
  }
  .line.step {
    stroke: var(--series-1);
    stroke-width: 0.7;
  }
  .line.amber {
    stroke: var(--warn);
    stroke-width: 1.4;
  }
  .line.bytes {
    stroke: var(--disk);
    stroke-width: 0.8;
  }
  .sw.wstep {
    stroke: var(--series-1);
  }
  .sw.wwarn {
    stroke: var(--warn);
  }
  .sw.wbytes {
    stroke: var(--disk);
  }
  .since {
    stroke: var(--warn);
    stroke-width: 1.6;
    pointer-events: none;
  }
  .stripe.up {
    fill: var(--series-1);
  }
  .stripe.down {
    fill: var(--series-2);
  }
  .sw.up {
    stroke: var(--series-1);
  }
  .sw.down {
    stroke: var(--series-2);
  }
  .ceil {
    stroke: var(--border);
  }
  .veil {
    fill: color-mix(in srgb, var(--accent) 10%, transparent);
    pointer-events: none;
  }
  .moment {
    fill: var(--accent);
  }
  .pick {
    fill: transparent;
    cursor: pointer;
  }
  .pick:focus-visible {
    stroke: var(--accent);
    stroke-width: 2;
    outline: none;
  }
</style>
