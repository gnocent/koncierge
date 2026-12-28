<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The map of the families: a line that says what the surface is, then a basin for each family.
  import { pave, scale } from '../../lib/inventory/surfaces';
  import { written } from '../../lib/format';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import type { Axis } from './address';
  import Basin from './Basin.svelte';
  import type { Cells } from '../../lib/fil';
  import { commonPrefix, type SaidFamily } from './says';
  import { isCrowd } from './top';

  let { families, place, axis, chosen, common, past, w, h, onpick, nextOf, curves }: { families: SaidFamily[]; /** What every family the server rendered holds, none when a filter of the server is set: the part of each in it. */ place?: number; axis: Axis; /** Over 24 h, for each family. */ curves?: Map<string, { cells: Cells; behind?: Cells; from: number; step: number }>; chosen: string | undefined; common: boolean; past: boolean; w: number; h: number; onpick: (name: string) => void; nextOf?: (name: string) => Next | undefined } = $props();

  // The bytes are not kept in the past: the surface is then the partitions, and the line says so.
  const value = (f: SaidFamily) => (past ? f.partitions : f.bytes);
  const map = $derived.by(() => {
    const n = families.length;
    const got = scale(families, value, { cap: 0.42, least: n > 30 ? 0.78 / n : n > 6 ? 0.62 / n : 0.08 });
    return { ...got, tiles: pave([...got.tiles].sort((a, b) => b.v - a.v), 9, TOP - 2, w - 18, h - TOP - 2) };
  });
  const prefix = $derived(commonPrefix(families.map((f) => f.name)));
  const crowd = $derived(isCrowd(families));
  // The field of the filter stands at the right of the line, where the card is wide enough.
  const beside = $derived(w >= 640);
  const room = $derived(w - 28 - (beside ? 350 : 0));
  const TOP = $derived(beside ? 46 : 30);

  // What the surface is, and what was changed in its scale; what does not fit is left out, the last first.
  const line = $derived.by(() => {
    const x = written(map.times, map.times >= 10 ? 0 : 1);
    const head = `${t('fboard.surface.label')} ${t(past ? 'fboard.surface.partitions' : 'fboard.surface.bytes')}.`;
    const cut = map.times > 1;
    const notes = cut ? [` ${t('fboard.surface.cut', { x })}`, ...(map.small ? [` ; ${t('fboard.surface.andSmall')}`] : [])] : map.small ? [` ${t('fboard.surface.small')}`] : [];
    if (prefix) notes.push(`. ${t('fboard.surface.prefix', { p: prefix })}`);
    while (notes.length && textWidth(head + notes.join(''), '13px sans-serif') > room) notes.pop();
    return head + notes.join('');
  });
</script>

<text class="m" x="14" y={beside ? 28 : 19}>{fitMiddle(line, room, '13px sans-serif')}</text>
{#each map.tiles as tile (tile.item.name)}
  <Basin family={tile.item} {tile} {axis} share={past || !place ? undefined : Math.round((100 * tile.item.bytes) / place)} curve={curves?.get(tile.item.name) && { cells: curves.get(tile.item.name)!.cells, ages: axis === 'lag' ? curves.get(tile.item.name)!.behind : undefined, read: axis === 'read', from: curves.get(tile.item.name)!.from, step: curves.get(tile.item.name)!.step }} common={common || crowd} {prefix} chosen={tile.item.name === chosen} zoom={nextOf?.(tile.item.name)} onpick={() => onpick(tile.item.name)} />
{/each}
