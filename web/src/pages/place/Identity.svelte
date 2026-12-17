<script lang="ts">
  // The line of identity of a rack or of a machine (above the panes): what it holds and where it stands. Wording only, no request: the
  // page gives the facts. It never wraps: a long name is cut in the middle (whole in its bubble), the short facts stay readable. A fact
  // that is not known is not written (no dash, no zero).
  import type { MapBroker } from '../../lib/api/home';
  import { bytes, duration, pct } from '../../lib/format';
  import { tn, t } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import type { PlaceRef } from '../../lib/placeFil';
  import { tip } from '../../lib/tip';

  let {
    ref,
    brokers,
    machines = 0,
    leadersShare = null,
    controller = null,
    rack = '',
    rackHref,
    agent = null,
  }: {
    ref: PlaceRef;
    /** The brokers of the rack or of the machine. */
    brokers: MapBroker[];
    /** Rack: its number of machines. */
    machines?: number;
    /** Rack: its leaders as a share of the leaders of the cluster (0 to 1); null = not known. */
    leadersShare?: number | null;
    /** The active controller when it is in this rack or machine (its broker id); null = not in it, or not known. */
    controller?: number | null;
    /** Machine: the rack it stands in, and where it leads. */
    rack?: string;
    rackHref?: string;
    /** Machine: the agent. `ageS` = seconds since its last answer, `cores` and `memory` (bytes) as it told them; null = not known, left out. */
    agent?: { state: 'ok' | 'no_agent'; ageS?: number | null; cores?: number | null; memory?: number | null } | null;
  } = $props();

  const NAME_MAX = 40;
  const leaders = $derived(brokers.reduce((n, b) => n + b.leaders, 0));
  const replicas = $derived(brokers.reduce((n, b) => n + b.replicas, 0));
</script>

{#snippet name(word: string, href: string | undefined, testid: string)}
  {@const shown = middle(word, NAME_MAX)}
  <span class="fact name" data-testid={testid} title={word} use:tip={word}>{#if href}<a {href}>{shown}</a>{:else}{shown}{/if}</span>
{/snippet}

<div class="identity" data-testid="place-identity">
  {#if ref.scope === 'machine' && rack}{@render name(t('phys.place.identity.rack', { rack }), rackHref, 'place-identity-rack')}{/if}
  {#if ref.scope === 'rack' && machines > 0}<span class="fact" data-testid="place-identity-machines">{tn('phys.place.identity.machines', machines)}</span>{/if}
  <span class="fact" data-testid="place-identity-brokers">{tn('phys.place.identity.brokers', brokers.length)}</span>
  {#if ref.scope === 'rack'}
    <span class="fact" data-testid="place-identity-leaders">{tn('phys.place.identity.leaders', leaders)}{#if leadersShare !== null}{' '}{t('phys.place.identity.ofCluster', { n: pct(leadersShare * 100) })}{/if}</span>
    <span class="fact" data-testid="place-identity-replicas">{tn('phys.place.identity.replicas', replicas)}</span>
  {/if}
  {#if controller !== null}<span class="fact ctl" data-testid="place-identity-controller">{t('phys.place.identity.controller', { id: controller })}</span>{/if}
  {#if ref.scope === 'machine' && agent}
    <span class="fact" class:none={agent.state === 'no_agent'} data-testid="place-identity-agent">{agent.state === 'no_agent' ? t('phys.place.identity.noAgent') : agent.ageS != null ? t('phys.place.identity.agentAge', { d: duration(agent.ageS * 1000) }) : t('phys.place.identity.agent')}</span>
    {#if agent.state === 'ok' && agent.cores != null && agent.memory != null}<span class="fact" data-testid="place-identity-hardware">{tn('phys.place.identity.cores', agent.cores, { mem: bytes(agent.memory) })}</span>{/if}
  {/if}
</div>

<style>
  /* One line, never wrapped: the names give way first (ellipsis), the short facts keep their width. */
  .identity {
    display: flex;
    flex-wrap: nowrap;
    align-items: baseline;
    gap: var(--s1) var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    margin-bottom: var(--s2);
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  .fact {
    flex: none;
  }
  .fact + .fact::before {
    content: '·';
    margin-right: var(--s2);
  }
  .fact.name {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fact.ctl {
    color: var(--text);
    font-weight: 600;
  }
  .fact.none {
    font-style: italic;
  }
</style>
