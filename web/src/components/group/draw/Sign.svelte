<script lang="ts">
  // A sign of the legend of a drawing, painted as in the drawing (`DrawDefs` is in the same card).
  // `paint` alone: a block of that colour. `chip`: a small object of a `tint`, `dashed` when it is awaited or gone; `flow`: a ribbon of a
  // `tint`; `line`: a stroke of a `tint`, `dashed` when it is estimated; `off`: paused; `mark`: a bar across, a place aimed at;
  // `icon`: a pictogram of the drawing. `frame`: an empty one, `dashed` for what is absent or leaves the lot; `shades`: of a `tint`, the darker
  // the more; `rule`: a mark of a threshold; `dot`: a round pill; `ring`: a round mark, `dashed` when it was given up; `rings`: the
  // larger the more; all in a `tone`. `stripe-bad`, `stripe-warn`, `shut`, `unknown`,
  // `expected`: the matters of `DrawDefs`. `day`: a curve over a day, of a `tint`; `under`: what is read, under its line; `strand`: a ribbon
  // that ends on the mark of a consumer group.
  import { TINTS, tint as paintOf, type Tint } from '../../../lib/groupDraw';
  import { t } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import DrawPicto from './DrawPicto.svelte';

  type Kind = 'day' | 'under' | 'strand' | 'paint' | 'read' | 'unread' | 'stuck' | 'missing' | 'scale' | 'ribbon' | 'estimate' | 'chip' | 'flow' | 'line' | 'off' | 'mark' | 'icon' | 'frame' | 'shades' | 'rule' | 'dot' | 'ring' | 'rings' | 'stripe-bad' | 'stripe-warn' | 'shut' | 'unknown' | 'expected';
  type Tone = 'ok' | 'bad' | 'warn' | 'note' | 'mute';
  const TONES: Record<Tone, string> = { ok: 'var(--ok)', bad: 'var(--bad)', warn: 'var(--warn)', note: 'var(--accent)', mute: 'var(--mute)' };

  let { kind = 'paint', paint, tint = 'rackn', dashed = false, small = false, icon, tone = 'mute' }: { tone?: Tone; kind?: Kind; paint?: string; tint?: Tint; dashed?: boolean; /** A chip as narrow as it is high. */ small?: boolean; icon?: Picto } = $props();

  const WIDE: Record<Kind, number> = { day: 24, under: 24, strand: 28, paint: 14, scale: 120, ribbon: 26, estimate: 26, read: 24, unread: 24, stuck: 24, missing: 24, chip: 24, flow: 26, line: 26, off: 24, mark: 6, icon: 16, frame: 24, shades: 30, rule: 6, dot: 12, ring: 12, rings: 22, 'stripe-bad': 24, 'stripe-warn': 24, shut: 24, unknown: 24, expected: 24 };
  const wide = $derived(small && kind === 'chip' ? 12 : WIDE[kind]);
  const high = $derived(kind === 'icon' ? 16 : 12);
</script>

