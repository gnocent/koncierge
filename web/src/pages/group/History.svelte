<script lang="ts">
  // The History view of a group: the curves of its lag, the moments, the grid of the lag by partition, the commits and the changes.
  // Nothing is read here: the page gives the readings of the period.
  import type { ComponentProps, Snippet } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Curve from '../../components/Curve.svelte';
  import Info from '../../components/Info.svelte';
  import ViewSwitch from '../../components/frame/ViewSwitch.svelte';
  import GroupHeat from '../../components/GroupHeat.svelte';
  import GroupMoments from '../../components/group/GroupMoments.svelte';
  import MarksPick from '../../components/MarksPick.svelte';
  import type { ChronicleItem, GroupCommits, GroupDetail, StoredEvent } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { ruleLines } from '../../lib/clusterRules.svelte';
  import { eventLabel, eventText, eventTitle } from '../../lib/events';
  import { dateTime, duration, num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import type { pageMarks } from '../../lib/marksRead.svelte';
  import { marksOf, MARK_PICTOS } from '../../lib/marks';
  import { markTitle } from '../../lib/markTitle';
  import { mergeFacts, type Fact } from '../../lib/factsList';
  import { rebalanceCause, rebalanceEvents } from '../../lib/rebalances';
  import { href, router } from '../../lib/router.svelte';

  let { part, cluster, base, name, at, win, share, group, marks, bands, changes, commits, gridTopics, removedEvents, rebalanceHref, rebalances, frieze, between, chronicle }: {
    /** The entries of the chronicle of the group (alerts, gestures, refused commits…): lines of the frieze. */
    chronicle?: ChronicleItem[];
    cluster: string;
    base: string;
    name: string;
    at: number | undefined;
    win: string | null;
    share: boolean;
    group: GroupDetail;
    marks: ReturnType<typeof pageMarks>;
    bands: ComponentProps<typeof Curve>['bands'];
    changes: StoredEvent[];
    commits: GroupCommits | null;
    gridTopics: string[];
    removedEvents: StoredEvent[];
    rebalanceHref: (rb?: number) => string;
    /** What of the History is drawn: the curves with the moments, the grid of the lag, or the facts (the commits and the changes). */
    part: 'curves' | 'heatmap' | 'facts';
    /** The rebalances that the `frieze` draws as lines of their own: they leave the changes. */
    rebalances?: StoredEvent[];
    /** Draws the frieze itself (the lines of the rebalances read their members), given the facts in order and the way to draw the others. */
    frieze?: Snippet<[Fact[], Snippet<[Fact]>]>;
    /** Drawn under the head of the changes (the switch of the rebalances and its ribbon, which the view chosen follows directly). */
    between?: Snippet;
  } = $props();

  // The commits show their bars or, when the stream gave rows, the oldest ones as a table (the bars first).
  let commitView = $state<'bars' | 'table'>('bars');
  const hasRows = $derived(commits?.source === 'stream' && !!commits.partitions?.length);
  const tableShown = $derived(hasRows && commitView === 'table');
  // The changes and, when the table of the commits is asked, its rows, in one list: the most recent first, by their dates.
  // Only the rebalances the list really draws leave the changes; the ids belong to a week, so the instant is part of the key.
  const drawn = $derived(frieze && rebalances ? rebalanceEvents(rebalances) : null);
  const own = $derived(drawn ? new Set(drawn.map((e) => `${e.ts_hi}:${e.id}`)) : null);
  const facts = $derived(mergeFacts(own ? changes.filter((e) => !own.has(`${e.ts_hi}:${e.id}`)) : changes, tableShown ? (commits?.partitions ?? []) : [], drawn ?? [], chronicle ? marksOf({ items: chronicle }, 'self') : []));
  const commitViews = $derived([
    { id: 'bars', titre: t('group.commits.view.bars'), picto: 'chart-bars' as const, testid: 'group-commits-view-bars' },
    { id: 'table', titre: t('group.commits.view.table'), picto: 'configuration' as const, testid: 'group-commits-view-table' },
  ]);
</script>

{#if part === 'curves'}
<MarksPick scope={marks.scope} read={marks.read} onchange={marks.set} />
<section class="panel zone curves" aria-label={t('group.view.history')} data-testid="group-curves">
  <p class="muted small why wide"><Info text={t('group.history.help')} /></p>
  <Curve {cluster} kind="group_total" key={name} title={t('group.history.lag')} {at} {win} {bands} format={num} icon="people" rules={ruleLines(cluster, { kind: 'group_total', object: name })} />
  {#if !share}<Curve {cluster} kind="group_behind" key={name} title={t('group.history.behind')} {at} {win} {bands} format={(v) => duration(v * 1000)} icon="hourglass" rules={ruleLines(cluster, { kind: 'group_behind', object: name })} />{/if}
</section>

<GroupMoments events={removedEvents} journal={(entry) => href(`${base}/journal`, { entry })} operates={clusters.operates(cluster)} />
{:else if part === 'heatmap'}
{#if !share}<GroupHeat {cluster} {base} {name} {at} topics={gridTopics} usual={group?.summary.usual} reads={group?.topics ?? []} {bands} />{/if}
{:else}
<!-- Live, what the stream tells of the commits; at a past date the curve only, which follows the time band. -->
{#if !share && (commits || at !== undefined)}
  <section class="panel zone" aria-label={t('group.commits')} data-testid="group-commits" data-source={commits?.source} data-stream={commits?.stream}>
    <header>
      <h3>{t('group.commits')}</h3>
      {#if commits}
        <span class="muted small" data-testid="group-commits-source">{t(commits.source === 'stream' ? 'group.commits.fromStream' : 'group.commits.fromCaptures')}</span>
      {/if}
      {#if hasRows}<ViewSwitch items={commitViews} valeur={commitView} onchange={(id) => (commitView = id as 'bars' | 'table')} />{/if}
    </header>
    {#if (!commits || commits.source === 'stream') && !tableShown}
      <Curve {cluster} kind="group_commits" key={name} title={t('group.commits.curve')} {at} {win} {bands} format={(v) => num(Math.round(v * 10) / 10)} icon="stamp" bars />
      <p class="muted small" data-testid="group-commits-help">{t('group.commits.curveHelp')}</p>
    {/if}
    {#if !commits}
      <p class="muted small" data-testid="group-commits-past">{t('group.commits.past')}</p>
    {:else if commits.source === 'stream'}
      <p class="facts small">
        <span data-testid="group-commits-last">
          <b>{t('group.commits.last')}</b> :
          {commits.last_commit ? dateTime(commits.last_commit, true) : t('group.commits.none', { since: dateTime(commits.since, true) })}
        </span>
        <span data-testid="group-commits-rate">
          <b>{t('group.commits.rate')}</b> :
          {commits.rate === undefined ? t('group.commits.rateWait') : t('group.commits.rateValue', { n: num(Math.round(commits.rate * 10) / 10) })}
        </span>
      </p>
      {#if tableShown && commits.partitions && commits.partitions_total > commits.partitions.length}
        <p class="muted small">{t('group.commits.more', { n: num(commits.partitions_total - commits.partitions.length) })}</p>
      {/if}
    {:else}
      {#if commits.last_commit}
        <p class="facts small" data-testid="group-commits-last-kept"><span><b>{t('group.commits.last')}</b> : {dateTime(commits.last_commit, true)} <span class="muted">{t('group.commits.lastKept')}</span></span></p>
      {/if}
      <p class="muted small" data-testid="group-commits-why">
        {commits.untracked
          ? t('group.commits.why.untracked')
          : commits.dropped
            ? t('group.commits.why.dropped')
            : commits.capped
              ? t('group.commits.why.capped')
              : t(`group.commits.why.${commits.stream}` as Key, { error: commits.error ?? '' })}
      </p>
      <p class="muted small" data-testid="group-commits-nocurve">{t('group.commits.noCurve')}</p>
    {/if}
  </section>
{/if}

<section class="panel zone" aria-label={t('group.changes')} data-testid="group-changes">
  <header><h3>{t('group.changes')}</h3><Info text={t('group.changesHelp')} /></header>
  {@render between?.()}
  {#snippet factRow(f: Fact)}
    {#if f.kind === 'commit'}
      <p class="change" data-testid="group-commit-row">
        <CurveIcon name="stamp" size={14} testid="group-fact-icon" />
        <span class="muted when">{dateTime(f.p.at, true)}</span> {t('group.commits.row')}
        <span class="muted">{f.p.topic}/{f.p.partition} → {num(f.p.offset)}</span>
      </p>
    {:else if f.kind === 'event'}
      <p class="change" data-testid="group-event-row" data-kind={f.m.kind}>
        <CurveIcon name={MARK_PICTOS[f.m.kind]} size={14} testid="group-fact-icon" />
        <span class="muted when">{dateTime(f.m.at, true)}</span> {markTitle(f.m.kind, f.m.type, f.m.details)}
        <span class="muted">{f.m.object.name}</span>
      </p>
    {:else if f.kind === 'change'}
      {@const e = f.e}
      <p class="change" data-testid="group-change" data-type={e.type}>
        <CurveIcon name={e.type === 'group_rebalanced' ? 'reassign' : 'events'} size={14} testid="group-fact-icon" />
        <span class="muted when">{dateTime(e.ts_hi, true)}</span> {eventLabel(e.type)}
        {#if e.type === 'group_rebalanced' && !e.details.baseline}
          <span class="muted" title={eventTitle(e)}>{rebalanceCause(e)}</span>
          <a href={rebalanceHref(e.id)} data-testid="group-change-detail">{t('group.change.detail')}</a>
        {:else}
          <span class="muted" title={eventTitle(e)}>{eventText(e)}</span>
        {/if}
      </p>
    {/if}
  {/snippet}
  {#snippet factList()}
  {#if frieze}
    {@render frieze(facts, factRow)}
  {:else}
  {#each facts as f (f.key)}
    {@render factRow(f)}
  {:else}
    <p class="muted none">{t('group.noChange')}</p>
  {/each}
  {/if}
  {/snippet}
  {#if tableShown}<div data-testid="group-commits-partitions" data-rows="commits">{@render factList()}</div>{:else}<div>{@render factList()}</div>{/if}
  <p class="small all"><a href={href(`/c/${encodeURIComponent(cluster)}/events`, { subject: name, of: 'group', at: router.query.get('at') })} data-testid="group-changes-events">{t('group.changes.all')} ↗</a></p>
</section>
{/if}

<style>
  /* A curve is as wide as its comparison blocks need to stand on one line (about 33 rem, the root being 14 px): as many columns as fit, all of one width. */
  .curves {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(33rem, 1fr));
    gap: var(--s3);
    margin-bottom: var(--s2);
  }
  @media (max-width: 800px) {
    .curves {
      grid-template-columns: minmax(0, 1fr);
    }}
  .wide {
    grid-column: 1 / -1;
  }
  .change {
    margin: 0;
    font-size: var(--t1);
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s5);
    margin: var(--s1) 0 var(--s2);
  }
  .when {
    font-variant-numeric: tabular-nums;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  .why {
    margin: 0 0 var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .all {
    margin: var(--s1) 0 0;
  }
  .none {
    margin: 0;
  }
</style>
