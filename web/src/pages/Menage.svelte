<script lang="ts">
  // The cleanup of a cluster (0.50): the topics and the consumer groups that no longer serve, drawn at the scale of what they hold, with
  // what giving them back would free. The page reads the collection (never the cluster) and keeps the objects that are checked; the views
  // (map, timeline, table) draw the same preparation. Nothing is checked at first.
  import { untrack, type Snippet } from 'svelte';
  import { api, type CleanupReport } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { bytes, dateTime, fullDate, num, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { prepare, type Menage } from '../lib/menage';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import MenageDefs from '../components/menage/MenageDefs.svelte';
  import MenageFrieze from '../components/menage/MenageFrieze.svelte';
  import MenageMap from '../components/menage/MenageMap.svelte';
  import MenageSelection from '../components/menage/MenageSelection.svelte';
  import MenageMini from '../components/menage/MenageMini.svelte';
  import MenageTable from '../components/menage/MenageTable.svelte';
  import { selKey } from '../lib/menageMap';

  let {
    cluster,
    base,
    keep,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const IDLE = [7, 30, 90] as const;
  const DEFAULT_IDLE = 30;
  const VIEWS = ['map', 'timeline', 'table'] as const;
  type View = (typeof VIEWS)[number];

  // The delay and the view are in the address (`idle`, `as`); the default of each is not written.
  const asked = $derived(router.num('idle'));
  const idle = $derived<number>(IDLE.includes(asked as (typeof IDLE)[number]) ? (asked as number) : DEFAULT_IDLE);
  const view = $derived<View>(router.query.get('as') === 'timeline' ? 'timeline' : router.query.get('as') === 'table' ? 'table' : 'map');
  const to = (extra: Record<string, string | undefined>) => keep(`${base}/cleanup`, { idle: idle === DEFAULT_IDLE ? undefined : String(idle), as: view === 'map' ? undefined : view, ...extra });

  // --- the reading -----------------------------------------------------------------------------
  const poll = new Poll();
  let report = $state.raw<CleanupReport | null>(null);
  $effect(() => {
    const [c, d] = [cluster, idle];
    untrack(() =>
      poll.start(async (signal) => {
        const r = await api.cleanup(c, d, signal);
        if (!signal.aborted) report = r;
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });
  // A report of another cluster is not shown under this one's name.
  $effect(() => {
    void cluster;
    untrack(() => {
      report = null;
      picked = new Set();
      sending = false;
    });
  });
  const m = $derived<Menage | null>(report ? prepare(report, idle) : null);

  // --- what is checked: the objects (`topic:name`, `group:name`) ----------------------------------------------
  let picked = $state.raw<ReadonlySet<string>>(new Set());
  // Only what is still a candidate counts: a change of delay or a new reading may take an object away.
  const checked = $derived.by(() => {
    if (!m) return new Set<string>();
    const valid = new Set([...m.cells, ...m.noBytes, ...m.unread].filter((c) => c.candidate).map((c) => selKey('topic', c.name)).concat(m.groups.map((g) => selKey('group', g.name))));
    return new Set([...picked].filter((k) => valid.has(k)));
  });
  const uncheckAll = (keys: string[]) => {
    const gone = new Set(keys);
    picked = new Set([...picked].filter((k) => !gone.has(k)));
  };
  // While the requests are sent, what is checked is what was sent: nothing is checked or unchecked under the loop.
  let sending = $state(false);
  const toggle = (key: string) => {
    if (sending) return;
    const next = new Set(checked);
    if (!next.delete(key)) next.add(key);
    picked = next;
  };

  const info = $derived(clusters.byId(cluster));
  const retentionDays = $derived(report?.context.offsets_retention_minutes ? Math.round(report.context.offsets_retention_minutes / 1440) : undefined);

  // --- the band ----------------------------------------------------------------------------------
  const here = $derived(to({}));
  const band = $derived.by<Indicateur[]>(() => {
    if (!m) return [];
    const unread = m.recoverableUnreadTopics > 0 ? tn('menage.tile.recoverableUnread', m.recoverableUnreadTopics, { n: num(m.recoverableUnreadTopics) }) : '';
    const share = m.recoverableShare !== undefined ? t('menage.tile.recoverableShare', { pct: Math.round(m.recoverableShare * 100), total: bytes(m.clusterBytes) }) : '';
    return [
      { id: 'recoverable', valeur: bytes(m.recoverableBytes), libelle: t('menage.tile.recoverable'), detail: [share, unread].filter(Boolean).join(' · '), dessin: bytesMini, href: here, testid: 'menage-tile-recoverable' },
      { id: 'topics', valeur: t('menage.tile.topicsOf', { n: num(m.topics), total: num(m.topicsTotal) }), libelle: t('menage.tile.topics'), detail: t('menage.tile.topicsHint'), dessin: topicsMini, href: here, testid: 'menage-tile-topics' },
      { id: 'partitions', valeur: num(m.partitions), libelle: t('menage.tile.partitions'), detail: t('menage.tile.partitionsHint', { total: num(m.partitionsTotal) }), dessin: partitionsMini, href: here, testid: 'menage-tile-partitions' },
      m.groupsUnjudged
        ? { id: 'groups', valeur: t('menage.tile.groupsUnjudged'), libelle: t('menage.tile.groups'), detail: t('menage.groups.unjudged'), dessin: groupsMini, href: here, testid: 'menage-tile-groups' }
        : { id: 'groups', valeur: t('menage.tile.groupsOf', { n: num(m.groupsCount), total: num(m.groupsTotal) }), libelle: t('menage.tile.groups'), detail: t('menage.tile.groupsHint', { days: m.idleDays }), dessin: groupsMini, href: here, testid: 'menage-tile-groups' },
    ];
  });

  const delays = $derived<Choice<number>[]>(IDLE.map((n) => ({ value: n, testid: `menage-idle-${n}`, text: t('menage.idle.days', { n }) })));
  const views = $derived([
    { id: 'map', titre: t('menage.view.map'), picto: 'overview' as const, testid: 'menage-view-map' },
    { id: 'timeline', titre: t('menage.view.timeline'), picto: 'hourglass' as const, testid: 'menage-view-timeline' },
    { id: 'table', titre: t('menage.view.table'), picto: 'configuration' as const, testid: 'menage-view-table' },
  ]);
</script>

{#snippet bytesMini()}{#if m}<MenageMini kind="bytes" {m} />{/if}{/snippet}
{#snippet topicsMini()}{#if m}<MenageMini kind="topics" {m} />{/if}{/snippet}
{#snippet partitionsMini()}{#if m}<MenageMini kind="partitions" {m} />{/if}{/snippet}
{#snippet groupsMini()}{#if m}<MenageMini kind="groups" {m} />{/if}{/snippet}

<Screen id={screenId} {fil}>
{@render banners?.()}
<MenageDefs />
{#if m === null}
  {#if poll.status === 'failed'}
    <div class="note warn" role="alert" data-testid="menage-error">
      <span>{t('common.error', { msg: poll.message })}</span>
      <button type="button" data-testid="menage-retry" onclick={() => poll.reload()}>↻</button>
    </div>
  {:else}
    <p class="muted" data-testid="menage-loading">{t('common.loading')}</p>
  {/if}
{:else}
  <div class="ident" data-testid="menage-identity">
    <b>{info?.name ?? cluster}</b>
    <i>·</i><span data-testid="menage-snapshot">{t('menage.snapshot', { time: timeOfDay(m.collectedAt) })}</span>
    {#if m.observedDays !== undefined}<i>·</i><span data-testid="menage-observed">{t('menage.observed', { n: num(m.observedDays) })}</span>{/if}
    {#if retentionDays !== undefined}<i>·</i><span data-testid="menage-retention">{t('menage.retention', { n: num(retentionDays) })}</span>{/if}
  </div>

  <Indicators items={band} testid="menage-indicators" />

  <div class="bar">
    <Blocks label={t('menage.idle.label')} choices={delays} value={idle} onchange={(v) => router.set({ idle: v === DEFAULT_IDLE ? null : String(v) })} name="menage-idle" />
    <ViewSwitch items={views} valeur={view} onchange={(v) => router.set({ as: v === 'map' ? null : v })} />
  </div>

  {#if m.state === 'tooShort'}
    <div class="note" data-testid="menage-short">
      <CurveIcon name="hourglass" size={16} testid="menage-short-icon" />
      <span><b>{t('menage.short.title')}.</b> {t('menage.short.text', { observed: num(m.observedDays ?? 0), days: m.idleDays, date: m.judgeableFrom === undefined ? '' : fullDate(m.judgeableFrom) })}</span>
    </div>
  {:else if m.state === 'nothing'}
    <div class="note" data-testid="menage-nothing">
      <CurveIcon name="broom" size={16} testid="menage-nothing-icon" />
      <span><b>{t('menage.nothing.title')}.</b> {t('menage.nothing.text', { days: m.idleDays })}</span>
    </div>
  {/if}
  {#if m.groupsUnjudged}
    <div class="note" data-testid="menage-incomplete">
      <CurveIcon name="caution" size={16} testid="menage-incomplete-icon" />
      <span><b>{t('menage.incomplete.title')}.</b> {t('menage.incomplete.text', { time: dateTime(m.collectedAt) })}</span>
    </div>
  {/if}

  <div class="cols">
    <div class="main">
      {#if view === 'map'}
        <MenageMap {m} selected={checked} ontoggle={toggle} />
      {:else if view === 'timeline'}
        <MenageFrieze {m} selected={checked} ontoggle={toggle} />
      {:else}
        <MenageTable {cluster} {m} selected={checked} ontoggle={toggle} />
      {/if}
    </div>
    <MenageSelection {cluster} {m} selected={checked} onuncheck={toggle} ondone={uncheckAll} onbusy={(b) => (sending = b)} />
  </div>
{/if}
</Screen>

<style>
  .ident {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .ident b {
    font-size: var(--t3);
    color: var(--text);
  }
  .ident i {
    font-style: normal;
    opacity: 0.6;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--s1) var(--s2);
    margin: var(--s2) 0;
  }
  .note {
    display: flex;
    align-items: flex-start;
    gap: var(--s2);
    margin-bottom: var(--s2);
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    line-height: 1.35;
    color: var(--text);
    border: 1px dashed var(--mute);
    border-radius: var(--r1);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--mute) 20%, transparent) 0 4px, transparent 4px 8px);
  }
  .note.warn {
    border-color: var(--warn);
  }
  .cols {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(260px, 330px);
    gap: var(--s3);
    align-items: start;
  }
  .main {
    min-width: 0;
  }
  @media (max-width: 900px) {
    .cols {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
