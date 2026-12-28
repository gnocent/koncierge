<script lang="ts">
  // The field of the card: the name or a topic read, typed in place, and the drawer of the filters.
  import FilterLine from '../../components/frame/FilterLine.svelte';
  import FilterSlider from '../../components/FilterSlider.svelte';
  import type { GroupCounts, VerdictName } from '../../lib/api';
  import { num } from '../../lib/format';
  import { stateWord } from '../../lib/groupStateText';
  import { t, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { verdictKind } from '../../lib/verdict';
  import { drawer, picked, type FilterWords } from './filters';

  let { counts, teams }: { counts: GroupCounts | undefined; teams: readonly string[] } = $props();

  const TITLES: Record<string, Key> = { team: 'team.label', type: 'filter.type', trend: 'lagtrend.filter.trend', nature: 'lagtrend.filter.nature', balance: 'topo.filter.balance', coordination: 'filter.coordination', state: 'filter.state', health: 'filter.health', verdict: 'filter.verdict', min_lag: 'filter.lag' };
  const words: FilterWords = {
    title: (p) => t(TITLES[p]),
    option(p, v) {
      if (p === 'min_lag') return `${t('filter.chip.lag')} ${t('filter.atLeast', { n: num(Number(v)) })}`;
      if (p === 'team') return v === '-' ? t('team.none') : v;
      if (p === 'type') return v;
      if (p === 'state') return stateWord(v);
      if (p === 'verdict') return verdictKind(v as VerdictName);
      if (p === 'trend') return t(`lagtrend.filter.${v === 'up_to_date' ? 'upToDate' : v}` as Key);
      if (p === 'nature') return t(`lagtrend.nature.${v}` as Key);
      if (p === 'balance') return t(`topo.filter.balance.${v}` as Key);
      return t(`filter.${p === 'health' ? 'status' : p}.${v}` as Key);
    },
  };
  const d = $derived(drawer({ counts, query: router.query, teams, words }));
  const LAGS = [0, 1, 100, 1_000, 10_000, 100_000];

  let timer: ReturnType<typeof setTimeout> | undefined;
  function typed(q: string) {
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: q || null, offset: null }), 220);
  }
  $effect(() => () => clearTimeout(timer));
</script>

<FilterLine
  compact
  dits={['team']}
  groupes={d.groups}
  actifs={d.active}
  testids={d.testids}
  onchange={(next) => router.set({ ...picked(next, d), offset: null })}
  libre={{ titre: t('gboard.search'), valeur: router.query.get('q') ?? '', onchange: typed, testid: 'org-filter' }}
>
  <div data-testid="org-filters">
    <FilterSlider label={t('filter.lag')} param="min_lag" marks={LAGS} short={(v) => num(v)} words={(v) => t('filter.atLeast', { n: num(v) })} name="org-min-lag" />
  </div>
</FilterLine>
