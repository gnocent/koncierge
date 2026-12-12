<script lang="ts">
  // Who a broker is on the network: the address the collection reaches it at, its place (rack, machine), the addresses it
  // announces and what sets it apart from its peers. A sign, not a problem: nothing here raises an alert.
  import type { BrokerDetail, BrokerOdd } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import Info from './Info.svelte';

  let { broker }: { broker: BrokerDetail } = $props();

  const identity = $derived(broker.identity);
  // The keys were not read (just after an update, or not rendered by the broker): the listeners are not known, nothing is compared.
  const read = $derived(!!identity && identity.source !== 'collected' && identity.listeners.length > 0);
  const odd = $derived<BrokerOdd[]>(read ? (identity?.odd ?? []) : []);
  const hasIp = $derived(!!identity?.listeners.some((l) => l.ip));
  const why = (o: BrokerOdd) => t(`identity.odd.${o === 'address' ? (hasIp ? 'addressIp' : 'addressName') : o}` as Key);
</script>

<details class="panel zone" data-anchor="identity" data-testid="broker-identity" data-odd={odd.join(' ')}>
  <summary data-testid="broker-identity-toggle">
    <h2>{t('identity.title')}</h2>
    {#if read}
      <span class="verdict" class:odd={odd.length > 0} data-testid="broker-identity-verdict">{odd.length ? t('identity.differs') : t('identity.alike')}</span>
    {/if}
  </summary>
  <div class="help"><Info text={t('identity.help')} /></div>
  <div class="cards">
    <div class="card">
      <span class="label">{t('identity.collected')}</span>
      <span class="mono" data-testid="broker-identity-collected">{broker.host}:{broker.port}</span>
    </div>
    <div class="listeners" data-testid="broker-identity-listeners">
      {#if read && identity}
        {#each identity.listeners as l (l.name)}
          <div class="card" class:inter={identity.inter === l.name}>
            <span class="label">{l.name}{#if l.protocol} · {l.protocol}{/if}</span>
            <span class="mono" class:ip={l.ip}>{l.host}:{l.port}</span>
            {#if identity.inter === l.name}<span class="muted">{t('identity.inter')}</span>{/if}
          </div>
        {/each}
      {:else}
        <span class="muted" data-testid="broker-identity-unread">{t('identity.unread')}</span>
      {/if}
    </div>
  </div>
  {#if odd.length}
    <div class="differs" data-testid="broker-identity-odd">
      <b>{t('identity.oddTitle')}</b>
      <ul>
        {#each odd as o (o)}<li data-testid={`broker-identity-odd-${o}`}>{why(o)}</li>{/each}
      </ul>
    </div>
  {/if}
</details>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  summary {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    cursor: pointer;
  }
  .help {
    margin: var(--s1) 0;
  }
  h2 {
    display: inline;
    margin: 0;
    font-size: var(--t2);
  }
  .verdict {
    font-size: var(--t1);
    color: var(--muted);
  }
  .verdict.odd {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .cards,
  .listeners {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    min-width: 0;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    overflow-wrap: anywhere;
  }
  .card.inter {
    border-color: var(--accent);
  }
  .label {
    color: var(--muted);
  }
  .ip {
    color: var(--warn-ink);
  }
  .differs {
    margin-top: var(--s2);
    padding: var(--s1) var(--s2);
    border-left: 3px solid var(--warn);
    font-size: var(--t1);
  }
  ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
  }
</style>
