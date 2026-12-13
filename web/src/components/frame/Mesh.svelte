<script lang="ts">
  // The mesh of the website, still (no animation: the workstation is CPU-bound): a field of triangles with three soft colour foci,
  // the state of the site at T = 0. Drawn once per theme; behind everything, the page colour stays the fallback.
  import { prefs } from '../../lib/prefs.svelte';

  const W = 1600;
  const H = 900;
  const C = 65;
  const FOCI = [
    [70, 85, 212],
    [14, 165, 198],
    [46, 148, 104]
  ];
  const LOOKS = {
    light: { base: [247, 245, 254], alpha: 0.04, facet: 0.012, stroke: 'rgba(255,255,255,.8)' },
    dark: { base: [11, 15, 23], alpha: 0.075, facet: 0.06, stroke: 'rgba(255,255,255,.022)' }
  };

  // The geometry, once: triangles with their centre and a fixed random facet.
  type Tri = { pts: string; x: number; y: number; f: number };
  const tris: Tri[] = (() => {
    let s = 11;
    const r = () => (s = (s * 16807) % 2147483647) / 2147483647;
    const nx = Math.ceil(W / C) + 2;
    const ny = Math.ceil(H / C) + 2;
    const P: number[][] = [];
    for (let j = 0; j <= ny; j++) for (let i = 0; i <= nx; i++) P.push([(i - 1) * C + (r() - 0.5) * C * 0.7, (j - 1) * C + (r() - 0.5) * C * 0.7]);
    const out: Tri[] = [];
    for (let j = 0; j < ny; j++)
      for (let i = 0; i < nx; i++) {
        const a = P[j * (nx + 1) + i], b = P[j * (nx + 1) + i + 1], d = P[(j + 1) * (nx + 1) + i], e = P[(j + 1) * (nx + 1) + i + 1];
        for (const t of r() < 0.5 ? [[a, b, e], [a, e, d]] : [[a, b, d], [b, e, d]])
          out.push({ pts: t.map((q) => q[0].toFixed(1) + ',' + q[1].toFixed(1)).join(' '), x: (t[0][0] + t[1][0] + t[2][0]) / 3, y: (t[0][1] + t[1][1] + t[2][1]) / 3, f: r() });
      }
    return out;
  })();

  // The foci at T = 0, as the site draws them.
  const foci = FOCI.map((c, m) => {
    const a = m * 2.094;
    const R = 560 + 90 * Math.sin(m);
    return { c, x: 800 + R * Math.cos(a), y: 450 + R * 0.6 * Math.sin(a) };
  });

  function draw(look: typeof LOOKS.light): string {
    const S = 430;
    return tris
      .map((t) => {
        let col = look.base.slice();
        for (const f of foci) {
          const w = look.alpha * Math.exp(-((t.x - f.x) ** 2 + (t.y - f.y) ** 2) / (2 * S * S));
          col = col.map((u, i) => u * (1 - w) + f.c[i] * w);
        }
        const l = 1 + look.facet * ((t.f - 0.5) * 1.2 + 1.1 * Math.sin(t.x * 0.0045 + t.y * 0.0035 + t.f * 6.28));
        return `<polygon points="${t.pts}" fill="rgb(${col.map((u) => Math.round(Math.min(255, u * l))).join(',')})" stroke="${look.stroke}" stroke-width=".4"/>`;
      })
      .join('');
  }

  // The page colour stays the fallback on <html>; the body lets the mesh through (app.css, [data-mesh]).
  $effect(() => {
    if (!prefs.mesh) return;
    document.documentElement.dataset.mesh = '';
    return () => delete document.documentElement.dataset.mesh;
  });

  const html = $derived(draw(prefs.dark ? LOOKS.dark : LOOKS.light));
</script>

{#if prefs.mesh}
  <svg class="mesh" viewBox="0 0 {W} {H}" preserveAspectRatio="xMidYMid slice" aria-hidden="true" data-testid="mesh">{@html html}</svg>
{/if}

<style>
  .mesh {
    position: fixed;
    inset: 0;
    z-index: -1;
    width: 100%;
    height: 100%;
    pointer-events: none;
  }
</style>
