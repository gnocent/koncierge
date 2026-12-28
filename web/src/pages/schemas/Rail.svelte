<script lang="ts">
  // The versions of a subject, a bar each, as tall as it has fields, what came in on top of it; past sixteen, what came in above a line
  // and what went out under it. A click takes a version as the newer one, with Shift as the older one.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { SchemaShape } from '../../lib/api/ecosystem';
  import { textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import { rail, type Bar } from './fields';
  import { dateSaid, type Dated } from './top';

  let { shapes, from, to, latest, dates, onpick }: {
    /** Every version held, the oldest first. */
    shapes: SchemaShape[];
    from?: number;
    to?: number;
    /** The last live version. */
    latest?: number;
    /** When each was registered, ms; absent: not known. */
    dates: Map<number, Dated>;
    onpick: (version: number, older: boolean) => void;
  } = $props();

  const HIGH = 100;
  let shift = false;

  const day = (v: number) => {
    const at = dates.get(v);
    return at ? dateSaid(at, { t, tn }, true) : '';
  };
  const fields = (s: SchemaShape) => (s.fields === undefined ? '' : tn('sch.rail.fields', s.fields, { n: num(s.fields) }));
  const said = (s: SchemaShape) => [s.version ? `v${s.version}` : t('sch.test.yours'), s.version === latest ? t('schemas.latest') : '', day(s.version), fields(s) || t('sch.top.unmeasured'), s.deleted ? t('sch.list.deleted') : ''].filter(Boolean).join(', ');
</script>

<DrawBox label={t('sch.rail.label')} h={HIGH}>
  {#snippet children(w, h)}
    {@const model = rail(shapes, { width: w - 30, height: h - 4, from, to })}
    {@const base = h - 24}
    {@const last = model.bars.at(-1)}
    <!-- Where the label of the last version begins: no other number is written under it. -->
    {@const reach = model.many && last ? last.x + last.w - textWidth(`v${latest} ${t('schemas.latest')}`, '600 13px sans-serif') - 22 : Infinity}
    <g transform="translate(15 0)">
      {#if model.selection}<rect class="range" x={model.selection.x - 1} y="1" width={model.selection.w} height={h - 24} rx="8" />{/if}
      {#each model.bars as b (b.shape.version)}
        {@render bar(b.named && b !== last && b.x + b.w / 2 > reach ? { ...b, named: false } : b, model.many, base, model.axis ?? 0, h)}
      {/each}
      {#if model.many}<line class="axis" x1="0" x2={w - 30} y1={(model.axis ?? 0) + 4} y2={(model.axis ?? 0) + 4} />{/if}
    </g>
  {/snippet}
</DrawBox>

{#snippet bar(b: Bar, many: boolean, base: number, axis: number, h: number)}
  {@const s = b.shape}
  {@const label = fields(s)}
  <g onclickcapture={(e: MouseEvent) => (shift = e.shiftKey)} onkeydowncapture={(e: KeyboardEvent) => (shift = e.shiftKey)} role="presentation">
    <DrawPick label={t('sch.rail.pick', { what: said(s) })} pressed={b.on} onpick={() => onpick(s.version, shift)} data-testid={`schema-version-${s.version}`}>
      <title>{said(s)}</title>
      <rect class="hit" x={b.x} y="0" width={Math.max(b.w, 6)} height={h} />
      {#if many}
        {#if b.h}<rect class="in" x={b.x} y={b.y + 4} width={b.w} height={Math.max(1, b.h - 1)} rx="2" />{/if}
        {#if b.down}<rect class="out" x={b.x} y={axis + 5} width={b.w} height={Math.max(1, b.down - 1)} rx="2" />{/if}
        {#if !b.h && !b.down}<rect class="flat" x={b.x} y={axis + 2} width={b.w} height="4" />{/if}
        {#if b.on}<rect class="ring" x={b.x - 1} y="1" width={b.w + 2} height={h - 24} rx="4" />{/if}
      {:else}
        <rect class="body" class:on={b.on} x={b.x} y={b.y} width={b.w} height={b.h} rx="6" fill={b.on ? 'url(#gd-paper)' : undefined} />
        {#if b.plus}<rect class="plus" x={b.x} y={b.y} width={b.w} height={b.plus} rx="2" />{/if}
        <rect class="ring" class:on={b.on} class:gone={s.deleted || !s.version} x={b.x} y={b.y} width={b.w} height={b.h} rx="6" />
        {#if label && b.h >= 16 && textWidth(label, '600 13px sans-serif') < b.w - 4}<text class={b.on ? 'b' : 'm'} x={b.x + b.w / 2} y={b.y + b.h / 2 + 5} text-anchor="middle">{label}</text>{/if}
      {/if}
      {#if s.deleted}<g data-testid="schema-version-deleted"></g>{/if}
    </DrawPick>
    {#if b.named}
      {#if many}
        <text class={b.on ? 'b' : 'm'} x={s.version === latest ? b.x + b.w : b.x + b.w / 2} y={h - 6} text-anchor={s.version === latest || !s.version ? 'end' : 'middle'}>{s.version ? `v${s.version}` : t('sch.test.yours')}{s.version === latest ? ` ${t('schemas.latest')}` : ''}</text>
      {:else}
        <text x={b.x} y={base + 18}><tspan class:strong={b.on}>{s.version ? `v${s.version}` : t('sch.test.yours')}</tspan><tspan class="when" dx="6">{s.deleted ? t('sch.list.deleted') : day(s.version)}</tspan>{#if s.version === latest}<tspan class="when" dx="6">{t('schemas.latest')}</tspan>{/if}</text>
      {/if}
    {/if}
  </g>
{/snippet}

<style>
  .hit {
    fill: transparent;
  }
  .body {
    fill: var(--surface-2);
  }
  .body.on {
    fill: url(#gd-paper);
  }
  .plus {
    fill: var(--series-1);
    opacity: 0.45;
  }
  .ring {
    fill: none;
    stroke: var(--border-strong);
  }
  .ring.on {
    stroke: var(--accent);
    stroke-width: 2.2;
  }
  .ring.gone {
    stroke-dasharray: 5 4;
  }
  .in {
    fill: color-mix(in srgb, var(--series-1) 45%, var(--surface));
    stroke: var(--series-1);
    stroke-width: 0.8;
  }
  .out {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-dasharray: 3 2;
  }
  .flat {
    fill: var(--border-strong);
  }
  .range {
    fill: var(--accent-soft);
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  .axis {
    stroke: var(--border-strong);
  }
  .when {
    fill: var(--muted);
  }
  .strong {
    font-weight: 600;
  }
</style>
