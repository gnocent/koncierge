<script lang="ts">
  // One object of the drawing of the notes: its name, and for an alert how long it has lasted. Its look says what is written of it.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, fitMiddle, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { second, tag, type Chip } from './grid';
  import type { Words } from './top';

  let { chip, now, words, onpick }: { chip: Chip; now: number; words: Words; onpick: () => void } = $props();

  const BOLD = '600 13px sans-serif';
  const PLAIN = '13px sans-serif';

  const o = $derived(chip.o);
  const top = $derived(chip.cy - chip.h / 2);
  const slim = $derived(chip.w < 135);
  const tx = $derived(chip.x + (slim ? 8 : 28));
  const note = $derived(chip.two ? '' : tag(o, now, words.t));
  const flag = $derived(!!o.critical && o.level === 'alert');
  const font = $derived(o.told === 'none' && (o.level === 'calm' || o.level === 'unread') ? PLAIN : BOLD);
  const room = $derived(chip.x + chip.w - tx - 6 - (note ? textWidth(note, PLAIN) + 12 : 0) - (flag && !chip.two ? 16 : 0));
  // Names differ at either end: both are kept, the whole one in the bubble.
  const name = $derived(fitMiddle(o.name, room, font));
  const line = $derived(chip.two ? second(o, words.t) : '');
  const label = $derived([o.name, line || note, flag ? t('fi.draw.critical') : ''].filter(Boolean).join(', '));
  const icon = $derived(chip.h >= 24 ? 16 : 14);
</script>

<DrawPick {label} pressed={chip.chosen} {onpick} data-testid="notes-chip">
  <!-- The group tells the compiler these are SVG: under a component, a <title> alone would make them HTML. -->
  <g>
    <title>{label}</title>
    <rect class="nt-cell {o.kind === 'gone' ? 'gone' : `${o.level} ${o.told}`}" class:chosen={chip.chosen} x={chip.x} y={top} width={chip.w} height={chip.h} rx="7" />
    {#if !slim}<DrawPicto name={o.kind === 'group' ? 'people' : 'queue'} x={chip.x + 7} y={chip.cy - icon / 2} size={icon} />{/if}
    <text class={font === BOLD ? 'b' : ''} class:struck={o.kind === 'gone'} x={tx} y={chip.two ? chip.cy - 3 : chip.cy + 4.5}>{name}</text>
    {#if line}<text class="bad" x={tx} y={chip.cy + 14}>{fitEnd(line, chip.x + chip.w - tx - (flag ? 22 : 6), PLAIN)}</text>{/if}
    {#if note}<text class="bad" x={chip.x + chip.w - 7 - (flag && !chip.two ? 16 : 0)} y={chip.cy + 4.5} text-anchor="end">{note}</text>{/if}
    {#if flag}<DrawPicto name="critical" x={chip.x + chip.w - 18} y={chip.two ? chip.cy + 3 : chip.cy - 7} size={14} />{/if}
  </g>
</DrawPick>

<style>
  .struck {
    text-decoration: line-through;
  }
</style>
