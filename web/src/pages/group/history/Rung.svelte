<script lang="ts">
  // Band 3, the alerts from the minute they rang, what somebody did at its hour, and in grey what rings on a broker or a topic it depends on.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitEnd, fitMiddle, textWidth } from '../../../lib/fitText';
  import { about, count, DASH, hour, span, stretch, when } from '../../../lib/groupSay';
  import { t, tk, tn } from '../../../lib/i18n';
  import { pictos, type Picto } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
  import type { HistoryFrame, RungLine } from './frame';
  import { rungBoxes, type RungBox } from './marks';

  let { frame: f, chosen, onpick }: { frame: HistoryFrame; chosen: string | null; onpick: (key: string) => void } = $props();

  const band = $derived(f.bands.alert!);
  const c = $derived(band.y + band.h / 2);
  const font = (bold: boolean) => `${bold ? '600 ' : ''}13px sans-serif`;
  const boxes = $derived(rungBoxes(f, (s, bold) => textWidth(s, font(bold)), (s, avail, bold) => fitEnd(s, avail, font(bold))));
  const change = $derived(f.facts.moment?.change);

  // What the filter hides is not said to be missing.
  const hidden = $derived(!f.told.length && !!(f.facts.rung.length || f.facts.near.length || f.facts.done.some((d) => d.at >= f.facts.since)));

  const sub = $derived.by(() => {
    if (f.facts.unread) return t('ghistoryTab.rung.unread');
    if (hidden) return '';
    // The alerts are kept by the server: known from the first hour collected, though the events may start later.
    if (!f.told.length) return f.model.cut ? t('ghistoryTab.rung.noneSince', { time: hour(f.model.since) }) : t('ghistoryTab.rung.noneIn', { h: about(f.model.now - f.model.since) });
    return f.told.every((l) => l.kind === 'near') ? t('ghistoryTab.rung.onlyNear') : '';
  });

  /** What stands at the right of a line. */
  function beside(l: RungLine): { text: string; bad: boolean; bold: boolean } {
    const { now } = f.model;
    if (l.kind === 'more') return { text: '', bad: false, bold: false };
    if (l.kind !== 'done' && l.episodes) {
      const ringing = l.episodes.filter((v) => v.until === null);
      const n = count(l.episodes.length);
      if (ringing.length) return { text: t('ghistoryTab.rung.timesRings', { n, time: when(Math.min(...ringing.map((v) => v.since)), now) }), bad: l.kind === 'own', bold: l.kind === 'own' };
      return { text: t('ghistoryTab.rung.timesOver', { n, s: stretch(l.rung.since, l.rung.until!, now) }), bad: false, bold: l.kind === 'own' };
    }
    if (l.kind === 'done') {
      const { done } = l;
      const time = when(done.at, now);
      if (change && f.facts.moment && change.mark.key === done.mark.key) {
        const apart = (Math.floor(f.facts.moment.at / 60) - Math.floor(done.at / 60)) * 60;
        if (apart) return { text: t('ghistoryTab.rung.change', { time, d: span(apart) }), bad: false, bold: true };
      }
      return { text: done.by ? t('ghistoryTab.rung.by', { time, by: done.by }) : time, bad: false, bold: true };
    }
    const { rung } = l;
    if (l.kind === 'near') {
      const on = `${tk(`ghistoryTab.rung.on.${rung.on!.kind}`, {}, rung.on!.kind)} ${rung.on!.name}`;
      const text = rung.until === null ? t('ghistoryTab.rung.near', { on, time: when(rung.since, now) }) : t('ghistoryTab.rung.nearOver', { on, s: stretch(rung.since, rung.until, now) });
      return { text, bad: false, bold: false };
    }
    if (rung.until !== null) return { text: stretch(rung.since, rung.until, now), bad: false, bold: true };
    return { text: t('ghistoryTab.rung.rings', { time: when(rung.since, now) }), bad: true, bold: true };
  }

  const full = (l: RungLine, box: RungBox) =>
    l.kind === 'more' ? `${moreSaid(l.n)}. ${t('ghistoryTab.rung.moreTip')}` : `${l.kind !== 'done' && l.rung.long ? `${l.rung.long}. ` : ''}${box.full}, ${beside(l).text}`;
  const moreSaid = (n: number) => tn('ghistoryTab.rung.more', n, { n: count(n) });
  /** The count of the lines not drawn steps aside from the mark of the moment. */
  function moreAt(x: number, said: string): number {
    const at = f.facts.moment ? f.x(f.facts.moment.at) : null;
    return at !== null && at > x - 10 && at < x + textWidth(said, font(true)) + 10 ? at + 14 : x;
  }
  const pictoOf = (l: Exclude<RungLine, { kind: 'more' }>): Picto => {
    if (l.kind === 'done') return l.done.mark.kind === 'note' || l.done.mark.kind === 'declared' ? 'annotation' : 'balance';
    return l.kind === 'own' ? 'bell' : l.rung.on!.kind === 'broker' ? 'broker' : 'queue';
  };
  /** A box open at its right: rounded at its left only. */
  const open = (b: { x0: number; x1: number }, y: number, half: number) => `M${b.x1} ${y - half}H${b.x0 + 5}q-5 0-5 5v${2 * half - 10}q0 5 5 5H${b.x1}`;
