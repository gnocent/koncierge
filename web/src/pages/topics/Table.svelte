<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The topics as a table: the server filters, sorts and pages them. The maquette's columns are shown, the others are ticked in the list
  // of columns; no fact of a topic is left out.
  import Broken from '../../components/frame/Broken.svelte';
  import { untrack } from 'svelte';
  import Deviation from '../../components/Deviation.svelte';
  import OrgList, { type Column } from '../../components/OrgList.svelte';
  import SparkPair from '../../components/SparkPair.svelte';
  import { tableSort, type Axis } from './address';
  import { fillGauge, sizeShare, type CellRow, type TileSeries } from '../../components/topics/TopicCells.svelte';
  import VolumeBytes from '../../components/VolumeBytes.svelte';
  import { api, type ListQuery, type TopicRow } from '../../lib/api';
  import { rateWords, windowHelp, type RateWindow } from '../../lib/flow';
  import { bytes, bytesFit, num, times, utc } from '../../lib/format';
  import { count, DASH, span } from '../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { lastReadWords } from '../../lib/lastRead';
  import { lastWriteFull, lastWriteWords, newestWords } from '../../lib/lastWrite';
  import type { ListFilters } from '../../lib/listFilters';
  import { periodColumns } from '../../lib/period';
  import type { Poll } from '../../lib/poll.svelte';
  import { configDuration } from '../../lib/configReadable';
  import { pictos } from '../../lib/pictos';
  import { approxCount, listFill, listRetention, nearMaxPercent } from '../../lib/retentionEffective';
  import { enc, router } from '../../lib/router.svelte';
  import { RED_STATES, stateKey } from '../../lib/topicState';
  import { packets } from '../../lib/topics/series';
  import { rateFit, topicVolume } from '../../lib/volume';
  import { usualPillWords } from '../../lib/usualWords';
  import { gapWords } from './gap';

  let {
    cluster,
    base,
    at,
    axis,
    keep,
    register,
    filters,
    teams,
    chosen,
    onpick,
    next,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    axis: Axis;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    filters: ListFilters;
    /** The cluster has teams. */
    teams: boolean;
    chosen: string | undefined;
    onpick: (name: string) => void;
    /** What a second click on the chosen topic does: the magnifying glass. */
    next?: Next;
  } = $props();

  // The first reading of the server has none before it: the rates of the list are then those of the window of the flow.
  // The « il y a » of the columns count from the reading, not from the clock of the browser.
  let listedAt = $state.raw<number>();
  let total = $state<number>();
  // The curves of the rows: one `grid` call for the page (cut by 200 keys), never one per row.
  let pageNames = $state.raw<string[]>([]);
  let tableSeries = $state.raw(new Map<string, TileSeries>());
  const tableWin = $derived(router.query.get('win'));
  $effect(() => {
    const [c, names, d, w] = [cluster, pageNames, at, tableWin];
    if (!names.length) {
      untrack(() => (tableSeries = new Map()));
      return;
    }
    const ctl = new AbortController();
    untrack(() => {
      const { cols, step } = periodColumns(w);
      const to = d ?? Date.now();
      Promise.all(packets(names).map((ks) => api.grid(c, 'topic_end', { keys: ks }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null))).then((grids) => {
        if (ctl.signal.aborted) return;
        const m = new Map<string, TileSeries>();
        for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { from: g!.from, step: g!.step, intake: r.cells, read: [] });
        tableSeries = m;
      });
    });
    return () => ctl.abort();
  });
  const withSeries = (r: TopicRow): CellRow => ({ ...r, series: tableSeries.get(r.name) });
  const loadTopics = (l: ListQuery, s: AbortSignal) =>
    api.topics(cluster, l, s).then((p) => {
      listedAt = p.at;
      pageNames = (p.items ?? []).map((r) => r.name);
      total = p.total;
      return p;
    });
  const clock = () => listedAt ?? at ?? Date.now();

  // What the rates are computed over: live, the 24 last readings for what is produced and for what groups read; at a date, the slices
  // of 5 minutes.
  const producedOver: RateWindow = $derived(at !== undefined ? 'slice' : 'flux');
  const readOver: RateWindow = $derived(producedOver);
  const producedHelp = $derived(windowHelp(producedOver));
  const readHelp = $derived(`${t('col.readHelp')}\n${windowHelp(readOver)}`);
  const bytesSort = $derived({ sort: 'bytes_rate', label: t('vol.sortBytes'), help: t('vol.sortBytes.help'), testid: 'sort-produced-bytes' });
  // The axis chosen sorts until a head is pressed.
  const byDefault = $derived(tableSort(axis, at !== undefined));

  function health(r: TopicRow): string {
    const trouble = r.offline
      ? t('fact.offline', { n: num(r.offline) })
      : r.under_min_isr
        ? t('fact.underMin', { n: num(r.under_min_isr) })
        : r.under_replicated
          ? t('fact.underReplicated', { n: num(r.under_replicated) })
          : '';
    // Usually written to and silent: said next to the replication trouble, or alone.
    if (r.silent) return trouble ? `${trouble} · ${t('health.silent')}` : t('health.silent');
    return trouble || t('health.ok');
  }

  // « — » for a topic without message, « une partition » for a topic of one; the ratio otherwise.
  const skewText = (r: TopicRow): string => (r.partitions === 1 ? t('topiclist.skew.single') : r.skew === undefined ? '—' : times(r.skew));
  const skewTone = (r: TopicRow) => (r.skew !== undefined && r.skew >= 4 ? 'sk-bad' : r.skew !== undefined && r.skew >= 2 ? 'sk-warn' : '');
  const writeColumns: Column<TopicRow>[] = $derived([
    { id: 'last_write', label: t('col.lastWrite'), sort: 'last_write', text: (r) => lastWriteFull(r, clock()), num: true, help: t('col.lastWriteHelp'), hint: (r) => (r.last_write ? utc(r.last_write) : undefined), cell: lastWriteCell },
    { id: 'mean_size', label: t('col.meanSize'), sort: 'mean_size', text: (r, rows) => (r.mean_size === undefined ? '—' : bytesFit(rows.map((x) => x.mean_size))(r.mean_size)), num: true, help: t('col.meanSizeHelp'), hint: (r) => (r.compacted ? t('topic.noMeanSize') : r.mean_size === undefined && !r.never_written ? t('topic.notReadYet') : undefined), cell: meanSizeCell },
    { id: 'purged', label: t('col.purged'), text: (r) => (r.purge_rate === undefined ? '—' : rateWords(r.purge_rate)), num: true, help: t('col.purgedHelp'), hint: (r) => (r.compacted ? t('topic.noPurge') : r.purge_rate === undefined && !r.never_written ? t('topic.notReadYet') : undefined) },
    { id: 'retention', fold: 'panel', label: t('topiclist.col.retention'), sort: 'kept', text: (r) => listRetention(r), help: t('topiclist.col.retentionHelp'), hint: (r) => (r.retention_by ? tk(`reteff.verdict.${r.retention_by}`) : undefined), cell: topicRetentionCell },
    { id: 'fill', label: t('topiclist.col.fill'), sort: 'fill', text: (r) => listFill(r) || '—', num: true, help: t('topiclist.col.fillHelp'), hint: (r) => (r.retention_fill !== undefined ? t('topiclist.fill.tip') : undefined), cell: fillC },
  ]);

  // The retention and the fill are computed live only: at a date the columns stay, and say it.
  const liveOnlyColumns: Column<TopicRow>[] = $derived([
    { id: 'retention', label: t('topiclist.col.retention'), text: () => t('reteff.liveShort'), cell: liveOnlyCell },
    { id: 'fill', label: t('topiclist.col.fill'), text: () => t('reteff.liveShort'), cell: liveOnlyCell },
  ]);

  const stateTone = (r: TopicRow) => (RED_STATES.includes(r.state) ? 'bad' : r.state === 'under_replicated' || r.state === 'watch' ? 'warn' : r.state === 'ok' ? 'ok' : 'muted');
  // The age of the oldest unread message of the worst reader; « up to date » only when it is measured.
  function behind(r: TopicRow): { text: string; tone: string } {
    const age = r.reader?.age_s;
    if (!r.reader) return { text: DASH, tone: 'muted' };
    if (age !== undefined && age >= 60) return { text: span(age), tone: r.state === 'late' || r.state === 'abandoned' || age >= 300 ? 'bad' : 'warn' };
    if (!r.lag_unreadable && (age !== undefined || r.lag === 0)) return { text: t('tboard.tile.onTime'), tone: 'ok' };
    return { text: t('tboard.tile.unmeasured'), tone: 'muted' };
  }
  const behindHint = (r: TopicRow) =>
    [r.reader && r.lag !== undefined ? t('tboard.tile.unread', { n: `${r.lag_unreadable ? '≥ ' : ''}${count(r.lag)}` }) : '', r.lag_unreadable ? t('topic.lagPartial') : ''].filter(Boolean).join('\n') || undefined;
  // The time a message stays, short: the sentence that says what decides it is in the bubble.
  function kept(r: TopicRow): string {
    switch (r.retention_by) {
      case 'compacted':
        return t('tboard.tile.compacted');
      case 'unlimited':
        return t('tboard.tile.noLimit');
      case 'size':
      case 'size_soon':
        return r.retention_kept_ms === undefined ? tk(`reteff.verdict.${r.retention_by}`) : `≈ ${configDuration(r.retention_kept_ms)} · ${t('tboard.table.bySize')}`;
      default:
        if (r.retention_by === 'time' && r.retention_set_ms !== undefined) return tk('reteff.atLeast', { value: configDuration(r.retention_set_ms) });
        return r.retention_set_ms === undefined ? listRetention(r) || DASH : configDuration(r.retention_set_ms);
    }
  }

  const topicColumns: Column<TopicRow>[] = $derived.by(() => {
    const live = at === undefined;
    // The last write, the mean size, the purge and the skew come from the live reading; the retention and the fill say so at a date.
    const [retention, fill] = live ? [writeColumns[3], writeColumns[4]] : liveOnlyColumns;
    const hidden = (c: Column<TopicRow>): Column<TopicRow> => ({ ...c, fold: 'always' });
    return [
      { id: 'name', label: t('tboard.table.topic'), sort: 'name', text: (r) => r.name },
      { id: 'state', label: t('col.state'), sort: 'problems', text: (r) => t(stateKey(r.state)), hint: (r) => (r.silent ? `${health(r)}\n${t('health.silentTip')}` : health(r)), cell: stateCell },
      { id: 'bytes', label: t('col.size'), sort: 'bytes', text: (r) => (r.bytes === undefined ? DASH : (r.size_partial ? '≥ ' : '') + bytes(r.bytes)), num: true, hint: (r, rows) => (r.bytes ? t('donnees.cell.size', { size: bytes(r.bytes), pct: Math.round(sizeShare(r, rows) * 100) }) : undefined), cell: sizeC },
      { id: 'produced', label: t('tboard.detail.produced'), sort: 'rate', text: (r) => (r.rate === undefined ? DASH : `${r.rate_partial ? '≥ ' : ''}${rateWords(r.rate)}`), num: true, help: producedHelp },
      { id: 'read', label: t('tboard.detail.read'), sort: 'read', text: (r) => (r.read === undefined ? DASH : `${r.read_partial ? '≥ ' : ''}${rateWords(r.read)}`), num: true, help: readHelp },
      { id: 'lag', label: t('col.lag'), sort: 'age', text: (r) => behind(r).text, num: true, hint: behindHint, cell: lagC },
      { id: 'partitions', label: t('col.partitions'), sort: 'partitions', text: (r) => num(r.partitions), num: true, cell: partitionsCell },
      { id: 'readers', label: t('tboard.table.readers'), sort: 'readers', text: (r) => (r.readers !== undefined ? num(r.readers) : r.no_reader ? num(0) : DASH), num: true },
      { ...retention, fold: undefined },
      // The team only from 1440 px.
      { id: 'team', fold: true, label: t('team.label'), text: (r: TopicRow) => r.team ?? t('tboard.table.noTeam'), cell: teamCell },
      ...(live ? [{ id: 'gap', fold: 'always' as const, label: t('tboard.table.gap'), sort: 'gap', text: (r: TopicRow) => gapWords(r.usual?.rate, { pill: (pct, value) => usualPillWords(pct, value, 'rate'), zero: t('usual.zero') }), num: true, help: t('tboard.table.gapHelp'), cell: gapCell }] : []),
      ...(live ? [{ id: 'bytes_rate', fold: 'always' as const, label: t('tboard.table.bytesRate'), sort: 'bytes_rate', sortTestid: 'sort-produced-bytes', text: () => '', num: true, help: producedHelp, cell: bytesProduced }] : []),
      { id: 'replication', fold: 'always', label: t('col.replication'), text: (r) => r.replication, num: true },
      { id: 'min_isr', fold: 'always', label: t('col.minIsr'), text: (r) => r.min_isr, num: true },
      hidden(fill),
      ...(live ? [...writeColumns.slice(0, 3).map(hidden), { id: 'skew', fold: 'always' as const, label: t('topiclist.col.skew'), sort: 'skew', text: skewText, num: true, help: t('topiclist.col.skewHelp'), cell: skewCell }] : []),
      { id: 'messages', fold: 'always', label: t('col.messagesApprox'), sort: 'messages', text: (r) => (r.messages_approx === undefined ? '—' : approxCount(r.messages_approx) + (r.compacted ? ` · ${t('reteff.list.compacted')}` : '')), num: true, help: t('col.messagesApproxHelp') },
      { id: 'last_read', fold: 'always', label: t('col.lastRead'), sort: 'last_read', text: (r) => lastReadWords(r, clock(), at !== undefined), help: t('col.lastReadHelp'), hint: (r) => (r.last_read ? utc(r.last_read) : undefined) },
      { id: 'brokers', fold: 'always', label: t('col.brokers'), text: (r) => r.brokers?.length ?? 0, num: true },
      { id: 'health', fold: 'always', label: t('col.health'), sort: 'problems', text: health, tone: (r) => (r.silent ? 'warn' : undefined), hint: (r) => (r.silent ? t('health.silentTip') : undefined) },
    ];
  });

  const filtered = $derived(!!router.query.get('q') || Object.values(filters).some((v) => v !== undefined));
  const order = $derived(router.query.get('sort') ?? byDefault.sort);
  const sortedBy = $derived(topicColumns.find((c) => c.sort === order)?.label.toLocaleLowerCase());
