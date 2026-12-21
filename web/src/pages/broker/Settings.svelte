<script lang="ts">
  // The Réglages pane of a broker (lot P3b, BR-16): the gap to its peers first, then the whole list of its settings in the last view (`view=all`).
  // The list reads the cluster live: that reading starts only when the view opens.
  import { untrack } from 'svelte';
  import { api, type BrokerDetail, type ConfigGaps } from '../../lib/api';
  import { dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, router } from '../../lib/router.svelte';
  import { keep } from '../../lib/links';
  import ConfigPanel from '../../components/ConfigPanel.svelte';
  import PeerGaps from '../../components/physique/PeerGaps.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import ViewSwitch from '../../components/frame/ViewSwitch.svelte';

  let { broker, id, cluster, at }: { broker: BrokerDetail; id: number; cluster: string; at: number | undefined } = $props();

  const view = $derived(router.query.get('view') === 'all' ? 'all' : 'gaps');
  const views = $derived([
    { id: 'gaps', titre: t('phys.settings.view.gaps'), picto: 'overview' as const, testid: 'broker-settings-as-gaps' },
    { id: 'all', titre: t('phys.settings.view.all'), picto: 'configuration' as const, testid: 'broker-settings-as-all' },
  ]);

  // The comparison is the collection's: read with the pane, again at the pace of the live view.
  let answer = $state.raw<ConfigGaps | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      answer = null;
      poll.reset();
      poll.start(async (signal) => {
        const r = await api.configGaps(c, d, signal);
        if (!signal.aborted) answer = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const to = (view?: 'all') => keep(`/c/${enc(cluster)}/b/${id}`, { tab: 'config', view });
  const mine = $derived((answer?.gaps ?? []).filter((g) => g.differ.some((d) => d.broker === id)).length);
  const indicators = $derived<Indicateur[]>([
    { id: 'keys', valeur: answer ? num(answer.tracked) : '?', libelle: t('phys.settings.keys'), bulle: t('phys.settings.keysTip'), picto: 'configuration', href: to(), testid: 'broker-settings-keys' },
    { id: 'gaps', valeur: answer && answer.brokers > 1 && answer.compared?.includes(id) ? num(mine) : '–', libelle: t('phys.settings.gaps'), bulle: t('phys.settings.gapsTip'), picto: 'overview', href: to(), testid: 'broker-settings-gaps' },
    {
      id: 'read',
      valeur: answer?.read_at ? dateTime(answer.read_at) : t('phys.settings.unread'),
      libelle: t('phys.settings.read'),
      bulle: t('phys.settings.readTip'),
      picto: 'hourglass',
      href: to('all'),
      testid: 'broker-settings-read',
    },
  ]);
</script>

{#if view === 'gaps'}
  <Indicators items={indicators} testid="broker-settings-band" />
{/if}
<div class="bar" data-testid="broker-settings-bar">
  <ViewSwitch items={views} valeur={view} onchange={(v) => router.set({ view: v === 'all' ? 'all' : null })} />
</div>
{#if view === 'gaps'}
  <PeerGaps {answer} {id} failed={poll.status === 'failed' ? poll.message : ''} />
{:else}
  <section class="panel zone config" aria-label={t('broker.config')}>
    <header><h2>{t('broker.config')}</h2></header>
    {#key id}
      <ConfigPanel
        {at}
        load={(s) => api.brokerConfig(cluster, id, s)}
        dated={broker.config}
        datedSource="STATIC_BROKER_CONFIG"
        set={(source) => source !== 'DEFAULT_CONFIG'}
        nothingSet={t('config.nothingOnBroker')}
        object="broker"
      />
    {/key}
  </section>
{/if}

<style>
  .bar {
    display: flex;
    align-items: center;
    margin-bottom: var(--s3);
  }
  .zone {
    padding: var(--s3) var(--s4);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
</style>
