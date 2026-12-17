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

  // The essential settings sit under the roles, on the right of the flow (validated mock-up); when the roles and the clients are taller
  // than the flow, they go under the flow instead, where the room is: the Description holds in the first screen either way.
  let flowH = $state(0);
  let sideH = $state(0);
  const settingsLeft = $derived(flowH > 0 && sideH > flowH);
</script>

<div class="description" data-testid="group-description">
  <div class="identity"><Identity identity={identityOf(group)} {href} /></div>
  <div class="left">
  <div class="flowbox" bind:clientHeight={flowH}>{@render flow()}</div>
  {#if group.summary.reprocess}<p class="small reprocess" data-testid="group-reprocess">{reprocessPhrase(group.summary.reprocess)}</p>{/if}
  {#if settingsLeft}<div class="settings"><DescSettings {group} {settingsHref} /></div>{/if}
  </div>
  <!-- The coordinator (a broker) and the leader (a member): the two roles that a group has and that are confused (v31, lot B3). -->
  <!-- The lines of the summary (v34, C3a.12): the roles, the clients, then the mentions of Connect and Streams, each a shortcut ↗ to its own screen. -->
  <div class="right">
  <div class="side" bind:clientHeight={sideH}>
  {#if group.roles || group.clients}<h2 class="sec" data-testid="group-desc-roles-title">{t('group.desc.roles.title')}</h2>{/if}
  <div class="summary-lines" data-testid="group-summary-lines">
    {#if group.roles}<GroupRoles roles={group.roles} {base} {keep} assignor={group.summary.protocol} />{/if}
    {#if group.clients || at !== undefined}<ClientsFacts clients={group.clients} now={group.at} past={at !== undefined} />{/if}
    <ConnectorMentions {cluster} {base} group={name} row />
    {#if group.streams_app}<StreamMention {cluster} {base} {name} {at} {keep} row />{/if}
  </div>
  <!-- The sequel of the topology (v32, lot B3b): the static member gone, the window of reprocessing. -->
  <StaticGone gone={group.static_gone} reason={group.static_reason} now={group.at ?? Date.now()} />
  </div>
  {#if !settingsLeft}<div class="settings"><DescSettings {group} {settingsHref} /></div>{/if}
  </div>
  <div class="assign"><DescAssign {group} {lu} /></div>
</div>

<style>
  .description {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  .side { display: grid; gap: var(--s3); align-content: start; min-width: 0; }
  .flowbox, .settings, .assign, .identity { min-width: 0; }
  /* Under 1280 px: one column, in the order it always had (flow, roles, reprocessing, assignment, settings): the two columns
     dissolve and `order` places their blocks. */
  .left, .right { display: contents; }
  .identity { order: 0; }
  .flowbox { order: 1; }
  .side { order: 2; }
  .reprocess { order: 3; margin: 0; }
  .assign { order: 4; }
  .settings { order: 5; }
  /* From 1280 px: the flow (and the reprocessing sentence) on the left, the roles and the essential settings on its right, the
     assignment under both, full width (validated mock-up, "Après B"). */
  @media (min-width: 1280px) {
    .description { grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); column-gap: var(--s3); }
    .left, .right { display: grid; gap: var(--s3); align-content: start; min-width: 0; grid-row: 2; }
    .identity { grid-column: 1 / -1; grid-row: 1; }
    .left { grid-column: 1; }
    .right { grid-column: 2; }
    .assign { grid-column: 1 / -1; grid-row: 3; }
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
