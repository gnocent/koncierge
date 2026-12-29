<script lang="ts" module>
  import { MORE_AFTER } from './batches';
  const ROW = 44;
  /** The rows closer together, when there are more topics than the card can hold. */
  const TIGHT = 30;
  const TOP = 70;
  const DETAIL = 326;
  /** The least height of the detail, and what stands around it: its gap, the foot. */
  const LEAST = 232;
  const AROUND = 13 + 36;
  /** The least height the drawing needs: two topics, the detail and the foot. */
  export const batchesHeight = (n: number): number => TOP + Math.min(n, 2) * ROW + LEAST + AROUND;
</script>

<script lang="ts">
  // Topics, axis Lots: the topics to regroup, the most work spared first, and for the one chosen what the brokers receive today and if
  // the lots were full: two conveyor belts that carry the same messages, the gain and the wait to fill a lot. A crate is a lot, a square a message.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, written } from '../../../lib/format';
  import { count } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { Batching, BatchState, BatchTopic } from '../../../lib/api/writes';
  import { aimed, attente, breakName, captionKey, conveyors, FULL_WINDOW_S, gainOf, gainRounded, sliceSaid, sparedPercent, squareOf, waitKeys } from './batches';
  import Conveyor from './Conveyor.svelte';
  import Crate from './Crate.svelte';

  let { batching, list, chosen, little, nothing, filtered, stale, onpick, onmore, w, h }: { batching: Batching; list: BatchTopic[]; chosen: string | undefined; little: number; nothing: BatchState; filtered: boolean; stale: string | undefined; onpick: (topic: string) => void; onmore: () => void; w: number; h: number } = $props();

  // The columns and boxes at the width of the card (971 px of it at 1280 of screen, 1131 at 1440).
  const c = $derived(w < 1100 ? { lot: 262, bar: 436, bw: 216, plein: 690, g: 156, d: 206, trou: 26 } : { lot: 330, bar: 515, bw: 280 + (w - 1131) * 0.6, plein: w - 296, g: 180, d: 247, trou: 40 });
  // The rows that fit above the detail and the foot, closer together when they are too many; the others are behind « n others », which leads to the table.
  const room = $derived(h - TOP - LEAST - AROUND);
  const row = $derived(list.length * ROW <= room ? ROW : TIGHT);
  const shown = $derived(list.slice(0, Math.max(2, Math.min(MORE_AFTER, Math.floor(room / row)))));
  // What a row holds, from its top: its text, and what is centred on it.
  const ty = $derived(row / 2 + 3.5);
  const mid = $derived(row / 2 - 1);
  const crate = $derived(row === ROW ? 26 : 22);
  const others = $derived(list.length - shown.length);
  const top = $derived(Math.max(1, ...list.map((x) => x.lots)));
  const topic = $derived(list.find((x) => x.topic === chosen));
  const rowsEnd = $derived(TOP + shown.length * row);
  const y = $derived(rowsEnd + 13);
  const footY = $derived(h - 16);
  const dh = $derived(Math.min(DETAIL + 120, Math.max(LEAST, footY - 20 - y)));
  const tight = $derived(dh < 300);
  const title = $derived(tight ? 38 : 44);
  const k = $derived(dh / DETAIL);
  const squat = $derived(dh < 260);
  // The lines of the gain box: closer together in a short detail.
  const O0 = $derived(tight ? { sub: 58, l1: 90, r1: 96, l2: 130, r2: 136, line: 168, pic: 178, w1: 192, w2: 208, w3: 223 } : { sub: 66, l1: 104, r1: 111, l2: 152, r2: 159, line: 206, pic: 226, w1: 240, w2: 258, w3: 275 });
  // A tall detail spreads the lines of the gain box; the three lines of the wait stay together.
  const O = $derived.by(() => {
    const more = Math.max(0, dh - 300);
    const down = (v: number, part: number) => v + Math.round(more * part);
    return { sub: O0.sub, l1: down(O0.l1, 0.12), r1: down(O0.r1, 0.12), l2: down(O0.l2, 0.24), r2: down(O0.r2, 0.24), line: down(O0.line, 0.36), pic: down(O0.pic, 0.42), w1: down(O0.w1, 0.42), w2: down(O0.w2, 0.42), w3: down(O0.w3, 0.42) };
  });
  const minutes = $derived(Math.max(1, Math.round((batching.window_s ?? 0) / 60)));
  const short = $derived(batching.window_s !== undefined && batching.window_s < FULL_WINDOW_S);

  const nb = '\u00a0';
  const rate = (v: number) => t('tboard.lots.perSecond', { v: written(v, v < 10 ? 1 : 0) });
  const times = (g: number) => t('tboard.lots.times', { x: written(gainRounded(g), g < 3 ? 1 : 0) });
  const par = (x: BatchTopic) => x.messages_per_lot ?? 0;
  const mpl = (x: BatchTopic) => written(par(x), par(x) % 1 ? 1 : 0);
  const msgsOf = (x: BatchTopic) => (par(x) > 1 ? t('tboard.lots.msgsOf.other', { n: mpl(x), of: x.target_messages ?? '' }) : t('tboard.lots.msgsOf.one', { n: mpl(x), of: x.target_messages ?? '' }));
  const fit = (s: string, avail: number, font = '600 13px system-ui') => fitMiddle(s, avail, font);
  const lines = (s: string, avail: number, font = '600 13px system-ui') => breakName(s, (x) => textWidth(x, font) <= avail, (x) => fitMiddle(x, avail, font));

  // The detail: three boxes, the topic, the two belts, the gain.
  const xm = $derived(14 + c.g + c.trou);
  const wm = $derived(w - 28 - c.g - c.d - 2 * c.trou);
  const xd = $derived(xm + wm + c.trou);
  const mg = $derived(14 + c.g / 2);
  const md = $derived(xd + c.d / 2);
  // The topic, in the middle of its box: its pictogram, its name, three figures.
  const names = $derived(topic ? lines(topic.topic, c.g - 16) : []);
  const card = $derived(y + (dh - 134 - (names.length - 1) * 16) / 2);
  const says = $derived(card + 92 + (names.length - 1) * 16);
  const belts = $derived(topic ? conveyors(topic) : undefined);
  const bx = $derived(xm + 16);
  const bw = $derived(wm - 69);
  // The crates grow with a detail that is tall.
  const cc = $derived(Math.min(squat ? 36 : Math.min(96, Math.max(46, Math.floor((dh - 200) / 2))), Math.floor((bw - 6) / 10) - 6));
  // Where the second belt starts: closer to the first in a short detail.
  const b2 = $derived(squat ? dh - 96 : Math.max(cc + 128, Math.min(180, Math.max(150, dh - 93))));
  const gap = $derived(Math.max(2, Math.min(18, (bw - 8 - 10 * cc) / 9)));
  const slice = $derived(belts ? sliceSaid(belts.ms) : undefined);
  const g = $derived(topic ? gainOf(topic) : undefined);
  const plein = $derived(topic?.target_messages ?? 1);
  const X = $derived(xd + 20);
  const larg = $derived(c.d - 40);
  const flux = (x0: number, x1: number, a0: number, b0: number, a1: number, b1: number) => `M${x0} ${a0}C${x0 + c.trou / 2} ${a0} ${x1 - c.trou / 2} ${a1} ${x1} ${a1}V${b1}C${x1 - c.trou / 2} ${b1} ${x0 + c.trou / 2} ${b0} ${x0} ${b0}Z`;
  const waitWords = $derived(topic ? waitKeys(topic) : undefined);
  // The cluster as a whole is said only when no filter narrows it: the share is that of all the topics to regroup.
  const spared = $derived(filtered ? undefined : sparedPercent(batching));
  const waitS = $derived(topic?.wait_ms !== undefined ? attente(topic.wait_ms) : undefined);
  const caption = $derived.by(() => {
    const a = topic ? aimed(topic) : undefined;
    if (!topic || !a) return '';
    const v = { size: bytes(a.bytes).replace(' ', nb), n: a.messages, b: bytes(topic.message_bytes).replace(' ', nb) };
    return tn(captionKey(topic, a), a.messages, v);
  });
  const key = (e: KeyboardEvent, go: () => void) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    e.stopPropagation();
    go();
  };
