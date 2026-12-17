<script lang="ts">
  // « Ce qu'il porte » (Description of a broker): its topics as a treemap, the area is the size on disk of the topic on this broker, the tint the
  // share of the replicas it leads (none, some, all). The topics left out of the list by the api are one block that is not a link. A click opens
  // the topic in the replicas of the broker. Read from the collection (`at` for a past date), never from the cluster.
  import { untrack } from 'svelte';
  import BlockMap, { type Block } from '../../components/BlockMap.svelte';
  import { api, type BrokerInside, type BrokerDetail } from '../../lib/api';
  import { bytes } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { Poll } from '../../lib/poll.svelte';
  import { enc } from '../../lib/router.svelte';

  let { cluster, broker, at }: { cluster: string; broker: BrokerDetail | number; at?: number } = $props();
  const id = $derived(typeof broker === 'number' ? broker : broker.id);

  const poll = new Poll();
  let inside = $state.raw<BrokerInside | null>(null);
  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      inside = null;
      poll.reset();
      poll.start(async (signal) => {
        const r = await api.brokerInside(c, b, { measure: 'disk', at: d }, signal);
        if (!signal.aborted) inside = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // The tint is the share of leaders, in the colour of the role and never an alert: none led, shared, all led.
  const lead = (led: number, replicas: number) => (led <= 0 ? 'none' : led >= replicas ? 'all' : 'some');
  // The sizes were not read (rights): none is told and none is 0, every topic has the same area, and the card says so.
  const unread = $derived(!!inside?.sizes_unknown);
  const size = (b: number, unknown?: number) => (unread || (b <= 0 && unknown) ? '—' : bytes(b));
  const blocks = $derived.by<Block[]>(() => {
    const base = `/c/${enc(cluster)}/b/${id}`;
    const out: Block[] = (inside?.topics ?? []).map((x) => ({
      name: x.topic,
      value: unread ? 1 : Math.max(x.bytes, 1),
      href: keep(base, { tab: 'replicas', rep: x.topic }),
      state: lead(x.led, x.replicas),
      lead: size(x.bytes, x.unknown),
      note: t('phys.broker.desc.load.led', { led: x.led, n: x.replicas }),
      tip: `${x.topic} · ${size(x.bytes, x.unknown)} · ${t('phys.broker.desc.load.led', { led: x.led, n: x.replicas })}`,
    }));
    const o = inside?.others;
    if (o && o.count > 0) {
      const name = tn('phys.broker.fil.topics.others', o.count);
      out.push({ name, value: unread ? 1 : Math.max(o.bytes ?? 0, 1), href: '#', lead: size(o.bytes ?? 0), tip: `${name} · ${size(o.bytes ?? 0)}` });
    }
    return out;
  });
  // The block of the others is not a link: its anchor goes nowhere.
  const stay = (e: MouseEvent) => {
    if ((e.target as Element).closest('a')?.getAttribute('href') === '#') e.preventDefault();
  };
  const legend = [
    ['none', 'phys.broker.desc.load.none'],
    ['some', 'phys.broker.desc.load.some'],
    ['all', 'phys.broker.desc.load.all'],
  ] as const;
</script>

<section class="cd panel zone" data-testid="broker-desc-load">
  <h3>{t('phys.broker.desc.load.title')} <span>{t('phys.broker.desc.load.sub')}</span></h3>
  {#if !inside}
    {#if poll.status === 'failed'}
      <p class="failed" data-testid="broker-desc-load-error">
        {t('inside.failed', { msg: poll.message })}
        <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
      </p>
    {:else}
      <p class="muted">{t('common.loading')}</p>
    {/if}
  {:else if !blocks.length}
    <p class="muted" data-testid="broker-desc-load-empty">{t('phys.broker.desc.load.empty')}</p>
  {:else}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div onclickcapture={stay}><BlockMap {blocks} testid="broker-desc-load-map" prefix="broker-desc-load-topic-" /></div>
    {#if unread}<p class="muted unread" data-testid="broker-desc-load-unread">{t('phys.broker.desc.load.unread')}</p>{/if}
    <p class="legend" data-testid="broker-desc-load-legend">
      {#each legend as [state, key] (state)}<span><i class="dot {state}"></i>{t(key)}</span>{/each}
    </p>
  {/if}
</section>

<style>
  .cd h3 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .cd h3 span {
    font-size: var(--t1);
    font-weight: 400;
    color: var(--muted);
  }
  .unread {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    background: var(--role-follower);
  }
  .dot.some {
    background: color-mix(in srgb, var(--role-leader) 45%, var(--tile));
  }
  .dot.all {
    background: var(--role-leader);
  }
  .failed {
    color: var(--bad-ink);
  }
</style>
