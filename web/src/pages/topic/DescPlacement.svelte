<script lang="ts">
  // Where a topic is laid: the racks, each with its brokers, and for each broker a bar of its replicas of this topic and a bar of its leaders.
  import type { ClusterMap, PartitionInfo } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';

  let {
    map,
    partitions,
    base,
    keep,
  }: {
    map: ClusterMap | null;
    partitions: PartitionInfo[] | null;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  const held = $derived.by(() => {
    const reps = new Map<number, number>();
    const leads = new Map<number, number>();
    for (const p of partitions ?? []) {
      for (const b of p.replicas) reps.set(b, (reps.get(b) ?? 0) + 1);
      if (p.leader >= 0) leads.set(p.leader, (leads.get(p.leader) ?? 0) + 1);
    }
    return { reps, leads };
  });
  const racks = $derived(
    (map?.racks ?? []).map((r) => {
      const brokers = r.machines.flatMap((m) => m.brokers).map((b) => ({ id: b.id, lost: b.lost, reps: held.reps.get(b.id) ?? 0, leads: held.leads.get(b.id) ?? 0 }));
      return { name: r.name, lost: r.lost, brokers, reps: brokers.reduce((a, b) => a + b.reps, 0), leads: brokers.reduce((a, b) => a + b.leads, 0) };
    }),
  );
  const nb = $derived(racks.reduce((a, r) => a + r.brokers.length, 0));
  const totals = $derived({ reps: racks.reduce((a, r) => a + r.reps, 0), leads: racks.reduce((a, r) => a + r.leads, 0) });
  const top = $derived(Math.max(1, ...racks.flatMap((r) => r.brokers.map((b) => b.reps))));
  const pct = (n: number) => `${(100 * n) / top}%`;
</script>

{#if racks.length}
  <section class="panel zone" aria-label={t('desc.place.title')} data-testid="topic-desc-placement">
    <header>
      <h2>{t('desc.place.title')}</h2>
      <span class="muted key" data-testid="topic-desc-place-count">{tn('desc.place.racks', racks.length)}, {tn('desc.place.brokers', nb)}</span>
      <span class="key"><i class="sw reps"></i>{t('desc.place.replicasTotal', { n: num(totals.reps) })}</span>
      <span class="key"><i class="sw leads"></i>{t('desc.place.leadersTotal', { n: num(totals.leads) })}</span>
    </header>
    <div class="racks">
      {#each racks as r (r.name)}
        <div class="rack" class:lost={r.lost} data-testid="topic-desc-rack" data-rack={r.name}>
          {#if r.name}
            <h3 title={r.name}><span class="rn">{r.name}</span><span class="muted">{t('desc.place.sum', { r: num(r.reps), l: num(r.leads) })}</span></h3>
          {/if}
          {#each r.brokers as b (b.id)}
            <a class="broker" class:empty={b.reps === 0} class:lost={b.lost} href={keep(`${base}/b/${enc(String(b.id))}`)} data-testid="topic-desc-broker" data-broker={b.id}>
              <span class="id">{t('desc.place.broker', { id: b.id })}</span>
              <span class="bars">
                <span class="line"><span class="bar reps" style:width={pct(b.reps)}></span><b>{num(b.reps)}</b></span>
                <span class="line"><span class="bar leads" style:width={pct(b.leads)}></span><b>{num(b.leads)}</b></span>
              </span>
            </a>
          {/each}
        </div>
      {/each}
    </div>
  </section>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0 auto 0 0;
    font-size: var(--t3);
  }
  .key {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .sw {
    width: 16px;
    height: 6px;
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    gap: var(--s2);
  }
  .rack {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .rack.lost {
    border-style: dashed;
  }
  h3 {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t2);
    min-width: 0;
  }
  .rn {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  h3 .muted {
    flex: none;
    font-size: var(--t1);
    font-weight: 400;
  }
  .broker {
    display: grid;
    grid-template-columns: 4.5rem minmax(0, 1fr);
    align-items: center;
    gap: var(--s2);
    padding: var(--s1);
    border-radius: var(--r1);
    color: var(--text);
    font-size: var(--t1);
  }
  .broker:hover {
    background: var(--surface);
    text-decoration: none;
  }
  .broker.empty {
    opacity: 0.55;
    border: 1px dashed var(--border);
  }
  .broker.lost .id {
    text-decoration: line-through;
  }
  .id {
    color: var(--muted);
    white-space: nowrap;
  }
  .bars {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s1);
    height: 10px;
  }
  .line b {
    font-variant-numeric: tabular-nums;
    font-weight: 500;
  }
  .bar {
    display: block;
    height: 8px;
    border-radius: 0 var(--r1) var(--r1) 0;
  }
  .reps {
    background: linear-gradient(90deg, color-mix(in srgb, var(--series-4) 25%, transparent), var(--series-4));
  }
  .leads {
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 25%, transparent), var(--accent));
  }
  i.sw {
    display: inline-block;
  }
</style>
