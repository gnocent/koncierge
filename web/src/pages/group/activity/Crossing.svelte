<script lang="ts">
  // What crosses every band: what is to come, now, the beginning and the end of the lag, its last rise. Drawn twice: `under` the bands,
  // the grounds; `over` them, the lines and what they say. The words never cover one another: one near an edge stands on the other side.
  import { textWidth } from '../../../lib/fitText';
  import { TOP } from '../../../lib/groupDay';
  import { t } from '../../../lib/i18n';
  import type { DayFrame } from './frame';
  import { date, hour, span } from './say';

  let { f, part, lost = false, unjudged = false, corner = 0 }: { f: DayFrame; part: 'under' | 'over'; lost?: boolean; unjudged?: boolean; /** The width of what stands over the top right corner. */ corner?: number } = $props();

  const uid = $props.id();
  const y0 = TOP - 24;
  const bottom = $derived(f.h - 28);
  const spell = $derived(f.story.spell);
  // Members not known are not members gone.
  const none = $derived(!f.model.members.length && !lost);
  const xb = $derived(spell?.since === undefined ? null : f.axis.x(spell.since));
  const xt = $derived(spell?.until === undefined ? null : f.axis.x(spell.until));
  const xr = $derived(f.rises === null ? null : f.axis.x(f.rises));

  /** A moment: its hour, with its date once a day has passed. */
  const at = (s: number) => (f.model.now - s < 86_400 ? hour(s) : `${date(s)} ${hour(s)}`);
  // Nobody reads any more, since before the window: the date is what is known.
  const stopped = $derived.by(() => {
    if (!none) return null;
    const last = f.model.rows.map((r) => r.lastAdvance).filter((v): v is number => v !== null);
    const v = last.length ? Math.max(...last) : null;
    return v !== null && v < f.model.win.from ? v : null;
  });

  interface Said { key: string; text: string; x: number; big: boolean; muted: boolean }
  const said = $derived.by(() => {
    const out: Said[] = [];
    const taken: [number, number][] = [];
    /** The first of the places that holds in the drawing and is free; `x`: the left of the words. */
    const place = (key: string, text: string, places: ((w: number) => number)[], big = true, muted = false) => {
      const w = textWidth(text, big ? '600 15px sans-serif' : '13px sans-serif');
      const x = places.map((p) => p(w)).find((a) => a >= 4 && a + w <= f.w - 8 - corner && taken.every(([from, to]) => a + w + 8 <= from || a >= to + 8));
      if (x === undefined) return false;
      taken.push([x, x + w]);
      out.push({ key, text, x, big, muted });
      return true;
    };
    if (f.ahead) {
      const wide = f.w >= 1050 && !f.model.cut;
      const d = f.ahead % 3600 ? span(f.ahead) : `${f.ahead / 3600} h`;
      const short = t(f.model.cut ? 'gactivity.cross.toCome' : 'gactivity.cross.aheadShort', { d });
      // What does not hold beside the field of the corner is said shorter.
      for (const text of [...(wide ? [t('gactivity.cross.ahead', { d })] : []), short, `+${d}`]) if (place('ahead', text, [() => f.x.xn + 10], false, true)) break;
    }
    const left = (x: number) => (w: number) => x - 8 - w;
    const right = (x: number) => () => x + 8;
    if (spell?.since !== undefined && spell.until !== undefined) {
      place('spell', t('gactivity.cross.span', { from: at(spell.since), to: at(spell.until) }), [right(xt!), left(xb!)]);
    } else if (spell?.since !== undefined) {
      place('spell', t(none ? 'gactivity.cross.stopped' : 'gactivity.cross.start', { time: at(spell.since) }), [left(xb!), right(xb!)]);
    } else if (spell?.until !== undefined) {
      place('spell', t('gactivity.cross.since', { time: at(spell.until) }), [right(xt!), left(xt!)]);
    }
    if (stopped !== null && spell?.since === undefined) place('stopped', t('gactivity.cross.stoppedSince', { date: date(stopped), time: hour(stopped) }), [() => f.x.x0], !unjudged, unjudged);
    if (f.rises !== null) place('rises', t('gactivity.cross.rises', { time: at(f.rises) }), [left(xr!), right(xr!)]);
    return out;
  });
  const lines = $derived([xb, xt, xr].filter((x): x is number => x !== null));
</script>

{#if part === 'under'}
  <linearGradient id={`gc-ahead-${uid}`} x1="0" x2="1"><stop offset="0" class="ahead-near" /><stop offset="1" class="ahead-far" /></linearGradient>
  <linearGradient id={`gc-late-${uid}`} x1="0" x2="1"><stop offset="0" class="late-near" /><stop offset="1" class="late-far" /></linearGradient>
  {#if f.ahead}
    <rect x={f.x.xn} y={y0} width={Math.max(0, f.x.x1 - f.x.xn)} height={bottom - y0} fill={`url(#gc-ahead-${uid})`} />
  {/if}
  {#if xb !== null}
    <rect x={xb} y={y0} width={Math.max(0, (xt ?? f.x.xn) - xb)} height={bottom - y0} fill={`url(#gc-late-${uid})`} />
  {/if}
  {#if xr !== null}
    <rect x={xr} y={y0} width={Math.max(0, f.x.xn - xr)} height={bottom - y0} fill={`url(#gc-late-${uid})`} />
  {/if}
{:else}
  <g class="over">
    <line class="now" x1={f.x.xn} x2={f.x.xn} y1={y0} y2={bottom + 4} />
    {#each lines as x, i (i)}
      <line class="mark" x1={x} x2={x} y1={y0} y2={bottom + 4} />
    {/each}
    {#each said as s (s.key)}
      <text class:b={s.big} class:m={s.muted} x={s.x} y={TOP - 11} font-size={s.big ? 15 : 13}>{s.text}</text>
    {/each}
  </g>
{/if}

<style>
  .over {
    pointer-events: none;
  }
  .now {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .ahead-near {
    stop-color: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .ahead-far {
    stop-color: color-mix(in srgb, var(--accent) 3%, var(--surface));
  }
  .late-near {
    stop-color: color-mix(in srgb, var(--bad) 11%, var(--surface));
  }
  .late-far {
    stop-color: color-mix(in srgb, var(--bad) 4%, var(--surface));
  }
</style>
