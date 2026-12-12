<script lang="ts">
  // Two dates of a cluster, chosen freely, and what changed between them: the
  // brokers gone with what they held, the replicas that moved, the partitions,
  // the topics and the groups. The dates live in the address.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import CompareSheet from '../components/physique/CompareSheet.svelte';
  import CompareMoves from '../components/physique/CompareMoves.svelte';
  import ViewSwitch, { type ViewItem } from '../components/frame/ViewSwitch.svelte';
  import CompareRacks from '../components/physique/CompareRacks.svelte';
  import { compareRacks, figuresOf } from '../lib/physique/compare';
  import CurveIcon from '../components/CurveIcon.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Icon from '../components/Icon.svelte';
  import { api, type ClusterMap, type TopologyDiff } from '../lib/api';
  import { compareState } from '../lib/physique/compare-state';
  import { eachBroker } from '../lib/eachBroker';
  import { dateTime, num } from '../lib/format';
  import { t, tnk, type Key } from '../lib/i18n';
  import { local, localMoment, offsetText } from '../lib/localDate';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';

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

  const poll = new Poll();
  let diff = $state.raw<TopologyDiff | null>(null);
  // The map as it is now, read only when the second date is « now »: the brokers that do not answer say that the source is mute.
  let now = $state.raw<ClusterMap | null>(null);
  let was = $state.raw<ClusterMap | null>(null);

  const HOUR = 3_600_000;
  // Without dates, the last hour: Date.now() once, not at each reading.
  const opened = Date.now();
  const to = $derived(router.num('to') ?? router.num('at') ?? opened);
  const from = $derived(router.num('from') ?? to - HOUR);

  $effect(() => {
    const [c, a, b] = [cluster, from, to];
    untrack(() => {
      if (a >= b) {
        diff = null;
        now = null;
        was = null;
        return;
      }
      poll.start(async (signal) => {
        const r = await api.diff(c, a, b, signal);
        if (signal.aborted) return;
        diff = r;
        const live = router.num('to') === undefined && router.num('at') === undefined;
        // The figures of every broker at both dates, for the drawing by rack; a map that fails to come leaves the drawing out.
        const [m, w] = await Promise.all([api.map(c, live ? undefined : b, signal).catch(() => null), api.map(c, a, signal).catch(() => null)]);
        if (!signal.aborted) [now, was] = [m, w];
      }, false);
    });
    return () => poll.stop();
  });

  // The date inputs speak the time of the zone chosen (the browser's, or UTC), to the second. An hour the clock skips is
  // refused: the date stays, and the field says so.
  let skipped = $state<'from' | 'to' | null>(null);
  const pick = (name: 'from' | 'to', value: string) => {
    const when = localMoment(value);
    skipped = when.gap ? name : skipped === name ? null : skipped;
    if (Number.isFinite(when.ms)) router.set({ [name]: when.ms });
  };

  const ids = (v: number[] | null | undefined) => v?.join(', ') || '—';
  const empty = $derived(
    diff !== null &&
      diff.partitions.total + diff.brokers_left.total + diff.brokers_joined.total + diff.topics_created.total + diff.topics_deleted.total + diff.topic_configs.total + diff.topic_partitions.total + diff.groups_created.total + diff.groups_deleted.total + diff.group_states.total === 0,
  );
  const muteFacts = $derived.by(() => {
    if (!now || !now.live) return undefined;
    const ids: number[] = [];
    let at = Infinity;
    eachBroker(now, (b) => {
      if (b.stale_since === undefined) return;
      ids.push(b.id);
      at = Math.min(at, b.values_at ?? b.stale_since);
    });
    return ids.length ? { ids: ids.sort((x, y) => x - y), at: dateTime(at, true) } : undefined;
  });
  const etat = $derived(
    compareState(
      {
        order: from >= to,
        noCapture: from < to && poll.status === 'nodata',
        empty: empty,
        left: (diff?.losses ?? []).map((l) => ({ id: l.id, rack: l.rack || undefined, replicas: l.replicas, leaders: l.leaders })),
        offline: (diff?.losses ?? []).reduce((n, l) => n + l.offline, 0),
        underMin: (diff?.losses ?? []).reduce((n, l) => n + l.under_min, 0),
        mute: muteFacts,
      },
      (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)),
    ),
  );
  // The blocks: « before » is counted back from the second date, « after » from now ; the date typed is the free way.
  const BEFORE = { '1h': HOUR, '6h': 6 * HOUR, day: 24 * HOUR, '7d': 168 * HOUR } as const;
  const AFTER = { '1h': HOUR, day: 24 * HOUR } as const;
  type BeforeKey = keyof typeof BEFORE;
  type AfterKey = 'now' | keyof typeof AFTER;
  const beforeChoices: Choice<BeforeKey>[] = (Object.keys(BEFORE) as BeforeKey[]).map((k) => ({ value: k, text: t(`compare.preset.${k}` as Key) }));
  const afterChoices: Choice<AfterKey>[] = (['now', '1h', 'day'] as const).map((k) => ({ value: k, text: t(`compare.preset.${k}` as Key) }));
  const beforeNow = $derived((Object.keys(BEFORE) as BeforeKey[]).find((k) => from === to - BEFORE[k]) ?? null);
  const afterNow = $derived<AfterKey | null>(router.num('to') === undefined && router.num('at') === undefined ? 'now' : null);
  const racks = $derived(diff && now && was ? compareRacks(diff, figuresOf(was), figuresOf(now)) : null);
  const openParam = $derived(router.query.get('open'));
  const openBroker = $derived(/^b(\d+)$/.test(openParam ?? '') ? Number(openParam!.slice(1)) : null);
  const VIEWS = ['racks', 'flux', 'table'] as const;
  const view = $derived(VIEWS.find((v) => v === router.query.get('view')) ?? 'racks');
  const views: ViewItem[] = [
    { id: 'racks', titre: t('compare.view.racks'), picto: 'rack', testid: 'compare-view-racks' },
    { id: 'flux', titre: t('compare.view.flux'), picto: 'flow', testid: 'compare-view-flux' },
    { id: 'table', titre: t('compare.view.table'), picto: 'configuration', testid: 'compare-view-table' },
  ];
  const sheetBroker = $derived(openBroker === null ? null : (racks?.flatMap((r) => r.brokers).find((b) => b.id === openBroker) ?? null));
  const sheetList = $derived(openParam === 'topics' || openParam === 'groups' ? openParam : null);
  // « Lire la période » replays the two dates on the map of the racks; closed while the dates are in the wrong order.
  const play = $derived<ActionItem[]>([
    {
      id: 'play',
      libelle: t('compare.play'),
      primaire: true,
      href: keep(base, { at: undefined, play_from: String(from), play_to: String(to) }),
      ferme: from >= to ? t('compare.order') : undefined,
      testid: 'compare-play',
      icone: 'play',
    },
  ]);
  const toggle = (id: number) => router.set({ open: openBroker === id ? null : `b${id}` });

  // The band: six figures, each a link to the view that explains it (the views come with the drawing, the table and the moves).
  const band = $derived.by<Indicateur[] | null>(() => {
    if (!diff) return null;
    const d = diff;
    const topics = d.topics_created.total + d.topics_deleted.total + d.topic_configs.total + d.topic_partitions.total;
    const groups = d.groups_created.total + d.groups_deleted.total + d.group_states.total;
    const to = (view: string) => keep(`${base}/compare`, { view });
    const item = (id: string, valeur: number | string, key: Key, href: string, niveau?: Indicateur['niveau'], own?: { testid: string }): Indicateur => ({
      id,
      valeur: typeof valeur === 'number' ? num(valeur) : valeur,
      libelle: t(key),
      bulle: t(`compare.tip.${id}` as Key),
      niveau,
      href,
      testid: `compare-ind-${id}`,
      valeurTestid: own?.testid,
    });
    return [
      item('left', d.brokers_left.total, 'compare.left', to('racks'), d.brokers_left.total ? 'bad' : 'ok', { testid: 'compare-left' }),
      item('joined', d.brokers_joined.total, 'compare.joined', to('racks'), undefined, { testid: 'compare-joined' }),
      item('leaders', d.leaders, 'compare.leaders', to('table'), undefined, { testid: 'compare-leaders' }),
      item('isrs', d.isrs, 'compare.isrs', to('table'), d.isrs ? 'warn' : 'ok', { testid: 'compare-isrs' }),
      item('replicas', d.replicas, 'compare.replicas', to('flux'), undefined, { testid: 'compare-replicas' }),
      item('topicsGroups', `${num(topics)} · ${num(groups)}`, 'compare.topicsGroups', keep(`${base}/compare`, { open: 'topics' })),
    ];
  });
