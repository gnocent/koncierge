<script lang="ts">
  // The right column of a simulated stop: what stops, what it would cost, the topics hit the most, and the way out.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { Exposure } from '../../../lib/api/home';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes } from '../../../lib/format';
  import { count, DASH, list } from '../../../lib/groupSay';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { quorumOf } from '../board/loss';
  import type { Facts } from '../board/facts';
  import { atLeast, rateOf } from './top';
  import type { PlaceProps } from '../screen';

  interface Props { exposure: Exposure; facts: Facts; keep: PlaceProps['keep']; base: string; onleave: () => void }
  let { exposure: e, facts, keep, base, onleave }: Props = $props();

  const stopped = $derived(facts.brokers.filter((b) => e.brokers.includes(b.id)));
  const rate = $derived(rateOf(stopped, 'bytes_in'));
  const rows = $derived([
    ...(e.scope === 'rack' ? [{ label: t('pb.side.machines'), value: count(facts.racks.find((r) => r.name === e.name)?.machines.length ?? 0) }] : []),
    // The title of a broker says it already.
    ...(e.scope === 'broker' ? [] : [{ label: t('pb.side.brokers'), value: list(e.brokers.map(String)) }]),
    { label: t('pb.sim.rate'), value: rate === null ? DASH : atLeast(bytes(rate.v), rate.floor ? 1 : 0, (k, v) => t(k as Key, v)) },
    { label: t('pb.sim.elect'), value: count(e.leaders_moved) },
    ...(e.quorum ? [{ label: t('pb.sim.quorum'), value: quorumOf(e.quorum) === 'unknown' ? tnk('pb.sim.quorumUnknown', e.quorum.unknown!, { n: count(e.quorum.unknown!) }) : t(quorumOf(e.quorum) === 'lost' ? 'pb.sim.lost' : 'pb.sim.kept', { n: e.quorum.kept, voters: e.quorum.voters }), tone: quorumOf(e.quorum) === 'lost' ? ('bad' as const) : undefined }] : e.quorum_unread ? [{ label: t('pb.sim.quorum'), value: t('pb.table.unknown') }] : []),
  ]);
  const added = (x: { offline_added: number; under_min_isr_added: number }) => x.offline_added + x.under_min_isr_added;
  const topics = $derived([...(e.topics ?? [])].sort((a, b) => added(b) - added(a)));
  // Each topic hit: how many of its partitions, and its name cut in the middle so that two of a family stay apart.
  let width = $state(0);
  const shown = $derived.by(() => {
    const family = width ? getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif' : '';
    return topics.slice(0, 5).map((tp) => {
      const n = count(tp.offline_added || tp.under_min_isr_added || tp.under_replicated);
      const value = t('pb.sim.of', { n, total: count(tp.partitions) });
      const short = width ? fitMiddle(tp.name, width - textWidth(value, `13px ${family}`) - textWidth('↗', `13px ${family}`) - 34, `13px ${family}`) : tp.name;
      return { name: tp.name, short, value, bad: !!(tp.offline_added || tp.under_min_isr_added) };
    });
  });
  const title = $derived(e.scope === 'broker' ? t('pb.tile.name', { id: e.name }) : e.scope === 'rack' && !e.name.startsWith('rack') ? t('pb.rack', { name: e.name }) : e.name);
</script>

<div data-testid="sim-panel">
  <ObjectDetail icon={e.scope === 'broker' ? 'broker' : e.scope === 'rack' ? 'rack' : 'host'} {title} {rows} links={[]} actions={[{ text: t('pb.sim.leave'), testid: 'sim-exit', onclick: onleave }]}>
    {#snippet below()}
      <h4>{t('pb.sim.topics')}</h4>
      <div bind:clientWidth={width}></div>
      {#if shown.length}
        <div class="box" data-ways>
          {#each shown as tp (tp.name)}
            <p data-testid="sim-topic">
              <a data-way data-go href={keep(`${base}/t/${encodeURIComponent(tp.name)}`)} title={tp.name}><span class="t">{tp.short}</span><span class:bad={tp.bad}>{tp.value}</span><span aria-hidden="true">↗</span></a>
            </p>
          {/each}
          {#if (e.topics_hit ?? e.topics_total) > shown.length}<p class="others">{tnk('issue.others', (e.topics_hit ?? e.topics_total) - shown.length)}</p>{/if}
        </div>
      {:else}
        <p class="muted">{t('sim.noTopic')}</p>
      {/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  h4 {
    margin: var(--s3) 0 var(--s1);
  }
  p {
    margin: var(--s1) 0;
    font-size: var(--t2);
  }
  .box {
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  .box p {
    margin: 0;
  }
  .box .others {
    padding: var(--s1) var(--s2);
    color: var(--muted);
  }
  .box p + p {
    border-top: 1px solid var(--border);
  }
  a {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-height: 28px;
    padding: 0 var(--s2);
    color: var(--text);
    text-decoration: none;
  }
  a:hover {
    background: var(--accent-soft);
  }
  .t {
    flex: 1;
    min-width: 0;
    color: var(--text);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  span {
    flex: none;
    color: var(--muted);
  }
  span.bad {
    color: var(--bad-ink);
  }
  @media (max-width: 800px) {
    a {
      min-height: 44px;
    }
  }
</style>
