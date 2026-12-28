<script lang="ts">
  // The quiet rules of a crowd: one square each, the nearer to its threshold the further right; what has no distance stands apart.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { ratio } from '../../../lib/metrics';
  import { t, tn } from '../../../lib/i18n';
  import type { Chosen } from './address';
  import type { Row } from './lanes';
  import { stack, type Swarm } from './swarm';

  let { said, chosen, onpick }: { said: Swarm; chosen: Chosen | null; onpick: (lu: Chosen) => void } = $props();

  const S = 14;
  const GROUP = 34;
  const isChosen = (r: Row) => chosen?.kind === r.lu.kind && chosen.name === r.lu.name;
  const enter = (e: KeyboardEvent, lu: Chosen) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(lu));

  // The height follows the width measured: a narrow box puts more lines of squares.
  let wide = $state(760);

  // Where the squares go, for a width: the axis, then one line a group, as many squares a line as fit.
  function laid(w: number) {
    const x0 = 24;
    const x1 = w - 24;
    const at = said.dots.map((d) => x0 + d.near * (x1 - x0));
    const lifts = stack(at, S);
    const base = 64 + (Math.max(0, ...lifts) + 1) * (S + 3);
    let y = base + 34;
    const per = Math.max(1, Math.floor((w - 24) / (S + 5)));
    const groups = said.groups.map((g) => {
      const top = y;
      y += GROUP + (Math.ceil(g.rows.length / per) - 1) * (S + 5);
      return { ...g, top, per };
    });
    return { x0, x1, at, lifts, base, groups, h: said.dots.length ? y : y - base + 8 };
  }
</script>

{#snippet square(r: Row, x: number, y: number, label: string)}
  <rect class="sq {r.tone}" class:on={isChosen(r)} {x} {y} width={S} height={S} rx="4" data-testid="rules-swarm-rule" data-name={r.title} role="button" tabindex="0" aria-label={label} aria-pressed={isChosen(r)} onclick={() => onpick(r.lu)} onkeydown={(e: KeyboardEvent) => enter(e, r.lu)}><title>{label}</title></rect>
{/snippet}

<div data-testid="rules-swarm" bind:clientWidth={wide}>
  <p>{tn('rboard.swarm.others', said.quiet)}</p>
  {#if !said.dots.length && !said.groups.length}
    <p class="none" data-testid="rules-swarm-none">{t('rboard.swarm.noMatch')}</p>
  {:else}
    <DrawDefs />
    <DrawBox label={t('rboard.swarm.draw')} h={laid(Math.max(wide, 320)).h} minW={320}>
      {#snippet children(w)}
        {@const L = laid(w)}
        {@const off = said.dots.length ? 0 : L.base - 8}
        {#if said.dots.length}
          <line class="axis" x1={L.x0} x2={L.x1} y1={L.base} y2={L.base} />
          <line class="limit" x1={L.x1} x2={L.x1} y1="8" y2={L.base} />
          <text class="m" x={L.x0} y={L.base + 18}>{t('rboard.swarm.axisFar')}</text>
          <text class="b" x={L.x1} y={L.base + 18} text-anchor="end">{t('rboard.lane.threshold')}</text>
          {#each said.dots.slice(0, 2) as d, i (d.row.id)}
            <text class="b" x={L.x1 - 8} y={20 + i * 20} text-anchor="end">{fitMiddle(`${d.row.title}, ${ratio(d.near)}`, w - 48, '600 13px sans-serif')}</text>
          {/each}
          {#each said.dots as d, i (d.row.id)}
            {@render square(d.row, L.at[i] - S / 2, L.base - 4 - (L.lifts[i] + 1) * (S + 3), t('rboard.swarm.at', { name: d.row.title, p: ratio(d.near) }))}
          {/each}
        {/if}
        {#each L.groups as g (g.id)}
          <text class="m" x="12" y={g.top - off}>{tn(`rboard.swarm.${g.id}`, g.rows.length)}</text>
          {#each g.rows as r, i (r.id)}
            {@render square(r, 12 + (i % g.per) * (S + 5), g.top - off + 6 + Math.floor(i / g.per) * (S + 5), `${r.title} : ${r.sub}`)}
          {/each}
        {/each}
      {/snippet}
    </DrawBox>
  {/if}
</div>

<style>
  p {
    margin: var(--s2) var(--s3) var(--s1);
    font-weight: 600;
  }
  .none {
    font-weight: 400;
    color: var(--muted);
  }
  .axis {
    stroke: var(--border-strong);
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.6;
  }
  .sq {
    cursor: pointer;
    fill: var(--surface);
    stroke: var(--muted);
    stroke-width: 1.2;
  }
  .sq.calm {
    fill: color-mix(in srgb, var(--ok) 30%, var(--surface));
    stroke: var(--ok);
  }
  .sq.unmeasured,
  .sq.unknown {
    stroke-dasharray: 3 2;
  }
  .sq.off {
    fill: var(--border);
  }
  .sq.on {
    stroke: var(--accent);
    stroke-width: 2.5;
  }
</style>
