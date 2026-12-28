<script lang="ts">
  // The readers of a topic as a table: the same facts as the drawing, a row each, in the ranking of the server until a head is clicked.
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import FilterLine from '../../../components/frame/FilterLine.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { catchView } from '../../../lib/catchup';
  import { behindWords, windowHelp } from '../../../lib/flow';
  import { num, pct } from '../../../lib/format';
  import { count, DASH, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { crossing, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { Facts } from './facts';
  import { ageSay, leftSay, stateSay, trendSay } from './say';
  import { readerRows, readOnly, type ReaderRow, type SortKey } from './table';

  let { cluster, name, keep, facts, produced, chosen, opens, onpick }: {
    cluster: string;
    name: string;
    keep: (path: string) => string;
    facts: Facts;
    produced?: number;
    chosen?: string;
    /** Whether a second click on this consumer group shows it alone. */
    opens: (group: string) => boolean;
    onpick: (group: string) => void;
  } = $props();

  // Past this many rows, the others on demand.
  const SHOWN = 200;
  let sort = $state<SortKey>('rank');
  let down = $state(false);
  let all = $state(false);
  const q = $derived(router.query.get('q') ?? '');
  const only = $derived(readOnly(router.query.get('only')));
  const rows = $derived(readerRows({ facts, produced, q, only, sort, down }));
  const words = { t, tn };

  const age = ({ g }: ReaderRow) => {
    if (g.age === null) return DASH;
    if (!g.age && g.kind === 'ok') return t('tread.table.upToDate');
    if (!g.age) return DASH;
    return g.from.behind?.open ? t('tread.table.moreThan', { d: span(g.age) }) : g.atLeast ? t('tread.table.atLeast', { d: span(g.age) }) : span(g.age);
  };
  // A gap known only by its bounds is said too.
  const ageHelp = ({ g }: ReaderRow) => {
    const b = g.from.behind;
    return [ageSay(g, facts.at, words), b && b.age === undefined && !b.open ? behindWords(b) : ''].filter(Boolean).join('\n') || undefined;
  };
  const gap = ({ g }: ReaderRow) => {
    const ms = g.from.gap_ms;
    return ms === undefined ? DASH : ms < 1000 ? t('tread.table.same') : span(ms / 1000);
  };
  // Since when is in the bubble of the state: the column is narrow.
  const trend = ({ g }: ReaderRow) => trendSay(g.from.catchup ? { ...g, from: { ...g.from, catchup: { ...g.from.catchup, since: undefined } } } : g, facts.at, words);
  const catchHelp = ({ g }: ReaderRow) => {
    const v = catchView(g.from.catchup, 'flux');
    return [t('col.catchup'), v?.base || v?.note, windowHelp('flux')].filter(Boolean).join('\n');
  };
  const left = ({ g }: ReaderRow) => leftSay(g, facts.endless, words, facts.limit?.by === 'size');
  const stateText = ({ g }: ReaderRow) => stateSay(g, facts.at, words);
  // The state in a word, as the column is narrow; its bubble says since when.
  const stateShort = (r: ReaderRow) => (r.g.word === 'slow' ? t('tread.word.slowAlone') : r.g.word === 'stopped' ? t('tread.word.stoppedAlone') : stateText(r));
  const tone = ({ g }: ReaderRow) => (g.tone === 'mute' ? 'unk' : g.tone);

  const columns: Column<ReaderRow>[] = $derived([
    { id: 'group', label: t('tread.col.group'), sort: 'name', text: (r) => r.g.group },
    { id: 'state', label: t('tread.col.state'), text: stateText, cell: stateCell },
    { id: 'members', label: t('tread.col.members'), sort: 'members', num: true, text: (r) => (r.members === null ? DASH : num(r.members)) },
    { id: 'rate', label: t('tread.col.rate'), sort: 'rate', num: true, gesture: 'read', text: (r) => (r.rate === null ? DASH : per(r.rate)), hint: (r) => [r.rate === null ? '' : t('tread.col.rateUnit', { n: per(r.rate) }), windowHelp('flux')].filter(Boolean).join('\n') },
    { id: 'share', label: t('tread.table.share'), sort: 'share', num: true, text: (r) => (r.share === null ? DASH : pct(100 * r.share)) },
    { id: 'lag', label: t('tread.col.lag'), sort: 'lag', num: true, text: (r) => count(r.g.from.lag), tone: (r) => (r.g.kind === 'late' || r.g.kind === 'stopped' ? tone(r) : undefined), hint: () => t('tread.unreadHelp') },
    { id: 'age', label: t('tread.col.age'), sort: 'age', num: true, text: age, cell: ageCell },
    { id: 'gap', label: t('tread.table.gap'), sort: 'gap', num: true, text: gap, hint: () => t('tread.col.gapHelp') },
    { id: 'trend', label: t('tread.col.trend'), text: (r) => trend(r).text, cell: trendCell },
    { id: 'left', label: t('tread.table.left'), sort: 'left', num: true, text: left, hint: (r) => [t('tread.col.leftHelp'), r.g.from.retention_left?.bytes_too ? t('tread.left.bytes') : ''].filter(Boolean).join('\n'), tone: (r) => (r.g.from.retention_left?.lost ? 'bad' : undefined) },
  ]);
</script>

{#snippet named(r: ReaderRow)}
  <a href={keep(crossing(cluster, r.g.group, name))} data-testid={`consumer-link-${r.g.group}`}>{r.g.group}</a>
  {#if opens(r.g.group)}<span class="glass" use:tip={t('again.again', { name: r.g.group })}><svg width="20" height="20"><Loupe x={10} y={10} /></svg></span>{/if}
{/snippet}
{#snippet stateCell(r: ReaderRow)}<span class={r.g.tone} use:tip={stateText(r)}>{stateShort(r)}</span> <span class="muted">{r.g.from.state}</span>{/snippet}
{#snippet ageCell(r: ReaderRow)}<span class={r.g.kind === 'ok' ? undefined : r.g.tone} data-testid="consumer-delay" use:tip={ageHelp(r)}>{age(r)}</span>{/snippet}
{#snippet trendCell(r: ReaderRow)}
  {@const said = trend(r)}
  <span data-testid="consumer-trend"><span class:bad={said.bad} data-testid="consumer-catchup" data-state={r.g.from.catchup?.state ?? 'none'} use:tip={catchHelp(r)}>{said.text}</span></span>
{/snippet}

<div class="head">
  <span data-testid="consumers-count">{q || only ? t('tread.table.shown', { n: num(rows.length), total: num(facts.readers.length) }) : tn('flow.groupCount', facts.readers.length)}</span>
  <FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: t('tread.table.find'), valeur: q, onchange: (v) => router.set({ q: v || null }), testid: 'consumers-filter' }} />
</div>
{#if rows.length}
  <DataTable testid="consumers" {columns} rows={all ? rows : rows.slice(0, SHOWN)} cle={(r) => r.g.group} name={named} {sort} {down}
    onsort={(key, d) => ((sort = key as SortKey), (down = d))}
    rowAttrs={(r) => ({ 'data-testid': `consumer-${r.g.group}` })}
    choisi={chosen} onchoisi={onpick} />
  {#if !all && rows.length > SHOWN}<button type="button" class="more" onclick={() => (all = true)}>{t('tread.table.more')}</button>{/if}
{:else}
  <Empty testid="consumers-nothing" phrase={t('tread.table.nothing')} action={{ texte: t('tread.table.clear'), testid: 'consumers-clear', onclick: () => router.set({ q: null, only: null }) }} />
{/if}

<style>
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    color: var(--muted);
    font-size: var(--t2);
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .ok {
    color: var(--ok-ink);
  }
  .mute {
    color: var(--muted);
  }
  .glass {
    display: inline-flex;
    vertical-align: middle;
    cursor: zoom-in;
  }
  .more {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font-weight: 600;
  }
</style>
