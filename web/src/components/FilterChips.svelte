<script lang="ts">
  // What is on in the filters of a list, as chips that take one filter off each, and
  // "clear all". Shown under the filters, and in the panel of an empty list.
  import { bytes, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { BALANCES, FILTER_PARAMS, GROUP_NATURES, READ_IDLES, SPLITS, TRENDS, type ListView } from '../lib/listFilters';
  import { router } from '../lib/router.svelte';
  import type { GroupType, VerdictName } from '../lib/api';
  import { stateWord } from '../lib/groupStateText';
  import { GROUP_TYPES } from '../lib/shareGroup';
  import { VERDICTS, verdictKind } from '../lib/verdict';

  let {
    view = 'topics',
    items,
    prefix = 'org',
    count = true,
    skip = [],
  }: {
    view?: ListView;
    /** The chips to show instead of those of the filters of an organization list: what a screen has in its address and no block to show. */
    items?: { param: string; text: string }[];
    /** Names the pieces for the tests: `<prefix>-chips`, `<prefix>-chip-<param>`. */
    prefix?: string;
    count?: boolean;
    /** The filters that the screen already shows elsewhere. */
    skip?: readonly string[];
  } = $props();

  const get = (k: string) => router.query.get(k) ?? '';
  const atLeast = (s: string) => t('filter.atLeast', { n: s });

  const computed = $derived.by(() => {
    const out: { param: string; text: string }[] = [];
    const team = get('team');
    const health = get('health');
    const readers = get('readers');
    const state = get('state');
    if (team && view !== 'families') out.push({ param: 'team', text: team === '-' ? t('team.none') : t('team.badge', { name: team }) });
    if (health) out.push({ param: 'health', text: view === 'topics' ? t(`filter.health.${health}` as Key) : t(`filter.status.${health}` as Key) });
    if (readers && view === 'topics') out.push({ param: 'readers', text: t(`filter.readers.${readers}` as Key) });
    if (state && view === 'groups') out.push({ param: 'state', text: stateWord(state) });
    const trend = get('trend');
    if (trend && view === 'groups' && (TRENDS as readonly string[]).includes(trend)) out.push({ param: 'trend', text: `${t('lagtrend.filter.trend')} : ${t(`lagtrend.filter.${trend === 'up_to_date' ? 'upToDate' : trend}` as Key).toLowerCase()}` });
    const nature = get('nature');
    if (nature && view === 'groups' && (GROUP_NATURES as readonly string[]).includes(nature)) out.push({ param: 'nature', text: `${t('lagtrend.filter.nature')} : ${t(`lagtrend.nature.${nature}` as Key)}` });
    const split = get('split');
    if (split && view === 'topics' && SPLITS.includes(split)) out.push({ param: 'split', text: t('filter.chip.split', { what: t(`filter.split.${split}` as Key).toLowerCase() }) });
    const idle = get('read_idle');
    if (idle && view === 'topics' && (READ_IDLES as readonly string[]).includes(idle)) out.push({ param: 'read_idle', text: `${t('filter.readIdle')} : ${t(`filter.readIdle.${idle}` as Key).toLowerCase()}` });
    // Where the groups run and what coordinates them (the shortcuts of the topology): chips, as the machines and the brokers are not finite.
    if (view === 'groups') {
      if (get('host')) out.push({ param: 'host', text: t('topo.chip.host', { host: get('host') }) });
      if (get('net')) out.push({ param: 'net', text: t('topo.chip.net', { net: get('net') }) });
      if (/^\d+$/.test(get('coordinator'))) out.push({ param: 'coordinator', text: t('topo.chip.coordinator', { id: get('coordinator') }) });
      const brokers = get('broker').split(',').filter((b) => /^\d+$/.test(b));
      if (brokers.length) out.push({ param: 'broker', text: tn('topo.chip.broker', brokers.length, { list: brokers.join(', ') }) });
      const balance = get('balance');
      if ((BALANCES as readonly string[]).includes(balance)) out.push({ param: 'balance', text: `${t('topo.filter.balance')} : ${t(`topo.filter.balance.${balance}` as Key).toLowerCase()}` });
    }
    const coordination = get('coordination');
    const activity = get('activity');
    if (coordination && view === 'groups') out.push({ param: 'coordination', text: t(`filter.coordination.${coordination}` as Key) });
    if (activity && view === 'groups') out.push({ param: 'activity', text: `${t('filter.activity')} : ${t(`filter.activity.${activity}` as Key)}` });
    const verdict = get('verdict');
    if (verdict && view === 'groups' && VERDICTS.includes(verdict as VerdictName)) out.push({ param: 'verdict', text: `${t('filter.verdict')} : ${verdictKind(verdict as VerdictName)}` });
    const type = get('type');
    if (type && view === 'groups' && GROUP_TYPES.includes(type as GroupType)) out.push({ param: 'type', text: `${t('filter.type')} : ${type}` });
    if (get('topic') && view === 'groups') out.push({ param: 'topic', text: t('filter.chip.topic', { name: get('topic') }) });
    if (get('topic_family') && view === 'groups') out.push({ param: 'topic_family', text: t('filter.chip.topicFamily', { name: get('topic_family') }) });
    const min = (param: string, label: Key, show: (n: number) => string) => {
      const n = router.num(param);
      if (n) out.push({ param, text: `${t(label)} ${atLeast(show(n))}` });
    };
    if (view !== 'groups') min('min_bytes', 'filter.chip.size', bytes);
    min('min_lag', 'filter.chip.lag', num);
    if (view === 'topics') min('min_partitions', 'filter.chip.partitions', num);
    const meanSize = router.num('min_mean_size');
    if (view === 'topics' && meanSize) out.push({ param: 'min_mean_size', text: `${t('topiclist.chip.meanSize')} ${atLeast(bytes(meanSize))}` });
    return out;
  });
  const chips = $derived((items ?? computed).filter((c) => !skip.includes(c.param)));
  const drop = (param: string) => router.set({ [param]: null, offset: null });
  const clear = () => router.set({ ...Object.fromEntries((items ? items.map((c) => c.param) : FILTER_PARAMS).map((p) => [p, null])), offset: null });
</script>

{#if chips.length}
  <div class="chips" data-testid={`${prefix}-chips`}>
    {#if count}<span class="muted">{tn('filter.count', chips.length)}</span>{/if}
    {#each chips as c (c.param)}
      <span class="chip" data-testid={`${prefix}-chip-${c.param}`}>{c.text} <button type="button" onclick={() => drop(c.param)} aria-label={t('filter.remove', { name: c.text })} data-testid={`${prefix}-chip-${c.param}-remove`}>×</button></span>
    {/each}
    <button type="button" class="clear" onclick={clear} data-testid={`${prefix}-chips-clear`}>{t('filter.clear')}</button>
  </div>
{/if}

<style>
  .chips {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1) 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--panel);
  }
  .chip button {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0 var(--s1);
    color: var(--muted);
  }
  .chip button:hover {
    color: var(--accent);
  }
  .clear {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0;
    color: var(--accent);
    font-size: var(--t1);
  }
</style>
