<script lang="ts">
  // The counters of the page of the alerts, in the band that every cluster screen has: what goes on, what nobody has seen,
  // what someone has taken. Each says in a bubble what it counts.
  import SummaryBand, { type SummaryBlock } from '../SummaryBand.svelte';
  import type { AlertCounts } from '../../lib/alerts';
  import { dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let { counts, takers, closed, alone, aloneNeverSeen, since }: { counts: AlertCounts; takers: string[]; closed: number; alone: number; aloneNeverSeen: number; since: number } = $props();

  const blocks = $derived<SummaryBlock[]>([
    {
      key: 'alerts-running',
      picto: 'bell',
      label: t('al.sum.running'),
      value: num(counts.running),
      detail: counts.severe ? t('al.sum.severe', { n: num(counts.severe) }) : undefined,
      tip: t('al.sum.running.tip'),
    },
    {
      key: 'alerts-not-seen',
      picto: 'caution',
      label: t('al.sum.notSeen'),
      value: num(counts.notSeen),
      tip: t('al.sum.notSeen.tip'),
    },
    {
      key: 'alerts-taken',
      picto: 'people',
      label: t('al.sum.taken'),
      value: num(counts.taken),
      detail: takers.length ? t('al.sum.by', { who: takers.join(', ') }) : undefined,
      tip: t('al.sum.taken.tip'),
    },
    {
      key: 'alerts-closed',
      picto: 'events',
      label: t('al.sum.closed'),
      value: num(closed),
      detail: since ? t('al.sum.closed.d', { from: dateTime(since) }) : undefined,
      tip: t('al.sum.closed.tip'),
    },
    {
      key: 'alerts-alone',
      picto: 'hourglass',
      label: t('al.sum.alone'),
      value: num(alone),
      detail: alone ? t('al.sum.alone.d', { n: num(aloneNeverSeen) }) : undefined,
      tip: t('al.sum.alone.tip'),
    },
  ]);
</script>

<SummaryBand {blocks} />
