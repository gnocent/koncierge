<script lang="ts">
  // The filters of a list of the organization beyond the name, the family and the
  // team: toggle blocks with "all" and thresholds on notches, never a menu nor a
  // field with arrows. What is chosen is in the address; the chips say what is on
  // and take a filter off one by one.
  import type { GroupCounts } from '../lib/api';
  import { bytes, num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { BALANCES, type ListView } from '../lib/listFilters';
  import { router } from '../lib/router.svelte';
  import { CLASSIC_STATES, GROUP_STATES } from '../lib/groupState';
  import { stateWord } from '../lib/groupStateText';
  import { GROUP_TYPES } from '../lib/shareGroup';
  import { VERDICTS, verdictWord } from '../lib/verdict';
  import Blocks, { type Choice } from './Blocks.svelte';
  import FilterChips from './FilterChips.svelte';
  import FilterSlider from './FilterSlider.svelte';

  let { view, counts, chips = true }: { view: ListView; chips?: boolean; counts?: GroupCounts } = $props();

  const MIB = 1024 * 1024;
  // Notches of the sizes (in MiB), of the lags (in messages) and of the partitions.
  const SIZES = [0, 1, 100, 1024, 10 * 1024, 100 * 1024];
  const LAGS = [0, 1, 100, 1_000, 10_000, 100_000];

  const get = (k: string) => router.query.get(k) ?? '';
  const health = $derived(get('health'));
  const state = $derived(get('state'));
  const coordination = $derived(get('coordination'));
  const verdict = $derived(get('verdict'));
  const trend = $derived(get('trend'));
  const nature = $derived(get('nature'));
  const type = $derived(get('type'));

  const all = (female = false): Choice<string> => ({ value: '', key: 'all', text: t(female ? 'filter.allF' : 'filter.all') });
  const status = ['ok', 'warn', 'bad'] as const;

  const statusChoices = $derived<Choice<string>[]>([all(true), ...status.map((v) => ({ value: v, text: t(`filter.status.${v}` as Key) }))]);

  // A block of the groups says what it would give: the list at the other filters, counted by the server.
  const sum = (c: Record<string, number>) => Object.values(c).reduce((a, b) => a + b, 0);
  const withCount = (text: string, n: number | undefined) => (n === undefined ? text : `${text} (${num(n)})`);
  const coordinationChoices = $derived<Choice<string>[]>([
    { ...all(), text: withCount(t('filter.all'), counts && sum(counts.coordination)) },
    ...(['coordinated', 'manual'] as const).map((v) => ({ value: v, text: withCount(t(`filter.coordination.${v}` as Key), counts?.coordination[v]) })),
  ]);
  // The verdicts, the worst first; all eight are counted, 0 included.
  const verdictChoices = $derived<Choice<string>[]>([
    { ...all(), text: withCount(t('filter.all'), counts && sum(counts.verdict)) },
    ...VERDICTS.map((v) => ({ value: v, text: withCount(verdictWord(v), counts?.verdict[v]) })),
  ]);

  // The states come from the counts of the server: the five of the classic protocol always, the others (Assigning, Reconciling, NotReady,
  // Unknown, which also holds every name Koncierge does not list) when a group is in one or when one is chosen. Kafka's names, with Empty
  // said « Vide ».
  const statesHere = $derived(GROUP_STATES.filter((v) => (CLASSIC_STATES as readonly string[]).includes(v) || (counts?.state?.[v] ?? 0) > 0 || v === state));
  const stateChoices = $derived<Choice<string>[]>([
    { ...all(), text: withCount(t('filter.all'), counts?.state && sum(counts.state)) },
    ...statesHere.map((v) => ({ value: v, text: withCount(stateWord(v), counts?.state?.[v]) })),
  ]);
  // The slope of the lag, and the nature of the group.
  const trendChoices = $derived<Choice<string>[]>([
    { ...all(true), text: withCount(t('lagtrend.filter.all'), counts?.trend && sum(counts.trend)) },
    ...(['rising', 'stable', 'falling', 'up_to_date'] as const).map((v) => ({ value: v, text: withCount(t(`lagtrend.filter.${v === 'up_to_date' ? 'upToDate' : v}` as Key), counts?.trend?.[v]) })),
  ]);
  const natureChoices = $derived<Choice<string>[]>([
    { ...all(true), text: withCount(t('lagtrend.filter.all'), counts?.nature && sum(counts.nature)) },
    ...(['app', 'connect', 'streams'] as const).map((v) => ({ value: v, text: withCount(t(`lagtrend.nature.${v}` as Key), counts?.nature?.[v]) })),
  ]);

  // The types the list has at the other filters: a block for each of them only (no filter that gives nothing), and none at all
  // when it has one, unless one is taken (it must be possible to take it off). The names are those of Kafka.
  const typesHere = $derived(counts ? GROUP_TYPES.filter((v) => counts.type[v] > 0 || v === type) : []);
  const typeChoices = $derived<Choice<string>[]>([
    { ...all(), text: withCount(t('filter.all'), counts && sum(counts.type)) },
    ...typesHere.map((v) => ({ value: v, text: withCount(v, counts?.type[v]) })),
  ]);

  // The share of the load between the members: the blocks that have a group, and the one chosen.
  const balance = $derived(get('balance'));
  const balanceChoices = $derived<Choice<string>[]>([
    { ...all(true), text: withCount(t('filter.allF'), counts?.balance && sum(counts.balance)) },
    ...BALANCES.filter((v) => !counts?.balance || counts.balance[v] > 0 || v === balance).map((v) => ({ value: v, text: withCount(t(`topo.filter.balance.${v}` as Key), counts?.balance?.[v]) })),
  ]);

  const pick = (param: string) => (v: string) => router.set({ [param]: v || null, offset: null });

  const size = (v: number) => bytes(v * MIB);
  const atLeast = (s: string) => t('filter.atLeast', { n: s });
</script>

<div class="fb" data-testid="org-filters">
  {#if view === 'groups'}
    {#if typesHere.length > 1 || (type && typesHere.length)}<Blocks label={t('filter.type')} choices={typeChoices} value={type} onchange={pick('type')} name="org-type" />{/if}
    <Blocks label={t('lagtrend.filter.trend')} choices={trendChoices} value={trend} onchange={pick('trend')} name="org-trend" />
    <Blocks label={t('lagtrend.filter.nature')} choices={natureChoices} value={nature} onchange={pick('nature')} name="org-nature" />
    <Blocks label={t('topo.filter.balance')} choices={balanceChoices} value={balance} onchange={pick('balance')} name="org-balance" />
    <Blocks label={t('filter.coordination')} choices={coordinationChoices} value={coordination} onchange={pick('coordination')} name="org-coordination" />
    <Blocks label={t('filter.state')} choices={stateChoices} value={state} onchange={pick('state')} name="org-state" />
    <Blocks label={t('filter.health')} choices={statusChoices} value={health} onchange={pick('health')} name="org-health" />
    <Blocks label={t('filter.verdict')} choices={verdictChoices} value={verdict} onchange={pick('verdict')} name="org-verdict" />
    <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => atLeast(num(v))} name="org-min-lag" />
  {:else}
    <Blocks label={t('filter.status')} choices={statusChoices} value={health} onchange={pick('health')} name="org-health" />
    <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => atLeast(num(v))} name="org-min-lag" />
    <FilterSlider label={t('filter.size')} param="min_bytes" marks={SIZES} scale={MIB} short={size} words={(v) => atLeast(size(v))} unit="MiB" decimals name="org-min-bytes" />
  {/if}
</div>

{#if chips}<FilterChips {view} />{/if}

<style>
  .fb {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s2) var(--s4);
    padding: var(--s2) var(--s2);
    margin-bottom: var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
  }
</style>
