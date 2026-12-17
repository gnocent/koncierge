<script lang="ts">
  // « Réglages essentiels » (Description of a broker): up to four tiles, read of what the collection kept (`broker.config`, `broker.identity`, the
  // sheet of versions), never of the cluster. A setting that was not collected is not drawn. A tile is marked when the broker differs from the
  // others on its keys (the comparison of the collection, as the Réglages pane reads it); a cluster of one broker has none.
  import { untrack } from 'svelte';
  import { api, type BrokerDetail, type ConfigGaps } from '../../lib/api';
  import { bytes } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { Poll } from '../../lib/poll.svelte';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';

  let { cluster, broker, brokers, at }: { cluster: string; broker: BrokerDetail; brokers: number; at?: number } = $props();
  const id = $derived(broker.id);
  const many = $derived(brokers > 1);

  let version = $state<string | null>(null);
  $effect(() => {
    const [c, d] = [cluster, at];
    const ctl = new AbortController();
    api.versions(c, (d ?? Date.now()) - 60_000, d === undefined ? 0 : d, ctl.signal)
      .then((v) => { if (!ctl.signal.aborted) version = v.brokers?.find((b) => b.broker === untrack(() => id))?.spans?.at(-1)?.line || null; })
      .catch(() => { if (!ctl.signal.aborted) version = null; });
    return () => ctl.abort();
  });

  let gaps = $state.raw<ConfigGaps | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, d, m] = [cluster, at, many];
    untrack(() => {
      gaps = null;
      poll.reset();
      if (!m) return;
      poll.start(async (signal) => {
        const r = await api.configGaps(c, d, signal);
        if (!signal.aborted) gaps = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  // What the others have for the keys of a tile: null when this broker is in the majority on all of them.
  const off = (keys: string[]) => {
    if (!many || !gaps?.compared?.includes(id)) return null;
    const hit = gaps.gaps.filter((g) => keys.includes(g.key) && g.differ.some((d) => d.broker === id));
    if (!hit.length) return null;
    return hit.map((g) => (g.majority_absent || g.majority === undefined || g.majority === '' ? t('phys.broker.desc.set.none') : g.majority)).join(' · ');
  };

  const cfg = $derived(broker.config ?? {});
  const rate = (v: string) => `${bytes(Number(v))}/s`;
  interface Tile { key: string; label: string; value: string; keys: string[] }
  const tiles = $derived.by<Tile[]>(() => {
    const out: Tile[] = [];
    if (version) out.push({ key: 'version', label: t('phys.broker.desc.set.version'), value: version, keys: [] });
    const ls = broker.identity?.listeners ?? [];
    if (ls.length) out.push({ key: 'listeners', label: t('phys.broker.desc.set.listeners'), value: ls.map((l) => `${l.protocol ?? l.name} ${l.port}`).join(' · '), keys: [] });
    const [net, io] = [cfg['num.network.threads'], cfg['num.io.threads']];
    if (net || io) out.push({ key: 'threads', label: t('phys.broker.desc.set.threads'), value: [net && t('phys.broker.desc.set.net', { n: net }), io && t('phys.broker.desc.set.io', { n: io })].filter(Boolean).join(' · '), keys: ['num.network.threads', 'num.io.threads'] });
    const [lead, fol] = [cfg['leader.replication.throttled.rate'], cfg['follower.replication.throttled.rate']];
    if (lead || fol) out.push({ key: 'throttle', label: t('phys.broker.desc.set.throttle'), value: lead && fol && lead !== fol ? t('phys.broker.desc.set.lf', { l: rate(lead), f: rate(fol) }) : rate((lead || fol)!), keys: ['leader.replication.throttled.rate', 'follower.replication.throttled.rate'] });
    return out;
  });
  const base = $derived(`/c/${enc(cluster)}/b/${id}`);
</script>

<section class="cd panel zone" data-testid="broker-desc-settings">
  <h3>{t('phys.broker.desc.set.title')} {#if many}<span>{t('phys.broker.desc.set.sub')}</span>{/if}</h3>
  {#if tiles.length}
    <div class="rg">
      {#each tiles as x (x.key)}
        {@const other = off(x.keys)}
        <div class="rt" class:diff={other !== null} data-testid="broker-desc-setting" data-key={x.key} data-differs={other !== null} use:tip={`${x.label} : ${x.value}`}>
          <div class="tl"><span class="lab">{x.label}</span>{#if other !== null}<span class="df">{t('phys.broker.desc.set.differs')}</span>{/if}</div>
          <div class="tv">{x.value}</div>
          {#if other !== null}<div class="ts">{t('phys.broker.desc.set.others', { v: other })}</div>{/if}
        </div>
      {/each}
    </div>
  {/if}
  <p class="vers">
    <a href={keep(base, { tab: 'config', view: 'all' })} data-testid="broker-desc-settings-all">{t('phys.broker.desc.set.all')}</a>
    {#if many}<a href={keep(base, { tab: 'config' })} data-testid="broker-desc-settings-compare">{t('phys.broker.desc.set.compare')}</a>{/if}
  </p>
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
  .rg {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr));
    gap: var(--s2);
  }
  .rt {
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well);
  }
  .rt.diff {
    border-color: var(--warn);
  }
  .tl {
    display: flex;
    justify-content: space-between;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .lab,
  .tv,
  .ts {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .df {
    flex: none;
    padding: 0 var(--s1);
    border-radius: var(--r1);
    border: 1px solid var(--warn);
    color: var(--warn-ink);
  }
  .tv {
    font-weight: 600;
  }
  .ts {
    font-size: var(--t1);
    color: var(--muted);
  }
  .vers {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
</style>
