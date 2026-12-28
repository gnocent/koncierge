<script lang="ts">
  // The drawing of the consumer groups, one row each: the late ones first and tall, with what waits over the period and what they read of
  // what is produced for them; then the others; past what fits, thin lines. The geometry is that of `plan`.
  import AgedArea from '../../components/group/draw/AgedArea.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Strip from '../../components/group/draw/Strip.svelte';
  import TimeMarks from '../../components/group/draw/TimeMarks.svelte';
  import type { BoardRow } from '../../lib/api';
  import type { Cells } from '../../lib/fil';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { shortDate } from '../../lib/format';
  import { BAD_MS } from '../../lib/groupFacts';
  import { about, count, DASH, kilo, part, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { verdictSaid } from '../../lib/verdict';
  import { groupTone } from '../../lib/level';
  import { written, type Fold, type Place, type Plan } from './plan';
  import { age, aged, arrow, arrowTip, big, calmState, foldNames, foldPaints, foldStates, icon, paints, unreadCount, verdict } from './row';
  import { lagColumns } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';

  let {
    p,
    lags,
    ages,
    from,
    period,
    past,
    chosen,
    onpick,
    zoomAt,
  }: {
    p: Plan;
    /** By name, the messages not read column by column; only the first groups have them. */
    lags: Map<string, Cells>;
    /** By name, the age of the oldest unread message column by column, seconds. */
    ages: Map<string, Cells>;
    /** Seconds: the date of the first column of the curves, and their period. */
    from: number;
    period: number;
    /** A date long past: no margin before a loss is known. */
    past: boolean;
    /** `group:<name>`, `fold:late`, `fold:calm` or null. */
    chosen: string | null;
    onpick: (lu: string) => void;
    /** The magnifying glass of the chosen box, when a second click leads on: its corner and the name it says. */
    zoomAt: (lu: string, x: number, y: number, name: string) => { x: number; y: number; name: string; open?: boolean } | undefined;
  } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, room: number, size: number, bold = false) => fitMiddle(text, room, `${bold ? '600 ' : ''}${size}px ${family}`);

  const x = $derived(p.x);
  // The column of the age is narrow below 1050 px: its longest words stand off the strip one size down.
  const stateSize = $derived(p.narrow ? 12 : 13);
  const speed = (n: number) => (n < 100 ? per(n) : kilo(n));
  const tone = (r: BoardRow) => (groupTone({ level: r.level, verdict: r.verdict ? { name: r.verdict } : undefined }) === 'warn' ? 'warn' : 'bad');
  const members = (r: BoardRow) => (r.members === undefined ? t('gboard.row.unknownMembers') : r.coordination === 'manual' ? t('gboard.row.manual') : r.members ? tn('gboard.row.members', r.members) : t('gboard.row.noMember'));
  const partitions = (r: BoardRow) => (p.narrow ? t('gboard.row.partitionsShort', { n: count(r.partitions ?? 0) }) : tn('gboard.by.partitions', r.partitions ?? 0));
  /** The size of a calm row: a count is never cut, the word is shortened instead. */
  const sized = (r: BoardRow, room: number) => {
    const long = `${members(r)}, ${partitions(r)}`;
    if (fit(long, room, 13) === long) return long;
    const parts = t('gboard.row.partitionsShort', { n: count(r.partitions ?? 0) });
    const short = `${members(r)}, ${parts}`;
    // The members then stay in the bubble of the row.
    return fit(short, room, 13) === short ? short : parts;
  };
  /** Nobody reads it: a group that assigns its partitions itself reads without member, and of an undescribed one nothing is known. */
  const unread = (r: BoardRow) => r.members === 0 && r.coordination !== 'manual' && !r.coordinator_unreachable;
  /** More than all of what is produced: it catches up. */
  const reads = (r: BoardRow) =>
    r.read === undefined ? t('gboard.row.unmeasured') : r.produced === undefined || !(r.produced || r.read) ? t('gboard.row.readSpeed', { v: speed(r.read) }) : r.read > r.produced * 1.02 ? t('gboard.row.catches') : t('gboard.top.reads', { p: part(r.read, r.produced) });
  const lostRow = (r: BoardRow) => !!r.retention_left?.lost || !!r.lost;
  /** The part of the retention that the oldest unread message has used up. */
  const used = (r: BoardRow) => (lostRow(r) ? 1 : r.retention_left?.retention_ms ? Math.min(1, (r.behind?.age ?? 0) / r.retention_left.retention_ms) : 0);
  const erased = (r: BoardRow) => (r.lost ? t('gboard.row.erased', { v: big(r.lost) }) : t('gboard.row.erasedUnknown'));
  /** The margin before a loss, on one line. */
  const loss = (r: BoardRow) => (lostRow(r) ? erased(r) : !past && r.retention_left?.ms ? t(p.narrow ? 'gboard.row.lossShort' : 'gboard.row.loss', { d: span(r.retention_left.ms / 1000) }) : unreadCount(r));
  /** The unread count with the arrow of its trend, as the other axes write it. */
  const unreadArrow = (r: BoardRow) => `${arrow(r)} ${unreadCount(r)}`.trim();
  /** One size down rather than cut in its middle. */
  const unreadSize = (r: BoardRow, room: number) => (fit(unreadArrow(r), room, 13) === unreadArrow(r) ? 13 : 12);
  const calmReads = (r: BoardRow) => (r.read === undefined ? t('gboard.row.unmeasured') : t('gboard.row.readSpeed', { v: speed(r.read) }));
  const lostCoordinator = (r: BoardRow) => (r.coordinator_unreachable ? t('group.roles.unreachable', { id: r.coordinator ?? DASH }) : '');
  const warned = (r: BoardRow) => lostCoordinator(r) ||
    (r.level && r.level.state !== 'ok' && r.verdict && r.verdict !== 'healthy' ? verdictSaid(r.verdict, r).toLowerCase() : '');

  /** What a late row has no room to write, for its bubble. */
  const unsaid = (r: BoardRow, lines: number) =>
    [
      ...(lines === 1 ? [verdict(r), unreadArrow(r)] : []),
      arrow(r) ? arrowTip(r) : '',
      lostCoordinator(r),
      `${members(r)}, ${partitions(r)}`,
      r.read !== undefined && r.produced !== undefined ? t('gboard.top.readOf', { read: speed(r.read), produced: speed(r.produced) }) : '',
      t(lostRow(r) ? 'gboard.row.unreadWord' : 'gboard.row.beforeLoss'),
    ]
      .filter(Boolean)
      .join('\n');

  const beside = (r: BoardRow) => !!warned(r) && textWidth(`${calmState(r) ?? t('gboard.row.upToDate')}  ${warned(r)}`, `600 13px ${family}`) <= x.h0 - x.a - 6;
  const sum = (l: BoardRow[]) => l.reduce<number | null>((a, r) => (r.read === undefined ? a : (a ?? 0) + r.read), null);
  /** The date and the figures under the pointer, over the curve of a row or its bar of heat; the click stays that of the row. */
  const curveRead = (r: BoardRow, x0: number, x1: number, curve = true) => lagColumns(x0, x1, from * 1000, period * 1000, ages.get(r.name) ?? [], curve ? lags.get(r.name) : undefined);
  const picked = (r: BoardRow) => chosen === `group:${r.name}`;
  const nameRoom = $derived(x.a - x.n - 48);
