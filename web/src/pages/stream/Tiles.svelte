<script lang="ts">
  // The five checks of an application, drawn: each element it looked at with its sign, and what is wrong in two lines. The checks that were
  // not judged share one hatched box. The judgement is `health.ts`; this file only draws it.
  import Barrel from '../../components/streams/Barrel.svelte';
  import Seat from '../../components/streams/Seat.svelte';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t, tn, type Key } from '../../lib/i18n';
  import { health, shares, type Check, type Item } from './health';

  let { app }: { app: StreamApp } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = (size: number, bold: boolean) => `${bold ? '600 ' : ''}${size}px ${family}`;
  const fit = (text: string, room: number, size = 13, bold = false) => fitMiddle(text, room, font(size, bold));

  const judged = $derived(health(app, { t, tn }));
  /** The checks at the head that have no level: named once, in one box. */
  const waiting = $derived.by(() => {
    const n = judged.checks.findIndex((c) => c.level !== null || c.say.length || c.id === 'instances');
    return judged.checks.slice(0, n);
  });
  const shown = $derived(judged.checks.slice(waiting.length));

  const GAP = 10;
  const H = 142;
  const PAD = 14;
  const name = (c: Check, room: number) => {
    const full = t(`sapp.health.${c.id}` as Key);
    const short = c.id === 'compaction' || c.id === 'purge' ? t(`sapp.health.${c.id}.short` as Key) : full;
    return textWidth(full, font(15, true)) <= room ? full : fit(short, room, 15, true);
  };

  /** The width the words of a check take. */
  const need = (c: Check) => Math.ceil(Math.max(0, ...c.say.map((s, j) => textWidth(s, font(13, !j && c.level !== 'ok')) + PAD * 1.5 + 1)));

  /** Those in fault first, then those not measured. */
  const rank = (i: Item) => (i.unknown ? 1 : i.ok ? 2 : 0);

  /** Past one row of drawings, a small square per element, those in fault first, on four rows at most. */
  function squares(items: Item[], w: number) {
    const cols = Math.max(1, Math.floor((w - 26) / 13));
    const sorted = [...items].sort((a, b) => rank(a) - rank(b));
    const cut = sorted.length > cols * 4 ? cols * 4 - 3 : sorted.length;
    return { cols, list: sorted.slice(0, cut), more: sorted.length - cut };
  }
</script>

