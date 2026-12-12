<script lang="ts">
  // Remove a static member (`group.instance.id`) from its group: Kafka keeps its partitions until its session expires, so a member that is gone for
  // good leaves them with no reader. Only the identifier and the instance that the preview read go to Kafka, which refuses itself a member that came
  // back under another identifier. The whole group rebalances; positions and messages stay.
  import type { ActionBody, GroupMember } from '../lib/api';
  import { t } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';

  let { cluster, group, member, initial, onclose }: { cluster: string; group: string; member: Pick<GroupMember, 'id' | 'instance_id' | 'client_host'>; initial?: ActionBody; onclose: () => void } = $props();

  const instance = $derived(member.instance_id ?? '');
  const request: ActionBody = $derived({ kind: 'group.remove_member', group, member: member.id, instance });
</script>

<ActionPanel {cluster} title={t('action.memberRemove.title', { instance, group })} {request} label={t('action.memberRemove.confirm', { instance })} live help={t('action.memberRemove.help')} {onclose} />
