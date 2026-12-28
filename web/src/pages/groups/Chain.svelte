<script lang="ts">
  // What the late consumer groups share: their rows on the left, on the right the values of the axis that hold what waits, all the others
  // together. The geometry is that of `plan` for the rows and of `chain` for the boxes and the ribbons.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawObject from '../../components/group/draw/DrawObject.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Strip from '../../components/group/draw/Strip.svelte';
  import TimeMarks from '../../components/group/draw/TimeMarks.svelte';
  import type { BoardAxis, BoardRow } from '../../lib/api';
  import type { Cells } from '../../lib/fil';
  import { fitMiddle } from '../../lib/fitText';
  import { link } from '../../lib/groupDraw';
  import { BAD_MS } from '../../lib/groupFacts';
  import { about, part, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { prefs } from '../../lib/prefs.svelte';
  import type { Box, Chain, Ribbon } from './chain';
  import type { Place, Plan } from './plan';
  import { age, aged, arrow, arrowTip, calmState, foldNames, foldPaints, foldStates, icon, paints, unreadCount, verdict } from './row';
  import { lagColumns } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let {
    p,
    c,
    axis,
    lags,
    ages,
    from,
    period,
    chosen,
    onpick,
    zoomAt,
  }: {
    p: Plan;
    c: Chain;
    axis: BoardAxis;
    /** By name, the messages not read column by column; only the first groups have them. */
    lags: Map<string, Cells>;
    /** By name, the age of the oldest unread message column by column, seconds. */
    ages: Map<string, Cells>;
    /** Seconds: the date of the first column of the curves, and their period. */
    from: number;
    period: number;
    /** `group:<name>`, `<axis>:<value>`, `fold:late`, `fold:calm` or null. */
    chosen: string | null;
    onpick: (lu: string) => void;
    /** The magnifying glass of the chosen box, when a second click leads on: its corner and the name it says. */
    zoomAt: (lu: string, x: number, y: number, name: string) => { x: number; y: number; name: string; open?: boolean } | undefined;
  } = $props();

  /** The date and the figures under the pointer, over the curve of a row or its bar of heat; the click stays that of the row. */
  const curveRead = (r: BoardRow, curve = true) => lagColumns(x.h0, x.h1, from * 1000, period * 1000, ages.get(r.name) ?? [], curve ? lags.get(r.name) : undefined);

  type Value = Extract<Box, { kind: 'value' }>;

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, room: number, size = 13, bold = false) => fitMiddle(text, room, `${bold ? '600 ' : ''}${size}px ${family}`);

  const PICTOS: Record<BoardAxis, Picto> = { host: 'host', subnet: 'subnet', broker: 'broker', topic: 'messages' };
  const PAINTS: Record<Ribbon['kind'], string> = { late: 'url(#gd-late)', more: 'url(#gd-late)', calm: 'url(#gd-ok)', none: 'none' };

  const x = $derived(c.x);
  const size = $derived(p.narrow ? 13 : 15);
  const wide = $derived(x.v1 - x.v0);
  const list = (names: string[]) => new Intl.ListFormat(prefs.lang).format(names);

  const nameOf = (b: Value) => (axis === 'broker' ? t('gboard.chain.broker', { id: b.value.value }) : b.value.value);
  const reads = (read: number | undefined, produced: number | undefined) => (read === undefined || !produced ? null : part(read, produced));
  /** What a value says of what it holds: who shares it, or its part of the only group that is late on it. */
  function said(b: Value): string | undefined {
    if (!b.single) return tn('gboard.chain.shared', b.value.groups.length);
    const { row, entry } = b.single;
    const got = reads(b.value.read, b.value.produced);
    if (entry.of === 1) return got === null ? t(`gboard.chain.only.${axis}`) : t(`gboard.chain.onlyReads.${axis}`, { p: got });
    if (entry.lag === undefined || !row.lag) return undefined;
    const share = part(entry.lag, row.lag);
    if (b.alone) {
      return p.narrow || entry.produced === undefined || !row.produced ? t('gboard.chain.share', { share }) : t('gboard.chain.shareLoad', { share, p: part(entry.produced, row.produced) });
    }
    return got === null ? t('gboard.chain.share', { share }) : t('gboard.chain.shareReads', { share, p: got });
  }
  /** A value of one low line says one short thing at its end. */
  function brief(b: Value): string {
    if (b.value.groups.length > 1) return t('gboard.chain.sharedShort', { n: b.value.groups.length });
    const { read, produced } = b.value;
    if (read !== undefined && produced && read > produced * 1.02) return t('gboard.row.catches');
    const got = reads(read, produced);
    return got === null ? '' : t('gboard.top.reads', { p: got });
  }
  /** The late groups that a box without value stands for. */
  function unheld(b: Box): { rows: BoardRow[]; why: string | null } {
    const rows = b.kind === 'orphan' ? [b.row] : b.kind === 'value' ? p.late.map((l) => l.row).filter((r) => b.value.groups.some((g) => g.name === r.name)) : [];
    const names = list(rows.map((r) => r.name));
    if (b.kind === 'value' && b.value.manual) return { rows, why: t('gboard.row.manual') };
    return { rows, why: rows.length && rows.every((r) => r.members === 0 && r.coordination !== 'manual') ? t('gboard.chain.nobody', { name: names }) : names };
  }

  // The chosen box that a second click shows alone; what the column tells by default is not chosen.
