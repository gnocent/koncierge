<script lang="ts">
  // On the chosen thing that a second click shows alone: a magnifying glass on its corner.
  import { pictos } from '../../../lib/pictos';

  let { x, y, onclick }: { x: number; y: number; onclick?: () => void } = $props();

  // Never cut: where the corner leaves the drawing or what of it is in view, it moves inside, clear of the words.
  function held(node: SVGGElement, at: { x: number; y: number }) {
    function place({ x, y }: { x: number; y: number }) {
      const set = (dx: number, dy: number) => node.setAttribute('transform', `translate(${x + dx} ${y + dy})`);
      set(0, 0);
      const svg = node.ownerSVGElement!;
      let { left, right, top, bottom } = svg.getBoundingClientRect();
      for (let e = svg.parentElement; e; e = e.parentElement) {
        if (getComputedStyle(e).overflow === 'visible') continue;
        const r = e.getBoundingClientRect();
        [left, right, top, bottom] = [Math.max(left, r.left), Math.min(right, r.right), Math.max(top, r.top), Math.min(bottom, r.bottom)];
      }
      const me = node.getBoundingClientRect();
      const scale = me.width / 19 || 1;
      const over = { x: Math.max(left - me.left, 0) || Math.min(right - me.right, 0), y: Math.max(top - me.top, 0) || Math.min(bottom - me.bottom, 0) };
      if (!over.x && !over.y) return;
      const words = [...svg.querySelectorAll('text')].map((t) => t.getBoundingClientRect());
      const free = (dy: number) => !words.some((w) => w.left < me.right + over.x && w.right > me.left + over.x && w.top < me.bottom + dy && w.bottom > me.top + dy);
      const dy = [0, -3, -6, -9, -12, -15, 3, 6, 9].map((d) => over.y + d * scale).find((d) => free(d) && me.top + d >= top && me.bottom + d <= bottom);
      set(over.x / scale, (dy ?? over.y) / scale);
    }
    // After the drawing has taken its place.
    let frame = requestAnimationFrame(() => place(at));
    return {
      update(next: { x: number; y: number }) {
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(() => place(next));
      },
      destroy: () => cancelAnimationFrame(frame),
    };
  }
</script>

<!-- The keyboard has the thing itself. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<g class="loupe" transform="translate({x} {y})" use:held={{ x, y }} data-testid="zoom-loupe" {onclick}>
  <circle r="9" />
  <svg x="-6" y="-6" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke-width="2" stroke-linecap="round" aria-hidden="true">{@html pictos.magnifier}</svg>
</g>

<style>
  .loupe {
    cursor: zoom-in;
  }
  circle {
    fill: #fff;
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .loupe :global(.k) {
    stroke: #312e81;
  }
</style>
