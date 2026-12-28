<script lang="ts">
  // « Un départ, un retour »: the last departure and its return drawn large, second by second, on the 227 px of the right column.
  // A line a member, the two phases numbered above, and what each phase is below.
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { locale, tz } from '../../../lib/format';
  import { span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import type { Zoom } from './detail';

  let { zoom }: { zoom: Zoom } = $props();

  const W = 227;
  const ROW = 24;
  const Y0 = 28;

  const layout = $derived.by(() => {
    const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
    const font = `600 12px ${family}`;
    const full = zoom.rows.map((r) => (r.others ? tn('ghistoryTab.d.otherMembers', r.others) : r.name));
    const room = Math.min(96, Math.max(...full.map((n) => textWidth(n, font))));
    return { x0: Math.ceil(room) + 8, names: full.map((n) => ({ full: n, cut: fitMiddle(n, room, font) })) };
  });
  const x = (s: number) => layout.x0 + ((s - zoom.from) / Math.max(1, zoom.to - zoom.from)) * (W - layout.x0);
  const mid = (a: number, b: number) => (x(a) + x(b)) / 2;
  const clock = (s: number) => new Date(s * 1000).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', second: '2-digit', ...tz() });
  const height = $derived(Y0 + zoom.rows.length * ROW + 18);
  // Two short phases that are far apart in the drawing: their two discs stay apart too.
  const discs = $derived.by(() => {
    const [a, b] = zoom.phases.map((p) => mid(p.from, p.to));
    const second = Math.min(W - 9, Math.max(b, a + 19));
    return [Math.min(a, second - 19), second];
  });
  const away = $derived(zoom.phases[0].from);
</script>

{#snippet bars(list: [number, number][], y: number, paint: string)}
  {#each list as [a, b], j (j)}
    <rect x={x(a)} {y} width={Math.max(2, x(b) - x(a) - 1.5)} height="17" rx="3" fill={paint} />
  {/each}
{/snippet}

<svg width={W} height={height} viewBox="0 0 {W} {height}" role="img" aria-label={t('ghistoryTab.d.zoomAlt')} data-testid="group-history-zoom" font-size="12">
  {#each zoom.phases as p, i (i)}
    <path class="bracket" d="M{x(p.from) + 0.7} {Y0 - 4}v-6H{Math.max(x(p.to) - 1.5, x(p.from) + 2)}v6" />
    <circle class="num" cx={discs[i]} cy={Y0 - 14} r="8.5" />
    <text class="strong" x={discs[i]} y={Y0 - 9.7} text-anchor="middle">{i + 1}</text>
  {/each}
  {#each zoom.rows as r, i (i)}
    {@const y = Y0 + i * ROW}
    <g use:tip={layout.names[i].cut === layout.names[i].full ? '' : layout.names[i].full}>
      <text class:strong={r.gone} x="0" y={y + 13}>{layout.names[i].cut}</text>
      {@render bars(r.reading, y, 'url(#gd-ok)')}
      {@render bars(r.stopped, y, 'url(#gd-stuck)')}
      {#each r.absent as [a, b], j (j)}
        <path class="away" d="M{x(a)} {y + 8.5}H{x(b) - 1.5}" />
        {@const c = Math.min(W - 24, Math.max(mid(a === away ? a : away, b), layout.x0 + 22))}
        <rect class="plate" x={c - 22} {y} width="44" height="17" rx="3" />
        <text class="bad" x={c} y={y + 13} text-anchor="middle">{t('ghistoryTab.d.absent')}</text>
      {/each}
    </g>
  {/each}
  <text class="m" x={layout.x0} y={height - 7}>{clock(zoom.from)}</text>
  <text class="m" x={W} y={height - 7} text-anchor="end">{clock(zoom.to)}</text>
</svg>
<ol>
  <li><i>1</i>{t('ghistoryTab.d.phase.shared', { d: span(zoom.phases[0].s) })}</li>
  <li><i>2</i>{t('ghistoryTab.d.phase.back', { d: span(zoom.phases[1].s) })}</li>
</ol>

<style>
  svg {
    display: block;
  }
  text {
    fill: var(--text);
  }
  .strong {
    font-weight: 600;
  }
  .m {
    fill: var(--muted);
  }
  .bad {
    fill: var(--bad-ink);
  }
  .bracket {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.4;
  }
  .num {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1.4;
  }
  .away {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .plate {
    fill: var(--surface);
  }
  ol {
    list-style: none;
    margin: var(--s2) 0;
    padding: 0;
  }
  li {
    display: flex;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  i {
    flex: none;
    width: 17px;
    height: 17px;
    border: 1.4px solid var(--border-strong);
    border-radius: 50%;
    font-size: var(--t1);
    font-weight: 600;
    line-height: 15px;
    text-align: center;
  }
</style>
