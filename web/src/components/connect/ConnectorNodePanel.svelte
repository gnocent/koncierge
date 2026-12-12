<script lang="ts">
  // v34 C5.14: the sheet of a topic of the sankey of a connector (S-6), in the column on the right: its rate, for a sink its lag, and the shortcuts to
  // the screens where the same topic is seen (pictogram of the screen, then the arrow). Presentation only: it reads what `connectorSankey` gave.
  import type { ConnectorSankeyTopic } from '../../lib/connectorSankey';
  import { num, rate as shortRate } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    topic,
    type,
    topicHref,
    messagesHref,
    groupHref,
    onclose,
  }: {
    topic: ConnectorSankeyTopic;
    type: 'source' | 'sink';
    topicHref: string;
    messagesHref: string;
    /** A sink only: the group the connector reads with. */
    groupHref?: string;
    onclose: () => void;
  } = $props();

  const sink = $derived(type === 'sink');
  // All the shortcuts leave the screen: all go under « Open ».
  const ouvrir = $derived<Entree[]>([
    { key: 'topic', picto: 'cylinder', label: t('connector.nd.toTopic'), href: topicHref, testid: 'connector-node-topic', pictoTestid: 'connector-node-topic-icon' },
    { key: 'messages', picto: 'messages', label: t('connector.nd.toMessages'), href: messagesHref, testid: 'connector-node-messages', pictoTestid: 'connector-node-messages-icon' },
    ...(groupHref ? [{ key: 'group', picto: 'people' as const, label: t('connector.nd.toGroup'), href: groupHref, testid: 'connector-node-group', pictoTestid: 'connector-node-group-icon' }] : []),
  ]);
</script>

<div class="fiche" role="dialog" aria-label={topic.name} data-testid="connector-node-sheet" data-node={topic.name}>
  <div class="tete">
    <b class="titre" data-testid="connector-node-title">{topic.name}</b>
    <button type="button" class="x" aria-label={t('connector.nd.close')} onclick={onclose} data-testid="connector-node-close">×</button>
  </div>
  <dl class="faits">
    <dt>{sink ? t('connector.nd.rateRead') : t('connector.nd.rateWritten')}</dt>
    <dd data-testid="connector-node-rate">{topic.rate === undefined ? t('connector.nd.noSeries') : t('connector.nd.rateValue', { n: shortRate(topic.rate) })}</dd>
    {#if sink}
      <dt>{t('connector.nd.lag')}</dt>
      <dd data-testid="connector-node-lag">{topic.lag === undefined ? t('connector.nd.lagUnread') : t('connector.nd.lagValue', { n: num(topic.lag) })}</dd>
    {/if}
  </dl>
  <div class="sorties"><ObjectMenu {ouvrir} cle={`t:${topic.name}`} titre={topic.name} testid="connector-node-menu" /></div>
</div>

<style>
  .fiche {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .tete {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .titre {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .x {
    padding: 0 var(--s1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t3);
    line-height: 1;
  }
  .faits {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .sorties {
    display: flex;
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
</style>