</script>

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="gh-alert" x1="0" x2="1"><stop offset="0" class="alert-low" /><stop offset="1" class="alert-high" /></linearGradient>
    <linearGradient id="gh-near" x1="0" x2="1"><stop offset="0" class="near-low" /><stop offset="1" class="near-high" /></linearGradient>
    <linearGradient id="gh-note" x1="0" x2="1"><stop offset="0" class="note-low" /><stop offset="1" class="note-high" /></linearGradient>
  </defs>
</svg>

{#snippet picto(name: Picto, x: number, y: number, size: number)}
  <svg class="picto" {x} {y} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[name]}</svg>
{/snippet}

{@render picto('bell', f.cols.t, c - 12, 24)}
<text class="b" x={f.cols.t + 34} y={sub || f.filtered ? c - 2 : c + 5} font-size="15">{t('ghistoryTab.rung.title')}</text>
{#if sub || f.filtered}<text class="m" x={f.cols.t + 34} y={c + 15}>{f.filtered ? t('ghistoryTab.wholeGroup') : sub}</text>{/if}

{#if f.facts.unread}
  <g use:tip={t('ghistoryTab.table.chronicleUnread')} data-testid="history-rung-unread">
    <rect x={f.cols.a} y={band.y} width={f.cols.b - f.cols.a} height={band.h} fill="url(#gd-missing)" opacity="0.55" />
  </g>
  {#if !f.told.length}
    <text class="b" x={f.cols.v} y={c - 1} font-size="18">{DASH}</text>
    <text class="m" x={f.cols.v} y={c + 17}>{t('ghistoryTab.rung.unread')}</text>
  {/if}
{:else if !f.told.length && !hidden}
  <line class="quiet" x1={f.cols.a} x2={f.cols.b} y1={c} y2={c} />
  <text class="b" x={f.cols.v} y={c - 1} font-size="18">0</text>
  <text class="m" x={f.cols.v} y={c + 17}>{t('ghistoryTab.rung.nothing')}</text>
{/if}

{#each boxes as b, i (i)}
  {@const l = f.told[i]}
  {@const said = beside(l)}
  {@const picked = chosen === b.key || (l.kind !== 'done' && l.kind !== 'more' && !!l.episodes?.some((v) => v.key === chosen))}
  <line class="quiet" x1={f.cols.a} x2={b.line} y1={b.y} y2={b.y} />
  <DrawPick label={full(l, b)} pressed={picked} onpick={() => onpick(b.key)} data-testid="history-rung" data-kind={b.kind}>
    <g use:tip={full(l, b)}>
      {#if l.kind === 'more'}
        {@const many = moreSaid(l.n)}
        {@const x = moreAt(b.nameAt.x, many)}
        <rect class="plate" x={x - 4} y={b.y - 10} width={textWidth(many, font(true)) + 12} height="20" />
        <text class="b" {x} y={b.y + 4.5} data-testid="history-rung-more">{many}</text>
      {:else if l.kind === 'done'}
        <rect class="note" class:near={change?.mark.key === b.key} class:on={picked} x={b.x0} y={b.y - 12} width={b.x1 - b.x0} height="24" rx="5" fill="url(#gh-note)" />
        <line class="tick" x1={b.tick} x2={b.tick} y1={b.y - 15} y2={b.y + 15} />
        {@render picto(pictoOf(l), b.x0 + 9, b.y - 8.5, 17)}
        <text class="b" x={b.nameAt.x} y={b.y + 4.5}>{b.name}</text>
      {:else}
        {@const half = b.kind === 'own' ? 11 : 10}
        {#each [b, ...b.also] as e, j (j)}
          {#if e.open}
            <path class={b.kind} class:on={picked} d={open(e, b.y, half)} fill={`url(#gh-${b.kind === 'own' ? 'alert' : 'near'})`} />
          {:else}
            <rect class={b.kind} class:on={picked} x={e.x0} y={b.y - half} width={e.x1 - e.x0} height={2 * half} rx="5" fill={`url(#gh-${b.kind === 'own' ? 'alert' : 'near'})`} />
          {/if}
        {/each}
        {#if b.x1 - b.x0 > 30}{@render picto(pictoOf(l), b.x0 + 9, b.y - 7.5, 15)}{/if}
        {#if b.plate}<rect class="plate" x={b.plate.x} y={b.y - 9} width={b.plate.w} height="18" />{/if}
        <text class:b={b.kind === 'own'} x={b.nameAt.x} y={b.y + 4.5} text-anchor={b.nameAt.end ? 'end' : 'start'}>{b.name}</text>
      {/if}
    </g>
  </DrawPick>
  {#if b.delay}
    {@const d = b.delay}
    {@const mid = (d.x0 + d.x1) / 2}
    <path class="delay" d={`M${d.x0 + 4} ${b.y}H${d.x1 - 4}M${d.x0 + 4} ${b.y - 5}v10M${d.x1 - 4} ${b.y - 5}v10`} />
    <rect class="plate" x={mid - 24} y={b.y - 9} width="48" height="18" />
    <text class="m" x={mid} y={b.y + 4.5} text-anchor="middle">{span((Math.floor(d.to / 60) - Math.floor(d.from / 60)) * 60)}</text>
  {/if}
  <g use:tip={said.text}>
    <text class:b={said.bold} class:bad={said.bad} x={f.cols.v} y={b.y + 4.5}>{fitMiddle(said.text, f.cols.e - f.cols.v, font(said.bold))}</text>
  </g>
{/each}

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .alert-low {
    stop-color: color-mix(in srgb, var(--bad) 10%, var(--surface));
  }
  .alert-high {
    stop-color: color-mix(in srgb, var(--bad) 38%, var(--surface));
  }
  .near-low {
    stop-color: color-mix(in srgb, var(--muted) 7%, var(--surface));
  }
  .near-high {
    stop-color: color-mix(in srgb, var(--muted) 26%, var(--surface));
  }
  .note-low {
    stop-color: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .note-high {
    stop-color: color-mix(in srgb, var(--accent) 30%, var(--surface));
  }
  .quiet {
    stroke: var(--border-strong);
    stroke-width: 2;
  }
  .own {
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  path.near,
  rect.near:not(.note) {
    stroke: var(--muted);
    stroke-width: 1.3;
  }
  .note {
    stroke: var(--accent);
  }
  .note.near {
    stroke-width: 1.5;
  }
  .on {
    stroke-width: 2.5;
  }
  .tick {
    stroke: var(--accent);
    stroke-width: 3;
  }
  .plate {
    fill: var(--surface);
  }
  .delay {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
