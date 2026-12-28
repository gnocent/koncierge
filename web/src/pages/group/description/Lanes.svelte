<script lang="ts">
  // The places: a lane by rack on both sides; on the left, its partitions and the broker that serves each.
  import { fitMiddle } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { per } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Chip from './Chip.svelte';
  import { paint } from './paint';
  import type { DescriptionPlan } from './plan';

  let { p, model, part, href, onpick }: { p: DescriptionPlan; model: GroupModel; part: 'back' | 'front'; href: (broker: number) => string; onpick: (c: Chosen) => void } = $props();

  const rackOf = (rack: string | null) => (rack ? t('gdescription.rack', { rack }) : t('gdescription.rackUnknown'));
  // A long name stops at the edge of its lane, whole under the pointer.
  const short = (said: string) => fitMiddle(said, p.x.l1 - p.x.l0 - 40, `600 14px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`);
</script>

{#each p.lanes as l (l.rack)}
  {#if part === 'back'}
    {@const colour = paint(l.rack, model.racks)}
    <rect x={p.x.l0} y={l.y0} width={p.x.l1 - p.x.l0} height={l.y1 - l.y0} rx="10" style:fill={colour} opacity="0.08" />
    <rect x={p.x.l0} y={l.y0} width="4" height={l.y1 - l.y0} rx="2" style:fill={colour} opacity="0.75" />
    {#if !p.nobody && !p.reader}
      <rect x={p.x.r0} y={l.y0} width={p.x.r1 - p.x.r0} height={l.y1 - l.y0} rx="10" style:fill={colour} opacity="0.08" />
      <rect x={p.x.r1 - 4} y={l.y0} width="4" height={l.y1 - l.y0} rx="2" style:fill={colour} opacity="0.75" />
    {/if}
  {:else}
    <g data-testid="group-desc-lane" data-rack={l.rack ?? ''}>
      <Pic name="rack" x={p.x.l0 + 12} y={l.y0 + 8} size={16} />
      <text class="b" x={p.x.l0 + 34} y={l.y0 + 21}>{short(rackOf(l.rack))}<title>{rackOf(l.rack)}</title></text>
    </g>
    {#each l.sources as s (s.row.key)}
      <Chip chip={s} {model} small={p.tight} {onpick} />
      {#if s.text}
        {#if s.hot}
          <text class="b" x={s.text.x} y={s.text.y + 4.5}>{t('gdescription.rate', { v: per(s.row.produced) })}</text>
        {:else if s.row.leader !== null}
          <a href={href(s.row.leader)} data-go><text x={s.text.x} y={s.text.y + 4.5}>{t('group.roles.broker', { id: s.row.leader })}</text></a>
        {:else}
          <text class="m" x={s.text.x} y={s.text.y + 4.5}>{t('gdescription.noLeader')}</text>
        {/if}
      {/if}
    {/each}
  {/if}
{/each}
