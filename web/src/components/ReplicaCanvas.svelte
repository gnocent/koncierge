<script lang="ts">
  // The replicas of a broker as tiles on a canvas: several thousand stay
  // fluid. Colour = role, size = stored data. A tile opens its topic. Laid out
  // by lib/replicas.ts.
  import type { Replica } from '../lib/api';
  import { bytes, num, rate } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { prefs } from '../lib/prefs.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import { hit, layoutReplicas, LABEL_HEIGHT, tileAt, type Block, type Layout, type Worth } from '../lib/replicas';

  let {
    items,
    onopen,
    worth,
    area = false,
    tone,
    describe,
    focus,
  }: {
    items: Replica[];
    onopen: (r: Replica) => void;
    /** A measure drawn by value: the side of a tile follows what the replica is worth (bytes, messages per second), not its size. */
    worth?: Worth;
    /** With `worth`: the area of a tile, not its side, follows the value (side in proportion to its square root, from nothing). Without it, the side only varies between 70 and 100 % of the cell, as the picture of the roles has always done. */
    area?: boolean;
    /** The colour of a tile in place of its role (a share of the measure): the name of a custom property, read at each drawing. */
    tone?: (r: Replica) => string;
    /** The bubble of a tile in place of the one of its role. */
    describe?: (r: Replica) => string;
    /** The partition to frame (`topic/partition`). */
    focus?: string | null;
  } = $props();

  let wrap = $state<HTMLDivElement>();
  let canvas = $state<HTMLCanvasElement>();
  let width = $state(0);
  const layout = $derived(width > 0 ? layoutReplicas(items, width, worth) : null);

  $effect(() => {
    if (!wrap) return;
    const ro = new ResizeObserver(([e]) => (width = Math.floor(e.contentRect.width)));
    ro.observe(wrap);
    return () => ro.disconnect();
  });

  function label(ctx: CanvasRenderingContext2D, b: Block, ink: string, muted: string) {
    const count = num(b.items.length);
    const room = b.w - ctx.measureText(count).width - 6;
    let name = b.name;
    if (ctx.measureText(name).width > room) {
      const keep = Math.max(1, Math.floor((name.length * room) / ctx.measureText(name).width) - 1);
      name = `${name.slice(0, keep)}…`;
    }
    ctx.fillStyle = ink;
    ctx.fillText(name, b.x, b.y + LABEL_HEIGHT - 6);
    ctx.fillStyle = muted;
    ctx.fillText(count, b.x + b.w - ctx.measureText(count).width, b.y + LABEL_HEIGHT - 6);
  }

  // The ink of a number on a tile: dark on a light colour, light on a dark one (a colour that is not #rrggbb gets the light one).
  function inkOn(colour: string): string {
    const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(colour);
    if (!m) return '#ffffff';
    const [r, g, b] = [m[1], m[2], m[3]].map((h) => parseInt(h, 16));
    return 0.299 * r + 0.587 * g + 0.114 * b > 150 ? '#1b2540' : '#ffffff';
  }

  function draw(l: Layout) {
    if (!canvas) return;
    // A very tall canvas stays within what browsers accept.
    const dpr = l.height > 4000 ? 1 : Math.min(devicePixelRatio || 1, 2);
    canvas.width = Math.ceil(width * dpr);
    canvas.height = Math.ceil(l.height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${l.height}px`;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.scale(dpr, dpr);
    const css = getComputedStyle(canvas);
    const color = (name: string) => css.getPropertyValue(name).trim();
    const fill: Record<Replica['role'], string> = { leader: color('--role-leader'), follower: color('--role-follower'), out_of_isr: color('--role-out'), adding: color('--role-moving') };
    const stripe = color('--role-out-2');
    const tones = new Map<string, string>();
    const toneOf = (name: string) => {
      let c = tones.get(name);
      if (c === undefined) tones.set(name, (c = color(name)));
      return c;
    };
    const moving = color('--role-moving');
    const ink = color('--text');
    const muted = color('--muted');
    ctx.font = `500 11px ${color('--font')}`;
    ctx.textBaseline = 'alphabetic';
    const gap = l.cell >= 10 ? 2 : 1;
    const full = l.cell - gap;
    const scaled = l.maxSize > 0 && l.cell >= 8;
    const numbered = l.cell >= 14;
    let written = 0;
    const labelFont = ctx.font;
    for (const b of l.blocks) {
      ctx.font = labelFont;
      ctx.textAlign = 'start';
      label(ctx, b, ink, muted);
      ctx.font = `600 ${l.cell >= 20 ? 10 : 9}px ${color('--font')}`;
      ctx.textAlign = 'center';
      b.items.forEach((r, i) => {
        const { x, y } = tileAt(l, b, i);
        const ratio = Math.sqrt(((worth ? worth(r) : r.size) ?? 0) / l.maxSize);
        const side = scaled ? Math.max(3, full * (area && worth ? ratio : 0.7 + 0.3 * ratio)) : full;
        const off = (full - side) / 2;
        const paint = tone ? toneOf(tone(r)) : fill[r.role];
        ctx.fillStyle = paint;
        ctx.fillRect(x + off, y + off, side, side);
        // A tile of 14 px and more has room for the number of its partition, when the number fits in it.
        if (numbered) {
          const n = String(r.partition);
          if (ctx.measureText(n).width <= side - 2) {
            ctx.fillStyle = !tone && r.role === 'out_of_isr' ? css.getPropertyValue('--on-out').trim() || '#ffffff' : inkOn(paint);
            ctx.fillText(n, x + off + side / 2, y + off + side / 2 + 3.5);
            written++;
          }
        }
        if (!tone && r.role === 'out_of_isr') {
          // Not on colour alone: a diagonal, as on the bars of the map.
          ctx.strokeStyle = stripe;
          ctx.lineWidth = Math.max(1, side / 5);
          ctx.beginPath();
          ctx.moveTo(x + off, y + off + side);
          ctx.lineTo(x + off + side, y + off);
          ctx.stroke();
          ctx.lineWidth = 1;
        }
        if (r.moving) {
          ctx.strokeStyle = moving;
          ctx.strokeRect(x + 0.5, y + 0.5, full - 1, full - 1);
        }
      });
    }
    numberedTiles = written;
  }

  // How many tiles carry their number: a tile that is large enough, with a number that fits (the specs read it).
  let numberedTiles = $state(0);

  // After the frame: App sets the theme on the document in an effect of its own.
  $effect(() => {
    void prefs.dark;
    const l = layout;
    if (!l) return;
    const id = requestAnimationFrame(() => draw(l));
    return () => cancelAnimationFrame(id);
  });

  let hover = $state<{ x: number; y: number; px: number; py: number; replica: Replica } | null>(null);

  // The framed partition: where its tile is, in the layout.
  const framed = $derived.by(() => {
    if (!layout || !focus) return null;
    for (const b of layout.blocks) {
      const i = b.items.findIndex((r) => `${r.topic}/${r.partition}` === focus);
      if (i >= 0) return tileAt(layout, b, i);
    }
    return null;
  });

  function move(e: PointerEvent) {
    if (!layout) return;
    const found = hit(layout, e.offsetX, e.offsetY);
    if (!found) {
      hover = null;
      return;
    }
    const { x, y } = tileAt(layout, found.block, found.index);
    hover = { x, y, px: e.clientX, py: e.clientY, replica: found.replica };
  }

  function open(e: MouseEvent) {
    const found = layout && hit(layout, e.offsetX, e.offsetY);
    if (found) onopen(found.replica);
  }

  const tipText = $derived.by(() => {
    if (!hover) return '';
    const r = hover.replica;
    if (describe) return describe(r);
    const parts = [t('replica.tip', { topic: r.topic, partition: r.partition, role: t(`replica.role.${r.role}` as Key) })];
    if (r.size) parts.push(bytes(r.size));
    if (r.rate !== undefined) parts.push(t('replica.rate', { n: rate(r.rate) }));
    if (r.moving) parts.push(t('broker.moving'));
    return parts.join(' · ');
  });
  const tipX = $derived(hover ? Math.min(hover.px + 14, innerWidth - 300) : 0);
  const tipY = $derived(hover ? Math.min(hover.py + 16, innerHeight - 80) : 0);
</script>

<div class="wrap" bind:this={wrap}>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <canvas
    bind:this={canvas}
    aria-label={t('broker.replicas')}
    data-testid="replica-canvas"
    data-tiles={items.length}
    data-blocks={layout?.blocks.length ?? 0}
    data-numbered={numberedTiles}
    data-mode={layout?.byFamily ? 'family' : 'topic'}
    style:cursor={hover ? 'pointer' : undefined}
    onpointermove={move}
    onpointerleave={() => (hover = null)}
    onclick={open}
  ></canvas>
  {#if framed && layout}
    <div class="frame" data-testid="replica-focus" style:left={`${framed.x - 3}px`} style:top={`${framed.y - 3}px`} style:width={`${layout.cell + 5}px`} style:height={`${layout.cell + 5}px`}></div>
  {/if}
  {#if hover && layout}
    <div class="ring" style:left={`${hover.x - 1}px`} style:top={`${hover.y - 1}px`} style:width={`${layout.cell + 1}px`} style:height={`${layout.cell + 1}px`}></div>
    <div class="tip-bubble shown" style:left={`${tipX}px`} style:top={`${tipY}px`} data-testid="replica-tip">{tipText}<span class="go" data-testid="replica-tip-go"><CurveIcon name="cylinder" size={14} testid="replica-tip-picto" /><span aria-hidden="true">↗</span> {t('replica.open')}</span></div>
  {/if}
</div>

<style>
  .wrap {
    position: relative;
    width: 100%;
    min-height: 2rem;
  }
  canvas {
    display: block;
  }
  .ring {
    position: absolute;
    pointer-events: none;
    border: 1px solid var(--text);
    border-radius: var(--r1);
  }
  .frame {
    position: absolute;
    pointer-events: none;
    border: 2px solid var(--accent);
    border-radius: var(--r1);
    box-shadow: 0 0 0 2px var(--surface);
  }
  .shown {
    display: block;
  }
  .go {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
    opacity: 0.85;
  }
</style>
