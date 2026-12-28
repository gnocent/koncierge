<script lang="ts">
  // What is folded under the alert chosen: the diagnosis, its objects, its course and sendings, the linked alerts. Nothing is read until opened.
  import AlertDetail from '../../../components/alerts/AlertDetail.svelte';
  import LinkedAlerts from '../../../components/alerts/LinkedAlerts.svelte';
  import AlertFacts from '../../../components/exploitation/AlertFacts.svelte';
  import { channelLabel } from '../../../lib/alerts';
  import type { ChannelSetting, FollowedAlert } from '../../../lib/api';
  import { num } from '../../../lib/format';
  import { t, tk } from '../../../lib/i18n';

  let { alert: a, cluster, channels, settings, publicUrl, now }: { alert: FollowedAlert; cluster: string; channels: string[]; settings: ChannelSetting[]; publicUrl: string; now: number } = $props();

  const ep = $derived(a.episode);
  let open = $state({ why: false, objects: false, course: false, linked: false });
  const title = $derived(`${tk(`alerts.kind.${a.kind}`, {}, a.kind)}${a.subject ? ` · ${a.subject}` : ''}`);
</script>

<div class="more" data-testid="alert-more" data-id={ep?.id}>
  {#if ep}
    <details bind:open={open.why} data-testid="alert-more-why">
      <summary>{t('anow.more.why')}</summary>
      {#if open.why}<AlertDetail episode={ep} link={a.link} diagnosis={a.diagnosis ?? ep.diagnosis} comment={a.comment ?? ep.comment} {cluster} channelName={channelLabel} />{/if}
    </details>
  {/if}
  <details bind:open={open.objects} data-testid="alert-more-objects">
    <summary>{t('anow.more.objects', { n: num(a.total) })}</summary>
    {#if open.objects}<AlertFacts part="objects" alert={a} {cluster} {channels} {settings} {publicUrl} {now} />{/if}
  </details>
  <details bind:open={open.course} data-testid="alert-more-course">
    <summary>{t('anow.more.course')}</summary>
    {#if open.course}<AlertFacts part="course" alert={a} {cluster} {channels} {settings} {publicUrl} {now} />{/if}
  </details>
  {#if a.linked?.length}
    <details bind:open={open.linked} data-testid="alert-more-linked">
      <summary>{t('anow.more.linked', { n: num(a.linked.length) })}</summary>
      {#if open.linked}<LinkedAlerts linked={a.linked} rootTitle={title} info={a.root_info} deliveries={ep?.deliveries ?? []} rootTaken={!!ep?.taken} />{/if}
    </details>
  {/if}
</div>

<style>
  .more {
    margin: var(--s2) 0;
    min-width: 0;
  }
  details {
    border-top: 1px solid var(--border);
    padding: var(--s1) 0;
  }
  summary {
    cursor: pointer;
    font-weight: 600;
  }
</style>
