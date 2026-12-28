<script lang="ts">
  // The right column of a Streams application: the object chosen, the gesture that gives copies to a store that has one, and the ways out.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { api, type Remedies, type StreamApp } from '../../lib/api';
  import { t, tn } from '../../lib/i18n';
  import { gestureHref } from '../../lib/remedy';
  import { enc, href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { detail, type Choice, type Way } from './detail';

  let { app, choice, cluster, base, keep, past }: { app: StreamApp; choice: Choice; cluster: string; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string; past: boolean } = $props();

  const sheet = $derived(detail(app, choice, { t, tn }));

  // The gesture is the remedy already delivered: its preview, its right and its approval are those of the problem. One read a cluster: a
  // reading lost and found again hides the gesture and shows it, and asks nothing again.
  const REPLICATION = 'streams_single_copy.replication';
  let remedies = $state<Remedies | null>(null);
  let asked = '';
  const oneCopy = $derived(!past && !!app.checks?.some((c) => c.check === 'one_copy'));
  $effect(() => {
    const c = cluster;
    if (!oneCopy || asked === c) return;
    asked = c;
    remedies = null;
    api.remedies(c, 'streams_single_copy').then(
      (r) => {
        if (asked === c) remedies = r;
      },
      () => {
        if (asked === c) asked = '';
      },
    );
  });

  const gesture = $derived(oneCopy && remedies?.can_act && sheet?.single ? remedies.entries.find((e) => e.code === REPLICATION)?.gestures?.find((g) => g.item === sheet.single!.topic && !g.reason && g.body) : undefined);
  const actions = $derived(
    gesture
      ? [{ text: sheet!.single!.copies ? t('streams.checks.copies', { n: sheet!.single!.copies }) : t('streams.checks.copiesBare'), primary: true, testid: 'stream-check-prepare', onclick: () => location.assign(gestureHref(cluster, 'streams_single_copy', REPLICATION, gesture)) }]
      : [],
  );

  const topic = $derived(`${base}/t/${enc(sheet?.topic ?? '')}`);
  function way(w: Way) {
    switch (w) {
      case 'topic':
        return { href: keep(topic), testid: 'stream-node-topic-link' };
      case 'messages':
        return { href: keep(topic, { tab: 'messages' }), testid: 'stream-node-messages' };
      case 'events':
        return { href: keep(`${base}/events`, sheet?.at ? { at: String(sheet.at) } : undefined), more: sheet?.at ? t('sapp.detail.then') : undefined };
      case 'alert':
        // Only for one who may write rules, and never at a past date.
        return !past && session.info?.super ? { href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: app.name }) } : null;
    }
  }
  // The other groups that read the repartition chosen are a click away.
  const readers = $derived((choice.kind === 'rep' ? app.anomalies.filter((a) => a.topic === choice.key) : []).map((a) => ({ name: a.group, more: t('sapp.topo.reader'), href: keep(`${base}/g/${enc(a.group)}`), testid: 'stream-node-reader' })));
  const links = $derived([...(sheet?.ways ?? []).map(way).filter((l) => l !== null), ...readers]);
</script>

{#if sheet}
  <div data-testid="stream-node-panel" data-kind={choice.kind} data-node={choice.key}>
    <ObjectDetail icon={sheet.icon} title={sheet.title} titleTestid="stream-node-title" rows={sheet.rows} {links} {actions} />
    {#if router.query.get('lu')}<button type="button" class="close" onclick={() => router.set({ lu: null })} data-testid="stream-node-close">{t('streams.node.close')}</button>{/if}
  </div>
{/if}

<style>
  .close {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
</style>
