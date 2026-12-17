<script lang="ts">
  // The groups touched by the brokers of a machine or a rack (v32, lot B3b, figure 8h): « Groupes touchés par ses brokers : 23, dont 4 à
  // traiter », with the way to the list filtered on those brokers. The comptes are those of the list (`counts.class`), read with one line.
  import { untrack } from 'svelte';
  import { api } from '../lib/api';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { groupsHref } from '../lib/topology';
  import CurveIcon from './CurveIcon.svelte';

  let {
    cluster,
    brokers,
    at,
    base,
    keep,
    total = $bindable(null),
  }: { cluster: string; brokers: number[]; at?: number; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string; total?: number | null } = $props();

  const ids = $derived([...brokers].sort((a, b) => a - b));
  const idsKey = $derived(ids.join(','));
  const poll = new Poll();
  let act = $state(0);

  $effect(() => {
    // The text of the ids, not their array: the page gives a new one at each poll of the map, for the same brokers.
    const [c, key, d] = [cluster, idsKey, at];
    untrack(() => {
      total = null;
      if (!key) return poll.stop();
      poll.start(
        async (signal) => {
          const page = await api.groups(c, { broker: key, limit: 1, offset: 0, at: d }, signal);
          total = page.total;
          act = page.counts?.class.act ?? 0;
        },
        d === undefined,
      );
    });
    return () => poll.stop();
  });
</script>

{#if ids.length}
  <p class="zg" data-testid="zoom-groups">
    <CurveIcon name="people" size={14} testid="zoom-groups-icon" />
    {#if poll.status === 'failed' && total === null}
      <span data-testid="zoom-groups-failed">{t('zoomGroups.failed')}</span>
    {:else if total === null}
      <span class="muted loading">{t('common.loading')}</span>
    {:else if total === 0}
      <span data-testid="zoom-groups-none">{t('zoomGroups.none')}</span>
    {:else}
      <span data-testid="zoom-groups-sentence">{t('zoomGroups.touched', { n: num(total) })}{#if act > 0}{t('zoomGroups.act', { n: num(act) })}{/if}</span>
      <a href={groupsHref(keep, base, { broker: ids })} aria-label={t('zoomGroups.link')} data-testid="zoom-groups-link">↗</a>
    {/if}
  </p>
{/if}

<style>
  .zg {
    display: flex;
    gap: var(--s1);
    align-items: center;
    margin: var(--s2) 0;
    font-size: var(--t1);
  }
</style>
