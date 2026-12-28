<script lang="ts">
  // The state a step keeps: a barrel filled as it weighs against the heaviest one (`part`, 0 to 1), hatched when its size is not known,
  // edged in red when it has one copy only. `base` is the bottom of the barrel. Needs `StreamDefs` and `DrawDefs`.
  let { x, base, w, h, part, title = '', red = false }: { x: number; base: number; w: number; h: number; part: number | null; title?: string; red?: boolean } = $props();

  const ry = $derived(Math.max(2, w / 7));
  const room = $derived(h - 2 * ry);
  const body = (y: number) => `M${x} ${y}V${base - ry}A${w / 2} ${ry} 0 0 0 ${x + w} ${base - ry}V${y}A${w / 2} ${ry} 0 0 1 ${x} ${y}Z`;
  const full = $derived(base - h + ry);
  const level = $derived(part === null || part <= 0 ? null : base - ry - Math.max(1, room * Math.min(1, part)));
</script>

<g class="barrel" class:red>
  {#if title}<title>{title}</title>{/if}
  <path d={body(full)} fill={part === null ? 'url(#gd-missing)' : 'url(#s-glass)'} />
  <ellipse cx={x + w / 2} cy={full} rx={w / 2} ry={ry} fill={part === null ? 'url(#gd-missing)' : 'url(#s-glass)'} />
  {#if level !== null}
    <path class="kept" d={body(level)} fill="url(#s-store)" />
    <ellipse class="kept" cx={x + w / 2} cy={level} rx={w / 2} ry={ry} fill="url(#s-store)" />
  {/if}
</g>

<style>
  .barrel {
    stroke: color-mix(in srgb, var(--accent) 45%, var(--surface));
  }
  .kept {
    stroke: var(--accent);
  }
  .red,
  .red .kept {
    stroke: var(--bad);
  }
</style>
