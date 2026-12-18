<script lang="ts">
  // The line of identity of a broker (Activité), above the band of five tiles: rack, machine, version of Kafka, roles, size of the
  // cluster, controller. Wording only, no request: the sheet gives the facts. It never wraps: a long name is cut in the middle (whole in
  // its bubble), the other facts stay readable. A fact that is not known is not written (no dash, no zero).
  import { t, tn } from '../../lib/i18n';
  import { middle } from '../../lib/moves';
  import { tip } from '../../lib/tip';
  import { duration } from '../../lib/format';

  let {
    id,
    address = '',
    rack,
    machine,
    version = null,
    leaders,
    followers,
    brokers,
    controller = null,
    rackHref,
    machineHref,
    stopped = false,
    stoppedFor = null,
  }: {
    id: number;
    /** « host:port » of the broker. */
    address?: string;
    rack: string;
    machine: string;
    /** « 3.9 »; absent = the segment is left out. */
    version?: string | null;
    leaders: number;
    followers: number;
    /** Brokers of the cluster. */
    brokers: number;
    /** Role in the quorum of the metadata; null = the quorum was not read, nothing is said. */
    controller?: 'active' | 'voter' | 'none' | null;
    rackHref?: string;
    machineHref?: string;
    /** The broker is absent from the cluster: said first, in the alert tone. */
    stopped?: boolean;
    /** How long it has been stopped (ms); null = the date of the stop is not known, only « stopped » is said. */
    stoppedFor?: number | null;
  } = $props();

  const NAME_MAX = 40;
  // The whole line in the bubble of the line: what the ellipsis may have cut.
  const whole = $derived([
    t('broker.title', { id }),
    address,
    rack && t('phys.broker.identity.rack', { rack }),
    machine && t('phys.broker.identity.machine', { name: machine }),
    version && t('phys.broker.identity.version', { version }),
    t('phys.broker.identity.roles', { leaders: tn('phys.broker.identity.leaders', leaders), followers: tn('phys.broker.identity.followers', followers) }),
    tn('phys.broker.identity.brokers', brokers),
    controller && t(controller === 'active' ? 'phys.broker.identity.controllerActive' : controller === 'voter' ? 'phys.broker.identity.controllerVoter' : 'phys.broker.identity.controllerNo'),
  ].filter(Boolean).join(' · '));
</script>

{#snippet name(word: string, href: string | undefined, testid: string)}
  {@const shown = middle(word, NAME_MAX)}
  <span class="fact name" data-testid={testid} title={word} use:tip={word}>{#if href}<a {href}>{shown}</a>{:else}{shown}{/if}</span>
{/snippet}

<div class="identity" data-testid="broker-fil-identity" title={whole}>
  <span class="fact title" data-testid="broker-fil-identity-title">{t('broker.title', { id })}</span>
  {#if address}<span class="fact mono addr" data-testid="broker-fil-identity-address">{address}</span>{/if}
  {#if stopped}<span class="fact stop" data-testid="broker-fil-identity-stopped"><i class="dot"></i>{stoppedFor != null ? t('phys.broker.fil.stoppedSince', { d: duration(stoppedFor) }) : t('phys.broker.fil.stopped')}</span>{/if}
  {#if rack}{@render name(t('phys.broker.identity.rack', { rack }), rackHref, 'broker-fil-identity-rack')}{/if}
  {#if machine}{@render name(t('phys.broker.identity.machine', { name: machine }), machineHref, 'broker-fil-identity-machine')}{/if}
  {#if version}<span class="fact" data-testid="broker-fil-identity-version">{t('phys.broker.identity.version', { version })}</span>{/if}
  <span class="fact" data-testid="broker-fil-identity-roles">{t('phys.broker.identity.roles', { leaders: tn('phys.broker.identity.leaders', leaders), followers: tn('phys.broker.identity.followers', followers) })}</span>
  <span class="fact" data-testid="broker-fil-identity-brokers">{tn('phys.broker.identity.brokers', brokers)}</span>
  {#if controller}
    <span class="fact" class:ctl={controller !== 'none'} data-testid="broker-fil-identity-controller">{t(controller === 'active' ? 'phys.broker.identity.controllerActive' : controller === 'voter' ? 'phys.broker.identity.controllerVoter' : 'phys.broker.identity.controllerNo')}</span>
  {/if}
</div>

<style>
  /* One line, never wrapped: the names give way first (ellipsis), the short facts keep their width. */
  .identity {
    display: flex;
    flex-wrap: nowrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    font-size: var(--t2);
    color: var(--muted);
    height: 28px;
    line-height: 28px;
    margin-bottom: 0;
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
  .fact.title {
    color: var(--text);
    font-weight: 600;
  }
  .fact.stop {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .dot {
    display: inline-block;
    width: 0.6em;
    height: 0.6em;
    margin-right: var(--s1);
    border-radius: 50%;
    background: var(--bad);
  }
  .fact.ctl {
    color: var(--text);
    font-weight: 600;
  }
</style>
