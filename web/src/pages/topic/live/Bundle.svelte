<svelte:options namespace="svg" />

<script lang="ts">
  // All the partitions of a topic on one scale: a body up to the most written, a thread each (past 60, ten packs of ranks), the hot ones or
  // the one that does most drawn over them; at the right, the most, the middle and the least.
  import type { FriezeTools } from '../../../components/group/draw/frieze.types';
  import { list, per } from '../../../lib/groupSay';
  import { area, TINTS } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { andBytes } from '../../../lib/volume';
  import { thick } from './bands';
  import Summit from './Summit.svelte';
  import type { partitions } from './facts';

  let { F, y, h, parts, side, mean }: { /** The mean size of its messages; absent when it is not known. */ mean?: number; F: FriezeTools; y: number; h: number; parts: ReturnType<typeof partitions>; side: number } = $props();

  type Cells = (number | null)[];
  const most = (lines: Cells[]): Cells =>
    (lines[0] ?? []).map((_, i) => {
      const v = lines.map((l) => l[i]).filter((x): x is number => typeof x === 'number');
      return v.length ? Math.max(...v) : null;
    });
  const first = $derived(thick(parts));
  const others = $derived(parts.rows.filter((r) => !first.includes(r)));
  const threads = $derived(parts.bands ? parts.bands.map((b) => b.cells) : others.map((r) => r.cells));
  const body = $derived(most((parts.hot.length ? parts.rows.filter((r) => !parts.hot.includes(r)) : parts.rows).map((r) => r.cells)));
  const hotBody = $derived(most(parts.hot.map((r) => r.cells)));
  const max = $derived(Math.max(0, ...parts.rows.flatMap((r) => r.cells.filter((v): v is number => v !== null))));
  const k = $derived((h - 6) / (max * 1.06 || 1));
  const base = $derived(y + h - 2);
  const plot = $derived({ x0: F.a, x1: F.b, base, k });
  // The first column the partitions are kept from.
  const since = $derived(parts.rows[0]?.cells.findIndex((v) => v !== null) ?? -1);

  const rows = $derived.by((): [string, string][] => {
    const known = parts.rows.filter((r) => r.now !== null);
    if (!known.length) return [];
    if (parts.hot.length) {
      const rest = known.filter((r) => !parts.hot.includes(r));
      const hot: [string, string][] = parts.hot.length > 2 ? [[tn('tlive.parts.hotN', parts.hot.length), per(parts.hot[0].now)]] : parts.hot.map((r) => [`p${r.partition}`, r.now === null ? '—' : per(r.now)]);
      return rest.length ? [...hot, [tn('tlive.parts.rest', rest.length), t('tlive.parts.span', { lo: per(rest.at(-1)!.now!, rest[0].now!), hi: per(rest[0].now!) })]] : hot;
    }
    if (known.length < 3) return known.map((r) => [`p${r.partition}`, per(r.now!)]);
    const mid = known[Math.floor(known.length / 2)];
    return [[t('tlive.parts.most', { id: known[0].partition }), per(known[0].now!)], [t('tlive.parts.middle'), per(mid.now!)], [t('tlive.parts.least', { id: known.at(-1)!.partition }), per(known.at(-1)!.now!)]];
  });
</script>

{#if since === -1}
  <text class="m" x={(F.a + F.b) / 2} y={y + h / 2 + 4} text-anchor="middle">{t('tlive.parts.unmeasured')}</text>
{:else}
  {#if parts.hot.length}
    {#each area(hotBody, plot) as s (s.line)}<path d={s.fill} fill="url(#gt-produced-bed)" />{/each}
  {/if}
  {@render F.curve(body, base, k, 1, { paint: 'produced', width: 0.8 })}
  <!-- A pack of ranks is no partition: it takes no ring. -->
  <g opacity={parts.rows.length > 24 ? 0.35 : 0.6}>
    {#each threads as cells, i (i)}
      {#each area(cells, plot) as s (s.line)}<path data-curve={parts.bands ? undefined : `p${others[i].partition}`} d={s.line} fill="none" stroke={TINTS.produced} stroke-width="0.8" />{/each}
    {/each}
  </g>
  {#each first as p (p.partition)}
    <g>
      <title>{`p${p.partition}${p.now === null ? '' : ` : ${andBytes(t('tlive.top.msg', { rate: per(p.now) }), p.now, mean)}`}`}</title>
      {#each area(p.cells, plot) as s (s.line)}<path data-curve={`p${p.partition}`} d={s.line} fill="none" stroke={TINTS.produced} stroke-width="1.9" />{/each}
    </g>
  {/each}
  {#if since > 0}
    {@const to = F.mid(since) - (F.mid(1) - F.mid(0)) / 2}
    <rect x={F.a} {y} width={to - F.a} height={h} rx="4" fill="url(#gd-missing)" opacity="0.55" />
    {#if to - F.a > 200}<text class="m halo" x={(F.a + to) / 2} y={y + h / 2 + 4} text-anchor="middle">{t('tlive.parts.notKept')}</text>{/if}
  {/if}
{/if}
{@render F.base(base)}
{#if since !== -1}
  {@const step = [500, 200, 100, 50, 20, 10, 5, 2, 1, 0.5].find((v) => v < max * 0.9) ?? max / 2}
  {#if step > 0}{@render F.level(base - step * k, t('tlive.top.msg', { rate: per(step) }))}{/if}
  {#if parts.hot.length}
    <Summit {F} cells={hotBody} {base} {k} say={(v) => t(parts.hot.length > 1 ? 'tlive.parts.summitEach' : 'tlive.parts.summit', { list: list(parts.hot.map((p) => `p${p.partition}`)), v: per(v) })} />
  {:else if first[0]}
    <Summit {F} cells={first[0].cells} {base} {k} say={(v) => t('tlive.parts.summit', { list: `p${first[0].partition}`, v: per(v) })} />
  {/if}
{/if}
{#if F.a < 20}
  <!-- A narrow screen has no column at the right: one line at the foot of the drawing. -->
  <text class="m halo" x={(F.a + F.b) / 2} y={y + h - 6} text-anchor="middle">{rows.map(([name, value]) => `${name} ${value}`).join(' · ')}</text>
{:else}
  {#each rows as [name, value], i (name)}
    {@const at = y + h / 2 - ((rows.length - 1) * 18) / 2 + i * 18 + 4.5}
    <text class="m" x={F.b + 24} y={at}>{name}</text>
    <text class="b" x={F.b + side - 14} y={at} text-anchor="end">{value}</text>
  {/each}
{/if}

<style>
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
</style>