</script>

{#snippet frame(y: number, h: number, on: boolean)}
  <rect class="hit" class:on x={x.n0 - 7} {y} width={x.h1 - x.n0 + 13} height={Math.max(1, h)} rx={Math.min(7, h / 3)} />
{/snippet}

{#snippet late(l: Place)}
  {@const r = l.row}
  {@const mid = l.c}
  {@const on = chosen === `group:${r.name}`}
  <DrawPick label={r.name} pressed={on} zoom={zoomAt(`group:${r.name}`, x.h1, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    {#if p.tall}
      {@const h = Math.min(58, l.h - 12)}
      {@const room = x.n1 - x.n0 - 55}
      {@const cells = lags.get(r.name)}
      <rect class="box" class:on x={x.n0} y={mid - h / 2} width={x.n1 - x.n0} height={h} rx="9"><title>{r.name}</title></rect>
      <DrawPicto name={icon(r)} x={x.n0 + 10} y={mid - (h >= 40 ? 12 : 8)} size={h >= 40 ? 24 : 16} />
      <text class="b" x={x.n0 + 43} y={mid - 4} font-size={size}>{fit(r.name, room, size, true)}</text>
      <text class="b {aged(r)}" x={x.n0 + 43} y={mid + 14}>{fit(verdict(r), room, 13, true)}</text>
      <text class="b {aged(r)}" x={x.a} y={mid - 1} font-size="18">{age(r)}</text>
      <!-- Closer columns: the count starts right after the box, or « non lus » is cut. -->
      {@const from = x.h0 - x.a < 90 ? x.n1 + 4 : x.a}
      <text class="m" x={from} y={mid + 18}>{fit(`${arrow(r)} ${unreadCount(r)}`.trim(), x.h0 - from - 2)}{#if arrow(r)}<title>{arrowTip(r)}</title>{/if}</text>
      <g use:reading={curveRead(r)}>
        {#if cells && ages.get(r.name)}
          <AgedArea {cells} ages={ages.get(r.name)!} x0={x.h0} x1={x.h1} base={l.base} k={l.areaH / Math.max(1000, ...cells.map((v) => v ?? 0))} curve="lag" />
        {:else}
          <Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={l.base - 14} h={12} />
        {/if}
        <rect class="read-zone" x={x.h0} y={l.base - Math.max(14, l.areaH)} width={Math.max(0, x.h1 - x.h0)} height={Math.max(14, l.areaH)} />
      </g>
      <line class="base" x1={x.h0} x2={x.h1} y1={l.base} y2={l.base} />
    {:else}
      {@const h = Math.min(15, l.h * 0.56)}
      {@render frame(l.y + 0.5, l.h - 1, on)}
      <DrawPicto name={icon(r)} x={x.n0 + 6} y={mid - 8} />
      <text class="b" x={x.n0 + 35} y={mid + 4.5}>{fit(r.name, x.a - x.n0 - 48, 13, true)}</text>
      <text class="b {aged(r)}" x={x.a} y={mid + 4.5}>{age(r)}</text>
      <g use:reading={curveRead(r, false)}><Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={mid - h / 2} {h} r={4} /><rect class="read-zone" x={x.h0} y={l.y} width={Math.max(0, x.h1 - x.h0)} height={l.h} /></g>
    {/if}
  </DrawPick>
{/snippet}

{#snippet calm(l: Place)}
  {@const r = l.row}
  {@const mid = l.c}
  {@const state = calmState(r)}
  <DrawPick label={r.name} pressed={chosen === `group:${r.name}`} zoom={zoomAt(`group:${r.name}`, x.h1, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    {@render frame(l.y + 0.5, l.h - 1, chosen === `group:${r.name}`)}
    <DrawPicto name={icon(r)} x={x.n0 + 7} y={mid - 7} size={14} />
    <text x={x.n0 + 35} y={mid + 4.5}>{fit(r.name, x.a - x.n0 - 44)}</text>
    <text class={state ? 'm' : 'ok'} x={x.a} y={mid + 4.5}>{state ?? t('gboard.row.upToDate')}</text>
    <g use:reading={curveRead(r, false)}><Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={mid - l.h * 0.22} h={Math.max(1.4, l.h * 0.44)} r={Math.min(4, l.h / 4)} /><rect class="read-zone" x={x.h0} y={l.y} width={Math.max(0, x.h1 - x.h0)} height={l.h} /></g>
  </DrawPick>
{/snippet}

{#snippet thin(lines: NonNullable<Plan['calmFold']>['lines'])}
  {#each lines as line (line.y)}
    <g>
      <title>{foldNames(line.rows)}</title>
      <Strip paints={foldPaints(line)} x0={x.h0} x1={x.h1} y={line.y} h={Math.max(0.9, line.h)} r={Math.min(3, line.h / 2)} />
    </g>
  {/each}
{/snippet}

{#snippet none(b: Box, lu: string)}
  {@const u = unheld(b)}
  {@const mid = b.c}
  {@const at = x.v0 + (b.low ? 38 : 44)}
  <DrawPick label={t(`gboard.chain.none.${axis}`)} pressed={chosen === lu} onpick={() => onpick(lu)} data-testid="groups-box">
    <rect class="none" class:on={chosen === lu} x={x.v0} y={b.y} width={wide} height={b.h} rx="9"><title>{u.rows.map((r) => r.name).join(', ')}</title></rect>
    <DrawPicto name="people" x={x.v0 + 12} y={mid - (b.low ? 8 : 11)} size={b.low ? 16 : 22} />
    <text class="b bad" x={at} y={mid + (b.low ? 4.5 : -3)} font-size={b.low ? 13 : 15}>{t(`gboard.chain.none.${axis}`)}</text>
    {#if !b.low && u.why}<text class="m" x={at} y={mid + 15}>{fit(u.why, x.v1 - at - 10)}</text>{/if}
  </DrawPick>
{/snippet}

<text class="m b" x={x.n0} y="20">{t('gboard.head.group')}</text>
<text class="m b" x={x.a} y="20">{t('gboard.head.lag')}</text>
<text class="m b" x={x.h0} y="20">{t('gboard.head.unread', { d: about(period) })}</text>
<text class="b" x={x.v0} y="20">{t(`gboard.by.${axis}`)}</text>

<!-- The ribbons pass under the boxes. -->
{#each c.ribbons as r, i (i)}
  {#if r.kind === 'none'}
    <path class="trait" d={`M${r.x0} ${r.y0}L${r.x1} ${r.y1}`} />
  {:else}
    <path d={link(r.x0, r.y0, r.x1, r.y1, r.w0, r.w1)} fill={PAINTS[r.kind]} opacity={r.kind === 'more' ? 0.5 : r.kind === 'calm' && p.calmFold ? 0.6 : 0.85} />
  {/if}
{/each}

{#each p.late as l (l.row.name)}
  {@render late(l)}
{/each}

{#if p.lateFold}
  {@const f = p.lateFold}
  <DrawPick label={tn('gboard.fold.late', f.rows.length)} pressed={chosen === 'fold:late'} onpick={() => onpick('fold:late')} data-testid="groups-fold-late">
    {@render frame(f.y, f.h, chosen === 'fold:late')}
    <text class="b {f.leastAge >= BAD_MS ? 'bad' : 'warn'}" x={x.n0 + 35} y={f.c + 4.5}>{tn('gboard.fold.late', f.rows.length)}</text>
    <text class="b {f.leastAge >= BAD_MS ? 'bad' : 'warn'}" x={x.a} y={f.c + 4.5}>{fit(t('gboard.fold.atLeast', { d: span(f.leastAge / 1000) }), x.h0 - x.a - 6, 13, true)}</text>
    {@render thin(f.lines)}
  </DrawPick>
{/if}

{#each p.calm as l (l.row.name)}
  {@render calm(l)}
{/each}

{#if p.calmFold}
  {@const f = p.calmFold}
  <DrawPick label={tn('gboard.fold.others', f.rows.length)} pressed={chosen === 'fold:calm'} onpick={() => onpick('fold:calm')} data-testid="groups-fold-calm">
    {@render frame(f.y, f.h, chosen === 'fold:calm')}
    {@render thin(f.lines)}
    <text class="b" x={x.n0 + 35} y={f.c + 4.5}>{p.late.length ? tn('gboard.fold.others', f.rows.length) : tn('gboard.fold.all', f.rows.length)}</text>
    {@const states = foldStates(f.rows)}
    {#each states as s, i (s.text)}<text class={s.ok ? 'ok' : 'm'} x={x.a} y={f.c + 4.5 + (i - (states.length - 1) / 2) * 15}>{fit(s.text, x.h0 - x.a - 2)}</text>{/each}
  </DrawPick>
{/if}

<!-- Keyed by what the box holds, not by where it stands: narrowed to it, the box stays and keeps the keyboard. -->
{#each c.boxes as b (b.kind === 'value' ? `=${b.value.value}` : b.kind === 'orphan' ? `!${b.row.name}` : '+')}
  {@const mid = b.c}
  {#if b.kind === 'more'}
    {@const also = t('gboard.chain.lateToo')}
    <rect class="box" x={x.v0} y={b.y} width={wide} height={b.h} rx="7" />
    <DrawPicto name={PICTOS[axis]} x={x.v0 + 9} y={mid - 7.5} size={15} />
    <text class="b" x={x.v0 + 32} y={mid + 4.5}>{tn(`gboard.chain.more.${axis}`, b.count)}</text>
    <text class="m" x={x.v1 - 10} y={mid + 4.5} text-anchor="end">{also}</text>
  {:else if b.kind === 'orphan'}
    {@render none(b, `group:${b.row.name}`)}
  {:else if b.value.value === ''}
    {@render none(b, `${axis}:`)}
  {:else}
    {@const lu = `${axis}:${b.value.value}`}
    <DrawPick label={nameOf(b)} pressed={chosen === lu} zoom={zoomAt(lu, x.v1, b.y, nameOf(b))} onpick={() => onpick(lu)} data-testid="groups-box">
      {#if b.low}
        {@const end = brief(b)}
        <rect class="box" class:red={b.red} class:on={chosen === lu} x={x.v0} y={b.y} width={wide} height={b.h} rx="7"><title>{nameOf(b)}</title></rect>
        <DrawPicto name={PICTOS[axis]} x={x.v0 + 9} y={mid - 7.5} size={15} />
        <text class="b" x={x.v0 + 32} y={mid + 4.5}>{fit(nameOf(b), wide - 130, 13, true)}</text>
        <text class={b.red ? 'b bad' : 'm'} x={x.v1 - 10} y={mid + 4.5} text-anchor="end">{end}</text>
      {:else}
        <DrawObject x={x.v0} y={b.y} w={wide} h={b.h} icon={PICTOS[axis]} title={nameOf(b)} sub={said(b)} level={b.red ? 'bad' : undefined} on={chosen === lu} {size} />
      {/if}
    </DrawPick>
  {/if}
{/each}

{#if c.rest}
  {@const r = c.rest}
  {@const title = r.names.length && r.names.length === r.count ? list(r.names.map((v) => (axis === 'broker' ? t('gboard.chain.broker', { id: v }) : v))) : tn(`gboard.chain.more.${axis}`, r.count)}
  {#snippet restBody()}
    <rect class="box" class:on={chosen === 'fold:rest'} x={x.v0} y={r.y} width={wide} height={r.h} rx="9" />
    <DrawPicto name={PICTOS[axis]} x={x.v0 + 11} y={r.c - 12} size={24} />
    <text class="b" x={x.v0 + 46} y={r.c - 3} font-size="15">{fit(title, wide - 56, 15, true)}</text>
    <text class="ok" x={x.v0 + 46} y={r.c + 15}>{t('gboard.chain.nothing')}</text>
  {/snippet}
  <!-- Only the machines and the sub-networks have a list behind this frame. -->
  {#if axis === 'host' || axis === 'subnet'}
    <DrawPick label={title} pressed={chosen === 'fold:rest'} onpick={() => onpick('fold:rest')} data-testid="groups-box-rest">{@render restBody()}</DrawPick>
  {:else}
    <g data-testid="groups-box-rest" aria-label={title}>{@render restBody()}</g>
  {/if}
{/if}

<TimeMarks axis={c.time} y={p.hoursY} />

<style>
  .read-zone {
    fill: transparent;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    fill: color-mix(in srgb, var(--accent) 6%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.red {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .none {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .none.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .trait {
    fill: none;
    stroke: color-mix(in srgb, var(--muted) 45%, var(--surface));
    stroke-width: 2;
    stroke-dasharray: 5 4;
  }
  .base {
    stroke: var(--border-strong);
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
