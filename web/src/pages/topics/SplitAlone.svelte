<script lang="ts">
  // Partitioning, one topic to take up again: the topic, the bars of its partitions against the limit with the four criteria under
  // them, and what is proposed.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, written } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { count, DASH, kilo, per } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { SaidFact } from './says';
  import { listed, SPLIT_NARROW, widestGap, type SplitAloneModel, type SplitCheck } from './split';

  let { m, row, w, h }: { m: SplitAloneModel; row: SaidFact | undefined; w: number; h: number } = $props();

  const brief = (wide: number, narrow: number) => (w >= 1000 ? wide : narrow);
  const dec = (v: number) => written(v, 1);
  const pct = (v: number) => t('tboard.split.percent', { v: dec(v) });
  const said = (v: number) => (m.measure === 'share' ? pct(v) : m.measure === 'rate' ? `${bytes(v)}/s` : bytes(v));
  const names = $derived(m.hot.length > 3 ? tn('tboard.split.first', m.hot.length - 3, { list: m.hot.slice(0, 3).map((i) => `p${i}`).join(', '), n: m.hot.length - 3 }) : listed(m.hot.map((i) => `p${i}`), (a, b) => t('tboard.split.and', { a, b })));

  // The boxes: the topic, its partitions, what is proposed. Side by side, or one under another in a narrow window.
  const narrow = $derived(w < SPLIT_NARROW);
  const y = 44;
  const H = $derived(h - y - 42);
  const bx = $derived(brief(276, 236));
  const cx = $derived(w - brief(306, 260));
  const topic = $derived(narrow ? { x: 14, y, w: w - 28, h: 96 } : { x: 14, y, w: bx - 54, h: H });
  const bars = $derived(narrow ? { x: 14, y: y + 108, w: w - 28, h: 408 } : { x: bx, y, w: cx - 40 - bx, h: H });
  const next = $derived(narrow ? { x: 14, y: y + 528, w: w - 28, h: 270 } : { x: cx, y, w: w - 14 - cx, h: H });
  const mid = $derived(topic.x + topic.w / 2);
  const c = $derived(y + H / 2);
  const px = $derived(bars.x + 16);
  const pw = $derived(bars.w - 32);
  const p0 = $derived(bars.y + 34);
  const p1 = $derived(narrow ? bars.y + 180 : y + H - 146);
  const top = $derived(Math.max((m.limit ?? 0) * 1.12, ...m.values, 1e-9));
  const k = $derived((p1 - p0 - 14) / top);
  const bw = $derived(pw / Math.max(1, m.values.length));
  const lim = $derived(m.limit === null ? null : p1 - m.limit * k);
  // What is said of the hot partitions: where the others leave the most room, else over the bars, on a plate; under the limit, or over it when
  // the ordinary bars are close to it.
  const said2 = $derived(m.times === null ? [] : [t('tboard.split.times', { x: dec(m.times) }), m.shares?.size != null && m.hot.length === 2 ? t('tboard.split.both', { p: pct(Math.round(m.shares.size * 100)) }) : ''].filter(Boolean));
  const hotSaid = $derived.by(() => {
    if (!m.hot.length || lim === null) return null;
    const gap = widestGap(m.hot, m.values.length);
    const plate = (gap.to - gap.from) * bw < 150;
    // The words of the limit hold the right end.
    const [x0, x1] = plate ? [px + 10, px + pw - 160] : [px + gap.from * bw + 10, gap.to === m.values.length ? bars.x + bars.w - 4 : px + gap.to * bw - 10];
    // One line, or two in a narrow window.
    const lines = narrow ? said2 : said2.length ? [said2.join(', ')] : [];
    const tall = 20 + 18 * lines.length;
    const under = p1 - lim - (plate ? 0 : Math.max(0, ...m.values.filter((_, i) => !m.hot.includes(i))) * k);
    const first = under >= tall + 28 || under >= lim - p0 ? lim + Math.max(20, Math.min(under - tall - 8, narrow ? 44 : 62)) : lim - tall - 8;
    const end = !plate && !gap.from;
    return { x: end ? x1 : x0, end, wide: x1 - x0, first, tall, lines, plate };
  });
  const ticks = $derived([...new Set([0, ...[12, 24, 36].filter((q) => q < m.values.length - 3), m.values.length - 1])]);
  const columns = $derived(narrow ? 2 : 4);
  const cw = $derived((pw - 8 * (columns - 1)) / columns);
  const ch = $derived(narrow ? 86 : y + H - p1 - 50);

  const facts = $derived([tn('tboard.split.count', m.partitions, { n: count(m.partitions) }), row?.bytes === undefined ? DASH : bytes(row.bytes), t('tboard.top.rate', { v: row?.rate === undefined ? DASH : row.rate >= 1e4 ? kilo(row.rate) : per(row.rate) })]);
  const criterion = (q: SplitCheck) => {
    const most = (v: string) => t(w >= 1000 ? 'tboard.split.atMost' : 'tboard.split.atMostShort', { v });
    switch (q.id) {
      case 'size':
        return { name: t('tboard.split.size'), value: q.value === null ? DASH : pct(q.value), sub: most(pct(q.limit)) };
      case 'rate':
        return { name: t('tboard.split.rate'), value: q.value === null ? DASH : `${bytes(q.value)}/s`, sub: most(`${bytes(q.limit)}/s`) };
      case 'members':
        return { name: t('tboard.split.readers'), value: q.value === null ? DASH : tn('tboard.split.members', q.value, { n: count(q.value) }), sub: most(count(q.limit)) };
      case 'racks':
        return { name: t('tboard.split.racks'), value: t(q.ok ? 'tboard.split.spread' : 'tboard.split.uneven'), sub: tn(w >= 1000 ? 'tboard.split.on' : 'tboard.split.brokers', m.brokers, { n: count(m.brokers) }) };
    }
  };
  const verdict = $derived(
    m.none === 'enough' ? [t('tboard.split.enough', { n: count(m.partitions) }), t('tboard.split.noUse')]
    : m.proposed !== null ? [`${count(m.partitions)} → ${count(m.proposed)}`, t(m.fresh ? 'tboard.split.newTopic' : 'tboard.split.partitions')]
    : [tn('tboard.tile.sound', m.partitions, { n: count(m.partitions) }).split(',')[0], t(m.none === 'group_not_reading' ? 'tboard.split.notReading' : 'tboard.split.noFewer')],
  );
  const shares = $derived(
    m.shares
      ? [
          { words: t('tboard.split.ofProduced'), v: m.shares.produced, paint: tint('produced', 'bed'), stroke: 'var(--series-1)' },
          { words: t('tboard.split.ofSize'), v: m.shares.size, paint: tint('kept', 'bed'), stroke: 'var(--kept)' },
        ].filter((s) => s.v !== null)
      : [],
  );
  // Two shares under the verdict: in a low window everything moves up, so that no bar runs over the words of the one above.
  const tight = $derived(narrow || (shares.length > 1 && H < 342));
  const link = (x0: number, x1: number, a: number, b: number, z: number, d: number) => {
    const m2 = (x0 + x1) / 2;
    return `M${x0} ${a}C${m2} ${a} ${m2} ${z} ${x1} ${z}V${z + d}C${m2} ${z + d} ${m2} ${a + b} ${x0} ${a + b}Z`;
  };