</script>

{#snippet frame(y: number, h: number, on: boolean)}
  <rect class="hit" class:on x={x.n - 7} {y} width={x.e - x.n + 14} height={Math.max(1, h)} rx={Math.min(9, h / 3)} />
{/snippet}

{#snippet bars(r: BoardRow, y: number, h: number, gap: number)}
  {@const most = Math.max(r.produced ?? 0, r.read ?? 0, 0.001)}
  {@const a = (p.barW * (r.produced ?? 0)) / most}
  {@const b = (p.barW * (r.read ?? 0)) / most}
  {#if r.read === undefined}
    <rect x={x.p} {y} width={p.barW} height={2 * h + gap} rx="3" fill="url(#gd-missing)" />
  {:else}
    <rect class="produced" x={x.p} {y} width={Math.max(2, a)} height={h} rx="3" />
    <rect class="read" x={x.p} y={y + h + gap} width={Math.max(2, b)} height={h} rx="3" />
    {#if b < a - 2}<rect class="unread" x={x.p + b} y={y + h + gap} width={a - b} height={h} rx="2" />{/if}
  {/if}
{/snippet}

{#snippet tall(l: Place, first: boolean)}
  {@const r = l.row}
  {@const c = l.c}
  {@const s = written(l.h)}
  {@const lost = lostRow(r)}
  {@const cells = lags.get(r.name)}
  {@const k = used(r)}
  {@const w = x.e - x.l}
  <DrawPick data-anchor="groupes" data-objet={r.name} label={r.name} pressed={picked(r)} zoom={zoomAt(`group:${r.name}`, x.e, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    <!-- A title stands first in its group; one alone in the content of the pick would be read as HTML. -->
    <g>
      {#if s.lines < 3}<title>{unsaid(r, s.lines)}</title>{/if}
          {@render frame(l.y + 3, l.h - 6, picked(r))}
      {#if !first && !picked(r)}<line class="rule" x1={x.n} x2={x.e} y1={l.y} y2={l.y} />{/if}
      <DrawPicto name={icon(r)} x={x.n + 2} y={c + s.picto} size={24} />
      <text class="b" x={x.n + 35} y={c + s.name[0]} font-size={p.narrow ? 13 : 15}>{fit(r.name, nameRoom, p.narrow ? 13 : 15, true)}</text>
      <text class="b {tone(r)}" x={x.n + 35} y={c + s.name[1]}>{fit(verdict(r), nameRoom, 13, true)}</text>
      {#if s.lines === 3}<text class="m" x={x.n + 35} y={c + s.name[2]}>{fit(lostCoordinator(r) || `${members(r)}, ${partitions(r)}`, x.h0 - x.n - 45, 13)}</text>{/if}
      <text class="b {aged(r)}" x={x.a} y={c + s.age[0]} font-size="18">{age(r)}</text>
      <text class="m" x={x.a} y={c + s.age[1]} font-size={unreadSize(r, x.h0 - x.a - 8)}>{fit(unreadArrow(r), x.h0 - x.a - 8, unreadSize(r, x.h0 - x.a - 8))}{#if arrow(r)}<title>{arrowTip(r)}</title>{/if}</text>
      <g use:reading={curveRead(r, x.h0, x.h1)} data-anchor="courbe">
        {#if cells && ages.get(r.name)}
          <AgedArea {cells} ages={ages.get(r.name)!} x0={x.h0} x1={x.h1} base={l.base} k={l.areaH / Math.max(1000, ...cells.map((v) => v ?? 0))} curve="lag" />
        {:else}
          <Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={l.base - 14} h={12} />
        {/if}
        <rect class="read-zone" x={x.h0} y={l.base - Math.max(14, l.areaH)} width={Math.max(0, x.h1 - x.h0)} height={Math.max(14, l.areaH)}><title></title></rect>
      </g>
      <line class="base" x1={x.h0} x2={x.h1} y1={l.base} y2={l.base} />
      {#if unread(r)}
        <text class="b bad" x={x.p} y={c + s.idle[0]} font-size="15">{t('gboard.row.readsNothing')}</text>
        {#if r.last_advance}<text class="m" x={x.p} y={c + s.idle[1]}>{t('gboard.row.since', { d: shortDate(r.last_advance) })}</text>{/if}
      {:else}
        <g data-anchor="lecture">
        {@render bars(r, c + s.bars.y, s.bars.h, s.bars.gap)}
        <text class="b" x={x.p} y={c + s.reading[0]}>{fit(reads(r), x.l - x.p - 8, 13, true)}</text>
        {#if s.lines === 3 && r.read !== undefined && r.produced !== undefined}<text class="m" x={x.p} y={c + s.reading[1]}>{fit(t('gboard.top.readOf', { read: speed(r.read), produced: speed(r.produced) }), x.l - x.p - 8, 13)}</text>{/if}
        </g>
      {/if}
      <g data-anchor="perte">
      {#if lost || (!past && r.retention_left?.ms)}
        <rect class="room" x={x.l} y={c + s.room} width={w} height="11" rx="4" />
        <rect x={x.e - Math.max(3, w * k)} y={c + s.room} width={Math.max(3, w * k)} height="11" rx={k > 0.97 ? 4 : 2} fill={lost ? 'url(#gd-stuck)' : 'url(#gd-late)'} />
      {:else}
        <rect x={x.l} y={c + s.room} width={w} height="11" rx="4" fill="url(#gd-unknown)" />
      {/if}
      <text class="b" class:bad={lost} x={x.l} y={c + s.loss[0]} font-size="15">{fit(lost ? erased(r) : !past && r.retention_left?.ms ? span(r.retention_left.ms / 1000) : t('gboard.row.lossUnknown'), w, 15, true)}</text>
      {#if s.lines === 3}<text class="m" x={x.l} y={c + s.loss[1]}>{t(lost ? 'gboard.row.unreadWord' : 'gboard.row.beforeLoss')}</text>{/if}
      </g>
    </g>
  </DrawPick>
{/snippet}

{#snippet low(l: Place)}
  {@const r = l.row}
  {@const c = l.c}
  {@const h = Math.min(15, l.h * 0.56)}
  {@const bw = p.barW * 0.62}
  <DrawPick data-anchor="groupes" data-objet={r.name} label={r.name} pressed={picked(r)} zoom={zoomAt(`group:${r.name}`, x.e, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    <g>
      <title>{unsaid(r, 1)}</title>
      {@render frame(l.y + 0.5, l.h - 1, picked(r))}
      <DrawPicto name={icon(r)} x={x.n + 6} y={c - 8} />
      <text class="b" x={x.n + 35} y={c + 4.5}>{fit(r.name, nameRoom, 13, true)}</text>
      <text class="b {aged(r)}" x={x.a} y={c + 4.5}>{age(r)}</text>
      <g use:reading={curveRead(r, x.h0, x.h1, false)}>
        <title></title>
        <Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={c - h / 2} {h} r={4} />
        <rect class="read-zone" x={x.h0} y={l.y} width={Math.max(0, x.h1 - x.h0)} height={l.h} />
      </g>
      {#if unread(r)}
        <text class="b bad" x={x.p} y={c + 4.5}>{t('gboard.row.readsNothing')}</text>
      {:else}
        <rect class="unread" x={x.p} y={c - 5} width={bw} height="10" rx="3" />
        <rect class="read" x={x.p} y={c - 5} width={Math.max(2, bw * Math.min(1, (r.read ?? 0) / (r.produced || 1)))} height="10" rx="3" />
        <text class="b" x={x.p + bw + 8} y={c + 4.5}>{fit(reads(r), x.l - x.p - bw - 12, 13, true)}</text>
      {/if}
      <text class={lostRow(r) ? 'b bad' : 'm'} x={x.l} y={c + 4.5}>{fit(loss(r), x.e - x.l, 13, lostRow(r))}</text>
    </g>
  </DrawPick>
{/snippet}

{#snippet phoneLate(l: Place)}
  {@const r = l.row}
  {@const y = l.y}
  {@const lost = lostRow(r)}
  {@const cells = lags.get(r.name)}
  {@const margin = lost ? erased(r) : !past && r.retention_left?.ms ? t('gboard.row.lossShort', { d: span(r.retention_left.ms / 1000) }) : t('gboard.row.lossUnknown')}
  <DrawPick data-anchor="groupes" data-objet={r.name} label={r.name} pressed={picked(r)} zoom={zoomAt(`group:${r.name}`, x.e, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    {@render frame(y + 2, l.h - 4, picked(r))}
    <DrawPicto name={icon(r)} x={x.n} y={y + 6} />
    <text class="b" x={x.n + 24} y={y + 19} font-size="15">{fit(r.name, x.e - x.n - 108, 15, true)}</text>
    <text class="b {aged(r)}" x={x.e} y={y + 19} font-size="15" text-anchor="end">{age(r)}</text>
    <text class="b {tone(r)}" x={x.n} y={y + 36}>{fit(`${verdict(r)} · ${lostCoordinator(r) || unreadArrow(r)}`, x.e - x.n, 13, true)}{#if arrow(r)}<title>{arrowTip(r)}</title>{/if}</text>
    <g use:reading={curveRead(r, x.h0, x.h1)}>
      {#if cells && ages.get(r.name)}
        <AgedArea {cells} ages={ages.get(r.name)!} x0={x.h0} x1={x.h1} base={l.base} k={l.areaH / Math.max(1000, ...cells.map((v) => v ?? 0))} curve="lag" />
      {:else}
        <Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={l.base - 14} h={12} />
      {/if}
      <rect class="read-zone" x={x.h0} y={l.base - Math.max(28, l.areaH)} width={Math.max(0, x.h1 - x.h0)} height={Math.max(28, l.areaH)} />
    </g>
    <line class="base" x1={x.h0} x2={x.h1} y1={l.base} y2={l.base} />
    <text class={unread(r) ? 'b bad' : 'b'} x={x.p} y={y + 88}>{fit(unread(r) ? t('gboard.row.readsNothing') : reads(r), x.l - x.p - 8, 13, true)}</text>
    <text class={lost ? 'b bad' : 'm'} x={x.e} y={y + 88} text-anchor="end">{fit(margin, x.e - x.l, 13, lost)}</text>
  </DrawPick>
{/snippet}

{#snippet phoneCalm(l: Place)}
  {@const r = l.row}
  {@const y = l.y}
  {@const state = calmState(r) ?? t('gboard.row.upToDate')}
  <DrawPick data-anchor="groupes" data-objet={r.name} label={r.name} pressed={picked(r)} zoom={zoomAt(`group:${r.name}`, x.e, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    {@render frame(y + 1, l.h - 2, picked(r))}
    <DrawPicto name={icon(r)} x={x.n + 1} y={y + 6} size={14} />
    <text x={x.n + 24} y={y + 17}>{fit(r.name, x.e - x.n - 32 - textWidth(state, `13px ${family}`), 13)}</text>
    <text class={calmState(r) ? 'm' : 'ok'} x={x.e} y={y + 17} text-anchor="end">{state}</text>
    <g use:reading={curveRead(r, x.h0, x.l - 16, false)}><Strip paints={paints(r, ages)} x0={x.h0} x1={x.l - 16} y={y + 27} h={9} r={3} /><rect class="read-zone" x={x.h0} y={y + 22} width={Math.max(0, x.l - 16 - x.h0)} height={l.h - 22} /></g>
    <text class={warned(r) ? 'warned' : 'm'} x={x.e} y={y + 36} text-anchor="end">{fit(warned(r) || calmReads(r), x.e - x.l + 8, 13)}</text>
  </DrawPick>
{/snippet}

{#snippet phoneFold(f: Fold, lu: string, label: string, testid: string)}
  <DrawPick {label} pressed={chosen === lu} onpick={() => onpick(lu)} data-testid={testid}>
    {@render frame(f.y + 1, f.h - 2, chosen === lu)}
    <text class="b" x={x.n + 24} y={f.c + 4}>{label}</text>
    {@render thin(f)}
  </DrawPick>
{/snippet}

{#snippet calm(l: Place)}
  {@const r = l.row}
  {@const c = l.c}
  {@const state = calmState(r)}
  <DrawPick data-anchor="groupes" data-objet={r.name} label={r.name} pressed={picked(r)} zoom={zoomAt(`group:${r.name}`, x.e, l.y + 3, r.name)} onpick={() => onpick(`group:${r.name}`)} data-testid="groups-row">
    <g>
    <title>{[`${members(r)}, ${partitions(r)}`, warned(r)].filter(Boolean).join('\n')}</title>
    {@render frame(l.y + 0.5, l.h - 1, picked(r))}
    <DrawPicto name={icon(r)} x={x.n + 7} y={c - 7} size={14} />
    <text x={x.n + 35} y={c + 4.5}>{fit(r.name, x.a - x.n - 44, 13)}</text>
    <text class={state ? 'm' : 'ok'} x={x.a} y={c + 4.5} font-size={state ? stateSize : undefined}>{state ?? t('gboard.row.upToDate')}{#if beside(r)}<tspan class="warned" dx="6">{warned(r)}</tspan>{/if}</text>
    <g use:reading={curveRead(r, x.h0, x.h1, false)}>
      <title></title>
      <Strip paints={paints(r, ages)} x0={x.h0} x1={x.h1} y={c - l.h * 0.22} h={Math.max(1.4, l.h * 0.44)} r={Math.min(4, l.h / 4)} />
      <rect class="read-zone" x={x.h0} y={l.y} width={Math.max(0, x.h1 - x.h0)} height={l.h} />
    </g>
    <text class="m" x={x.p} y={c + 4.5}>{fit(calmReads(r), x.l - x.p - 8, 13)}</text>
    {#if warned(r) && !beside(r)}
      <text class="warned" x={x.l} y={c + 4.5}>{fit(warned(r), x.e - x.l, 13, true)}</text>
    {:else}
      <text class="m" x={x.l} y={c + 4.5}>{sized(r, x.e - x.l)}</text>
    {/if}
    </g>
  </DrawPick>
{/snippet}

{#snippet thin(f: Fold)}
  {#each f.lines as line (line.y)}
    <g>
      <title>{foldNames(line.rows)}</title>
      <Strip paints={foldPaints(line)} x0={x.h0} x1={x.h1} y={line.y} h={Math.max(0.9, line.h)} r={Math.min(3, line.h / 2)} />
    </g>
  {/each}
{/snippet}

{#if p.phone}
  {#each p.late as l (l.row.name)}{@render phoneLate(l)}{/each}
  {#if p.lateFold}{@render phoneFold(p.lateFold, 'fold:late', tn('gboard.fold.late', p.lateFold.rows.length), 'groups-fold-late')}{/if}
  {#if p.ruleY !== null}<line class="split" x1={x.n} x2={x.e} y1={p.ruleY} y2={p.ruleY} />{/if}
  {#each p.calm as l (l.row.name)}{@render phoneCalm(l)}{/each}
  {#if p.calmFold}{@render phoneFold(p.calmFold, 'fold:calm', tn(p.late.length ? 'gboard.fold.others' : 'gboard.fold.all', p.calmFold.rows.length), 'groups-fold-calm')}{/if}
{:else}
<text class="m b" x={x.n} y="20">{t('gboard.head.group')}</text>
<text class="m b" x={x.a} y="20">{t('gboard.head.lag')}</text>
<text class="m b" x={x.h0} y="20">{t('gboard.head.unread', { d: about(period) })}</text>
<text class="m b" x={x.p} y="20">{t('gboard.head.reading')}</text>

{#each p.late as l, i (l.row.name)}
  {#if written(l.h).lines > 1}{@render tall(l, i === 0)}{:else}{@render low(l)}{/if}
{/each}

{#if p.lateFold}
  {@const f = p.lateFold}
  <DrawPick label={tn('gboard.fold.late', f.rows.length)} pressed={chosen === 'fold:late'} onpick={() => onpick('fold:late')} data-testid="groups-fold-late">
    {@render frame(f.y, f.h, chosen === 'fold:late')}
    <text class="b {f.leastAge >= BAD_MS ? 'bad' : 'warn'}" x={x.n + 35} y={f.c + 4.5}>{tn('gboard.fold.late', f.rows.length)}</text>
    <text class="b {f.leastAge >= BAD_MS ? 'bad' : 'warn'}" x={x.a} y={f.c + 4.5} font-size={stateSize}>{fit(t('gboard.fold.atLeast', { d: span(f.leastAge / 1000) }), x.h0 - x.a - 2, stateSize, true)}</text>
    {@render thin(f)}
  </DrawPick>
{/if}

{#if p.ruleY !== null}<line class="split" x1={x.n} x2={x.e} y1={p.ruleY} y2={p.ruleY} />{/if}

{#each p.calm as l (l.row.name)}
  {@render calm(l)}
{/each}

{#if p.calmFold}
  {@const f = p.calmFold}
  {@const read = sum(f.rows)}
  <DrawPick label={tn('gboard.fold.others', f.rows.length)} pressed={chosen === 'fold:calm'} onpick={() => onpick('fold:calm')} data-testid="groups-fold-calm">
    {@render frame(f.y, f.h, chosen === 'fold:calm')}
    {@render thin(f)}
    <text class="b" x={x.n + 35} y={f.c - 3}>{p.late.length ? tn('gboard.fold.others', f.rows.length) : tn('gboard.fold.all', f.rows.length)}</text>
    <text class="m" x={x.n + 35} y={f.c + 14}>{fit(f.hadLag ? tn('gboard.fold.hadLag', f.hadLag) : f.unseen ? tn('gboard.fold.unseen', f.unseen) : t('gboard.fold.noLag'), x.h0 - x.n - 45, 13)}</text>
    {@const states = foldStates(f.rows)}
    {#each states as s, i (s.text)}<text class={s.ok ? 'ok' : 'm'} x={x.a} y={f.c - 3 + i * 16 - Math.max(0, states.length - 2) * 8}>{fit(s.text, x.h0 - x.a - 2, 13)}</text>{/each}
    {#if read !== null}<text class="m" x={x.p} y={f.c + 4.5}>{t('gboard.fold.read', { v: speed(read) })}</text>{/if}
  </DrawPick>
{/if}
{/if}

<TimeMarks axis={p.time} y={p.hoursY} />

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
  .rule {
    stroke: var(--border);
  }
  .split,
  .base {
    stroke: var(--border-strong);
  }
  .produced {
    fill: url(#gd-produced);
    stroke: var(--series-1);
    stroke-width: 0.8;
  }
  .read {
    fill: url(#gd-read-up);
    stroke: var(--series-2);
    stroke-width: 0.8;
  }
  .unread {
    fill: url(#gd-unread);
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .room {
    fill: url(#gd-produced);
    opacity: 0.45;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  .warned {
    fill: var(--warn-ink);
    font-weight: 600;
  }
</style>