{#if kind === 'scale'}<span class="from">{t('gd.onTime')}</span>{/if}
<svg width={wide} height={high} viewBox="0 0 {wide} {high}" aria-hidden="true" focusable="false">
  {#if kind === 'day'}
    <path d="M0 12V7C5 1 9 2 13 6s8 3 11-1v7z" fill="url(#gd-{tint === 'read' ? 'read-up' : 'produced'})" />
    <path d="M0 7C5 1 9 2 13 6s8 3 11-1" class="crest" stroke={TINTS[tint]} />
  {:else if kind === 'under'}
    <path d="M0 0v5C5 11 9 10 13 6s8-3 11 1V0z" fill="url(#gd-read)" />
    <path d="M0 5C5 11 9 10 13 6s8-3 11 1" class="crest" stroke={TINTS.read} />
  {:else if kind === 'strand'}
    <path d="M0 6H18" class="strand" />
    <rect x="17" y="1" width="10" height="10" rx="3" class="group" />
  {:else if kind === 'estimate'}
    <path d="M0 6H26" class="estimate" />
  {:else if kind === 'ribbon'}
    <path d="M0 1C10 1 14 4 26 4V11C14 11 10 8 0 8Z" class="ribbon" />
  {:else if kind === 'flow'}
    <path d="M0 1C10 1 14 4 26 4V11C14 11 10 8 0 8Z" fill={paintOf(tint, 'flow')} />
  {:else if kind === 'line'}
    <path d="M0 6H26" class="line" stroke={TINTS[tint]} stroke-dasharray={dashed ? '4 3' : undefined} />
  {:else if kind === 'mark'}
    <path d="M3 0V12" class="mark" />
  {:else if kind === 'icon'}
    {#if icon}<DrawPicto name={icon} x={0} y={0} />{/if}
  {:else if kind === 'frame'}
    <rect x="0.8" y="0.8" width="22.4" height="10.4" rx="3" fill="none" stroke={TONES[tone]} stroke-width="1.5" stroke-dasharray={dashed ? '3 2.5' : undefined} />
  {:else if kind === 'shades'}
    {#each [0.22, 0.52, 0.9] as opacity, i (i)}
      <rect x={i * 10.5} y="1" width="9" height="10" rx="2" fill={TINTS[tint]} fill-opacity={opacity} />
    {/each}
  {:else if kind === 'rule'}
    <path d="M3 0V12" class="rule" stroke={TONES[tone]} />
  {:else if kind === 'dot'}
    <circle cx="6" cy="6" r="4.5" fill={TONES[tone]} />
  {:else if kind === 'ring'}
    <circle cx="6" cy="6" r="4.8" fill={tone === 'ok' ? 'url(#gd-ok)' : 'none'} stroke={TONES[tone]} stroke-width="1.5" stroke-dasharray={dashed ? '3 2.5' : undefined} />
  {:else if kind === 'rings'}
    <circle cx="4" cy="6" r="2.6" fill="none" stroke={TONES[tone]} stroke-width="1.4" /><circle cx="15.5" cy="6" r="5" fill="none" stroke={TONES[tone]} stroke-width="1.4" />
  {:else if kind === 'stripe-bad' || kind === 'stripe-warn' || kind === 'shut' || kind === 'unknown' || kind === 'expected'}
    <rect x="0.5" y="0.5" width="23" height="11" rx="3" fill="url(#gd-{kind})" class={kind} />
  {:else if kind === 'chip'}
    <rect x="0.6" y="0.6" width={wide - 1.2} height="10.8" rx="3" fill={dashed ? 'transparent' : paintOf(tint, 'chip')} stroke={TINTS[tint]} stroke-width="1.2" stroke-dasharray={dashed ? '3 2.5' : undefined} />
  {:else if kind === 'read' || kind === 'unread' || kind === 'missing' || kind === 'off'}
    <rect x="0.5" y="0.5" width="23" height="11" rx="3" fill="url(#gd-{kind === 'read' ? 'read-up' : kind})" class={kind} />
  {:else}
    <rect width={wide} height="12" rx="3" fill={paint ?? `url(#gd-${kind})`} />
  {/if}
</svg>

<style>
  svg {
    display: block;
  }
  .from {
    margin-right: var(--s1);
  }
  .crest {
    fill: none;
    stroke-width: 1.5;
  }
  .strand {
    fill: none;
    stroke: color-mix(in srgb, var(--series-2) 45%, transparent);
    stroke-width: 7;
  }
  .group {
    fill: var(--surface);
    stroke: var(--series-2);
    stroke-width: 1.4;
  }
  .estimate {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.6;
    stroke-dasharray: 3 3;
  }
  .line {
    fill: none;
    stroke-width: 1.8;
  }
  .mark {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.8;
  }
  .rule {
    stroke-width: 1.8;
  }
  .stripe-bad {
    stroke: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .stripe-warn,
  .expected {
    stroke: color-mix(in srgb, var(--warn) 65%, var(--surface));
  }
  .shut,
  .unknown {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .ribbon {
    fill: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .read {
    stroke: var(--series-2);
  }
  .unread {
    stroke: var(--bad);
  }
  .missing,
  .off {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
</style>
