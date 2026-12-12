<script lang="ts">
  // The members of a group by machine (page of a group, tab « Membres », sub-view « Par machine »): one card for each client address
  // (Kafka gives the address of a client, not the name of its machine), with its members inside. A member has two gauges: its lag in time
  // (scale A, the colour and the length of the step of the delay) and what it reads, relative to the fastest member. The read rate of each
  // of its positions is in the tip of the second gauge. A note says when every member is on one machine.
  import { duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import CurveIcon from './CurveIcon.svelte';
  import '../lib/heat-palette.css';

  interface Stat {
    id: string;
    name: string;
    host: string;
    /** The leader of its group (the crown). */
    leader?: boolean;
    lag: number;
    rate: number;
    partitions: number;
    secs: number | null;
    cls: string | null;
    ref: { rate: number; source: 'usual' | 'mean' } | null;
    rates: { label: string; rate: number }[];
  }

  let { members }: { members: Stat[] } = $props();

  const machines = $derived.by(() => {
    const by = new Map<string, Stat[]>();
    for (const m of members) by.set(m.host, [...(by.get(m.host) ?? []), m]);
    return [...by]
      .map(([host, list]) => ({ host, list: [...list].sort((a, b) => b.lag - a.lag || a.name.localeCompare(b.name)), lag: list.reduce((n, x) => n + x.lag, 0) }))
      .sort((a, b) => b.lag - a.lag || a.host.localeCompare(b.host));
  });
  const fastest = $derived(Math.max(0, ...members.map((m) => m.rate)));
  const rateText = (r: number) => `${num(Math.round(r * 10) / 10)} msg/s`;
  const delayWords = (m: Stat) => (m.secs === null ? '—' : m.secs < 1 ? t('group.tree.under1s') : duration(m.secs * 1000));
  const lagTip = (m: Stat) => [t('group.tree.lag', { lag: num(m.lag) }), m.ref ? t(m.ref.source === 'usual' ? 'group.tree.refUsual' : 'group.tree.refMean', { r: rateText(m.ref.rate) }) : m.lag > 0 ? t('group.tree.noRate.member') : ''].filter(Boolean).join('\n');
  const readTip = (m: Stat) => [t('group.tree.rate', { r: rateText(m.rate) }), ...m.rates.map((p) => `${p.label} : ${rateText(p.rate)}`)].join('\n');
</script>

<section class="panel zone" aria-label={t('group.machines.title')} data-testid="group-machines" data-count={machines.length}>
  <header>
    <h2>{t('group.machines.title')}</h2>
    <span class="muted small">{t('group.machines.help')}</span>
  </header>
  {#if machines.length === 1 && members.length > 1}
    <p class="muted small" data-testid="group-machines-one">{t('group.machines.one')}</p>
  {/if}
  <div class="grid">
    {#each machines as mc (mc.host)}
      <article class="machine" data-testid="group-machine" data-host={mc.host}>
        <h3><span class="mono">{mc.host || '—'}</span><span class="muted small">{tn('group.machines.members', mc.list.length)}</span></h3>
        {#each mc.list as m (m.id)}
          <div class="member" data-testid="group-machine-member" data-member={m.id} data-level={m.cls ?? 'none'}>
            <span class="who"><b>{m.name}{#if m.leader}<span class="crown" data-testid="group-machine-leader" use:tip={t('group.roles.leader.tip')}><CurveIcon name="crown" size={13} testid="group-machine-crown" /></span>{/if}</b><span class="muted small">{tn('unit.partitions', m.partitions)}</span></span>
            <span class="gauge" use:tip={lagTip(m)}>
              <span class="label">{t('group.machines.lag')}</span>
              <span class="track"><i style:width={`${m.cls ? ((Number(m.cls.slice(1)) + 1) / 40) * 100 : 0}%`} style:background={m.cls ? `var(--hm-${m.cls})` : 'transparent'}></i></span>
              <span class="val">{delayWords(m)}</span>
            </span>
            <span class="gauge" use:tip={readTip(m)}>
              <span class="label">{t('group.machines.read')}</span>
              <span class="track"><i class="read" style:width={`${fastest > 0 ? (m.rate / fastest) * 100 : 0}%`}></i></span>
              <span class="val">{rateText(m.rate)}</span>
            </span>
          </div>
        {/each}
      </article>
    {/each}
  </div>
</section>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(19rem, 1fr));
    gap: var(--s2);
    margin-top: var(--s2);
  }
  .machine {
    display: grid;
    gap: var(--s2);
    align-content: start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
  }
  h3 {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t2);
  }
  .member {
    display: grid;
    gap: var(--s1);
    padding-top: var(--s1);
    border-top: 1px solid var(--tile-border);
  }
  .who {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .gauge {
    display: grid;
    grid-template-columns: 3.4rem minmax(0, 1fr) 6rem;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .label {
    color: var(--muted);
  }
  .val {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .track {
    height: 8px;
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    transition: width 420ms var(--ease);
  }
  .track i.read {
    background: var(--role-follower);
  }
  .crown {
    margin-left: var(--s1);
    vertical-align: -2px;
  }
</style>
