<script lang="ts">
  // No reading of the settings: Kafka refuses it, the broker did not answer, or none was made yet. Nothing is shown as identical.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import type { BrokerSettings } from '../../../lib/api/home';
  import { timeOfDay } from '../../../lib/format';
  import { t } from '../../../lib/i18n';
  import { session } from '../../../lib/session.svelte';

  let { settings, seen }: { settings: BrokerSettings; /** The brokers of the cluster are read: Describe is allowed. */ seen: boolean } = $props();

  const failed = $derived(settings.failed);
  const denied = $derived(failed?.reason === 'denied');
</script>

<div class="refused" data-testid="broker-settings-refused">
  {#if denied}<CurveIcon name="lock" size={56} testid="broker-settings-refused-icon" />{/if}
  <h2>
    {#if denied}{t('bset.refused.title')}
    {:else if failed}{t('bset.top.unreachable', { time: timeOfDay(failed.at) })}
    {:else}{t(settings.live ? 'bset.top.notYet' : 'bset.top.nothingKept')}{/if}
  </h2>
  {#if denied}
    <div class="account">
      <p class="who"><CurveIcon name="people" size={24} testid="broker-settings-account-icon" /><b>{t('bset.refused.account')}</b><span>{t('bset.refused.where')}</span></p>
      {#if seen}
        <p class="right allowed" data-testid="broker-settings-describe"><i aria-hidden="true">✓</i><span><b>Describe</b> {t('bset.refused.cluster')}</span><em>{t('bset.refused.allowed')}</em></p>
      {/if}
      <p class="right"><i aria-hidden="true">✗</i><span><b>{settings.right ?? 'DescribeConfigs'}</b> {t('bset.refused.what')}</span><em>{t('bset.refused.denied')}</em></p>
    </div>
    <!-- The page of what Koncierge can read is that of an administrator. -->
    {#if session.info?.super}<a class="go" href="/koncierge/rights" data-testid="broker-settings-rights">{t('bset.refused.see')} ↗</a>{/if}
  {/if}
</div>

<style>
  .refused {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--s3);
    padding: var(--s5) var(--s3);
    text-align: center;
    min-width: 0;
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .account {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    box-sizing: border-box;
    width: min(32rem, 100%);
    padding: var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    text-align: left;
    font-size: var(--t2);
  }
  .who,
  .right {
    display: flex;
    align-items: center;
    gap: var(--s3);
    margin: 0;
  }
  .who span {
    margin-left: auto;
    color: var(--muted);
  }
  .right {
    padding: var(--s3);
    border: 2px solid var(--bad);
    border-radius: var(--r2);
    background: linear-gradient(var(--surface), color-mix(in srgb, var(--bad) 8%, var(--surface)));
  }
  .right span {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  i {
    font-style: normal;
    font-weight: 600;
    color: var(--bad);
  }
  em {
    font-style: normal;
    font-weight: 600;
    color: var(--bad);
  }
  .allowed {
    border: 1px solid var(--border-strong);
    background: var(--surface);
  }
  .allowed i {
    color: var(--ok-ink);
  }
  .allowed em {
    font-weight: 400;
    color: var(--muted);
  }
  .go {
    padding: var(--s2) var(--s4);
    border-radius: var(--r2);
    background: var(--accent);
    color: var(--surface);
    font-weight: 600;
    text-decoration: none;
  }
</style>