</script>

<div class="table">
  <p class="head" data-testid="topics-table-head">{total === undefined ? '' : sortedBy ? tn('tboard.table.head', total, { n: count(total), by: sortedBy }) : tn('tboard.table.count', total, { n: count(total) })}</p>
  <OrgList columns={teams ? topicColumns : topicColumns.filter((c) => c.id !== 'team')} load={loadTopics} {at} {filters} {byDefault} limit={200} pagedOnly {register} testid="org-topics" colonnes="topics" choisi={chosen} onchoisi={onpick} zoom={chosen && next ? { key: chosen, ...next } : undefined}>
    {#snippet empty()}<p class="muted" data-testid="org-list-none">{t(filtered ? 'tboard.noMatch' : 'tboard.empty')}</p>{/snippet}
    {#snippet name(r: TopicRow)}<span class="named"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.messages}</svg><a class="nm" href={keep(`${base}/t/${enc(r.name)}`)} title={r.name}><Broken text={r.name} /></a></span>{#if r.nature && r.nature !== 'user'}<span class="nat" data-testid="org-row-nature" data-nature={r.nature}>{tk(`nature.badge.${r.nature}`)}</span>{/if}{#if r.shown_for_problem}<span class="nat" data-testid="org-row-shown" title={t('nature.shownForProblem.tip')}>{t('nature.shownForProblem')}</span>{/if}{#if r.critical}<span class="nat">{t('tboard.critical')}</span>{/if}{#each r.tags ?? [] as label (label)}<a class="tag" href={keep(`${base}/org`, { tab: 'topics', tag: label, team: router.query.get('team') ?? undefined })} data-testid="org-row-tag">{label}</a>{/each}{/snippet}
  </OrgList>
</div>

{#snippet stateCell(r: TopicRow)}<span class={stateTone(r)}>{t(stateKey(r.state))}</span>{#if r.silent}<span class="mark">{t('health.silent')}</span>{/if}{/snippet}
{#snippet teamCell(r: TopicRow)}<span class:muted={!r.team}>{r.team ?? t('tboard.table.noTeam')}</span>{/snippet}
{#snippet liveOnlyCell()}<span class="muted" data-testid="org-live-only">{t('reteff.liveShort')}</span>{/snippet}
{#snippet topicRetentionCell(r: TopicRow)}<span data-testid="org-retention" data-verdict={r.retention_by} title={listRetention(r)}>{kept(r)}</span>{/snippet}
{#snippet sizeC(r: TopicRow, rows: TopicRow[])}{#if r.bytes === undefined}<span class="muted">{DASH}</span>{:else}<span class="size" data-testid="topic-cell-size"><span class="bar" aria-hidden="true">{#if r.bytes}<i style:width={`${Math.max(sizeShare(r, rows) * 100, 4)}%`}></i>{/if}</span><span>{r.size_partial ? '≥ ' : ''}{bytes(r.bytes)}</span></span>{/if}{/snippet}
{#snippet fillC(r: TopicRow)}{@render fillGauge(r)}{/snippet}
{#snippet lagC(r: TopicRow)}{@const b = behind(r)}<span class={b.tone} class:strong={b.tone === 'bad' || b.tone === 'warn'} data-testid="topic-cell-lag">{b.text}</span>{/snippet}
{#snippet partitionsCell(r: TopicRow)}<span class="parts" title={[r.concentrated ? t('topiclist.mark.concentrated.tip') : '', r.rule_broken ? t('topiclist.mark.rule.tip', { n: r.rule_broken }) : ''].filter(Boolean).join('\n') || undefined}>{#if r.split === 'under' || r.split === 'over'}<a class="split" href={keep(`${base}/t/${enc(r.name)}`, { tab: 'partitions', view: 'balance' })} title={t(`topiclist.mark.${r.split}.tip` as Key)} data-testid="org-split-mark" data-split={r.split}>{num(r.partitions)}</a>{:else}{num(r.partitions)}{/if}{#if r.concentrated}<span class="flag" title={t('topiclist.mark.concentrated.tip')} data-testid="org-split-concentrated" aria-label={t('topiclist.mark.concentrated')}></span>{/if}{#if r.rule_broken}<span class="flag" title={t('topiclist.mark.rule.tip', { n: r.rule_broken })} data-testid="org-split-rule" aria-label={t('topiclist.mark.rule')}></span>{/if}</span>{/snippet}
{#snippet skewCell(r: TopicRow)}<span class={skewTone(r)} data-testid="org-skew">{skewText(r)}</span>{#if r.skew !== undefined && r.skew_on === 'size'}{' '}<span class="muted">{t('topiclist.skew.size')}</span>{/if}{/snippet}
{#snippet lastWriteCell(r: TopicRow)}{@const n = newestWords(r)}{lastWriteWords(r, clock())}{#if n}<span class="newest">{n}</span>{/if}{/snippet}
{#snippet meanSizeCell(r: TopicRow, rows: TopicRow[])}{r.mean_size === undefined ? '—' : bytesFit(rows.map((x) => x.mean_size))(r.mean_size)}{#if r.near_max}{@const pct = nearMaxPercent(r) ?? 50} <span class="nearmax" data-testid="org-near-max" title={t('topiclist.nearMax.tip', { pct, max: bytes(r.max_message_bytes ?? 0) })}>{t('topiclist.nearMax', { pct })}</span>{/if}{/snippet}
{#snippet spark(r: TopicRow)}{@const s = tableSeries.get(r.name)}{#if s}<SparkPair read={s.read} intake={s.intake} from={s.from} step={s.step} w={64} h={16} testid="topic-cell-spark" fmt={rateWords} msgBytes={r.mean_size} name={r.name} />{' '}{/if}{/snippet}
{#snippet gapCell(r: TopicRow)}{#if r.usual?.rate}<Deviation figure={r.usual.rate} unit="rate" />{:else}<span class="muted">{DASH}</span>{/if}{/snippet}
{#snippet bytesProduced(r: TopicRow, rows: TopicRow[])}{#if r.rate === undefined}<span class="muted">{DASH}</span>{:else}{@render spark(r)}<VolumeBytes said={topicVolume(r, rateFit(rows))} /> <Deviation figure={r.usual?.rate} unit="rate" />{/if}{/snippet}

<style>
  /* The head of the card stays, the rows scroll under theirs. */
  .table {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .table :global(.scroll) {
    flex: 1 1 auto;
    min-height: 0;
    overflow: auto;
  }
  .head {
    flex: none;
    display: flex;
    align-items: center;
    min-height: 32px;
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  /* The chosen row is washed, not framed. */
  .table :global(tr.chosen) {
    outline: none;
    background: var(--accent-soft);
  }
  .table :global(.tools.held:empty) {
    display: none;
  }
  .table :global(table.data.dense th),
  .table :global(table.data.dense td) {
    vertical-align: middle;
    white-space: nowrap;
  }
  .table :global(table.data.dense td) {
    font-size: var(--t2);
  }
  .table :global(table.data.dense td:first-child) {
    min-width: 20ch;
    white-space: normal;
  }
  /* The size is read with its bar, from the left. */
  .table :global(th[data-head='bytes']),
  .table :global(td[data-col='bytes']) {
    text-align: left;
  }
  .named,
  .size {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .named svg {
    flex: none;
  }
  .named :global(.k) {
    stroke: var(--pic-line);
  }
  .named :global(.w) {
    fill: var(--pic-paper);
  }
  .named :global(.i) {
    fill: var(--pic-line);
  }
  .nm {
    color: var(--text);
    font-weight: 600;
  }
  .bar {
    flex: none;
    width: 64px;
    height: var(--s2);
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 25%, transparent), color-mix(in srgb, var(--series-1) 60%, transparent));
  }
  .newest {
    display: block;
    max-width: 9rem;
    margin-left: auto;
    white-space: normal;
    font-size: var(--t1);
    color: var(--muted);
  }
  /* A dot: what it says is in its bubble. */
  .flag {
    display: inline-block;
    width: 6px;
    height: 6px;
    margin-left: var(--s1);
    border-radius: 50%;
    background: var(--muted);
    vertical-align: middle;
  }
  .nat,
  .mark,
  .nearmax {
    margin-left: var(--s2);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .nat,
  .muted {
    color: var(--muted);
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn,
  .mark,
  .nearmax,
  .sk-warn,
  .split {
    color: var(--warn-ink);
  }
  .bad,
  .sk-bad {
    color: var(--bad-ink);
  }
  .strong,
  .sk-bad,
  .split {
    font-weight: 600;
  }
  .tag {
    margin-left: var(--s2);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--muted);
  }
  .tag:hover {
    color: var(--accent);
  }
</style>
