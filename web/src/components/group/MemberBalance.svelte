<script lang="ts">
  // How the load is shared between the members of a group (v31, lot B3): the rate to read of the partitions of each member against the fair
  // share (total ÷ members), so that a hot partition shows where a count of partitions would not. When it is not even, the banner says why
  // (the split in whole partitions, or the assignment) and what would make it even; a member with nothing to read is told apart.
  import type { Balance, GroupMember } from '../../lib/api';
  import type { LagGrid, Position } from '../../lib/api/groups';
  import { num, pct, timeOfDay } from '../../lib/format';
  import type { AxisCtx } from '../../lib/groupAxes';
  import { hostShares, memberLagSeries, memberShares } from '../../lib/memberLag';
  import Spark from '../Spark.svelte';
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
    positions,
    ctx,
    grids,
    rebalances = [],
    onMember,
  }: {
    /** Absent (or without an object: no member, not applicable): the table of the members is drawn without the state header. */
    balance?: Balance;
    members: GroupMember[];
    /** The topics the group reads: the one whose partitions would make the share even is named when there is only one. */
    topics: string[];
    /** The reading is the live one: the rates exist. */
    live: boolean;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** With the positions (and the context), the table of the members grouped by machine replaces the bars. */
    positions?: Position[];
    ctx?: AxisCtx;
    /** The hourly lag grids, for the 24 h curve of each member; null or absent: no history. */
    grids?: LagGrid[] | null;
    /** The instants of the rebalances, in seconds: marks on the curves. */
    rebalances?: number[];
    onMember?: (id: string) => void;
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
  const showBars = $derived(!!f && (f.unbalanced || f.idle > 0) && !(positions && ctx));
  // Rows = the members of the group ∪ the holders of the positions; no member at all: the empty state, whatever the positions say.
  const table = $derived(!!positions && !!ctx && members.length > 0);
  const hosts = $derived.by(() => {
    const out = new Map<string, { members: string[]; rate?: number; lag?: number; racksDiffer: boolean }>();
    if (!positions || !ctx || !members.length) return out;
    const live = new Set(members.map((m) => m.id));
    for (const [h, v] of hostShares(positions, ctx)) {
      const ids = v.members.filter((id) => live.has(id));
      if (ids.length) out.set(h, { ...v, members: ids });
    }
    const placed = new Set([...out.values()].flatMap((v) => v.members));
    // A member that holds nothing has its row, empty and marked: an idle member is an asymmetry to show.
    for (const m of members) {
      if (placed.has(m.id)) continue;
      const h = ctx.members[m.id]?.client_host ?? m.client_host ?? '';
      const v = out.get(h) ?? { members: [], racksDiffer: false };
      v.members = [...v.members, m.id];
      out.set(h, v);
    }
    return out;
  });
  const shares = $derived(positions ? memberShares(positions, members.length) : new Map<string, { partitions: number; rate?: number; lag?: number; equal: number }>());
  const series = $derived(positions && grids ? memberLagSeries(grids, positions) : new Map<string, { from: number; step: number; cells: (number | null)[] }>());
  const known = $derived(new Set((grids ?? []).filter((g) => g.rows).flatMap((g) => g.rows!.map((r) => `${g.topic}|${r.partition}`))));
  const held = (id: string) => (positions ?? []).filter((p) => p.member === id);
  const partial = (id: string) => held(id).some((p) => !known.has(`${p.topic}|${p.partition}`));
  const short = (id: string) => who(id).replace(/^.*-consumer-/, 'consumer-');
  const P = (v: number | undefined) => (v === undefined ? '—' : pct(v * 100));
  const hostOrder = $derived([...hosts.keys()]);
  const markAt = (s: { from: number; step: number; cells: unknown[] }, at: number) => ((at - s.from) / (s.step * s.cells.length)) * 100;
</script>

{#snippet bar(v: number | undefined, equal: number, hot: boolean, testid: string, bad = false)}
  <span class="bb" data-testid={testid}>
    <span class="tr">{#if v !== undefined}<i class:hi={hot} class:bad={bad && hot} data-testid={bad && hot ? 'balance-hot' : undefined} style:width={`${Math.min(100, v * 100)}%`}></i>{/if}<span class="fair" style:left={`${equal * 100}%`} use:tip={t('group.balance.fairMark', { share: P(equal) })}></span></span>
    <em>{P(v)}</em>
  </span>
{/snippet}

{#if f || table || (!!positions && !!ctx)}
  <section class="bal" data-testid="group-balance" data-state={balance?.state ?? 'none'} aria-label={t('group.balance.title')}>
    {#if f}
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
    {:else if balance?.state === 'balanced'}
      <p class="ok muted" data-testid="group-balance-ok"><CurveIcon name="balance" size={14} testid="group-balance-icon" /> {t('group.balance.balanced')}</p>
    {:else if balance?.state === 'unmeasured'}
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
    {/if}
    {#if !!positions && !!ctx && !members.length}
      <p class="muted" data-testid="balance-empty">{t('group.balance.noMembers')}</p>
    {/if}
    {#if table}
      <table class="bt" data-testid="balance-table">
        <thead><tr><th>{t('group.balance.col.member')}</th><th>{t('group.balance.col.partitions')}</th><th>{t('group.balance.col.rate')}</th><th>{t('group.balance.col.lag')}</th><th>{t('group.balance.col.spark')}</th><th>{t('group.balance.col.held')}</th></tr></thead>
        <tbody>
          {#each hostOrder as h (h)}
            {@const hs = hosts.get(h)!}
            <tr class="hg" data-testid="balance-host" data-host={h}>
              <td colspan="6">
                <b>{h || '—'}</b> · {tn('group.balance.host', hs.members.length, { rate: P(hs.rate), lag: P(hs.lag) })}
                <span class="hl">{@render bar(hs.lag, hs.members.length / members.length, hs.lag !== undefined && hs.lag > 1.3 * (hs.members.length / members.length), 'balance-bar-lag-host', true)}</span>
                {#if hs.racksDiffer}<span class="warnx" data-testid="balance-racks-differ"> · {t('group.balance.racksDiffer', { racks: [...new Set(hs.members.map((m) => ctx!.members[m]?.rack).filter(Boolean))].join(', ') })}</span>{/if}
              </td>
            </tr>
            {#each hs.members as id (id)}
              {@const sh = shares.get(id)}
              {@const s = series.get(id)}
              <tr class="mr" class:click={!!onMember} data-testid="balance-member" data-member={id} data-idle={held(id).length === 0 ? '' : undefined} onclick={() => onMember?.(id)}>
                <td><span use:tip={id}>{short(id)}</span><small> · {ctx!.members[id]?.rack || '—'}</small></td>
                <td>{@render bar(sh?.partitions, sh?.equal ?? 1 / members.length, false, 'balance-bar-partitions')}</td>
                <td>{@render bar(sh?.rate, sh?.equal ?? 1 / members.length, sh?.rate !== undefined && sh.rate > 1.3 * sh.equal, 'balance-bar-rate')}</td>
                <td>{@render bar(sh?.lag, sh?.equal ?? 1 / members.length, sh?.lag !== undefined && sh.lag > 1.3 * sh.equal, 'balance-bar-lag', true)}</td>
                <td>
                  {#if s && s.cells.some((v) => v !== null)}
                    <span class="sp" data-testid="balance-spark">
                      <Spark cells={s.cells} from={s.from} step={s.step} w={160} h={28} fade />
                      {#each rebalances.filter((r) => r >= s.from && r < s.from + s.step * s.cells.length) as r (r)}
                        <span class="rb" style:left={`${markAt(s, r)}%`} use:tip={t('group.balance.rebalanceMark', { at: timeOfDay(r * 1000) })}></span>
                      {/each}
                    </span>
                    {#if partial(id)}<small class="muted">{t('group.balance.partial')}</small>{/if}
                  {:else}
                    <span class="muted" data-testid="balance-spark" data-none="">{t('group.balance.noHistory')}</span>
                  {/if}
                </td>
                <td class="muted">{held(id).length ? tn('unit.partitions', held(id).length) : t('group.balance.idleRow')}</td>
              </tr>
            {/each}
          {/each}
        </tbody>
      </table>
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
  .bt {
    width: 100%;
    border-collapse: collapse;
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .bt th {
    text-align: left;
    color: var(--muted);
    font-weight: normal;
    padding: var(--s1);
  }
  .bt td {
    padding: var(--s1);
    vertical-align: middle;
  }
  .hg td {
    background: var(--well);
  }
  .warnx {
    color: var(--warn-ink);
  }
  .mr.click {
    cursor: pointer;
  }
  .mr.click:hover {
    background: var(--well);
  }
  .bb {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .bb .tr {
    flex: 1;
    min-width: 5rem;
  }
  .bb em {
    font-style: normal;
    font-variant-numeric: tabular-nums;
    min-width: 3.5rem;
  }
  .tr i.bad {
    background: var(--bad);
  }
  .hl {
    display: inline-block;
    min-width: 12rem;
    vertical-align: middle;
    margin-left: var(--s2);
  }
  .tr i.hi {
    border-bottom: 2px solid var(--warn-ink);
  }
  .sp {
    position: relative;
    display: inline-block;
  }
  .rb {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 0;
    border-left: 1px dashed var(--text);
  }
</style>
