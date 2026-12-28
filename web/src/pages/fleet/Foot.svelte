<script lang="ts">
  // Under the rows, in sight while they scroll: the hours of the health bands, the legend and the period. Under the cards and tiles,
  // whose bands have no common axis: the period and the signs they hold (`drawn`), without the hours.
  import TimeMarks from '../../components/group/draw/TimeMarks.svelte';
  import { minutesAt } from '../../lib/localDate';
  import type { FleetItem, FleetSpan } from '../../lib/api/home';
  import { textWidth } from '../../lib/fitText';
  import { friezeAxis } from '../../lib/frieze';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';

  let { items, span, w, drawn, onspan }: { items: FleetItem[]; span: FleetSpan; w: number; drawn?: string[]; onspan: (span: FleetSpan) => void } = $props();

  const top = $derived(drawn ? 14 : 40);

  const period = $derived((span === '7d' ? 7 : 1) * 86_400_000);
  const axisEnd = $derived(items.find((c) => c.levels)?.levels?.to_ms ?? Date.now());
  const axis = $derived.by(() => {
    const to = axisEnd;
    const from = items.find((c) => c.levels)?.levels?.from_ms ?? to - period;
    return friezeAxis({ from, end: to, now: to, a: 26, b: w - 26, offsetMin: minutesAt });
  });
  const HEALTH = ['ok', 'warn', 'bad', 'none'] as const;
  const SIGNS = $derived.by((): { id: string; text: string; short?: string }[] => {
    if (!drawn) {
      return [
        { id: 'produced', text: t('park.legend.produced') }, { id: 'read', text: t('park.legend.read') }, { id: 'broker', text: t('park.legend.broker') },
        { id: 'ok', text: t(span === '7d' ? 'park.legend.ok.7d' : 'park.legend.ok.24h'), short: t('park.legend.ok.short') },
        { id: 'warn', text: t('park.legend.warn') }, { id: 'bad', text: t('park.legend.bad') }, { id: 'none', text: t('park.legend.none') },
      ];
    }
    const flows = (['disk', 'produced', 'read'] as const).filter((id) => drawn.includes(id)).map((id) => ({ id, text: t(`park.legend.${id}`) }));
    // The first sign of health says what the colours are of.
    const health = HEALTH.filter((id) => drawn.includes(id)).map((id, i) => {
      const level = t(id === 'ok' ? 'park.legend.sound' : `park.legend.${id}`);
      return { id, text: i ? level : t(span === '7d' ? 'park.legend.health.7d' : 'park.legend.health.24h', { level }) };
    });
    return [...flows, ...health];
  });
  // Left to right, before the period. A card too narrow for the full words takes shorter ones, closer: no sign is left out for them.
  const lay = (short: boolean) => {
    let x = 14;
    return SIGNS.map((sign) => {
      const { id } = sign, text = (short && sign.short) || sign.text, wide = id === 'produced' || id === 'read' || id === 'disk' ? 24 : 14;
      const at = x, end = at + wide + 6 + Math.ceil(textWidth(text, '13px sans-serif'));
      x = end + (short ? 12 : 20);
      return { id, text, x: at, wide, end };
    });
  };
  const legend = $derived.by(() => {
    const fits = (s: { end: number }) => s.end <= w - 112;
    const full = lay(false);
    return full.every(fits) ? full : lay(true).filter(fits);
  });
  const press = (e: KeyboardEvent, s: FleetSpan) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onspan(s);
  };
</script>

{#if !drawn}<TimeMarks {axis} y={18} />{/if}
{#each legend as s (s.id)}
  {@const y = top}
  {#if s.id === 'produced' || s.id === 'read'}<rect x={s.x} {y} width="24" height="8" fill={tint(s.id, 'flow')} />
  {:else if s.id === 'disk'}<rect class="key broker" x={s.x} {y} width="23" height="9" rx="3" /><rect x={s.x} {y} width="9" height="9" rx="3" fill={tint('kept', 'bed')} />
  {:else if s.id === 'broker'}<rect class="key broker" x={s.x} y={y - 3} width="13" height="14" rx="3" /><rect x={s.x} y={y + 4} width="13" height="7" rx="2" fill={tint('kept', 'bed')} />
  {:else}<rect class="key {s.id}" x={s.x} y={y - 3} width="14" height="12" rx="3" fill={s.id === 'none' ? 'url(#gd-missing)' : undefined} />{/if}
  <text class="m" x={s.x + s.wide + 6} y={y + 8}>{s.text}</text>
{/each}
{#each ['24h', '7d'] as const as s, i (s)}
  <g class="pick" role="button" tabindex="0" aria-pressed={span === s} data-testid={`fleet-span-${s}`} onclick={() => onspan(s)} onkeydown={(e) => press(e, s)}>
    <rect class="period" class:on={span === s} x={w - 104 + i * 45} y={top - 8} width="45" height="24" rx="7" />
    <text class:b={span === s} x={w - 81.5 + i * 45} y={top + 9} text-anchor="middle">{t(`park.span.${s}`)}</text>
  </g>
{/each}

<style>
  .key.broker {
    fill: var(--surface);
    stroke: var(--kept);
  }
  .key.ok {
    fill: color-mix(in srgb, var(--ok) 40%, var(--surface));
  }
  .key.warn {
    fill: color-mix(in srgb, var(--warn) 70%, var(--surface));
  }
  .key.bad {
    fill: var(--bad);
  }
  .key.none {
    stroke: var(--border-strong);
  }
  .period {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .period.on {
    fill: color-mix(in srgb, var(--accent) 14%, var(--surface));
    stroke: var(--accent);
  }
  .pick {
    cursor: pointer;
  }
  .pick:focus-visible .period {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