</script>

<g data-testid="org-batches">
  <defs>
    <linearGradient id="lt-copies" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.44" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.72" /></linearGradient>
    <linearGradient id="lt-reponse" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.7" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.95" /></linearGradient>
    <linearGradient id="lt-warn" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--warn)" stop-opacity="0.34" /><stop offset="1" stop-color="var(--warn)" stop-opacity="0.72" /></linearGradient>
    <linearGradient id="lt-gris" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--disk)" stop-opacity="0.18" /><stop offset="1" stop-color="var(--disk)" stop-opacity="0.46" /></linearGradient>
    <linearGradient id="lt-bleu" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity="0.12" /><stop offset="1" stop-color="var(--series-1)" stop-opacity="0.46" /></linearGradient>
    <linearGradient id="lt-papier" x1="0" x2="1"><stop offset="0" stop-color="var(--surface)" /><stop offset="1" stop-color="var(--surface-2)" /></linearGradient>
    <linearGradient id="lt-corps" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="color-mix(in srgb, var(--accent) 9%, var(--surface))" /><stop offset="0.3" stop-color="var(--surface)" /><stop offset="1" stop-color="color-mix(in srgb, var(--accent) 5%, var(--surface))" /></linearGradient>
  </defs>

  {#if list.length === 0}
    <circle cx="23" cy="22" r="8" fill="none" stroke="var(--ok)" stroke-width="1.4" />
    <path d="M19 22.5l3 3 5.5-6" fill="none" stroke="var(--ok)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
    <text class="b" x="40" y="27" data-testid="batches-none">{nothing === 'little' ? t('tboard.lots.todo.little') : nothing === 'few' ? t('tboard.lots.noneFew') : t('tboard.lots.none')}</text>
  {:else}
    <text class="m" x="14" y="27"><tspan class="b t">{tn('tboard.lots.head', list.length, { n: count(list.length) })}</tspan> {spared === undefined ? t('tboard.lots.headTail') : (batching?.partial ? tn('tboard.lots.headSparedRead', batching.judged ?? 0, { p: spared, n: batching.judged ?? 0 }) : t('tboard.lots.headSpared', { p: spared }))}</text>
    {#if others > 0}
      <text class="more" x={w - 14} y="56" text-anchor="end" role="button" tabindex="0" aria-label={tn('tboard.lots.more', others, { n: count(others) })} data-testid="batches-more" onclick={(e) => { e.stopPropagation(); onmore(); }} onkeydown={(e) => key(e, onmore)}>{tn('tboard.lots.more', others, { n: count(others) })} →</text>
    {/if}
    {#each [[14, t('tboard.lots.col.topic')], [c.lot, t('tboard.lots.col.lot')], [c.bar, t('tboard.lots.col.rate')], [c.plein, t('tboard.lots.col.full')]] as [cx, label] (cx)}
      <text class="m" x={cx} y="56">{label}</text>
    {/each}
    <g data-anchor="lots-liste">
    {#each shown as x, i (x.topic)}
      {@const ry = TOP + i * row}
      {@const name = row === ROW ? lines(x.topic, c.lot - 40 - 12) : [fit(x.topic, c.lot - 40 - 12)]}
      {@const on = x === topic}
      {@const gain = gainOf(x)}
      {@const bar = c.bw * (x.lots / top)}
      {@const aim = c.bw * ((x.target_lots ?? 0) / top)}
      <g class="line" class:on role="button" tabindex="0" aria-pressed={on} aria-label={x.topic} data-testid="batches-line-{x.topic}" aria-current={on ? 'true' : undefined} onclick={(e) => { e.stopPropagation(); onpick(x.topic); }} onkeydown={(e) => key(e, () => onpick(x.topic))}>
        {#if i}<path d="M14 {ry - 1}H{w - 14}" stroke="var(--border)" />{/if}
        <rect class="hit" x="7" y={ry} width={w - 14} height={row - 2} rx="8" fill={on ? 'color-mix(in srgb, var(--accent) 5%, transparent)' : 'transparent'} stroke={on ? 'var(--accent)' : 'none'} stroke-width="2" />
        <DrawPicto name="messages" x={16} y={ry + mid - 8} size={16} />
        {#each name as part, j (j)}
          <text class="b" x="40" y={ry + (name.length > 1 ? 18 + j * 14 : ty)} font-size={name.length > 1 ? 12 : undefined}>{part}<title>{x.topic}</title></text>
        {/each}
        <Crate x={c.lot + (26 - crate) / 2} y={ry + mid - crate / 2} c={crate} n={par(x)} plein={x.target_messages ?? 1} amber />
        <text x={c.lot + 34} y={ry + ty}>{msgsOf(x)}</text>
        <rect x={c.bar} y={ry + mid - 7} width={Math.max(2, bar)} height="14" rx="3" fill="url(#lt-warn)" stroke="var(--warn)" stroke-width="1" />
        {#if x.target_lots !== undefined}
          <rect x={c.bar} y={ry + mid - 7} width={Math.max(1.5, aim)} height="14" rx={Math.min(3, aim / 2)} fill="var(--surface)" />
          <rect x={c.bar} y={ry + mid - 7} width={Math.max(1.5, aim)} height="14" rx={Math.min(3, aim / 2)} fill="url(#lt-reponse)" stroke="var(--series-1)" stroke-width="1" />
        {/if}
        <rect x={c.plein} y={ry + mid - 11} width="58" height="22" rx="5" fill="url(#lt-bleu)" stroke="var(--series-1)" />
        <text class="b" x={c.plein + 29} y={ry + ty} text-anchor="middle">{rate(x.lots)}</text>
        {#if x.target_lots !== undefined}
          <path d="M{c.plein + 66} {ry + mid}h22m-5-4 5 4-5 4" fill="none" stroke="var(--accent)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
          <rect x={c.plein + 98} y={ry + mid - 11} width="58" height="22" rx="5" fill="url(#lt-bleu)" stroke="var(--series-1)" stroke-width="2" />
          <text class="b" x={c.plein + 127} y={ry + ty} text-anchor="middle">{rate(x.target_lots)}</text>
        {/if}
        {#if gain !== undefined}<text class="b" x={c.plein + 172} y={ry + ty}>{times(gain)}</text>{/if}
      </g>
    {/each}
    </g>

    {#if topic}
      <path d={flux(14 + c.g, xm, y + 93 * k, y + 233 * k, y + 60 * k, y + 180 * k)} fill="var(--border)" opacity="0.7" />
      <path d={flux(xm + wm, xd, y + 60 * k, y + 180 * k, y + 93 * k, y + 213 * k)} fill="var(--border)" opacity="0.7" />
      <rect x="14" {y} width={c.g} height={dh} rx="10" fill="url(#lt-papier)" stroke="var(--border-strong)" />
      <rect data-anchor="lots-tapis" x={xm} {y} width={wm} height={dh} rx="10" fill="var(--surface)" stroke="var(--border-strong)" />
      <rect data-anchor="lots-gain" x={xd} {y} width={c.d} height={dh} rx="10" fill="url(#lt-corps)" stroke="var(--border-strong)" />
      <g data-testid="batches-detail" data-topic={topic.topic}>
        <DrawPicto name="messages" x={mg - 22} y={card} size={44} />
        {#each names as part, j (j)}
          <text class="b" x={mg} y={card + 66 + j * 16} text-anchor="middle">{part}<title>{topic.topic}</title></text>
        {/each}
        <text class="m" x={mg} y={says} text-anchor="middle">{t('tboard.lots.msgPerSecond', { v: written(topic.messages, 0) })}</text>
        {#if topic.message_bytes !== undefined}<text class="m" x={mg} y={says + 19} text-anchor="middle">{t('tboard.lots.perMessage', { b: bytes(topic.message_bytes) })}</text>{/if}
        <text class="m" x={mg} y={says + 38} text-anchor="middle">{tn('tboard.lots.partitions', topic.partitions, { n: topic.partitions })}</text>

        {#if belts && slice}
          <text class="b" x={bx} y={y + 26}>{slice.unit === 's' && slice.v === 1 ? t('tboard.lots.everySecond') : t('tboard.lots.every', { d: `${written(slice.v, slice.v % 1 ? 1 : 0)}${nb}${slice.unit}` })}</text>
          <text class="b" font-size="15" x={bx} y={y + 64}>{t('tboard.lots.today')}</text>
          <text class="m" x={bx + 96} y={y + 64}>{tn('tboard.lots.count', belts.today.length, { n: belts.today.length, m: belts.total })}</text>
          <Conveyor testid="batches-belt-today" x={bx} y={y + 76} w={bw} crates={belts.today} {plein} c={cc} {gap} amber />
          <text class="b" font-size="15" x={bx} y={y + b2 + 4}>{t('tboard.lots.full')}</text>
          <text class="m" x={bx + 62} y={y + b2 + 4}>{tn('tboard.lots.fullCount', belts.full.length, { n: belts.full.length, m: belts.total })}</text>
          <Conveyor testid="batches-belt-full" x={bx} y={y + b2 + 16} w={bw} crates={belts.full} {plein} c={cc} {gap} />
        {/if}
        <text class="m" font-size="12" x={bx} y={y + dh - 14} data-testid="batches-caption">{fit(caption, bw + 40, '12px system-ui')}</text>

        {#if g !== undefined}
          <text class="huge" font-size="24" x={md} y={y + title} text-anchor="middle" data-testid="batches-gain">{times(g)}</text>
          <text class="m" x={md} y={y + O.sub} text-anchor="middle">{t('tboard.lots.gainOf')}</text>
          <text class="m" x={X} y={y + O.l1}>{t('tboard.lots.today')}</text>
          <text class="b" x={X + larg} y={y + O.l1} text-anchor="end">{rate(topic.lots)}</text>
          <rect x={X} y={y + O.r1} width={larg} height="16" rx="4" fill="url(#lt-warn)" stroke="var(--warn)" />
          {#if topic.target_lots !== undefined}
            <text class="m" x={X} y={y + O.l2}>{t('tboard.lots.full')}</text>
            <text class="b" x={X + larg} y={y + O.l2} text-anchor="end">{rate(topic.target_lots)}</text>
            <rect x={X} y={y + O.r2} width={larg} height="16" rx="4" fill="var(--border)" opacity="0.45" />
            <rect x={X} y={y + O.r2} width={larg / g} height="16" rx="4" fill="url(#lt-reponse)" stroke="var(--series-1)" />
          {/if}
        {/if}
        {#if waitS !== undefined}
          <path d="M{X} {y + O.line}H{X + larg}" stroke="var(--border)" />
          <DrawPicto name="stopwatch" x={X} y={y + O.pic} size={26} />
          <text class="b" x={X + 36} y={y + O.w1} data-testid="batches-wait">{t('tboard.lots.waitFigure', { s: written(waitS, waitS < 1 ? 2 : 1) })}</text>
          <text class="m" x={X + 36} y={y + O.w2}>{t('tboard.lots.waitFor')}</text>
          <text class="m" x={X + 36} y={y + O.w3}>{t(waitWords?.in ?? 'tboard.lots.waitIn')}</text>
        {/if}
      </g>
    {/if}
  {/if}

  {#if stale}<text class="warn" x={w - 14} y="27" text-anchor="end" data-testid="batches-stale">{stale}</text>
  {:else if short}<text class="m" x={w - 14} y="27" text-anchor="end" data-testid="batches-window">{batching.window_s! < 60 ? t('tboard.lots.windowShort') : tn('tboard.lots.window', minutes, { n: minutes })}</text>{/if}
  {#if little > 0}
    <circle cx="22" cy={footY - 4.5} r="7.5" fill="color-mix(in srgb, var(--ok) 12%, var(--surface))" stroke="var(--ok)" stroke-width="1.4" />
    <path d="M18.6 {footY - 4.2}l2.4 2.4l4.4 -4.8" fill="none" stroke="var(--ok)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
    <text class="m" x="38" y={footY} data-testid="batches-little">{tn(list.length ? 'tboard.lots.little' : 'tboard.lots.judged', little, { n: count(little) })}</text>
  {/if}
  {#if topic?.target_messages && list.length}<text class="m" x={w - 14} y={footY} text-anchor="end">{squareOf(topic.target_messages) > 1 ? t('tboard.lots.square.other', { n: squareOf(topic.target_messages) }) : t('tboard.lots.square.one')}</text>{/if}
</g>

<style>
  text {
    fill: var(--text);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
  .m .t {
    fill: var(--text);
  }
  .warn {
    fill: var(--warn-ink);
    font-weight: 600;
  }
  .huge {
    font-weight: 600;
  }
  .line {
    cursor: pointer;
  }
  .line:focus-visible {
    outline: none;
  }
  .line:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .more:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .more {
    fill: var(--accent);
    cursor: pointer;
    font-weight: 600;
  }
</style>
