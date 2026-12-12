<script lang="ts">
  // Delete a group: its positions are erased (kept in the journal, from where the group is made again), its messages are not. The preview is at
  // once, with the card of the group, what Kafka would do alone, the three things an application meets when it starts again, and the ways to keep
  // the group instead. The name is typed again, or copied: the screen says exactly what differs.
  import { middleCut } from '../lib/actions';
  import type { ActionBody } from '../lib/api';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import ActionPanel from './ActionPanel.svelte';

  let {
    cluster,
    group,
    onkeep,
    onclose,
  }: {
    cluster: string;
    group: string;
    /** The ways to keep the group: move it to the end of the log, or make a new group positioned as it is. */
    onkeep: (way: 'reset-end' | 'fresh') => void;
    onclose: () => void;
  } = $props();

  const request: ActionBody = $derived({ kind: 'group.delete', group });
  const cut = $derived(middleCut(group));
</script>

<ActionPanel {cluster} title={t('action.groupDelete.title', { group: cut })} {request} label={t('action.groupDelete.confirm')} live help={t('action.groupDelete.help')} {onclose}>
  {#if cut !== group}
    <p class="long" data-testid="group-delete-long" use:tip={group}>{t('action.groupDelete.long', { name: group, n: group.length })}</p>
  {/if}
  <div class="keep" data-testid="group-delete-keep">
    <span class="muted">{t('action.groupDelete.keep')}</span>
    <button type="button" class="act" onclick={() => onkeep('reset-end')} data-testid="group-delete-keep-end">{t('action.groupDelete.keep.end')}</button>
    <button type="button" class="act" onclick={() => onkeep('fresh')} data-testid="group-delete-keep-fresh">{t('action.fresh')}</button>
  </div>
</ActionPanel>

<style>
  .long {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    word-break: break-all;
  }
  .keep {
    flex: 1 1 100%;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
</style>
