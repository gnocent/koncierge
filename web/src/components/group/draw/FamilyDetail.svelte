<script lang="ts">
  // The detail of a family of topics in the right column, the same for every drawing of a large consumer group that gathers its topics.
  import type { ComponentProps } from 'svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, kilo, per, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import ObjectDetail from './ObjectDetail.svelte';
  import Zoom from './Zoom.svelte';

  /** `family`: its name, one of `model.topics[].family`. */
  let { family, model, links = [], pin }: { family: string; model: GroupModel; links?: ComponentProps<typeof ObjectDetail>['links']; pin?: ComponentProps<typeof ObjectDetail>['pin'] } = $props();

  const topics = $derived(model.topics.filter((tp) => tp.family === family));
  const rows = $derived(topics.flatMap((tp) => tp.rows));
  /** What some topics have no reading for is « at least ». */
  const sum = (of: 'lag' | 'produced' | 'read', say: (v: number) => string) => {
    const read = topics.map((tp) => tp[of]).filter((v) => v !== null);
    return read.length ? `${read.length < topics.length ? '≥ ' : ''}${say(read.reduce((a, v) => a + v, 0))}` : DASH;
  };
  const lines = $derived.by<ComponentProps<typeof ObjectDetail>['rows']>(() => {
    const late = topics.reduce((a, tp) => a + tp.late, 0);
    const oldest = topics.reduce<{ behind: number; open: boolean } | null>((a, tp) => (tp.behind !== null && tp.behind > (a?.behind ?? 0) ? { behind: tp.behind, open: tp.open } : a), null);
    const tone = lateTone({ late, behind: oldest?.behind ?? null });
    const rate = (v: number) => t('gfilter.rate', { v: per(v) });
    return [
      { label: t('gfilter.d.topics'), value: count(topics.length) },
      { label: t('gfilter.d.partitions'), value: count(topics.reduce((a, tp) => a + tp.partitions, 0)) },
      ...(late ? [{ label: t('gfilter.d.late'), value: count(late), tone }] : []),
      { label: t('gfilter.d.lag'), value: sum('lag', kilo), tone },
      { label: t('gfilter.d.produced'), value: sum('produced', rate) },
      { label: t('gfilter.d.read'), value: sum('read', rate) },
      ...(late && oldest ? [{ label: t('gfilter.d.oldest'), value: oldest.open ? t('gfilter.worst.open', { d: span(oldest.behind) }) : span(oldest.behind), tone }] : []),
    ];
  });
</script>

<ObjectDetail icon="folder" title={family} titleTestid="group-family-title" rows={lines} {links} {pin}>
  {#snippet below()}<Zoom chosen={{ kind: 'family', key: family }} {model} {rows} />{/snippet}
</ObjectDetail>
