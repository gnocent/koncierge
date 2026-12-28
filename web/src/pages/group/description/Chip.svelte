<script lang="ts">
  // A partition: « p4 » on the colour of the rack of the broker that serves it, hatched after the end of the log, hollow when it is awaited.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { rated } from '../../../lib/groupBytes';
  import { DASH } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { paint, rackKey } from './paint';
  import type { Chip } from './plan';

  let { chip, model, small, onpick }: { chip: Chip; model: GroupModel; small: boolean; onpick: (c: Chosen) => void } = $props();

  const row = $derived(chip.row);
  const colour = $derived(paint(row.rack, model.racks));
  const name = $derived(`p${row.partition}`);
  const y0 = $derived(chip.y - chip.h / 2);
  const hollow = $derived(chip.how !== 'held');
  const bubble = $derived(
    [
      `${row.topic} · ${name}`,
      t('gdescription.chip.broker', { id: row.leader ?? DASH, rack: row.rack ?? DASH }),
      model.manual && row.member ? t('gd.undeclared') : row.client ? t('gdescription.chip.member', { member: row.client, rack: row.hostRack ?? DASH }) : t('gdescription.chip.nobody'),
      t('gdescription.chip.rates', { produced: rated(row, 'produced'), read: rated(row, 'read') }),
    ].join('\n'),
  );
</script>

<DrawPick label={`${row.topic} ${name}`} pressed={chip.on} onpick={() => onpick({ kind: 'partition', key: partitionKey(row.topic, row.partition) })} data-testid="group-desc-partition" data-partition={partitionKey(row.topic, row.partition)} data-how={chip.how}>
  <g use:tip={bubble}>
    <rect class="paper" x={chip.x} y={y0} width={chip.w} height={chip.h} rx="6" />
    <rect x={chip.x} y={y0} width={chip.w} height={chip.h} rx="6" style:fill={row.undated && !hollow ? 'color-mix(in srgb, var(--muted) 30%, var(--surface))' : undefined} fill={hollow ? 'transparent' : row.past ? 'url(#gd-missing)' : `url(#gt-rack${rackKey(row.rack, model.racks)}-chip)`} style:stroke={chip.how === 'keeps' ? 'var(--warn)' : chip.on && chip.how !== 'waits' ? 'var(--accent)' : colour} stroke-width={(chip.on && chip.how !== 'waits') || chip.how === 'keeps' ? 2 : 1.2} stroke-dasharray={hollow ? '3 3' : undefined} />
    {#if row.past && !hollow}<rect class="paper" x={chip.x + 4} y={y0 + 2} width={chip.w - 8} height={Math.max(0, chip.h - 4)} rx="6" />{/if}
    <text class="b" x={chip.x + chip.w / 2} y={chip.y + 4.5} text-anchor="middle" font-size={small ? 12 : 13}>{name}</text>
  </g>
</DrawPick>

<style>
  .paper {
    fill: var(--surface);
  }
</style>
