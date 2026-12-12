<script lang="ts">
  // The Activité pane of a broker (lot P3b, BR-18): the marks of the curves to choose, then what changed on the broker over the window of the
  // time band, and the way to all its events. The page gives the broker, the date, the window and the marks (kept between Activité and Santé).
  import Activity from '../../components/Activity.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import MarksPick from '../../components/MarksPick.svelte';
  import { keep } from '../../lib/links';
  import { t } from '../../lib/i18n';
  import { enc, router } from '../../lib/router.svelte';
  import type { pageMarks } from '../../lib/marksRead.svelte';

  let { id, cluster, at, win, marks }: { id: number; cluster: string; at: number | undefined; win: string | null; marks: ReturnType<typeof pageMarks> } = $props();

  const before = $derived(Number(router.query.get('before')) || undefined);
</script>

<section class="panel zone" aria-label={t('phys.broker.pane.activity')} data-testid="broker-activity">
  <MarksPick scope={marks.scope} read={marks.read} onchange={marks.set} compact />
</section>
<Activity {cluster} kind="broker" name={String(id)} {at} {win} {before} />
<p class="more">
  <a href={keep(`/c/${enc(cluster)}/events`, { subject: String(id), of: 'broker' })} data-testid="broker-activity-events-link">
    <CurveIcon name="events" size={14} testid="broker-activity-events-icon" /> {t('phys.broker.activity.events')} ↗
  </a>
</p>

<style>
  .zone {
    padding: var(--s3) var(--s4);
    margin-bottom: var(--s3);
    min-width: 0;
  }
  .more {
    margin: var(--s2) 0 0;
  }
</style>
