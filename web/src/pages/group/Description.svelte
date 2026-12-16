<script lang="ts">
  // The Description of a consumer group: what the group is (its line of identity, then its flow with the panel of the node picked).
  import type { Snippet } from 'svelte';
  import type { GroupDetail } from '../../lib/api';
  import { identityOf } from '../../lib/groupFilBand';
  import { t } from '../../lib/i18n';
  import { reprocessPhrase } from '../../lib/groupSuite';
  import ClientsFacts from '../../components/group/ClientsFacts.svelte';
  import ConnectorMentions from '../../components/ConnectorMentions.svelte';
  import StreamMention from '../../components/StreamMention.svelte';
  import GroupRoles from '../../components/group/GroupRoles.svelte';
  import StaticGone from '../../components/group/StaticGone.svelte';
  import DescAssign from './DescAssign.svelte';
  import DescSettings from './DescSettings.svelte';
  import Identity from './Identity.svelte';

  let { group, href, flow, lu, settingsHref, cluster, base, name, at, keep }: { group: GroupDetail; href: (key: string) => string; flow: Snippet; lu: string | null; settingsHref: string; cluster: string; base: string; name: string; at: number | undefined; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();
</script>

<div class="description" data-testid="group-description">
  <Identity identity={identityOf(group)} {href} />
  {@render flow()}
  <!-- The coordinator (a broker) and the leader (a member): the two roles that a group has and that are confused (v31, lot B3). -->
  <!-- The lines of the summary (v34, C3a.12): the roles, the clients, then the mentions of Connect and Streams, each a shortcut ↗ to its own screen. -->
  {#if group.roles || group.clients}<h2 class="sec" data-testid="group-desc-roles-title">{t('group.desc.roles.title')}</h2>{/if}
  <div class="summary-lines" data-testid="group-summary-lines">
    {#if group.roles}<GroupRoles roles={group.roles} {base} {keep} assignor={group.summary.protocol} />{/if}
    {#if group.clients || at !== undefined}<ClientsFacts clients={group.clients} now={group.at} past={at !== undefined} />{/if}
    <ConnectorMentions {cluster} {base} group={name} row />
    {#if group.streams_app}<StreamMention {cluster} {base} {name} {at} {keep} row />{/if}
  </div>
  <!-- The sequel of the topology (v32, lot B3b): the static member gone, the window of reprocessing. -->
  <StaticGone gone={group.static_gone} reason={group.static_reason} now={group.at ?? Date.now()} />
  {#if group.summary.reprocess}<p class="small" data-testid="group-reprocess">{reprocessPhrase(group.summary.reprocess)}</p>{/if}
  <DescAssign {group} {lu} />
  <DescSettings {group} {settingsHref} />
</div>

<style>
  .description {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  .small {
    font-size: var(--t1);
  }
  .sec {
    margin: 0;
    font-size: var(--t2);
    font-weight: 600;
  }
</style>
