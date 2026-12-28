<script lang="ts">
  // The small drawing of a form in the gallery of the editor: illustrated, several colours, gradients, never a flat fill. `off`: greyed out (the form is refused).
  // An unknown form draws a neutral frame.
  let { form, off = false }: { form: string; off?: boolean } = $props();

  const uid = `fi${Math.random().toString(36).slice(2, 8)}`;
  const heat = [0.2, 0.55, 0.9, 0.4, 0.75, 0.3, 0.95, 0.6, 0.25, 0.8, 0.45, 0.65];
  const tree = [
    { x: 2, y: 2, w: 24, h: 18 },
    { x: 28, y: 2, w: 18, h: 10 },
    { x: 28, y: 14, w: 10, h: 6 },
    { x: 40, y: 14, w: 6, h: 6 },
    { x: 2, y: 22, w: 14, h: 8 },
    { x: 18, y: 22, w: 28, h: 8 },
  ];
</script>

<svg viewBox="0 0 48 32" class:off aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="{uid}-a" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style="stop-color: var(--series-6)" /><stop offset="1" style="stop-color: var(--series-1)" /></linearGradient>
    <linearGradient id="{uid}-b" x1="0" y1="0" x2="1" y2="1"><stop offset="0" style="stop-color: var(--series-2)" /><stop offset="1" style="stop-color: var(--series-5)" /></linearGradient>
    <linearGradient id="{uid}-w" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color: var(--warn)" /><stop offset="1" style="stop-color: var(--bad)" /></linearGradient>
    <linearGradient id="{uid}-g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color: color-mix(in srgb, var(--ok) 60%, white)" /><stop offset="1" style="stop-color: var(--ok)" /></linearGradient>
    <linearGradient id="{uid}-v" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color: color-mix(in srgb, var(--series-4) 55%, transparent)" /><stop offset="1" style="stop-color: color-mix(in srgb, var(--series-4) 0%, transparent)" /></linearGradient>
  </defs>
  {#if form === 'indicator'}
    <text x="3" y="17" class="big" fill="url(#{uid}-b)">42</text>
    <path d="M3 28 12 23 20 26 29 19 37 22 45 15" fill="none" stroke="url(#{uid}-a)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
  {:else if form === 'line'}
    <path d="M2 28 10 20 18 23 28 9 36 16 46 6V30H2Z" fill="url(#{uid}-v)" />
    <path d="M2 28 10 20 18 23 28 9 36 16 46 6" fill="none" stroke="url(#{uid}-a)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" />
    <path d="M23 9h10" stroke="url(#{uid}-w)" stroke-width="2" stroke-linecap="round" />
  {:else if form === 'bars'}
    <rect x="3" y="4" width="40" height="5" rx="2.5" fill="url(#{uid}-a)" />
    <rect x="3" y="13" width="30" height="5" rx="2.5" fill="url(#{uid}-b)" />
    <rect x="3" y="22" width="18" height="5" rx="2.5" fill="url(#{uid}-w)" />
  {:else if form === 'heat'}
    {#each heat as v, i (i)}
      <rect x={3 + (i % 4) * 11} y={3 + Math.floor(i / 4) * 9} width="9" height="7" rx="1.5" fill="url(#{uid}-{v > 0.7 ? 'w' : v > 0.45 ? 'b' : 'a'})" opacity={0.4 + v * 0.6} />
    {/each}
  {:else if form === 'peaks'}
    {#each [[0, 'a'], [1, 'b'], [2, 'w']] as [r, ink] (r)}
      {@const y = 3 + Number(r) * 9.5}
      {#each [0, 1, 2, 3, 4, 5] as c (c)}
        {@const high = c === 1 + Number(r) * 2}
        {@const h = high ? 8 : Math.abs(c - 1 - Number(r) * 2) === 1 ? 5 : 3}
        <rect x={3 + c * 7.2} y={y + 8 - h} width="5.6" height={h} rx="1.2" fill={high ? `url(#${uid}-${ink})` : 'var(--border-strong)'} />
      {/each}
    {/each}
  {:else if form === 'multiples'}
    {#each [0, 1, 2, 3] as i (i)}
      {@const x = 2 + (i % 2) * 23}
      {@const y = 2 + Math.floor(i / 2) * 15}
      <rect {x} {y} width="21" height="13" rx="2" fill="none" stroke="var(--border-strong)" />
      <path d="M{x + 2} {y + 10} {x + 7} {y + 6 + (i % 3) * 2} {x + 12} {y + 9} {x + 19} {y + 3 + (i % 2) * 3}" fill="none" stroke="url(#{uid}-{i % 2 ? 'b' : 'a'})" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
    {/each}
  {:else if form === 'treemap'}
    {#each tree as r, i (i)}
      <rect x={r.x} y={r.y} width={r.w} height={r.h} rx="2" fill="url(#{uid}-{i === 1 ? 'b' : i === 3 ? 'w' : 'a'})" opacity={1 - i * 0.09} />
    {/each}
  {:else if form === 'topology'}
    <path d="M24 9 11 22M24 9 24 22M24 9 37 22" stroke="var(--border-strong)" stroke-width="1.5" fill="none" />
    <circle cx="24" cy="8" r="5" fill="url(#{uid}-b)" />
    {#each [11, 24, 37] as x (x)}
      <rect x={x - 5} y="20" width="10" height="9" rx="2" fill="url(#{uid}-a)" />
    {/each}
  {:else if form === 'saturation'}
    {#each [26, 17, 8] as w, i (i)}
      <rect x="3" y={4 + i * 9} width="36" height="6" rx="3" fill="none" stroke="var(--border-strong)" />
      <rect x="3" y={4 + i * 9} width={w + 6} height="6" rx="3" fill="url(#{uid}-{i === 0 ? 'w' : 'a'})" />
    {/each}
    <path d="M42 2V30" stroke="var(--bad)" stroke-width="1.5" stroke-dasharray="2 2" />
  {:else if form === 'flow'}
    <path d="M4 6C20 6 20 12 44 10V15C22 17 22 12 4 12Z" fill="url(#{uid}-a)" opacity="0.85" />
    <path d="M4 18C20 18 24 26 44 24V29C24 30 20 24 4 24Z" fill="url(#{uid}-b)" opacity="0.85" />
    <rect x="2" y="4" width="3" height="22" rx="1.5" fill="url(#{uid}-w)" />
  {:else if form === 'thread'}
    <path d="M2 16H46" stroke="var(--border-strong)" stroke-width="1.5" />
    <path d="M2 14 9 7 16 11 24 4 32 9 46 5V14Z" fill="url(#{uid}-v)" />
    <path d="M2 14 9 7 16 11 24 4 32 9 46 5" fill="none" stroke="url(#{uid}-a)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
    <path d="M2 18 10 24 18 21 28 28 38 22 46 26V18Z" fill="url(#{uid}-w)" opacity="0.55" />
    <path d="M2 18 10 24 18 21 28 28 38 22 46 26" fill="none" stroke="url(#{uid}-b)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
  {:else if form === 'events'}
    <path d="M4 16H44" stroke="var(--border-strong)" stroke-width="1.5" />
    <circle cx="9" cy="16" r="3.5" fill="url(#{uid}-a)" />
    <circle cx="20" cy="16" r="3.5" fill="url(#{uid}-w)" />
    <circle cx="31" cy="16" r="3.5" fill="url(#{uid}-b)" />
    <circle cx="41" cy="16" r="3.5" fill="url(#{uid}-a)" />
    <path d="M20 12V5M31 12V8" stroke="var(--border-strong)" stroke-width="1.5" stroke-linecap="round" />
  {:else if form === 'cluster_state'}
    {#each [0, 1, 2] as i (i)}
      <rect x={3 + i * 15} y="4" width="12" height="24" rx="2.5" fill="none" stroke="var(--border-strong)" />
      <circle cx={9 + i * 15} cy="10" r="2.5" fill="url(#{uid}-{i === 1 ? 'w' : 'a'})" />
      <rect x={6 + i * 15} y="16" width="6" height="3" rx="1.5" fill="url(#{uid}-b)" />
      <rect x={6 + i * 15} y="21" width="6" height="3" rx="1.5" fill="url(#{uid}-a)" />
    {/each}
  {:else if form === 'partitions'}
    {#each [0, 1, 2] as r (r)}
      {#each [0, 1, 2, 3, 4] as c (c)}
        <circle cx={7 + c * 8.5} cy={7 + r * 9} r="3.2" fill="url(#{uid}-{(r * 5 + c) % 7 === 3 ? 'w' : (r + c) % 2 ? 'b' : 'a'})" />
      {/each}
    {/each}
  {:else if form === 'matrix'}
    {#each [0, 1, 2, 3] as r (r)}
      {#each [0, 1, 2, 3, 4] as c (c)}
        <rect x={3 + c * 8.8} y={2 + r * 7.5} width="7" height="6" rx="1.2" fill="url(#{uid}-{r === c ? 'w' : (r + c) % 2 ? 'b' : 'a'})" opacity={r === c ? 1 : 0.45} />
      {/each}
    {/each}
  {:else if form === 'calendar'}
    <rect x="3" y="4" width="42" height="25" rx="3" fill="none" stroke="var(--border-strong)" />
    <rect x="3" y="4" width="42" height="7" rx="3" fill="url(#{uid}-a)" />
    {#each [0, 1, 2, 3, 4, 5] as i (i)}
      <rect x={7 + (i % 3) * 13} y={14 + Math.floor(i / 3) * 7} width="9" height="5" rx="1.2" fill="url(#{uid}-{i === 4 ? 'w' : i % 2 ? 'b' : 'a'})" opacity={i === 4 ? 1 : 0.6} />
    {/each}
  {:else if form === 'quadrant'}
    <rect x="25" y="3" width="20" height="13" rx="2" fill="url(#{uid}-w)" opacity="0.2" />
    <path d="M4 3V28H45M25 3V28M4 16H45" fill="none" stroke="var(--border-strong)" stroke-width="1.2" stroke-linecap="round" />
    <circle cx="35" cy="8" r="4" fill="url(#{uid}-w)" />
    <circle cx="14" cy="9" r="2.6" fill="url(#{uid}-b)" />
    <circle cx="40" cy="22" r="3" fill="url(#{uid}-a)" />
    <circle cx="19" cy="22" r="4.2" fill="url(#{uid}-a)" opacity="0.85" />
    <circle cx="30" cy="14" r="1.8" fill="url(#{uid}-b)" />
    <circle cx="10" cy="24" r="1.8" fill="url(#{uid}-b)" />
  {:else if form === 'ranking'}
    <path d="M10 5C25 5 23 14 38 14M10 14C25 14 23 5 38 5" fill="none" stroke="url(#{uid}-a)" stroke-width="2" stroke-linecap="round" />
    <path d="M10 23C25 23 23 28 38 28" fill="none" stroke="url(#{uid}-b)" stroke-width="2" stroke-linecap="round" />
    <path d="M10 28C25 28 23 23 38 23" fill="none" stroke="url(#{uid}-w)" stroke-width="2" stroke-linecap="round" />
    {#each [5, 14, 23, 28] as y, i (i)}
      <circle cx="8" cy={y} r="2.6" fill="url(#{uid}-{i === 3 ? 'w' : i % 2 ? 'b' : 'a'})" />
    {/each}
    {#each [5, 14, 23, 28] as y, i (i)}
      <circle cx="40" cy={y} r="2.6" fill="url(#{uid}-{i === 2 ? 'w' : i % 2 ? 'a' : 'b'})" />
    {/each}
  {:else if form === 'beforeafter'}
    <path d="M6 4V28M42 4V28" stroke="var(--border-strong)" stroke-width="1.2" stroke-linecap="round" />
    <path d="M6 8 42 22" stroke="url(#{uid}-w)" stroke-width="2" stroke-linecap="round" />
    <path d="M6 24 42 6" stroke="url(#{uid}-b)" stroke-width="2" stroke-linecap="round" />
    <path d="M6 16 42 12" stroke="url(#{uid}-a)" stroke-width="2" stroke-linecap="round" />
    {#each [8, 24, 16] as y, i (i)}
      <circle cx="6" cy={y} r="2.4" fill="url(#{uid}-{i === 0 ? 'w' : i === 1 ? 'b' : 'a'})" />
    {/each}
    {#each [22, 6, 12] as y, i (i)}
      <circle cx="42" cy={y} r="2.4" fill="url(#{uid}-{i === 0 ? 'w' : i === 1 ? 'b' : 'a'})" />
    {/each}
  {:else if form === 'waterfall'}
    <rect x="3" y="8" width="7" height="20" rx="1.8" fill="url(#{uid}-a)" />
    <rect x="13" y="4" width="6" height="4" rx="1.4" fill="url(#{uid}-b)" />
    <rect x="21" y="4" width="6" height="9" rx="1.4" fill="url(#{uid}-w)" />
    <rect x="29" y="13" width="6" height="5" rx="1.4" fill="url(#{uid}-b)" />
    <rect x="38" y="4" width="7" height="24" rx="1.8" fill="url(#{uid}-a)" />
    <path d="M10 8H13M19 4H21M27 13H29M35 18H38" stroke="var(--border-strong)" stroke-width="1.2" stroke-linecap="round" />
  {:else if form === 'deviation'}
    {#each [0, 1, 2, 3] as r (r)}
      {#each [0, 1, 2, 3, 4, 5] as c (c)}
        {@const k = r * 6 + c}
        {@const hot = k === 8 || k === 9 || k === 20}
        {@const cold = k === 3 || k === 14}
        <rect x={3 + c * 7.3} y={3 + r * 7} width="6" height="5.4" rx="1.2" fill={hot ? `url(#${uid}-w)` : cold ? `url(#${uid}-b)` : 'none'} stroke={hot || cold ? 'none' : 'var(--border-strong)'} opacity={hot || cold ? 1 : 0.7} />
      {/each}
    {/each}
  {:else if form === 'balance'}
    <rect x="2" y="12" width="44" height="8" rx="2" fill="url(#{uid}-v)" />
    {#each [[7, -2], [14, 6], [21, -7]] as g, i (i)}
      <rect x={g[0] - 3} y={g[1] > 0 ? 16 : 16 + g[1]} width="5" height={Math.abs(g[1])} rx="1.2" fill="url(#{uid}-{g[1] > 4 ? 'w' : 'a'})" />
    {/each}
    {#each [[28, 3], [35, -5], [42, 8]] as g, i (i)}
      <rect x={g[0] - 3} y={g[1] > 0 ? 16 : 16 + g[1]} width="5" height={Math.abs(g[1])} rx="1.2" fill="url(#{uid}-{g[1] > 4 ? 'w' : 'b'})" />
    {/each}
    <path d="M2 16H46" stroke="var(--border-strong)" stroke-width="1.3" stroke-dasharray="2.5 2" />
  {:else if form === 'horizon'}
    {#each [0, 1] as r (r)}
      {@const y = 4 + r * 14}
      <rect x="2" {y} width="44" height="12" rx="2" fill="none" stroke="var(--border-strong)" />
      <path d="M3 {y + 11} 3 {y + 7} 12 {y + 5} 20 {y + 8} 30 {y + 2} 38 {y + 6} 45 {y + 4} 45 {y + 11}Z" fill="url(#{uid}-{r ? 'b' : 'a'})" opacity="0.4" />
      <path d="M3 {y + 11} 3 {y + 9} 12 {y + 8} 20 {y + 9.5} 30 {y + 5} 38 {y + 8} 45 {y + 7} 45 {y + 11}Z" fill="url(#{uid}-{r ? 'b' : 'a'})" opacity="0.7" />
      <path d="M22 {y + 11} 26 {y + 8} 30 {y + 8} 34 {y + 11}Z" fill="url(#{uid}-w)" />
    {/each}
  {:else if form === 'cumulative'}
    <path d="M3 29C14 24 22 10 45 4V17C32 19 24 24 3 29Z" fill="url(#{uid}-w)" opacity="0.45" />
    <path d="M3 29C14 24 22 10 45 4" fill="none" stroke="url(#{uid}-a)" stroke-width="2" stroke-linecap="round" />
    <path d="M3 29C24 24 32 19 45 17" fill="none" stroke="url(#{uid}-b)" stroke-width="2" stroke-linecap="round" />
    <path d="M34 8.5V18" stroke="var(--border-strong)" stroke-width="1.2" />
  {:else if form === 'candles'}
    {#each [[7, 16, 19, 27, 30], [16, 9, 12, 20, 24], [25, 3, 5, 13, 16], [34, 4, 7, 16, 21], [43, 12, 15, 22, 27]] as c, i (i)}
      <path d="M{c[0]} {c[1]}V{c[4]}" stroke={i < 3 ? 'var(--bad)' : 'var(--ok)'} stroke-width="1.4" stroke-linecap="round" />
      <rect x={c[0] - 2.6} y={c[2]} width="5.2" height={c[3] - c[2]} rx="1" fill="url(#{uid}-{i < 3 ? 'w' : 'g'})" />
    {/each}
  {:else if form === 'ridges'}
    {#each [[12, 9], [18, 8], [24, 6], [30, 10]] as r, i (i)}
      <path d="M2 {r[0]}C10 {r[0]} 12 {r[0] - 3} 18 {r[0] - 5}S28 {r[0] - r[1]} 34 {r[0] - r[1] + 1}S42 {r[0]} 46 {r[0]}Z" fill="url(#{uid}-{i < 2 ? 'a' : i === 2 ? 'b' : 'w'})" opacity="0.8" />
    {/each}
  {:else if form === 'parallel'}
    <path d="M5 3V29M17.5 3V29M30 3V29M42.5 3V29" stroke="var(--border-strong)" stroke-width="1.4" stroke-linecap="round" />
    <path d="M5 24C11 24 11 20 17.5 20S24 23 30 23 36 18 42.5 18" fill="none" stroke="url(#{uid}-a)" stroke-width="1.8" />
    <path d="M5 19C11 19 11 25 17.5 25S24 18 30 18 36 24 42.5 24" fill="none" stroke="url(#{uid}-b)" stroke-width="1.8" />
    <path d="M5 6C11 6 11 12 17.5 12S24 5 30 5 36 8 42.5 8" fill="none" stroke="url(#{uid}-w)" stroke-width="2.4" />
  {:else if form === 'marimekko'}
    {#each [[2, 20, 10, 7, 9], [23.5, 12, 6, 13, 7], [37, 9, 9, 9, 8]] as c, i (i)}
      <rect x={c[0]} y="2" width={c[1]} height={c[2]} rx="1.2" fill="url(#{uid}-a)" opacity="0.95" />
      <rect x={c[0]} y={3.2 + c[2]} width={c[1]} height={c[3]} rx="1.2" fill="url(#{uid}-b)" opacity="0.85" />
      <rect x={c[0]} y={4.4 + c[2] + c[3]} width={c[1]} height={c[4]} rx="1.2" fill="url(#{uid}-w)" opacity="0.8" />
    {/each}
  {:else}
    <rect x="3" y="3" width="42" height="26" rx="4" fill="none" stroke="var(--border-strong)" stroke-dasharray="3 2" />
  {/if}
</svg>

<style>
  svg {
    display: block;
    width: 100%;
    height: auto;
  }
  svg.off {
    filter: grayscale(1);
    opacity: 0.45;
  }
  .big {
    font-size: var(--t3);
    font-weight: 700;
  }
</style>
