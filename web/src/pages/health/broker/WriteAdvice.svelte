<script lang="ts">
  // « Que faire ? » on the axis Write of the Health of a broker: the advice of the broker, the command to copy when it changes a setting, the way to
  // the broker that is waited for, and a word when this broker has nothing to fix.
  import Named from '../../../components/frame/Named.svelte';
  import See from '../../../components/frame/See.svelte';
  import type { WriteBroker, Writes } from '../../../lib/api/writes';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { adviceCommand } from '../../../lib/writes/command';
  import { adviceSaid, brokerNames } from '../../../lib/writes/said';
  import { adviceOf } from './writeSteps';
  import WriteCommand from '../../place/map/WriteCommand.svelte';

  let { broker, writes, to }: { broker: WriteBroker; writes: Writes; to: { id: number; href: string } | null } = $props();

  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const advice = $derived(adviceOf(writes, broker));
  // Where the broker only waits, the advice does not tell to take copies off the other one: that is said on its own page.
  const text = $derived(advice ? adviceSaid(advice, words, writes.brokers ?? [], { short: broker.waits_for !== undefined && broker.waits_for !== broker.id }) : '');
  const command = $derived(advice ? adviceCommand(advice) : null);
  /** It waits for another one, which is the one to look at. */
  const elsewhere = $derived(broker.waits_for !== undefined && broker.waits_for !== broker.id);
</script>

{#if text}
  <span class="todo" data-testid="write-advice"><Named {text} names={brokerNames(advice?.broker)} /></span>
  {#if elsewhere} <span data-testid="write-nothing">{t('wr.side.nothing', { id: broker.id })}</span>{/if}
  {#if to}<div class="see"><See href={to.href} icon="broker" name={t('wr.detail.toBroker', { id: to.id })} testid="write-advice-broker" /></div>{/if}
  <WriteCommand {command} />
{/if}

<style>
  .todo,
  .see {
    font-weight: 400;
  }
  .see {
    margin-top: var(--s2);
  }
</style>