</script>

<g data-testid="org-split-alone">
  {#if !narrow}
    <path class="flow" d={link(topic.x + topic.w, bars.x, c - 70, 140, y + 60, p1 - y - 60)} />
    <path class="flow" d={link(bars.x + bars.w, next.x, y + 60, p1 - y - 60, c - 50, 100)} />
  {/if}

  <rect class="box side" fill="url(#gd-paper)" x={topic.x} y={topic.y} width={topic.w} height={topic.h} rx="10" />
  <DrawPicto name="messages" size={narrow ? 28 : 48} x={mid - (narrow ? 14 : 24)} y={narrow ? topic.y + 8 : c - 92} />
  <text class="b" x={mid} y={narrow ? topic.y + 56 : c - 12} text-anchor="middle"><title>{m.topic}</title>{fitMiddle(m.topic, topic.w - 16, '600 13px sans-serif')}</text>
  {#if narrow}
    <text class="m" x={mid} y={topic.y + 80} text-anchor="middle">{fitMiddle(facts.join(' · '), topic.w - 16, '13px sans-serif')}</text>
  {:else}
    {#each facts as line, i (i)}
      <text class="m" x={mid} y={c + 22 + i * 20} text-anchor="middle">{line}</text>
    {/each}
  {/if}

  <rect class="box" x={bars.x} y={bars.y} width={bars.w} height={bars.h} rx="10" />
  <text class="b" x={px} y={bars.y + 25}>{t(m.measure === 'share' ? 'tboard.split.barsShare' : m.measure === 'rate' ? 'tboard.split.barsRate' : 'tboard.split.barsSize')}</text>
  {#each m.values as v, i (i)}
    {@const bad = m.hot.includes(i)}
    {@const g = Math.min(3, bw * 0.2)}
    <rect class:bad class="bar" x={px + i * bw + g / 2} y={p1 - v * k} width={Math.max(0.5, bw - g)} height={v * k} rx={Math.min(2.5, bw / 4)} fill={tint(bad ? 'bad' : 'kept', 'bed')} />
  {/each}
  {#if lim !== null && m.limit !== null}
    <line class="limit" x1={px} x2={px + pw} y1={lim} y2={lim} />
    <text class="bad" x={px + pw} y={lim + 18} text-anchor="end">{t(m.measure === 'share' ? 'tboard.split.limitDisk' : 'tboard.split.limit', { v: said(m.limit) })}</text>
  {/if}
  <line class="base" x1={px} x2={px + pw} y1={p1} y2={p1} />
  {#if hotSaid}
    <g class="over" text-anchor={hotSaid.end ? 'end' : 'start'} data-testid="org-split-hot">
      {#if hotSaid.plate}<rect class="plate" x={hotSaid.x - 6} y={hotSaid.first - 17} width={hotSaid.wide + 12} height={hotSaid.tall + 23} rx="6" />{/if}
      <text class="b bad" x={hotSaid.x} y={hotSaid.first} font-size="18">{said(m.values[m.hot[0]])}</text>
      <text class="b" x={hotSaid.x} y={hotSaid.first + 20}>{fitMiddle(names, hotSaid.wide, '600 13px sans-serif')}</text>
      {#each hotSaid.lines as line, i (i)}
        <text class="m" x={hotSaid.x} y={hotSaid.first + 38 + i * 18}>{fitMiddle(line, hotSaid.wide, '13px sans-serif')}</text>
      {/each}
    </g>
  {/if}
  {#each ticks as i (i)}
    <text class="m" x={px + (i + 0.5) * bw} y={p1 + 17} font-size="12" text-anchor="middle">p{i}</text>
  {/each}
  {#each m.checks as q, i (q.id)}
    {@const x = px + (i % columns) * (cw + 8)}
    {@const s = criterion(q)}
    {@const cy = p1 + 36 + Math.floor(i / columns) * (ch + 8)}
    <g data-testid="org-split-check-{q.id}" data-ok={q.ok}>
      <rect class="check" class:failed={q.ok === false} {x} y={cy} width={cw} height={ch} rx="9" />
      {#if q.ok !== null}
        <circle class={q.ok ? 'passed' : 'missed'} cx={x + 19} cy={cy + 21} r="9" />
        <path class={q.ok ? 'tick' : 'cross'} d={q.ok ? `M${x + 14.5} ${cy + 21.5}l3 3 6-6.5` : `M${x + 15.5} ${cy + 17.5}l7 7M${x + 22.5} ${cy + 17.5}l-7 7`} />
      {/if}
      <text class="b" x={x + 34} y={cy + 25.5}>{fitMiddle(s.name, cw - 38, '600 13px sans-serif')}</text>
      <text class="b" class:bad={q.ok === false} x={x + 10} y={cy + 54} font-size={textWidth(s.value, '600 15px sans-serif') < cw - 14 ? 15 : 13}>{fitMiddle(s.value, cw - 12, '600 13px sans-serif')}</text>
      <text class="m" x={x + 10} y={cy + 74}>{fitMiddle(s.sub, cw - 12, '13px sans-serif')}</text>
    </g>
  {/each}

  <rect class="box side" fill="url(#gd-body)" x={next.x} y={next.y} width={next.w} height={next.h} rx="14" />
  <DrawPicto name={m.none === 'enough' ? 'balance' : 'reassign'} size={tight ? 28 : 40} x={next.x + next.w / 2 - (tight ? 14 : 20)} y={next.y + (tight ? 10 : 30)} />
  <text class="b" x={next.x + next.w / 2} y={next.y + (tight ? 68 : 108)} font-size="24" text-anchor="middle">{verdict[0]}</text>
  <text class="m" x={next.x + next.w / 2} y={next.y + (tight ? 88 : 128)} text-anchor="middle">{verdict[1]}</text>
  {#if shares.length}
    {@const x0 = next.x + 20}
    {@const w0 = next.w - 40}
    {@const said0 = next.y + (tight ? 116 : 164)}
    <text x={x0} y={said0}><tspan class="b">{names}</tspan>, {tn('tboard.split.outOf', m.hot.length, { n: m.hot.length, total: count(m.partitions) })}</text>
    {#each shares as s, i (s.words)}
      {@const yy = said0 + 24 + i * (tight ? 62 : Math.min(110, (H - 218) / 2))}
      <rect class="bar" x={x0} y={yy} width={w0} height="22" rx="6" fill={s.paint} style:stroke={s.stroke} />
      <rect class="under" x={x0} y={yy} width={w0 * s.v!} height="22" rx="6" />
      <rect class="bar bad" x={x0} y={yy} width={w0 * s.v!} height="22" rx="6" fill={tint('bad', 'bed')} />
      <text class="b bad" x={x0} y={yy + 46} font-size="18">{pct(Math.round(s.v! * 100))}</text>
      <text class="m" x={x0 + 56} y={yy + 45}>{fitMiddle(s.words, w0 - 56, '13px sans-serif')}</text>
    {/each}
  {/if}
</g>

<style>
  .flow {
    fill: color-mix(in srgb, var(--muted) 14%, transparent);
  }
  .box {
    stroke: var(--border-strong);
  }
  .box:not(.side) {
    fill: var(--surface);
  }
  .under {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .bar {
    stroke: var(--kept);
    stroke-width: 0.9;
  }
  .bar.bad {
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .plate {
    fill: color-mix(in srgb, var(--surface) 86%, transparent);
  }
  .over text {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .limit {
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .base {
    stroke: var(--border-strong);
  }
  .check {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .check.failed {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .passed {
    fill: color-mix(in srgb, var(--ok) 14%, var(--surface));
    stroke: var(--ok);
    stroke-width: 1.4;
  }
  .missed {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .tick,
  .cross {
    fill: none;
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .tick {
    stroke: var(--ok);
  }
  .cross {
    stroke: var(--bad);
  }
</style>
