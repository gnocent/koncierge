<script lang="ts">
  // The Description pane of a broker (0.40, lot 3): what the broker is. The blocks arrive one by one (where it is, what it carries, its disks,
  // its essential settings, the flow, the identity, the way to the other panes).
  import type { Snippet } from 'svelte';
  import type { BrokerDetail, ClusterMap } from '../../lib/api';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { t } from '../../lib/i18n';
  import type { Thresholds } from '../../lib/limits';
  import BrokerDisks from '../../components/BrokerDisks.svelte';
  import BrokerIdentity from '../../components/BrokerIdentity.svelte';
  import DescGoto from './DescGoto.svelte';
  import DescFlow from './DescFlow.svelte';
  import DescLoad from './DescLoad.svelte';
  import DescSettings from './DescSettings.svelte';
  import DescWhere from './DescWhere.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    health,
    used,
    diskLimits,
    stale,
    hrefOf,
    onsim,
    onside,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    map?: ClusterMap | null;
    health: Health | null;
    /** The share of the fullest disk, when known. */
    used: number | null;
    diskLimits: Thresholds;
    stale: boolean;
    /** The address of a pane of this broker. */
    hrefOf: (pane: string) => string;
    onsim?: () => void;
    /** Hands the detail of the node clicked in the flow to the column on the right (none: nothing is open). */
    onside?: (detail: Snippet | undefined) => void;
  } = $props();

  /** How many brokers the cluster has, by its map (none read: the settings are not compared). */
  const brokers = $derived(map?.racks.reduce((n, r) => n + r.machines.reduce((k, m) => k + m.brokers.length, 0), 0) ?? 0);
</script>

<section aria-label={t('phys.broker.pane.description')} data-testid="broker-description">
  <h2>{t('phys.broker.pane.description')}</h2>
  <div class="desc">
    <DescWhere {broker} {id} {cluster} {at} {map} {health} {onsim} />
    <DescLoad {cluster} {broker} {at} />
    <BrokerDisks dirs={broker.log_dirs} limits={diskLimits} live={at === undefined} />
    <DescSettings {cluster} {broker} {brokers} {at} />
  </div>
  <!-- The two folded blocks share one row; an opened one takes the whole row and the other goes below. -->
  <div class="folds">
    <DescFlow {id} {cluster} {at} {onside} />
    <BrokerIdentity {broker} />
  </div>
  <DescGoto {broker} {cluster} {used} {diskLimits} {stale} {hrefOf} />
</section>

<style>
  .folds {
    display: grid;
    align-items: start;
    gap: var(--s3);
    margin-bottom: var(--s3);
  }
  .folds > :global(details) {
    margin: 0;
  }
  @media (min-width: 1100px) {
    .folds {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .folds > :global(details[open]) {
      grid-column: 1 / -1;
    }
  }
  /* The four cards of what the broker is: one column, two side by side when the page has the room. */
  .desc {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    margin-bottom: var(--s3);
  }
  .desc > :global(section) {
    min-width: 0;
    margin: 0;
  }
  @media (min-width: 1100px) {
    .desc {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
