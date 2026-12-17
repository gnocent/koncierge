<script lang="ts">
  // « Où il est » (Description pane of a broker): the rack of the broker and its machines, from the map the page already holds (no reading of its own).
  // The machines and the blades are capped (the budget of the first screen): the machine of the broker is always whole, the others share what room is left.
  import type { BrokerDetail, ClusterMap } from '../../lib/api';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { enc, router } from '../../lib/router.svelte';
  import BrokerTile from '../../components/BrokerTile.svelte';

  let {
    broker,
    id,
    cluster,
    at,
    map = null,
    health,
    onsim,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The map of the cluster, already read by the page. Null until it is read. */
    map?: ClusterMap | null;
    health: Health | null;
    onsim?: () => void;
  } = $props();

  const base = $derived(`/c/${enc(cluster)}`);
  const win = $derived(router.query.get('win'));
  const MAX_MACHINES = 6;
  const MAX_BLADES = 8;
  const rack = $derived(map?.racks.find((r) => r.machines.some((m) => m.brokers.some((b) => b.id === id))) ?? null);
  const machines = $derived.by(() => {
    if (!rack) return { shown: [], more: 0, moreBlades: 0 };
    const own = rack.machines.filter((m) => m.brokers.some((b) => b.id === id));
    const rest = rack.machines.filter((m) => !own.includes(m));
    let room = MAX_BLADES - own.reduce((n, m) => n + m.brokers.length, 0);
    let moreBlades = 0;
    const shown = [...own.map((m) => ({ m, brokers: m.brokers }))];
    for (const m of rest.slice(0, Math.max(0, MAX_MACHINES - own.length))) {
      const brokers = m.brokers.slice(0, Math.max(0, room));
      room -= brokers.length;
      moreBlades += m.brokers.length - brokers.length;
      if (brokers.length) shown.push({ m, brokers });
    }
    const hidden = rest.length - (shown.length - own.length);
    return { shown, more: Math.max(0, hidden), moreBlades };
  });
  const roleShare = (n: number) => (broker.replicas > 0 ? (n / broker.replicas) * 100 : 0);
</script>

<section class="bloc where panel zone" aria-label={t('phys.broker.where.title')} data-testid="broker-where">
  <h2>{t('phys.broker.where.title')}</h2>
  <h3 data-testid="broker-where-rack">{broker.rack ? t('phys.broker.where.rack', { rack: broker.rack }) : t('phys.broker.where.noRack')}</h3>
  {#if rack && map}
    <div class="machines">
      {#each machines.shown as { m, brokers } (m.name)}
        <div class="machine" class:own={m.brokers.some((b) => b.id === id)} data-testid={`broker-where-machine-${m.name}`}>
          <span class="mname">{m.name}</span>
          <div class="blades">
            {#each brokers as b (b.id)}
              <div class="blade" class:me={b.id === id} data-testid={`broker-where-blade-${b.id}`}>
                <BrokerTile broker={b} max={map.max_replicas} href={keep(`${base}/b/${b.id}`, { at: at === undefined ? undefined : String(at), win: win ?? undefined })} size="compact" {health} onsim={b.id === id ? onsim : undefined} />
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
    {#if machines.more > 0}<p class="muted" data-testid="broker-where-more">{t('phys.broker.where.more', { n: num(machines.more) })}</p>{/if}
    {#if machines.moreBlades > 0}<p class="muted" data-testid="broker-where-more-blades">{t('phys.broker.where.moreBlades', { n: num(machines.moreBlades) })}</p>{/if}
  {:else}
    <p class="machine own"><span class="mname" data-testid="broker-where-machine">{broker.machine}</span></p>
  {/if}
  <span class="muted">{t('phys.broker.where.replicas', { n: num(broker.replicas) })}</span>
  <div class="roles" role="img" aria-label={t('phys.broker.where.roles', { leaders: num(broker.leaders), followers: num(broker.followers), isr: num(broker.out_of_isr) })} data-testid="broker-where-roles">
    <i class="l" style:width="{roleShare(broker.leaders)}%"></i><i class="s" style:width="{roleShare(broker.followers)}%"></i>
  </div>
  <div class="legend">
    <span><i class="sw l"></i>{tn('tile.leaders', broker.leaders)}</span>
    <span><i class="sw s"></i>{tn('tile.followers', broker.followers)}</span>
    <span><i class="sw x"></i>{t('phys.broker.where.isr', { n: num(broker.out_of_isr) })}</span>
  </div>
</section>

<style>
  .where h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .machines {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  .machine {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s2);
  }
  .mname {
    min-width: 7ch;
    font-size: var(--t2);
    color: var(--muted);
  }
  .blades {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  /* A tile has no width of its own (it fills its cell on the map): left to shrink in a row, it collapsed to nothing and its content spilled on the host name. */
  .blade {
    flex: 0 1 9rem;
    min-width: 7rem;
  }
  .blade.me {
    outline: 2px solid var(--accent);
    border-radius: var(--r2);
  }
  .roles {
    display: flex;
    height: 0.6rem;
    margin: var(--s1) 0;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .roles i.l,
  .sw.l {
    background: var(--accent);
  }
  .roles i.s,
  .sw.s {
    background: var(--muted);
  }
  .sw.x {
    background: var(--warn);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    font-size: var(--t2);
  }
  .sw {
    display: inline-block;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
  }
  .bloc {
    margin-bottom: var(--s3);
  }
  .bloc h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
</style>
