<script lang="ts">
  // « Aller voir » (Description pane of a broker): a shortcut to each other view of the broker, with a sentence of its state said from what the page already holds.
  import type { BrokerDetail } from '../../lib/api';
  import { keep } from '../../lib/links';
  import { enc, href, router } from '../../lib/router.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { num, pct, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { level, type Thresholds } from '../../lib/limits';

  let {
    broker,
    cluster,
    used,
    diskLimits,
    stale,
    hrefOf,
  }: {
    broker: BrokerDetail;
    cluster: string;
    /** The share of the fullest disk, when known. */
    used: number | null;
    diskLimits: Thresholds;
    /** Set aside by the collection: the figures are the last it heard. */
    stale: boolean;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
  } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  type Go = { id: string; picto: 'copies' | 'flow' | 'gauge' | 'hourglass' | 'events' | 'people' | 'stamp'; title: string; say: string; href: string; testid: string };
  const goTo = $derived.by<Go[]>(() => {
    const disk = used === null ? t('phys.broker.go.health') : t(level(used, diskLimits) === 'ok' ? 'phys.broker.go.healthDisk' : 'phys.broker.go.healthDiskHigh', { pct: pct(used * 100) });
    return [
      { id: 'replicas', picto: 'copies', title: t('phys.broker.pane.replicas'), say: broker.out_of_isr > 0 ? t('phys.broker.go.replicasIsr', { n: num(broker.replicas), isr: num(broker.out_of_isr) }) : t('phys.broker.go.replicas', { n: num(broker.replicas), led: num(broker.leaders) }), href: hrefOf('replicas'), testid: 'broker-go-replicas' },
      { id: 'health', picto: 'gauge', title: t('phys.broker.pane.health'), say: stale ? t('phys.broker.go.healthMute', { at: broker.values_at ? timeOfDay(broker.values_at, true) : '—' }) : disk, href: hrefOf('health'), testid: 'broker-go-health' },
      { id: 'restarts', picto: 'hourglass', title: t('phys.broker.pane.restarts'), say: t(stale ? 'phys.broker.go.restartsMute' : 'phys.broker.go.restarts'), href: hrefOf('restarts'), testid: 'broker-go-restarts' },
      { id: 'activity', picto: 'events', title: t('phys.broker.pane.activity'), say: t('phys.broker.go.activity'), href: hrefOf('activity'), testid: 'broker-go-activity' },
      { id: 'groups', picto: 'people', title: t('broker.toTopology'), say: t('phys.broker.go.groups'), href: href(`${base}/org`, { tab: 'groups', as: 'topology', side: 'brokers', pick: String(broker.id), at: router.query.get('at') }), testid: 'broker-to-topology' },
      { id: 'version', picto: 'stamp', title: t('phys.broker.go.versionTitle'), say: t('phys.broker.go.version'), href: keep(`${base}/operations`, { block: 'versions' }), testid: 'broker-go-version' },
      { id: 'summary', picto: 'flow', title: t('phys.broker.pane.summary'), say: t('phys.broker.go.summary'), href: hrefOf('summary'), testid: 'broker-to-activity' },
    ];
  });
</script>

<section class="bloc goto" aria-label={t('phys.broker.go.title')} data-testid="broker-goto">
  <h2>{t('phys.broker.go.title')}</h2>
  {#each goTo as g (g.id)}
    <a class="go" href={g.href} data-testid={g.testid}>
      <CurveIcon name={g.picto} size={18} testid="{g.testid}-icon" />
      <span class="gt"><b>{g.title}</b><span class="muted" data-testid="{g.testid}-say">{g.say}</span></span>
      <span aria-hidden="true">↗</span>
    </a>
  {/each}
</section>

<style>
  /* Three columns: the seven shortcuts stand on three rows, the Activity last. One column when the page is narrow. */
  .goto {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    column-gap: var(--s3);
  }
  .goto h2 {
    grid-column: 1 / -1;
  }
  @media (max-width: 900px) {
    .goto {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .go {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border-radius: var(--r2);
    color: var(--text);
    text-decoration: none;
  }
  .go:hover {
    background: var(--border);
  }
  .gt {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }
  .bloc {
    margin-bottom: var(--s3);
  }
  .bloc h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
</style>
