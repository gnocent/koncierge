<script lang="ts">
  // The reader of a manual group, that Kafka does not know: a dashed box across the racks, with what it reads of each partition.
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { per } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import Chip from './Chip.svelte';
  import type { DescriptionPlan } from './plan';

  let { box, model, part, small = false, onpick }: { box: NonNullable<DescriptionPlan['reader']>; model: GroupModel; part: 'back' | 'front'; small?: boolean; onpick: (c: Chosen) => void } = $props();
</script>

{#if part === 'back'}
  <rect class="reader" x={box.x0} y={box.y0} width={box.x1 - box.x0} height={box.y1 - box.y0} rx="12" />
{:else}
  <g data-testid="group-desc-reader">
    <Pic name="people" x={box.x0 + 16} y={box.y0 + 17} size={34} />
    <text class="b" x={box.x0 + 62} y={box.y0 + 32} font-size="18">{t('gd.undeclared')}</text>
    <text class="m" x={box.x0 + 62} y={box.y0 + 52}>{t('gdescription.reader.picks')}</text>
    {#each box.chips as c (c.row.topic + c.row.partition)}
      <Chip chip={c} {model} {small} {onpick} />
      {#if !small}<text class={c.row.late ? 'bad' : 'm'} x={c.x + 48} y={c.y + 4.5}>{t('gdescription.reads', { v: per(c.row.read) })}</text>{/if}
    {/each}
    <text class="m" x={box.x0 + 16} y={box.y1 - 34}>{t('gdescription.reader.unknown')}</text>
    <text class="m" x={box.x0 + 16} y={box.y1 - 16}>{t('gdescription.reader.howMany')}</text>
  </g>
{/if}

<style>
  .reader {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-width: 1.6;
    stroke-dasharray: 6 5;
  }
</style>
