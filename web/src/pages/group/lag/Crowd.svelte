<script lang="ts">
  // The drawing of the Lag tab for a large consumer group: the shapes of `crowd.ts` laid down, one zone over them that finds what is under
  // the pointer, and one stop of the keyboard whose arrows go from object to object.
  import { zoomable } from '../zoom.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { column, edge, hideReading, showReading } from '../../../lib/readout';
  import { ageColour, calmReading, lagReading } from './read';
  import { tip } from '../../../lib/tip';
  import type { Chosen } from '../../../lib/groupChoice';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import { crowdAt, type CrowdFrame } from './crowd';
  import Fault from './Fault.svelte';

  const zoomAt = zoomable();
  let { f, win, w, h, label, onpick, onvoid }: { f: CrowdFrame; win: { from: number; step: number }; w: number; h: number; label: string; onpick: (c: Chosen) => void; onvoid: () => void } = $props();

  let over = $state(-1);
  let cursor = $state(0);
  let keyed = $state(false);
  const anchors: Element[] = [];
  const at = $derived(f.hits.length ? Math.min(cursor, f.hits.length - 1) : -1);
  const pointed = $derived(f.hits[over] ?? (keyed ? f.hits[at] : undefined));
  const links = $derived(f.hits.filter((x) => x.href));
  /** What the on-screen explanation lights: the lines on the left, then who reads or serves on the right. */
  const lit = $derived(
    (['partition', 'lecteurs'] as const).flatMap((zone) => {
      const l = f.hits.filter((x) => x.x0 < w * 0.45 === (zone === 'partition'));
      if (!l.length) return [];
      const [x, y] = [Math.min(...l.map((o) => o.x0)), Math.min(...l.map((o) => o.y0))];
      return [{ zone, x, y, width: Math.max(...l.map((o) => o.x1)) - x, height: Math.max(...l.map((o) => o.y1)) - y }];
    }),
  );

  // On the period of a row, the white bubble says the column; elsewhere the zone says its object.
  let timed = $state(false);
  function move(e: PointerEvent) {
    const zone = e.currentTarget as SVGGraphicsElement;
    const box = zone.ownerSVGElement!.getBoundingClientRect();
    const [px, py] = [e.clientX - box.left, e.clientY - box.top];
    over = crowdAt(f, px, py);
    const s = f.series.find((s) => py >= s.y0 && py < s.y1);
    const col = s ? column(px, s.x0, s.x1, s.cells.length) : null;
    timed = col !== null;
    if (!s || col === null) return hideReading(zone);
    const x = box.left + s.x0 + ((col + 0.5) / s.cells.length) * (s.x1 - s.x0);
    const value = s.cells[col];
    showReading(
      zone,
      {
        x,
        y: e.clientY,
        right: edge(box.left + s.x1, s.x1 - s.x0),
        rule: [box.top + s.y0, box.top + s.y1],
        dots: s.k === null || value === null || value === undefined ? [] : [{ x, y: box.top + s.base - value * s.k, colour: ageColour(s.ages[col]) }],
      },
      { ...(s.calm ? calmReading(win, col, s.ages[col], s.open) : lagReading(win, col, value, s.ages[col], s.open)), more: s.name },
    );
  }
  // What a second click would show alone, on the drawing.
  const glassed = $derived(f.hits.find((h) => h.choice && zoomAt(h.choice, 0, 0)));
  function leave(e: PointerEvent) {
    over = -1;
    timed = false;
    if (e.pointerType === 'mouse') hideReading(e.currentTarget as Element);
  }
  function pick(i: number) {
    const hit = f.hits[i];
    if (hit?.choice) onpick(hit.choice);
    // A broker has no detail here: its page, by its own link.
    else if (hit?.href) anchors[links.indexOf(hit)]?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));
    // The zone lies over the whole drawing, under a button: the empty of it is told here.
    else onvoid();
  }
  function keys(e: KeyboardEvent) {
    const step = e.key === 'ArrowDown' || e.key === 'ArrowRight' ? 1 : e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? -1 : 0;
    if (step && f.hits.length) {
      e.preventDefault();
      keyed = true;
      cursor = (at + step + f.hits.length) % f.hits.length;
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      pick(at);
    }
  }
</script>

{#each lit as { zone, ...box } (zone)}<rect class="light" data-anchor={zone} {...box} />{/each}
{#each f.under as p, i (i)}<path d={p.d} fill={p.fill} opacity={p.opacity} />{/each}
{#each f.boxes as b, i (i)}<rect class={b.cls} x={b.x} y={b.y} width={b.w} height={b.h} rx={b.rx} />{/each}
{#each f.paths as p, i (i)}<path d={p.d} fill={p.fill ?? 'none'} class={p.cls} opacity={p.opacity} />{/each}
{#each f.faults as v, i (i)}
  <Fault x={v.x} y={v.y} w={v.w} h={v.h} icon={v.icon} label={v.label} racks={v.racks} share={v.share} load={v.load} read={v.read} produced={v.produced} red={v.red} on={v.on} />
{/each}
{#each f.pics as p, i (i)}<Pic name={p.name} x={p.x} y={p.y} size={p.size} />{/each}
{#each f.texts as x, i (i)}<text class={x.cls} x={x.x} y={x.y} font-size={x.size} text-anchor={x.anchor}>{x.s}</text>{/each}
<g role="button" tabindex="0" aria-label={pointed ? `${label} : ${pointed.label}` : label} data-testid="group-lag-crowd" onkeydown={keys} onblur={() => (keyed = false)}>
  <rect
    class="zone"
    class:hand={!!f.hits[over]?.choice}
    role="presentation"
    x="0"
    y="0"
    width={w}
    height={h}
    use:tip={timed ? null : (pointed?.tip ?? null)}
    onpointermove={move}
    onpointerdown={move}
    onpointerleave={leave}
    onclick={() => pick(over)}
  />
</g>
{#each links as l, i (i)}
  <a href={l.href} aria-label={l.label} bind:this={anchors[i]}><rect class="zone hand" x={l.x0} y={l.y0} width={l.x1 - l.x0} height={l.y1 - l.y0} use:tip={l.tip} /></a>
{/each}
{#if glassed}
  <g role="presentation" onclick={(e) => (e.stopPropagation(), onpick(glassed.choice!))}><Loupe x={glassed.x1 - 2} y={glassed.y0 + 2} /></g>
{/if}
{#if keyed && at >= 0}
  {@const k = f.hits[at]}
  <rect class="ring" x={k.x0} y={k.y0} width={k.x1 - k.x0} height={k.y1 - k.y0} rx="6" />
{/if}

<style>
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  text.bad {
    stroke: none;
  }
  .on {
    fill: color-mix(in srgb, var(--accent) 8%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
  .lit {
    fill: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .light {
    fill: none;
    pointer-events: none;
  }
  .dash {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 4 4;
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  .ridge {
    stroke: var(--bad);
    stroke-width: 1.2;
  }
  .rule {
    stroke: var(--border-strong);
    stroke-width: 0.8;
  }
  .stub {
    stroke: color-mix(in srgb, var(--bad) 30%, var(--border-strong));
    stroke-width: 1.4;
  }
  .mark {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .faint {
    opacity: 0.4;
  }
  .ok {
    fill: var(--ok-ink);
  }
  text.ok {
    fill: var(--ok-ink);
  }
  .zone {
    fill: transparent;
  }
  .hand {
    cursor: pointer;
  }
  g:focus-visible,
  a:focus-visible {
    outline: 2px solid var(--accent);
  }
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
    pointer-events: none;
  }
</style>
