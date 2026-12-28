<script lang="ts">
  // One machine of a crowd, clicked: what it receives or still gives, and its brokers, each opening on its own. A figure not read is a dash.
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { bytes, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { machineRate, type Model } from './model';
  import { leftOf } from './partial';

  let { host, model, brokerHref, netHref, back, drawn = false }: { host: string; model: Model; /** The drawing has a line for each broker that receives: no link is needed to open one. */ drawn?: boolean; brokerHref: (id: number) => string; /** The page of a broker draws the traffic of the cards of its machine. */ netHref: (id: number) => string; /** Absent: the machine was not picked, there is nothing to close. */ back?: string } = $props();

  const takers = $derived(model.receivers.filter((r) => r.host === host));
  const givers = $derived(model.givers.filter((g) => g.host === host));
  const ids = $derived([...new Set([...takers, ...givers].map((b) => b.broker))].sort((a, b) => a - b));
  const known = $derived(model.total !== null);
  const rate = $derived(machineRate(model, host));
  const left = $derived(known ? leftOf(takers) : null);
  const rows = $derived([
    { label: t('movesp.broker.rack'), value: (takers[0] ?? givers[0])?.rack ?? '—' },
    { label: t('movesp.crowd.brokers'), value: ids.map((i) => num(i)).join(', ') },
    ...(takers.length
      ? [
          { label: t('movesp.crowd.receives'), value: rate === null ? '—' : `${bytes(rate)}/s` },
          { label: t('movesp.broker.left'), value: left === null ? '—' : bytes(left) },
        ]
      : []),
  ]);
</script>

{#if ids.length}
  <div data-testid="move-machine">
    <ObjectDetail icon="machine" title={host} {rows} links={[{ href: netHref(ids[0]), more: t('movesp.machine.net'), testid: 'move-machine-net' }]} actions={[...(back ? [{ text: t('movesp.broker.back'), onclick: () => router.go(back), testid: 'move-back' }] : []), ...(drawn && takers.length ? [] : ids).map((id) => ({ text: t('movesp.machine.broker', { id }), onclick: () => router.go(brokerHref(id)), testid: `move-machine-broker-${id}` }))]} />
  </div>
{/if}
