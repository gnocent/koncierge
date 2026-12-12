<script lang="ts">
  // v34 C3a.16: the sheet of a node of the sankey of a group (S-2), in the column on the right: a machine (host, members, partitions held, rate read)
  // or a topic (rate read, lag), and the menu of the object (« Ouvrir »: the screens where the same object is seen, pictogram of the screen). Every
  // figure has its word. Presentation only: it reads what `groupSankey` gave, nothing more.
  import { num, rate as shortRate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { SankeyMachine, SankeyTopic } from '../../lib/groupSankey';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    node,
    machineHref,
    topicHref,
    lagHref,
    onclose,
  }: {
    node: SankeyMachine | SankeyTopic;
    machineHref: string;
    topicHref: string;
    lagHref: string;
    onclose: () => void;
  } = $props();

  const machine = $derived('members' in node ? node : null);
  const topic = $derived('members' in node ? null : node);
  const title = $derived(machine ? (machine.host ?? t('group.sk.unknown')) : (topic?.name ?? ''));
  const held = $derived(machine ? machine.partitions.length + machine.more : 0);
  // Every exit leads to another screen: « Ouvrir » (L1b-12a). The key is the id of the node of the drawing.
  const ouvrir = $derived<Entree[]>(
    machine
      ? [{ key: 'machines', picto: 'machine', label: t('group.skd.toMachines'), href: machineHref, testid: 'group-sankey-sheet-machines', pictoTestid: 'group-sankey-sheet-machines-icon' }]
      : [
          { key: 'topic', picto: 'cylinder', label: t('group.skd.toTopic'), href: topicHref, testid: 'group-sankey-sheet-topic', pictoTestid: 'group-sankey-sheet-topic-icon' },
          { key: 'lag', picto: 'hourglass', label: t('group.skd.toLag'), href: lagHref, testid: 'group-sankey-sheet-lag-link', pictoTestid: 'group-sankey-sheet-lag-icon' },
        ],
  );
</script>

<div class="fiche" role="dialog" aria-label={title} data-testid="group-sankey-sheet" data-node={node.id}>
  <div class="tete">
    <b class="titre" data-testid="group-sankey-sheet-title">{title}</b>
    <button type="button" class="x" aria-label={t('group.skd.close')} onclick={onclose} data-testid="group-sankey-sheet-close">×</button>
  </div>
  <dl class="faits">
    {#if machine}
      <dt>{t('group.skd.host')}</dt>
      <dd data-testid="group-sankey-sheet-host">{machine.host ?? t('group.sk.unknown')}</dd>
      <dt>{t('group.skd.members')}</dt>
      <dd data-testid="group-sankey-sheet-members">{tn('group.sk.members', machine.members.length)} · {machine.members.join(', ')}</dd>
      <dt>{t('group.skd.partitions')}</dt>
      <dd data-testid="group-sankey-sheet-partitions">{tn('group.sk.partitions', held)}{#if machine.partitions.length}{' · '}{machine.partitions.join(', ')}{#if machine.more > 0}{', '}{t('group.sk.more', { n: num(machine.more) })}{/if}{/if}</dd>
    {/if}
    <dt>{t('group.skd.rate')}</dt>
    <dd data-testid="group-sankey-sheet-rate">{topic?.unread ? t('group.sk.unread') : t('flow.rate', { n: shortRate(node.rate) })}</dd>
    {#if node.lag !== undefined}
      <dt>{t('group.skd.lag')}</dt>
      <dd data-testid="group-sankey-sheet-lag">{t('group.skd.lagValue', { n: num(node.lag) })}</dd>
    {/if}
  </dl>
  <div class="go"><ObjectMenu {ouvrir} cle={node.id} titre={title} testid="group-sankey-sheet-menu" /></div>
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
</style>