</script>

{#snippet drawing()}
  <section class="panel zone" aria-label={t(`compare.view.${view}` as Key)} data-testid="compare-drawing">
    <div class="head">
      <h2>{view === 'flux' ? t('compare.moves') : view === 'table' ? t('compare.partitions') : t('compare.byRack')} {#if view === 'table' && diff}<span class="muted">{num(diff.partitions.total)}</span>{/if}{#if view === 'racks' && racks}<span class="muted">{t('compare.byRackSub', { b: racks.reduce((n, r) => n + r.brokers.length, 0), r: racks.length })}</span>{/if}</h2>
      <span class="spacer"></span>
      <span data-testid="compare-view"><ViewSwitch items={views} valeur={view} onchange={(id) => router.set({ view: id === 'racks' ? null : id })} /></span>
    </div>
    {#if view === 'flux'}
      <div data-testid="compare-moves">
        {#if diff?.moves?.length}
          <CompareMoves moves={diff.moves} gone={(diff.losses ?? []).map((l) => l.id)} open={openBroker} onopen={toggle} />
        {:else}
          <p class="muted none" data-testid="compare-moves-none">{t('compare.flow.empty')}</p>
        {/if}
      </div>
    {:else if view === 'table'}
      {#if diff && diff.partitions.total}
        <table class="data dense" data-testid="compare-partitions">
          <thead>
            <tr>
              <th>{t('chrono.partition')}</th>
              <th>{t('chrono.leader')}</th>
              <th>{t('chrono.isr')}</th>
              <th>{t('chrono.replicas')}</th>
            </tr>
          </thead>
          <tbody>
            {#each diff.partitions.items ?? [] as p (`${p.topic}/${p.partition}`)}
              <tr>
                <td><a class="mono" href={keep(`${base}/t/${enc(p.topic)}`, { tab: 'activity', view: 'history', partition: String(p.partition), at: String(to) })}>{p.topic}/{p.partition}</a></td>
                <td class="mono">{p.leader_from === p.leader_to ? p.leader_to : `${p.leader_from} → ${p.leader_to}`}</td>
                <td class="mono">{ids(p.isr_from)} → {ids(p.isr_to)}</td>
                <td class="mono">{ids(p.replicas_from)} → {ids(p.replicas_to)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
        {#if diff.partitions.total > (diff.partitions.items?.length ?? 0)}<p class="muted more">{t('events.others', { n: num(diff.partitions.total - (diff.partitions.items?.length ?? 0)) })}</p>{/if}
      {:else}
        <p class="muted none" data-testid="compare-partitions-none">{t('compare.noPartitions')}</p>
      {/if}
    {:else if racks}
      <div data-testid="compare-by-rack"><CompareRacks {racks} mute={muteFacts?.ids ?? []} open={openBroker} onopen={toggle} /></div>
    {/if}
  </section>
{/snippet}

{#snippet sheet()}
  {#if diff}<CompareSheet broker={sheetBroker} list={sheetBroker ? null : sheetList} {diff} {base} {from} {to} {keep} onclose={() => router.set({ open: null })} />{/if}
{/snippet}

{#snippet acts()}
  <ActionBar items={play} />
{/snippet}

{#snippet title()}
  <h1><Icon name="events" size={20} /> {t('compare.title')}</h1>
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} actions={acts} droite={sheetBroker || sheetList ? sheet : undefined}>
{@render banners?.()}
<section class="panel dates" data-testid="compare-dates">
  <div class="row back">
    <a data-go class="act" href={keep(base)} data-testid="compare-back-racks"><CurveIcon name="overview" size={16} testid="compare-back-racks-icon" /> ← {t('compare.back.racks')}</a>
    <a data-go class="act" href={keep(`${base}/events`)} data-testid="compare-back-events"><CurveIcon name="events" size={16} testid="compare-back-events-icon" /> ← {t('compare.back.events')}</a>
  </div>
  <div class="row pick">
    <div class="side">
      <Blocks label={t('compare.before')} name="compare-before" choices={beforeChoices} value={beforeNow} onchange={(k) => router.set({ from: to - BEFORE[k] })} />
      <label class="free"><span class="sr">{t('compare.free.from')}</span><input type="datetime-local" step="1" value={local(from)} onchange={(e) => pick('from', e.currentTarget.value)} aria-invalid={skipped === 'from'} aria-label={t('compare.free.from')} title={skipped === 'from' ? t('action.reset.gap') : undefined} data-testid="compare-from" /><span class="clock" data-testid="compare-from-zone">{offsetText(from)}</span></label>
    </div>
    <div class="side">
      <Blocks label={t('compare.after')} name="compare-after" choices={afterChoices} value={afterNow} onchange={(k) => router.set({ at: null, to: k === 'now' ? null : Date.now() - AFTER[k] })} />
      <label class="free"><span class="sr">{t('compare.free.to')}</span><input type="datetime-local" step="1" value={local(to)} onchange={(e) => pick('to', e.currentTarget.value)} aria-invalid={skipped === 'to'} aria-label={t('compare.free.to')} title={skipped === 'to' ? t('action.reset.gap') : undefined} data-testid="compare-to" /><span class="clock" data-testid="compare-to-zone">{offsetText(to)}</span></label>
    </div>
  </div>
</section>
{#if skipped}<p class="note" role="alert" data-testid="compare-gap">{t('action.reset.gap')}</p>{/if}

{#if from >= to}
  <div class="banner warn" data-testid="compare-order">{t('compare.order')}</div>
{:else if poll.status === 'nodata'}
  <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
{:else if poll.status === 'failed'}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !diff}
  <p class="muted loading">{t('common.loading')}</p>
{:else if empty}
  {#if band}<Indicators items={band} testid="compare-figures" />{/if}
  {@render drawing()}
  <section class="panel zone"><p class="muted none" data-testid="compare-empty">{t('compare.none')}</p></section>
{:else}
  {#if band}<Indicators items={band} testid="compare-figures" />{/if}

  {@render drawing()}

  {#if diff.losses?.length}
    <section class="panel zone" aria-label={t('compare.losses')} data-testid="compare-losses">
      <h2>{t('compare.losses')}</h2>
      {#each diff.losses as l (l.id)}
        <details>
          <summary data-testid={`compare-loss-${l.id}`}>
            <a href={keep(`${base}/b/${l.id}`, { at: String(from) })}>{t('broker.title', { id: l.id })}</a>
            <span class="muted">{l.host}{l.rack ? ` · ${l.rack}` : ''}</span>
            · {t('compare.lossLine', { replicas: num(l.replicas), leaders: num(l.leaders) })}
            {#if l.offline}<span class="tag bad">{t('compare.offline', { n: num(l.offline) })}</span>{/if}
            {#if l.under_min}<span class="tag warn">{t('compare.underMin', { n: num(l.under_min) })}</span>{/if}
          </summary>
          <ul>
            {#each l.lost.items ?? [] as r (`${r.topic}/${r.partition}`)}
              <li><a class="mono" href={keep(`${base}/t/${enc(r.topic)}`, { tab: 'activity', view: 'history', partition: String(r.partition), at: String(to) })}>{r.topic}/{r.partition}</a>{#if r.leader}<b> {t('topic.legend.leader')}</b>{/if} <span class="muted">ISR {ids(r.isr)}</span></li>
            {/each}
          </ul>
          {#if l.lost.total > (l.lost.items?.length ?? 0)}<p class="muted more">{t('events.others', { n: num(l.lost.total - (l.lost.items?.length ?? 0)) })}</p>{/if}
        </details>
      {/each}
    </section>
  {/if}

  {#if diff.topics_created.total + diff.topics_deleted.total + diff.topic_configs.total + diff.topic_partitions.total}
    <section class="panel zone" aria-label={t('org.topics')} data-testid="compare-topics">
      <h2>{t('org.topics')}</h2>
      <ul>
        {#each diff.topics_created.items ?? [] as n (n)}<li><span class="tag">{t('event.topic_created')}</span> <a class="mono" href={keep(`${base}/t/${enc(n)}`, { at: String(to) })}>{n}</a></li>{/each}
        {#each diff.topics_deleted.items ?? [] as n (n)}<li><span class="tag">{t('event.topic_deleted')}</span> <a class="mono" href={keep(`${base}/t/${enc(n)}`, { at: String(from) })}>{n}</a></li>{/each}
        {#each diff.topic_partitions.items ?? [] as c (c.name)}<li><span class="tag">{t('event.partitions_added')}</span> <a class="mono" href={keep(`${base}/t/${enc(c.name)}`, { at: String(to) })}>{c.name}</a> {c.from} → {c.to}</li>{/each}
        {#each diff.topic_configs.items ?? [] as c (c.name)}
          <li><span class="tag">{t('event.topic_config_changed')}</span> <a class="mono" href={keep(`${base}/t/${enc(c.name)}`, { at: String(to) })}>{c.name}</a> <span class="muted">{c.changes.map((e) => `${e.key} : ${e.from || '—'} → ${e.to || '—'}`).join(' · ')}</span></li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if diff.groups_created.total + diff.groups_deleted.total + diff.group_states.total}
    <section class="panel zone" aria-label={t('org.groups')} data-testid="compare-groups">
      <h2>{t('org.groups')}</h2>
      <ul>
        {#each diff.groups_created.items ?? [] as n (n)}<li><span class="tag">{t('event.group_created')}</span> <a class="mono" href={keep(`${base}/g/${enc(n)}`, { at: String(to) })}>{n}</a></li>{/each}
        {#each diff.groups_deleted.items ?? [] as n (n)}<li><span class="tag">{t('event.group_deleted')}</span> <a class="mono" href={keep(`${base}/g/${enc(n)}`, { at: String(from) })}>{n}</a></li>{/each}
        {#each diff.group_states.items ?? [] as s (s.name)}<li><a class="mono" href={keep(`${base}/g/${enc(s.name)}`, { at: String(to) })}>{s.name}</a> <span class="muted">{s.from} → {s.to}</span></li>{/each}
      </ul>
    </section>
  {/if}

  <p class="muted note">{t('compare.note', { from: dateTime(from, true), to: dateTime(to, true) })}</p>
{/if}
</Screen>

<style>
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .dates {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  .side {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  label {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  input {
    font-size: var(--t1);
  }
  .clock {
    margin-left: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    overflow-x: auto;
  }
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  details {
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  ul {
    margin: var(--s1) 0 var(--s1);
    padding: 0;
    list-style: none;
    columns: 2 22rem;
    column-gap: var(--s5);
    font-size: var(--t1);
  }
  li {
    overflow-wrap: anywhere;
    break-inside: avoid;
  }
  .tag {
    display: inline-block;
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--muted);
  }
  .tag.bad {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .tag.warn {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  th,
  td {
    font-size: var(--t1);
  }
  .more,
  .note,
  .none {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
</style>
