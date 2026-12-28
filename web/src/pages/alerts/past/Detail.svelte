<script lang="ts">
  // The episode chosen in the history, under « Que faire ? »: its name, its facts, the ways to its other screens, and the rest folded
  // (diagnosis, remedy, course, objects, linked alerts), read only when asked. One that the period does not hold is read apart.
  import AlertDetail from '../../../components/alerts/AlertDetail.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import Around from '../../../components/frame/Around.svelte';
  import { targetOf } from '../../../lib/around';
  import { channelLabel, cutMiddle } from '../../../lib/alerts';
  import { api, type AlertEpisode } from '../../../lib/api';
  import { dateTime, duration } from '../../../lib/format';
  import { t, tk, tn } from '../../../lib/i18n';
  import { objectPath } from '../../../lib/objectPath';
  import type { Picto } from '../../../lib/pictos';
  import { enc, href } from '../../../lib/router.svelte';
  import { objectOfAlert } from '../../../lib/alertKinds';
  import { factsOf, nameOf } from './rows';
  import { kindName } from './lanes';

  let { cluster, episodes, chosen, id, now, past }: { cluster: string; episodes: AlertEpisode[]; chosen?: AlertEpisode; id?: number; now: number; past: boolean } = $props();

  const words = { t, tn, tk };
  const base = $derived(`/c/${enc(cluster)}`);
  const wanted = $derived(id ?? chosen?.id);
  let open = $state(false);
  let read = $state.raw<AlertEpisode | 'gone' | null>(null);
  const listed = $derived(episodes.find((e) => e.id === wanted));
  const episode = $derived(listed ?? (read && read !== 'gone' && read.id === wanted ? read : undefined));
  const whole = $derived(read && read !== 'gone' && read.id === wanted ? read : undefined);

  $effect(() => {
    const [c, n] = [cluster, wanted];
    if (!n || (!open && listed)) return;
    const stop = new AbortController();
    api.alertEpisode(c, n, stop.signal).then(
      (e) => (read = e),
      () => !stop.signal.aborted && (read = 'gone'),
    );
    return () => stop.abort();
  });

  const ICONS: Record<string, Picto> = { topic: 'cylinder', group: 'people', broker: 'broker', connector: 'plug', machine: 'host', rack: 'rack', cluster: 'cluster' };
  const about = $derived(episode ? objectOfAlert(episode) : undefined);
  const boxed = $derived((episode?.items?.length ?? 0) > 1 ? undefined : targetOf(about?.kind ?? '', about?.name));
  const links = $derived.by(() => {
    if (!episode) return [];
    const o = about;
    const page = o?.name && ['topic', 'group', 'broker'].includes(o.kind) ? objectPath(base, o.kind, o.name) : undefined;
    return [
      ...(page && !boxed ? [{ href: href(page), name: o!.kind === 'broker' ? undefined : o!.name }] : []),
      ...(episode.root ? [{ href: href(`${base}/alerts`, { view: 'history', a: episode.root }), more: t('al.hist.linked') }] : []),
      { href: href(`${base}/events`, { at: episode.opened + 30 * 60_000, win: '1h' }), more: t('xway.moment'), testid: 'alert-events-moment' },
      { href: href(`${base}/alerts`, { view: 'rules' }) },
    ];
  });
</script>

{#if episode}
  <div class="pinned" data-testid="alert-pinned" data-id={episode.id}>
    {#snippet box()}<Around {cluster} target={boxed!} keep={href} at={undefined} />{/snippet}
    <ObjectDetail around={boxed ? box : undefined} icon={ICONS[about?.kind ?? 'cluster'] ?? 'bell'} title={nameOf(episode, words)} sub={`${kindName(episode, words)} · ${episode.ref}`} rows={factsOf(episode, episodes, now, past, words, { at: dateTime, for: duration })} {links}>
      {#snippet after()}
        <details bind:open data-testid="alert-more">
          <summary>{t('apast.more')}</summary>
          {#if whole}
            {#if (whole.items?.length ?? 0) > 1}
              <p class="list"><b>{t('apast.objects', { n: whole.items!.length })}</b> {whole.items!.map((i) => cutMiddle(i, 40)).join(', ')}</p>
            {/if}
            {#if whole.linked?.length}
              <p class="list"><b>{t('apast.linked', { n: whole.linked.length })}</b> {whole.linked.map((l) => `${tk(`alerts.kind.${l.kind}`, {}, l.kind)}${l.subject ? ` ${cutMiddle(l.subject, 30)}` : ''}`).join(', ')}</p>
            {/if}
            <AlertDetail episode={whole} diagnosis={whole.diagnosis} comment={whole.comment} {cluster} channelName={channelLabel} />
          {:else}
            <p>{t('al.hist.loading')}</p>
          {/if}
        </details>
      {/snippet}
    </ObjectDetail>
  </div>
{:else if read === 'gone'}
  <p data-testid="alert-pinned-gone">{t('al.gone')}</p>
{/if}

<style>
  .pinned {
    border-top: 1px solid var(--border);
    margin-top: var(--s3);
    padding-top: var(--s3);
  }
  summary {
    cursor: pointer;
    font-weight: 600;
  }
  .list {
    overflow-wrap: anywhere;
  }
</style>
