<script lang="ts" module>
  // The pieces that the drawings of the Flow tab of a connector share: a plain box, the system outside, who writes, a reader, the legend.
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { TINTS, type Tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import type { Box } from './frame';
  import { FULL_H } from './frame';
  import type { Row } from './table';
  import { blocked } from './facts';
  import { ageSaid, speedSaid } from './say';
  import { delaySaid } from './table';

  const family = () => (typeof document === 'undefined' ? 'sans-serif' : getComputedStyle(document.body).fontFamily);
  export const fit = (text: string, avail: number, size = 13, bold = false) => fitMiddle(text, avail, `${bold ? '600 ' : ''}${size}px ${family()}`);
  export const speed = (v: number | null | undefined, partial?: boolean, short?: boolean) => speedSaid(v, { t, tn }, partial, short);
  export const SYSTEM_PICTO: Record<string, Picto> = { s3: 'disk', elasticsearch: 'messages', database: 'queue', other: 'disk' };
  /** « reads no more » before the delay when it fits: the delay alone is never cut for it. */
  function lateness(r: Row, avail: number): string {
    const age = ageSaid(r, { t, tn });
    const long = t('cflow.draw.stoppedLate', { age });
    return blocked(r) && textWidth(long, `600 13px ${family()}`) <= avail ? long : t('cflow.draw.lateBy', { age });
  }
  export const stopped = (r: Row, members: number | undefined) => members === 0 && blocked(r);
  export { paints, heads, plain, outer, writers, reader, nobody, stop, dashed, ribbon, legend };
  export interface Sign { kind: 'ribbon' | 'waits' | 'stop' | 'unknown' | 'none' | 'words'; tint?: Tint; text: string }
</script>

<!-- What is not read: frank red stripes on a light ground, the same wherever it is said. -->
{#snippet paints()}
  <defs>
    <pattern id="cf-unread" width="9" height="9" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="9" height="9" style:fill="color-mix(in srgb, var(--bad) 14%, var(--panel))" />
      <rect width="4.5" height="9" fill="var(--bad)" />
    </pattern>
  </defs>
{/snippet}

{#snippet heads(items: [number, string][])}
  {#each items as [x, text], i (i)}<text class="m" {x} y="20" font-size="13">{text}</text>{/each}
{/snippet}

{#snippet plain(b: Box, tone?: 'bad' | 'warn' | 'absent', on: boolean = false, paint: string = 'url(#gd-paper)')}
  <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="12" fill={tone === 'bad' ? 'color-mix(in srgb, var(--bad) 7%, var(--panel))' : tone === 'absent' ? 'var(--panel)' : paint}
    stroke={tone === 'bad' ? 'var(--bad)' : tone === 'warn' ? 'var(--warn)' : 'var(--border-strong)'} stroke-width={tone === 'bad' || tone === 'warn' ? 2 : 1.2} stroke-dasharray={tone === 'absent' ? '6 5' : undefined} />
  {#if on}<rect x={b.x + 4} y={b.y + 4} width={b.w - 8} height={b.h - 8} rx="9" fill="none" stroke="var(--accent)" stroke-width="2" />{/if}
{/snippet}

{#snippet writers(b: Box, producers: number | undefined, made: number | null, partial?: boolean)}
  {@const m = b.x + b.w / 2}
  {@const c = b.y + b.h / 2}
  {@render plain(b)}
  <DrawPicto name="net-out" x={m - 19} y={c - 56} size={38} />
  {@const said = producers === undefined ? '' : tn('cflow.fig.producers', producers, { n: count(producers) })}
  {@const two = producers === undefined || textWidth(said, `600 13px ${family()}`) > b.w - 20}
  {#if two}
    <!-- The column is narrow: on two lines, never cut nor against its edges. -->
    <text class="b" x={m} y={c + 6} text-anchor="middle">{producers === undefined ? t('cflow.draw.producers') : count(producers)}</text>
    <text class="m" x={m} y={c + 23} text-anchor="middle">{producers === undefined ? t('cflow.loss.unread') : t('cflow.draw.producers')}</text>
  {:else}
    <text class="b" x={m} y={c + 6} text-anchor="middle">{said}</text>
  {/if}
  <text class="m" x={m} y={c + (two ? 44 : 27)} text-anchor="middle">{fit(speed(made, partial, true), b.w - 8)}</text>
{/snippet}

{#snippet outer(b: Box, picto: Picto, name: string, place: string | undefined, words: string[], bad: boolean)}
  {@const m = b.x + b.w / 2}
  {@const c = b.y + b.h / 2}
  <g><title>{name}{place ? ` : ${place}` : ''}</title>
    {@render plain(b)}
    <DrawPicto name={picto} x={m - 19} y={c - 66} size={38} />
    <text class="b" x={m} y={c} font-size="15" text-anchor="middle">{fit(name, b.w - 10, 15, true)}</text>
    {#if place}<text class="m" x={m} y={c + 20} font-size="12" text-anchor="middle">{fit(place.replace(/^\w+:\/\//, ''), b.w - 14, 12)}</text>{/if}
    {#each words as w, i (i)}<text class={bad ? (i ? 'bad' : 'b bad') : 'm'} x={m} y={c + 45 + i * 18} text-anchor="middle">{fit(w, b.w - 8)}</text>{/each}
  </g>
{/snippet}

{#snippet row(b: Box, y: number, label: string, value: string, tone: 'bad' | 'm' | '', share: number | null, paint: string)}
  <!-- Both bars start after the longer of the two words, whatever the language. -->
  {@const lead = Math.max(66, 24 + Math.max(textWidth(t('cflow.draw.produced'), `13px ${family()}`), textWidth(t('cflow.draw.read'), `13px ${family()}`)))}
  {@const bx = b.x + lead}
  {@const bw = Math.max(20, b.w - lead - 104)}
  <text class="m" x={b.x + 14} y={y + 4.5}>{label}</text>
  <rect x={bx} y={y - 6} width={bw} height="12" rx="3.5" fill={share === null ? 'url(#gd-missing)' : paint} opacity={share === 0 && !paint.includes('unread') ? 0.25 : 1} />
  {#if share !== null && share > 0 && share < 0.98}<rect x={bx + bw * share + 1} y={y - 6} width={bw * (1 - share) - 1} height="12" rx="3.5" fill="url(#cf-unread)" stroke="var(--bad)" stroke-width="0.8" />{/if}
  <text class={tone === 'bad' ? 'b bad' : tone} x={b.x + b.w - 12} y={y + 4.5} text-anchor="end">{value}</text>
{/snippet}

{#snippet reader(b: Box, r: Row, name: string, made: number | null, extra: string | undefined, members: number | undefined, madePartial?: boolean)}
  {@const is = delaySaid(r)}
  {@const halted = stopped(r, members)}
  {@const late = is === 'late'}
  {@const bad = late || halted}
  {@const full = b.h >= FULL_H}
  {@const y0 = full ? b.y + b.h / 2 - (extra && b.h >= FULL_H + 24 ? 48 : 36) : b.y + b.h / 2 - 8}
  {@const say = late && r.oldest !== null ? lateness(r, b.w - 58) : halted ? t('cflow.draw.stopped') : is === 'unknown' ? t('cflow.draw.readUnknown') : is === 'upToDate' ? t('cflow.draw.upToDate') : t('cflow.loss.ageUnknown')}
  <g><title>{name}&nbsp;: {say}</title>
    {@render plain(b, bad ? 'bad' : undefined, r.own, 'var(--panel)')}
    <DrawPicto name={r.own ? 'plug' : 'people'} x={b.x + 13} y={y0 - 11} size={24} />
    <text class="b" x={b.x + 46} y={y0} font-size="15">{fit(name, b.w - 58, 15, true)}</text>
    <text class={bad ? 'b bad' : 'm'} x={b.x + 46} y={y0 + 18}>{fit(say, b.w - 58)}</text>
    {#if full}
      {@render row(b, y0 + 45, t('cflow.draw.produced'), speed(made, madePartial, true), '', made === null ? null : 1, 'url(#gt-produced-chip)')}
      {@render row(b, y0 + 69, t('cflow.draw.read'), blocked(r) ? t('cflow.loss.nothing') : speed(r.read, r.readPartial), bad ? 'bad' : '', r.read === null ? null : !made ? (r.read ? 1 : 0) : Math.min(1, r.read / made), blocked(r) ? 'url(#cf-unread)' : 'url(#gt-read-chip)')}
      {#if extra && b.h >= FULL_H + 24}<text class="m" x={b.x + 14} y={y0 + 98}>{fit(extra, b.w - 24)}</text>{/if}
    {/if}
  </g>
{/snippet}

{#snippet nobody(b: Box, title: string, lines: string[])}
  {@const c = b.x + b.w / 2}
  {@const m = b.y + b.h / 2}
  {@render plain(b, 'absent')}
  {#if b.h >= 120}<DrawPicto name="people" x={c - 13} y={m - 42} size={26} />{/if}
  <text class="b" x={c} y={m + 6} font-size="15" text-anchor="middle">{fit(title, b.w - 10, 15, true)}</text>
  {#each lines as line, i (i)}<text class="m" x={c} y={m + 26 + i * 18} text-anchor="middle">{fit(line, b.w - 10)}</text>{/each}
{/snippet}

<!-- Nothing goes through: the line stops against a bar, then only dashes. -->
{#snippet stop(x0: number, x1: number, y: number, colour: string)}
  {@const m = x0 + (x1 - x0) * 0.42}
  <path d={`M${x0} ${y}H${m - 4}`} stroke={colour} stroke-width="2.5" />
  <path d={`M${m} ${y - 13}v26`} stroke={colour} stroke-width="4" stroke-linecap="round" />
  <path d={`M${m + 7} ${y}H${x1}`} stroke={colour} stroke-width="2" stroke-dasharray="4 5" />
{/snippet}

{#snippet dashed(x0: number, x1: number, y: number)}
  <path d={`M${x0} ${y}H${x1}`} stroke="var(--disk)" stroke-width="2" stroke-dasharray="5 5" />
{/snippet}

{#snippet ribbon(x0: number, x1: number, y: number, w: number, tint: Tint)}
  <DrawFlow points={[{ x: x0, y, w: Math.max(1.4, w) }, { x: x1, y, w: Math.max(1.4, w) }]} {tint} strong />
{/snippet}

{#snippet legend(signs: Sign[], width: number, y: number)}
  {@const wide = signs.map((s) => (s.kind === 'words' ? 0 : 31) + textWidth(s.text, `13px ${family()}`))}
  {@const gap = Math.max(8, Math.min(24, (width - 28 - wide.reduce((a, b) => a + b, 0)) / Math.max(1, signs.length - 1)))}
  <path d={`M0 ${y}H${width}`} stroke="var(--border)" />
  {#each signs as s, i (i)}
    {@const x = 14 + wide.slice(0, i).reduce((a, b) => a + b + gap, 0)}
    <g transform={`translate(${x} ${y + 12})`}>
      {#if s.kind === 'ribbon'}
        <path d="M0 1c10 0 14 3 26 3v7c-12 0-16-3-26-3z" fill="url(#gt-{s.tint ?? 'plain'}-chip)" />
        <path d="M0 1c10 0 14 3 26 3M0 8c12 0 14 3 26 3" fill="none" stroke={TINTS[s.tint ?? 'plain']} stroke-width="0.9" />
      {:else if s.kind === 'waits'}<rect width="24" height="12" rx="3" fill="url(#cf-unread)" stroke="var(--bad)" />
      {:else if s.kind === 'unknown'}<rect width="24" height="12" rx="3" fill="url(#gd-missing)" stroke="var(--disk)" />
      {:else if s.kind === 'stop'}<path d="M0 6h8M16 6h8" stroke="var(--bad)" stroke-width="2" /><path d="M12 -1v14" stroke="var(--bad)" stroke-width="3.5" stroke-linecap="round" />
      {:else if s.kind === 'none'}<path d="M0 6h18" stroke="var(--disk)" stroke-width="2" stroke-dasharray="4 4" /><path d="M21 0v12" stroke="var(--disk)" stroke-width="3" stroke-linecap="round" />{/if}
      <text class="m" x={s.kind === 'words' ? 0 : 31} y="11">{s.text}</text>
    </g>
  {/each}
{/snippet}
