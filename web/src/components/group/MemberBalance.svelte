<script lang="ts">
  // How the load is shared between the members of a group (v31, lot B3): the rate to read of the partitions of each member against the fair
  // share (total ÷ members), so that a hot partition shows where a count of partitions would not. When it is not even, the banner says why
  // (the split in whole partitions, or the assignment) and what would make it even; a member with nothing to read is told apart.
  import type { Balance, GroupMember } from '../../lib/api';
  import { num } from '../../lib/format';
  import { rateWords } from '../../lib/flow';
  import { t, tn } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { balanceFigures } from '../../lib/topology';
  import { balanceSentences, factorWords } from '../../lib/topologyText';
  import CurveIcon from '../CurveIcon.svelte';
  import Info from '../Info.svelte';

  let {
    balance,
    members,
    topics,
    live,
    base,
    keep,
  }: {
    balance: Balance;
    members: GroupMember[];
    /** The topics the group reads: the one whose partitions would make the share even is named when there is only one. */
    topics: string[];
    /** The reading is the live one: the rates exist. */
    live: boolean;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  const f = $derived(balanceFigures(balance));
  const byId = $derived(new Map(members.map((m) => [m.id, m])));
  const who = (id: string) => byId.get(id)?.client_id || id;
  const topic = $derived(topics.length === 1 ? topics[0] : undefined);
  const said = $derived(f ? balanceSentences(f, who, topic) : {});
  /** The partitions a member reads, as « p0, p1 », the first few. */
  function partsOf(id: string): string {
    const all = Object.values(byId.get(id)?.assigned ?? {}).flat();
    const list = all.slice(0, 6).map((p) => `p${p}`);
    return list.join(', ') + (all.length > 6 ? ` +${num(all.length - 6)}` : '');
  }
  const showBars = $derived(!!f && (f.unbalanced || f.idle > 0));
</script>

{#if f}
  <section class="bal" data-testid="group-balance" data-state={balance.state} aria-label={t('group.balance.title')}>
    {#if f.unbalanced || f.idle > 0}
      <div class="banner warn" data-testid="group-balance-banner">
        <CurveIcon name="balance" size={16} testid="group-balance-icon" />
        <span>
          {#if said.head}<span data-testid="group-balance-head">{said.head}</span>{/if}
          {#if said.cause} <span data-testid="group-balance-cause">{said.cause}</span>{/if}
          {#if said.even}
            <span data-testid="group-balance-even">{said.even}</span>
            {#if topic}<a href={keep(`${base}/t/${enc(topic)}`)} data-testid="group-balance-topic">{topic} ↗</a>{/if}
          {/if}
          {#if said.idle} <span data-testid="group-balance-idle">{said.idle}</span>{/if}
        </span>
        <Info text={t('group.balance.title.tip')} />
      </div>
    {:else if balance.state === 'balanced'}
      <p class="ok muted" data-testid="group-balance-ok"><CurveIcon name="balance" size={14} testid="group-balance-icon" /> {t('group.balance.balanced')}</p>
    {:else if balance.state === 'unmeasured'}
      <p class="muted" data-testid="group-balance-unmeasured"><CurveIcon name="balance" size={14} testid="group-balance-icon" /> {t(live ? 'group.balance.unmeasured.live' : 'group.balance.unmeasured.past')}</p>
    {/if}
    {#if showBars}
      <div class="mbal" data-testid="group-balance-bars">
        {#each f.bars as b (b.id)}
          <div class="mb" data-testid="group-balance-member" data-member={b.id} data-worst={b.worst ? 'true' : 'false'}>
            <span class="who"><b use:tip={b.id}>{who(b.id)}</b><small>{byId.get(b.id)?.client_host ?? ''}{partsOf(b.id) ? ` · ${partsOf(b.id)}` : ''}</small></span>
            <span class="tr">
              <i class:hi={b.worst} style:width={`${b.pct}%`}></i>
              {#if f.fairPct !== undefined}<span class="fair" style:left={`${f.fairPct}%`} data-testid="group-balance-fair"></span>{/if}
            </span>
            <span class="v">{b.rate !== undefined && f.measured ? rateWords(b.rate) : ''}{b.x !== undefined && f.measured ? ` · ×${factorWords(b.x)}` : ''}{!f.measured ? tn('unit.partitions', b.partitions) : ''}</span>
          </div>
        {/each}
        {#if f.fairPct !== undefined}<small class="muted" data-testid="group-balance-dash">{t('group.balance.dash')}</small>{/if}
      </div>
    {/if}
  </section>
{/if}

<style>
  .bal {
    margin: var(--s1) 0;
  }
  .banner {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
  }
  .ok,
  .muted {
    color: var(--muted);
    font-size: var(--t1);
    margin: 0;
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .mbal {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
    max-width: 46rem;
  }
  .mb {
    display: grid;
    grid-template-columns: minmax(9rem, 13rem) 1fr 9rem;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .who {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .who b {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .who small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tr {
    position: relative;
    height: 12px;
    border-radius: var(--r1);
    background: var(--well);
  }
  .tr i {
    position: absolute;
    left: 0;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    background: var(--series-4);
  }
  .tr i.hi {
    background: var(--warn);
  }
  .fair {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 0;
    border-left: 2px dashed var(--text);
  }
  .v {
    font-variant-numeric: tabular-nums;
    font-size: var(--t1);
  }
</style>