{#snippet sign(x: number, y: number, ok: boolean, unknown?: boolean)}
  <circle class={unknown ? 'unsure' : ok ? 'yes' : 'no'} cx={x} cy={y} r="6" />
  <path class="mark" d={unknown ? `M${x - 3} ${y}h6` : ok ? `M${x - 2.9} ${y}l2.2 2.4l3.7 -4.8` : `M${x - 2.3} ${y - 2.3}l4.6 4.6m0 -4.6l-4.6 4.6`} />
{/snippet}

{#snippet element(c: Check, it: Item, cx: number, y: number)}
  {#if c.id === 'copies'}
    {#each [2, 1, 0] as k (k)}
      {#if it.copies === null}
        {#if k === 0}<Barrel x={cx - 9} base={y + 38} w={17} h={32} part={null} />{/if}
      {:else if k < (it.copies ?? 0)}
        <Barrel x={cx - 9 + (k - 1) * 7} base={y + 38 - k * 2} w={17} h={32 - k * 2} part={0.62} red={it.copies === 1} />
      {:else if it.copies === 1}
        <rect class="ghost" x={cx - 9 + (k - 1) * 7} y={y + 8 - k * 2} width="17" height="28" rx="5" />
      {/if}
    {/each}
  {:else if c.id === 'compaction'}
    {#each [0, 1, 2] as k (k)}
      {@const h = it.ok ? [8, 13, 26][k] : 26}
      <rect class={it.ok ? 'bar' : 'raw'} x={cx - 16 + k * 11} y={y + 36 - h} width="9" height={h} rx="2.5" fill={it.ok ? 'url(#s-store)' : 'url(#gd-late)'} />
    {/each}
  {:else if c.id === 'purge'}
    <rect class="pipe" x={cx - 19} y={y + 12} width="38" height="18" rx="6" />
    <rect x={it.ok ? cx + 7 : cx - 18} y={y + 13} width={it.ok ? 11 : 36} height="16" rx="5" fill={it.ok ? 'url(#s-store)' : 'url(#gd-late)'} />
    {#if !it.ok}<rect class="stop" x={cx - 22} y={y + 8} width="3.5" height="26" rx="1.5" />{/if}
  {:else if c.id === 'reader'}
    {#if it.ok}
      <Pic name="people" x={cx - 14} y={y + 6} size={28} />
    {:else}
      <Pic name="people" x={cx - 24} y={y + 8} size={24} />
      <Pic name="people" x={cx + 1} y={y + 8} size={24} />
    {/if}
  {:else}
    <Seat x={cx - 14} y={y + 5} size={28} here={!it.gone} />
  {/if}
{/snippet}

{#snippet body(c: Check, x: number, y: number, w: number)}
  {@const per = Math.max(1, Math.floor((w - 24) / 30))}
  {#if c.level === null && !c.say.length}
    <rect x={x + PAD} y={y + 40} width={w - PAD * 2} height="44" rx="6" fill="url(#gd-missing)" opacity="0.5" />
  {:else if c.items.length > per}
    {@const q = squares(c.items, w)}
    {#each q.list as it, i (i)}
      <g>
        <title>{it.say ?? it.name}</title>
        <rect class={it.unknown ? 'unsure' : it.ok ? 'square' : 'fault'} x={x + PAD + (i % q.cols) * 13} y={y + 40 + Math.floor(i / q.cols) * 13} width="10" height="10" rx="3" />
      </g>
    {/each}
    {#if q.more}<text class="m" font-size="12" x={x + w - PAD} y={y + 88} text-anchor="end">{t('sapp.health.more', { n: q.more })}</text>{/if}
  {:else}
    {@const step = Math.min(48, (w - 28) / Math.max(1, c.items.length))}
    {#each c.items as it, i (i)}
      {@const cx = x + PAD + step * (i + 0.5)}
      <g>
        {#if it.name}<title>{it.say ?? it.name}</title>{/if}
        {@render element(c, it, cx, y + 38)}
        {@render sign(cx, y + 86, it.ok, it.unknown)}
      </g>
    {/each}
  {/if}
{/snippet}

<div class="tiles" data-testid="stream-tiles">
  <StreamDefs />
  <DrawDefs />
  <DrawBox label={t('sapp.health.draw')} h={H + PAD * 2} minW={920}>
    {#snippet children(width)}
      {@const n = waiting.length + shown.length}
      {@const widths = shares([...waiting.map(() => 0), ...shown.map(need)], width - PAD * 2 - (n - 1) * GAP)}
      {@const left = (i: number) => PAD + widths.slice(0, i).reduce((a, v) => a + v + GAP, 0)}
      {#if waiting.length}
        {@const ww = widths.slice(0, waiting.length).reduce((a, v) => a + v, 0) + GAP * (waiting.length - 1)}
        <g data-testid="stream-checks-waiting">
          <rect class="tile" x={PAD} y={PAD} width={ww} height={H} rx="10" />
          {#each waiting as c, i (c.id)}
            {@const room = (ww - PAD * 2) / waiting.length}
            <text class="b" font-size="15" x={PAD * 2 + i * room} y={PAD + 24}>{name(c, room - 8)}</text>
          {/each}
          <rect x={PAD * 2} y={PAD + 40} width={ww - PAD * 2} height="44" rx="6" fill="url(#gd-missing)" opacity="0.5" />
          <text class="m" x={PAD * 2} y={PAD + 113}><title>{judged.why}</title>{fit(judged.why, ww - PAD * 2)}</text>
        </g>
      {/if}
      {#each shown as c, i (c.id)}
        {@const x = left(i + waiting.length)}
        {@const w = widths[i + waiting.length]}
        <g data-testid="stream-check-tile" data-check={c.id} data-level={c.level ?? 'unknown'}>
          <rect class="tile {c.level ?? ''}" {x} y={PAD} width={w} height={H} rx="10" />
          <text class="b" font-size="15" x={x + PAD} y={PAD + 24}>{name(c, w - PAD * 2)}</text>
          {@render body(c, x, PAD, w)}
          {#each c.say as s, j (j)}
            <text class={c.level === 'bad' || c.level === 'warn' ? `${j ? '' : 'b '}${c.level}` : 'm'} x={x + PAD} y={PAD + 113 + j * 18}><title>{s}</title>{fit(s, w - PAD * 1.5, 13, !j && c.level !== 'ok')}</text>
          {/each}
        </g>
      {/each}
    {/snippet}
  </DrawBox>
</div>

<style>
  .unsure {
    fill: var(--muted);
  }
  .tiles {
    min-width: 0;
  }
  .tile {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .tile.bad {
    fill: color-mix(in srgb, var(--bad) 6%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tile.warn {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .yes {
    fill: var(--ok);
  }
  .no,
  .stop,
  .fault {
    fill: var(--bad);
  }
  .mark {
    fill: none;
    stroke: var(--surface);
    stroke-width: 1.7;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .ghost {
    fill: none;
    stroke: var(--bad);
    stroke-dasharray: 3 2.5;
  }
  .bar {
    stroke: var(--accent);
    stroke-width: 0.8;
  }
  .raw {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .pipe {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .square {
    fill: color-mix(in srgb, var(--ok) 28%, var(--surface));
    stroke: var(--ok);
    stroke-width: 0.8;
  }
</style>
