<script lang="ts">
  // What a plan of moves does, on the map: one tile per broker, by rack and
  // host, with what it holds before and after, what arrives, what leaves, its
  // leaders and its disk. The brokers a plan leaves alone stay in the background.
  // On a cluster of many brokers the API lists only the brokers a plan touches
  // and counts the others by rack: one discreet line says how many stay as they
  // are. The journal has no map, the map of now not being the one of that day: a
  // plan of the past lists the brokers it touched, whether the API listed the
  // others (a plan from before) or not. The moves, or the leaders an
  // election changes, come last, folded, the API keeping the first 200. A balance
  // of the leaders says what it reorders, that nothing is copied, the spread of
  // the leaders before and after, and what does not change. A rebalance says,
  // criterion by criterion in its order, the spread before and after, tinted
  // when it stays past its tolerance, and, when the API gives one, what a
  // tolerance twice as wide would copy instead: said, not offered. The brokers a
  // ceiling of CPU or network kept out of the destinations are hatched on the map,
  // even those a large cluster leaves unlisted, and a table says what was measured
  // against the ceiling; with none left to receive, the plan says it is refused for that.
  import { electWords, throttle } from '../lib/actions';
  import type { ElectResult } from '../lib/electSaid';
  import { electSaid } from '../lib/electSaid';
  import { api, type BrokerBalance, type CappedBroker, type ClusterMap, type MapBroker, type PlacementView, type ReplicaMove } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { aboutClock, bytes, duration, num, pct, shortTime } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { enc } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import ReplicaChange from './ReplicaChange.svelte';
  import PlacementTable from './PlacementTable.svelte';

  let {
    cluster,
    kind,
    view,
    result,
    past = false,
    target,
    asTable = false,
  }: {
    cluster: string;
    kind: string;
    /** What the plan acts on: `broker:7` for the drain of a broker. */
    target?: string;
    view: PlacementView;
    result?: Record<string, number> | null;
    /** Read from the journal. */
    past?: boolean;
    /** The brokers as a table, the last view of the preview, instead of the map. */
    asTable?: boolean;
  } = $props();

  // The topics of a scope of topics that the preview names: the first ten, then how many more.
  const TOPICS_SHOWN = 10;
  // A plan is refused beyond it; the map warns from the objective of filling of the cluster (85 % unless it is set).
  const DISK_LIMIT = 90;
  const DISK_NEAR = $derived(Math.round(clusters.diskTarget(cluster) * 100));

  let map = $state.raw<ClusterMap | null>(null);
  let loaded = $state(false);
  let electionsOpen = $state(false);
  let movesOpen = $state(false);

  $effect(() => {
    if (past) return;
    const ctrl = new AbortController();
    api.map(cluster, undefined, ctrl.signal).then(
      (m) => {
        map = m;
        loaded = true;
      },
      () => {
        if (!ctrl.signal.aborted) loaded = true;
      },
    );
    return () => ctrl.abort();
  });

  const listed = $derived(view.brokers ?? []);
  const capped = $derived(view.capped ?? []);
  const cut = $derived(new Set(capped.map((c) => c.broker)));
  const moves = $derived(view.moves ?? []);
  // An undo of partitions picked one by one, job:48 orders/0,3: its moves are a table, with what each one is today and goes back to.
  const picked = $derived(kind === 'placement.undo' && /^job:\d+ \S/.test(target ?? ''));
  const since = $derived(new Map((view.since ?? []).map((s) => [`${s.topic}/${s.partition}`, s.left])));
  const added = (m: ReplicaMove) => m.to.filter((id) => !m.from.includes(id)).length;
  const elections = $derived(view.elections ?? []);
  const leaders = $derived(kind === 'placement.leaders');
  const spread = $derived(leaders ? view.leader_spread : undefined);
  const touched = (b: BrokerBalance) => b.in > 0 || b.out > 0 || b.leaders !== b.leaders_after;
  const reached = $derived(new Map<number, MapBroker>((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers.map((b): [number, MapBroker] => [b.id, b])))));
  // A broker out of the destinations that the plan leaves unlisted still has its tile, built from the map.
  const extra = $derived.by((): BrokerBalance[] => {
    const have = new Set(listed.map((b) => b.id));
    return [...cut].flatMap((id) => {
      const m = reached.get(id);
      if (have.has(id) || !m) return [];
      return [{ id, replicas: m.replicas, replicas_after: m.replicas, leaders: m.leaders, leaders_after: m.leaders, bytes: m.bytes, bytes_after: m.bytes, in: 0, out: 0, bytes_in: 0, disk_percent_after: -1 }];
    });
  });
  const brokers = $derived([...listed, ...extra]);
  // The brokers the plan touches that the collection has set aside: the preview says so, and the write keeps its delays.
  const silent = $derived(past ? [] : brokers.filter((b) => touched(b) && !!reached.get(b.id)?.stale_since && !reached.get(b.id)?.lost).map((b) => b.id));
  // The brokers counted as unchanged, less those just given a tile, by rack.
  const rackOf = $derived(new Map((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers.map((b): [number, string] => [b.id, d.name])))));
  const untouched = $derived(
    (view.untouched ?? [])
      .map((u) => ({ ...u, brokers: u.brokers - extra.filter((b) => rackOf.get(b.id) === u.rack).length }))
      .filter((u) => u.brokers > 0),
  );
  const untouchedCount = $derived(untouched.reduce((n, u) => n + u.brokers, 0));
  // The fullest broker listed, what arrives included: the scale of the bars.
  const scale = $derived(Math.max(1, ...brokers.map((b) => b.replicas + b.in)));
  const share = (n: number) => `${(n / scale) * 100}%`;

  // The ceilings: what each measured and was held to, brokers sharing a reading in one row.
  const place = $derived(new Map((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers.map((b): [number, string] => [b.id, d.name ? `${d.name} · ${m.name}` : m.name])))));
  const said = (c: CappedBroker, v: number) => (c.metric === 'host.net_bytes' ? throttle(v) : pct(v * 100));
  const metric = (c: CappedBroker) => tk(`placement.cap.metric.${c.metric}`, {}, c.metric);
  const why = (c: CappedBroker) => `${metric(c)} ${said(c, c.value)} > ${said(c, c.cap)}`;
  const rows = $derived.by(() => {
    const by = new Map<string, { brokers: number[]; c: CappedBroker }>();
    for (const c of capped) {
      const k = `${c.metric}|${c.value}|${c.cap}`;
      const row = by.get(k) ?? { brokers: [], c };
      row.brokers.push(c.broker);
      by.set(k, row);
    }
    return [...by.values()].map((r) => ({ ...r, where: [...new Set(r.brokers.map((id) => place.get(id)).filter(Boolean))].join(', ') }));
  });
  // What may still receive: the brokers alive, less those left out and the one a drain empties.
  const drained = $derived(kind === 'placement.drain' ? Number(/^broker:(\d+)$/.exec(target ?? '')?.[1] ?? -1) : -1);
  const left = $derived(map ? [...reached.values()].filter((b) => !b.lost && !cut.has(b.id) && b.id !== drained).length : -1);

  const racks = $derived.by(() => {
    const by = new Map(brokers.map((b) => [b.id, b]));
    return (map?.racks ?? [])
      .map((d) => ({
        name: d.name,
        machines: d.machines.map((m) => ({ name: m.name, brokers: m.brokers.flatMap((b) => by.get(b.id) ?? []) })).filter((m) => m.brokers.length),
      }))
      .filter((d) => d.machines.length);
  });
  // A broker gone from the map still holds replicas; a plan of the past names only those it touched.
  const apart = $derived(past ? brokers.filter(touched) : brokers.filter((b) => !reached.has(b.id)));

  /** The disk after the plan, from what the map says of it today, in whole percents like the plan. */
  function diskWords(b: BrokerBalance): string {
    const now = reached.get(b.id);
    const from = now && now.disk_total > 0 ? Math.floor((1 - now.disk_usable / now.disk_total) * 100) : b.disk_percent_after;
    return from === b.disk_percent_after ? t('tile.disk', { pct: pct(from) }) : t('placement.disk', { from: pct(from), to: pct(b.disk_percent_after) });
  }

  /** The brokers that the plan touches and whose disk it says: drawn before and after, against the objective and the refusal. */
  const diskCols = $derived(leaders ? [] : brokers.filter((b) => touched(b) && b.disk_percent_after >= 0));
  const diskBefore = (b: BrokerBalance) => {
    const now = reached.get(b.id);
    return now && now.disk_total > 0 ? Math.floor((1 - now.disk_usable / now.disk_total) * 100) : b.disk_percent_after;
  };

  /** The brokers for the table, as the map shows them: every one listed (past: only those touched), the untouched ones marked as such. */
  const lines = $derived(
    (past ? brokers.filter(touched) : brokers).map((b) => ({
      id: b.id,
      replicas: b.replicas,
      replicas_after: b.replicas_after,
      leaders: b.leaders,
      leaders_after: b.leaders_after,
      in: b.in,
      out: b.out,
      bytes: b.bytes,
      bytes_after: b.bytes_after,
      disk: diskBefore(b),
      disk_after: b.disk_percent_after,
      same: !touched(b),
      lost: !!reached.get(b.id)?.lost,
      capped: cut.has(b.id),
      away: leaders && b.leaders > 0 && b.leaders_after === 0,
    })),
  );

  function tileLabel(b: BrokerBalance): string {
    const lines = [t('broker.title', { id: b.id }), t('placement.tile.replicas', { from: num(b.replicas), to: num(b.replicas_after) })];
    for (const c of capped.filter((c) => c.broker === b.id)) lines.push(`${t('placement.cap.tile')} : ${why(c)}`);
    if (b.in || b.out) lines.push(t('placement.tile.moves', { in: num(b.in), out: num(b.out) }));
    if (b.bytes !== b.bytes_after) lines.push(t('placement.tile.bytes', { from: bytes(b.bytes), to: bytes(b.bytes_after) }));
    lines.push(t('placement.tile.leaders', { from: num(b.leaders), to: num(b.leaders_after) }));
    if (b.disk_percent_after >= 0) lines.push(diskWords(b), t('action.diskObjective', { pct: pct(DISK_NEAR) }));
    return lines.join('\n');
  }
</script>

{#snippet tile(b: BrokerBalance)}
  {@const moved = touched(b)}
  {@const lost = reached.get(b.id)?.lost}
  {@const out = cut.has(b.id)}
  {@const [from, to, word] = leaders ? [b.leaders, b.leaders_after, t('placement.leadersWord')] : [b.replicas, b.replicas_after, t('placement.replicas')]}
  <div
    class="tile"
    class:same={!moved}
    class:lost
    class:hatch-lost={lost}
    class:emptied={b.replicas > 0 && b.replicas_after === 0}
    class:away={leaders && b.leaders > 0 && b.leaders_after === 0}
    class:full={b.disk_percent_after > DISK_LIMIT}
    class:capped={out}
    data-capped={out}
    data-testid={`preview-broker-${b.id}`}
    data-moved={moved}
    data-replicas={b.replicas}
    data-after={b.replicas_after}
    data-in={b.in}
    data-out={b.out}
    data-leaders={b.leaders}
    data-leaders-after={b.leaders_after}
    data-disk={b.disk_percent_after}
    use:tip={tileLabel(b)}
  >
    <span class="id">{b.id}</span>
    <span class="body">
      {#if moved}
        <span class="count"><b>{num(from)} <span aria-hidden="true">→</span> {num(to)}</b> <span class="muted">{word}</span>{#if leaders && from > 0 && to === 0}<span class="line away-tag" data-testid={`preview-away-${b.id}`}>{t('placement.tile.away')}</span>{/if}</span>
      {:else}
        <span class="count muted">{tn('tile.replicas', b.replicas)}</span>
      {/if}
      {#if out}<span class="line cap">{t('placement.cap.tile')}</span>{/if}
      <span class="bar" aria-hidden="true">
        <i class="kept" style:width={share(b.replicas - b.out)}></i>
        <i class="out" style:width={share(b.out)}></i>
        <i class="in" style:width={share(b.in)}></i>
      </span>
      {#if moved}
        {#if b.in || b.out}
          <span class="flows">
            {#if b.in}<span class="plus" data-testid={`preview-in-${b.id}`}>+{num(b.in)} {t('placement.arrive')}</span>{/if}
            {#if b.out}<span class="minus" data-testid={`preview-out-${b.id}`}>−{num(b.out)} {t('placement.leave')}</span>{/if}
          </span>
        {/if}
        {#if !leaders}<span class="line"><i class="lead"></i>{t('placement.leaderLine', { from: num(b.leaders), to: num(b.leaders_after) })}</span>{/if}
        {#if b.disk_percent_after >= 0}
          <span class="line" class:warn={b.disk_percent_after >= DISK_NEAR} class:bad={b.disk_percent_after > DISK_LIMIT} data-testid={`preview-disk-${b.id}`}>{diskWords(b)}</span>
        {/if}
      {/if}
    </span>
  </div>
{/snippet}

{#snippet estimateLine(e: NonNullable<PlacementView['estimate']>)}
  {@const now = Date.now()}
  <!-- Two bounds that say the same thing (a share of 100 %, or bounds that round alike) are one figure, not a range. -->
  {@const form = !e.high_s ? 'low' : duration(e.high_s * 1000) === duration(e.low_s * 1000) ? 'one' : 'range'}
  <p class="sum est" data-testid="plan-estimate" data-form={form}>
    <span class="estp">{t('move.band.estimate')}</span>
    <strong data-testid="plan-estimate-value">{form === 'range' ? t('placement.estimate.value', { low: duration(e.low_s * 1000), high: duration(e.high_s! * 1000) }) : form === 'one' ? t('placement.estimate.one', { low: duration(e.low_s * 1000) }) : t('placement.estimate.lowOnly', { low: duration(e.low_s * 1000) })}</strong>
    <span data-testid="plan-estimate-end">{form === 'range'
      ? t('placement.estimate.end', { from: aboutClock(now, e.low_s * 1000), to: shortTime(now + e.high_s! * 1000), now: shortTime(now) })
      : form === 'one'
        ? t('placement.estimate.endOne', { from: aboutClock(now, e.low_s * 1000), now: shortTime(now) })
        : t('placement.estimate.endLow', { from: aboutClock(now, e.low_s * 1000), now: shortTime(now) })}</span>
    <Info text={t('placement.estimate.help', { basis: t(`placement.estimate.basis.${e.direction}`, { id: e.broker }), high: e.high_s ? t('placement.estimate.helpHigh', { pct: num(Math.round((e.share ?? 1) * 100)) }) : e.no_high === 'lots' ? t('placement.estimate.helpLots') : t('placement.estimate.helpNoHigh') })} />
  </p>
{/snippet}

<div class="plan" data-testid="placement-preview">
  {#if view.scope}
    {@const sc = view.scope}
    <div class="scope" data-testid="plan-scope" data-kind={sc.kind}>
      <p class="sum">
        <strong class="scope-name" title={sc.kind === 'topics' ? undefined : sc.name}>{t('placement.scope.line', {
          scope: sc.kind === 'family' ? t('placement.scope.kind.family', { name: sc.name ?? '' }) : sc.kind === 'team' ? t('placement.scope.kind.team', { name: sc.name ?? '' }) : tn('placement.scope.kind.topics', sc.topic_count || (sc.topics?.length ?? 0)),
        })}</strong>
        {#if sc.internal_left?.length}
          <span class="muted" data-testid="plan-scope-internal-left">· {t('placement.scope.internalLeft', { names: sc.internal_left.join(', ') })}</span>
        {:else if !sc.internal}
          <span class="muted">· {t('placement.scope.internalOut')}</span>
        {/if}
      </p>
      {#if sc.kind === 'topics' && sc.topics?.length}
        <!-- The approver reads the names, not a bubble: the first ten, then how many more. -->
        <p class="topics" data-testid="plan-scope-topics" data-count={sc.topics.length}>
          {#each sc.topics.slice(0, TOPICS_SHOWN) as name (name)}<span class="mono topic">{name}</span>{/each}
          {#if sc.topics.length > TOPICS_SHOWN}<span class="muted" data-testid="plan-scope-topics-more">{t('placement.scope.topicsMore', { n: num(sc.topics.length - TOPICS_SHOWN) })}</span>{/if}
        </p>
      {/if}
      <div class="share" data-testid="plan-scope-partitions">
        <span class="muted">{t('placement.scope.share')}</span>
        <span class="sb"><i style:width={`${sc.cluster_partitions ? (sc.partitions / sc.cluster_partitions) * 100 : 0}%`}></i></span>
        <span>{t('placement.scope.partitions', { part: num(sc.partitions), all: num(sc.cluster_partitions), pct: num(Math.round(sc.cluster_partitions ? (sc.partitions / sc.cluster_partitions) * 100 : 0)) })}</span>
      </div>
      <div class="share" data-testid="plan-scope-bytes">
        <span class="muted"></span>
        <span class="sb"><i style:width={`${sc.cluster_bytes ? (sc.bytes / sc.cluster_bytes) * 100 : 0}%`}></i></span>
        <span>{t('placement.scope.bytes', { part: bytes(sc.bytes), all: bytes(sc.cluster_bytes), pct: num(Math.round(sc.cluster_bytes ? (sc.bytes / sc.cluster_bytes) * 100 : 0)) })}</span>
      </div>
      {#if sc.outside_rule}<p class="muted small" data-testid="plan-scope-outside">{tn('placement.scope.outside', sc.outside_rule)}</p>{/if}
    </div>
  {/if}
  {#if view.avoid?.length}<p class="muted small" data-testid="plan-avoid">{t('placement.avoid', { ids: view.avoid.join(', ') })}</p>{/if}
  {#if view.partial}
    <p class="partial" data-testid="plan-partial"><strong>{view.partial.budget ? t('placement.partial.budgetTitle') : t('placement.partial.title', { n: num(view.partial.limit) })}</strong> {view.partial.budget ? t('placement.partial.budgetText') : t('placement.partial.text', { n: num(view.partial.limit) })}</p>
  {/if}
  <p class="sum" data-testid="placement-summary">
    {#if spread}
      <strong>{tn('placement.reordered', view.partitions)}</strong>
      {#if view.elected}<span>· {tn('placement.electedToo', view.elected)}</span>{/if}
      <span data-testid="plan-no-copy">· {t('placement.noCopy')}</span>
      <span data-testid="plan-spread" data-before={spread.before} data-after={spread.after}>· {t('placement.spread', { from: pct(spread.before), to: pct(spread.after) })}</span>
      <Info text={t('placement.spreadHelp')} />
    {:else if leaders}
      <strong>{tn('placement.elections', view.partitions)}</strong>
    {:else}
      <strong>{tn('placement.partitions', view.partitions)}</strong>
      {#if view.bytes}<span>· {t('placement.bytes', { size: bytes(view.bytes) })}{#if view.bytes_between_racks}<span data-testid="plan-between-racks">{t('placement.betweenRacks', { size: bytes(view.bytes_between_racks) })}</span>{/if}</span>{/if}
      {#if view.bytes_between_racks}<Info text={t('placement.betweenRacksHelp')} />{/if}
      {#if view.rate}<span>· {view.seconds ? t('placement.seconds', { d: duration(view.seconds * 1000), rate: throttle(view.rate) }) : t('placement.at', { rate: throttle(view.rate) })}</span>{/if}
      {#if view.seconds}<Info text={t('placement.secondsHelp')} />{/if}
    {/if}
    {#if past && result?.job !== undefined}
      <a href={`/c/${enc(cluster)}/moves?job=${result.job}`} data-testid="plan-job">{t('journal.job', { id: result.job })}</a>
    {:else if past && result?.elected !== undefined}
      <span data-testid="plan-elected">· {electSaid(result as ElectResult, electWords).text}</span>
    {/if}
  </p>
  {#if view.estimate && !leaders && !spread}{@render estimateLine(view.estimate)}{/if}
  {#if spread}<p class="same-line" data-testid="plan-unchanged">{t('placement.unchanged')}</p>{/if}
  {#each silent as id (id)}
    <p class="silent" data-testid={`plan-mute-${id}`}>
      <span>{t('placement.mute', { id })}</span>
      <span class="tag" data-testid="plan-mute-badge">{t('placement.mute.badge')}</span>
    </p>
  {/each}

  {#if view.criteria?.length}
    <div class="spreads">
      <p class="same-line">{t('placement.spreads')} <Info text={t('placement.spreadsHelp')} /></p>
      <ol data-testid="plan-criteria">
        {#each view.criteria as c, i (c.name)}
          <li class:over={c.after > c.tolerance} data-testid={`plan-criterion-${c.name}`} data-before={c.before} data-after={c.after} data-tolerance={c.tolerance}>
            <span class="rank">{i + 1}</span>
            <span>{t(`placement.criterion.${c.name}`)}</span>
            <b>{pct(c.before)} <span aria-hidden="true">→</span> {pct(c.after)}</b>
            <span class="muted">{t('placement.criterion.within', { n: pct(c.tolerance) })}</span>
          </li>
        {/each}
      </ol>
      {#if view.looser && !past}
        {@const l = view.looser}
        <p class="same-line" data-testid="plan-looser" data-partitions={l.partitions} data-bytes={l.bytes}>
          {t('placement.looser', {
            tol: pct(l.tolerance),
            criterion: t(`placement.criterion.${l.criterion}`).toLowerCase(),
            less: tn('placement.looser.partitions', l.partitions),
            lsize: bytes(l.bytes),
            n: num(view.partitions),
            size: bytes(view.bytes),
          })}
        </p>
      {/if}
    </div>
  {/if}

  <p class="key" aria-hidden="true">
    {#if !leaders}
      <span><i class="kept"></i>{t('placement.key.kept')}</span>
      <span><i class="in"></i>{t('placement.key.in')}</span>
      <span><i class="out"></i>{t('placement.key.out')}</span>
    {/if}
    {#if !past && brokers.some((b) => !touched(b))}<span><i class="same"></i>{t('placement.key.same')}</span>{/if}
    {#if capped.length}<span><i class="cap"></i>{t('placement.cap.key')}</span>{/if}
  </p>

  {#if capped.length}
    <div class="cap-box" data-testid="plan-capped" data-brokers={[...cut].join(',')}>
      <p class="cap-note" data-testid="plan-capped-note">
        <strong>{tn('placement.cap.excluded', cut.size)}</strong>{#if left > 0}<span>&nbsp;; {tn('placement.cap.left', left)}</span>{/if}
      </p>
      <table class="cap-table">
        <thead>
          <tr><th>{t('placement.cap.broker')}</th><th>{t('placement.cap.where')}</th><th>{t('placement.cap.measure')}</th><th class="num">{t('placement.cap.measured')}</th><th class="num">{t('placement.cap.ceiling')}</th><th class="num">{t('placement.cap.age')}</th></tr>
        </thead>
        <tbody>
          {#each rows as r (r.c.metric + r.c.value + r.c.cap)}
            <tr data-testid="plan-capped-row" data-brokers={r.brokers.join(',')}>
              <td><b>{r.brokers.join(', ')}</b></td>
              <td>{r.where}</td>
              <td>{metric(r.c)}</td>
              <td class="num"><b class="over">{said(r.c, r.c.value)}</b></td>
              <td class="num">{said(r.c, r.c.cap)}</td>
              <td class="num">{duration(r.c.age_ms)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if left === 0}<p class="cap-note nobody" data-testid="plan-capped-nobody">{t('placement.cap.nobody')}</p>{/if}
    </div>
  {/if}

  {#if !past && !loaded}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    {#if asTable}
      <PlacementTable {lines} diskNear={DISK_NEAR} diskLimit={DISK_LIMIT} />
    {:else}
    {#if racks.length}
      <div class="racks" style:--n={Math.min(racks.length, 4)} data-testid="placement-map">
        {#each racks as d (d.name)}
          <section class="rack" data-testid={`preview-rack-${d.name}`}>
            {#if d.name}<h4><Icon name="rack" size={13} /> {d.name}</h4>{/if}
            {#each d.machines as m (m.name)}
              <section class="machine" data-testid={`preview-machine-${m.name}`}>
                <h5><Icon name="machine" size={12} /> {m.name}</h5>
                <div class="tiles">
                  {#each m.brokers as b (b.id)}{@render tile(b)}{/each}
                </div>
              </section>
            {/each}
          </section>
        {/each}
      </div>
    {/if}
    {#if apart.length}
      <div class="tiles apart" data-testid="placement-apart">
        {#each apart as b (b.id)}{@render tile(b)}{/each}
      </div>
    {/if}
    {#if diskCols.length}
      <div class="dk" data-testid="plan-disks" role="img" aria-label={t('placement.disk.label')}>
        {#each diskCols as b (b.id)}
          {@const before = diskBefore(b)}
          <div class="col" data-testid={`plan-disk-${b.id}`} data-before={before} data-after={b.disk_percent_after}>
            <div class="tube">
              <i class="b" style:height={`${Math.min(100, before)}%`}></i>
              <i class="a" class:over={b.disk_percent_after >= DISK_NEAR} class:full={b.disk_percent_after > DISK_LIMIT} style:height={`${Math.min(100, b.disk_percent_after)}%`}></i>
              <i class="obj" style:top={`${100 - DISK_NEAR}%`}></i>
              <i class="lim" style:top={`${100 - DISK_LIMIT}%`}></i>
            </div>
            <span class="lb" class:w={b.disk_percent_after >= DISK_NEAR}>{b.id} · {pct(b.disk_percent_after)}</span>
          </div>
        {/each}
      </div>
      <p class="key dkkey" data-testid="plan-disks-key" aria-hidden="true">
        <span><i class="db"></i>{t('placement.disk.before')}</span>
        <span><i class="da"></i>{t('placement.disk.after')}</span>
        <span><i class="dobj"></i>{t('placement.disk.objective', { pct: pct(DISK_NEAR) })}</span>
        <span><i class="dlim"></i>{t('placement.disk.limit', { pct: pct(DISK_LIMIT) })}</span>
      </p>
    {/if}
    {/if}
    {#if untouchedCount}
      <p class="same-line" data-testid="placement-untouched" data-count={untouchedCount}>
        {tn('placement.untouched', untouchedCount)}
        {#if untouched.length > 1}· {untouched.map((u) => `${u.rack || t('map.noRack')} ${num(u.brokers)}`).join(' · ')}{/if}
      </p>
    {/if}
  {/if}

  {#if elections.length}
    <details ontoggle={(e) => (electionsOpen = e.currentTarget.open)} data-testid="placement-elections">
      <summary>{view.partitions > elections.length ? t('placement.electionsFirst', { n: num(elections.length), total: num(view.partitions) }) : tn('placement.electionsList', elections.length)}</summary>
      {#if electionsOpen}
        <ol>
          {#each elections as e (`${e.topic}/${e.partition}`)}
            <li data-testid="placement-election">
              <span class="who">{e.topic} <span class="muted">{t('placement.partition', { id: e.partition })}</span></span>
              <span class="change">{t('placement.leaderOf', { from: e.from < 0 ? t('topic.noLeader') : e.from, to: e.to })}</span>
            </li>
          {/each}
        </ol>
      {/if}
    </details>
  {/if}

  {#if picked && moves.length}
    <table class="data dense undo" data-testid="undo-table">
      <thead>
        <tr>
          <th>{t('placement.undo.col.partition')}</th>
          <th>{t('placement.undo.col.now')}</th>
          <th>{t('placement.undo.col.back')}</th>
          <th class="num">{t('placement.undo.col.copies')}</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {#each moves as m (`${m.topic}/${m.partition}`)}
          {@const was = since.get(`${m.topic}/${m.partition}`)}
          <tr class:since={!!was} data-testid="undo-row" data-partition={`${m.topic}-${m.partition}`} data-since={!!was}>
            <td class="mono">{m.topic}-{m.partition}</td>
            <td class="mono" class:strong={!!was}>{m.from.join(' ')}</td>
            <td class="mono">{m.to.join(' ')}</td>
            <td class="num">{num(added(m))}</td>
            <td>
              {#if was}
                <span class="badge warn" data-testid="undo-since">{t('placement.undo.state.since')}</span>
                <span class="muted was">{t('placement.undo.left', { ids: was.join(' ') })}</span>
              {:else}
                <span class="badge ok">{t('placement.undo.state.back')}</span>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p class="same-line" data-testid="undo-sum">
      {#if view.partitions > moves.length}{t('placement.movesFirst', { n: num(moves.length), total: num(view.partitions) })} · {/if}{tn('placement.undo.copies', moves.reduce((n, m) => n + added(m), 0))}{#if view.bytes} · {t('placement.bytes', { size: bytes(view.bytes) })}{/if}
    </p>
  {:else if moves.length}
    <details ontoggle={(e) => (movesOpen = e.currentTarget.open)} data-testid="placement-moves">
      <summary>{view.partitions > moves.length ? t('placement.movesFirst', { n: num(moves.length), total: num(view.partitions) }) : tn('placement.moves', moves.length)}</summary>
      {#if movesOpen}
        <ol>
          {#each moves as m (`${m.topic}/${m.partition}`)}
            <li data-testid="placement-move" data-partition={m.partition} data-to={m.to.join(',')}>
              <span class="who">{m.topic} <span class="muted">{t('placement.partition', { id: m.partition })}</span></span>
              <span class="change"><ReplicaChange from={m.from} to={m.to} /></span>
              <span class="muted size">{m.bytes ? bytes(m.bytes) : ''}</span>
            </li>
          {/each}
        </ol>
      {/if}
    </details>
  {/if}
</div>

<style>
  .plan {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .sum {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--s1);
    margin: 0;
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
  }
  .same-line {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .silent {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
    font-size: var(--t1);
  }
  .silent .tag {
    padding: 0 var(--s2);
    border: 1px solid var(--warn);
    border-radius: 999px;
    color: var(--warn-ink);
    font-size: var(--t1);
    font-weight: 500;
  }
  .spreads ol {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    max-height: none;
    margin: 0 0 0;
    overflow: visible;
  }
  .spreads li {
    display: inline-flex;
    align-items: baseline;
    gap: var(--s1);
    padding: 0;
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .spreads .rank {
    font-size: var(--t1);
    color: var(--muted);
  }
  .spreads .over b {
    color: var(--warn-ink);
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .key i {
    display: inline-block;
    width: 0.8rem;
    height: 0.45rem;
    border-radius: 0;
  }
  .dk {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(3.6rem, 1fr));
    gap: var(--s2);
    align-items: end;
    margin: var(--s1) 0 var(--s1);
  }
  .dk .col {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .dk .tube {
    position: relative;
    width: 100%;
    max-width: 34px;
    height: 96px;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--role-follower) 18%, transparent);
    overflow: hidden;
  }
  .dk .tube .b {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    background: var(--series-1);
    opacity: 0.55;
  }
  .dk .tube .a {
    position: absolute;
    left: 22%;
    right: 22%;
    bottom: 0;
    background: var(--series-1);
  }
  .dk .tube .a.over {
    background: var(--warn);
  }
  .dk .tube .a.full {
    background: var(--bad);
  }
  .dk .tube .obj,
  .dk .tube .lim {
    position: absolute;
    left: 0;
    right: 0;
    height: 0;
  }
  .dk .tube .obj {
    border-top: 1.5px dashed var(--accent);
  }
  .dk .tube .lim {
    border-top: 1.5px solid var(--bad);
  }
  .dk .lb {
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .dk .lb.w {
    color: var(--warn-ink);
    font-weight: 700;
  }
  .dkkey .db,
  .dkkey .da {
    background: var(--series-1);
  }
  .dkkey .db {
    opacity: 0.55;
  }
  .dkkey .dobj,
  .dkkey .dlim {
    height: 0;
    border-top: 1.5px dashed var(--accent);
    border-radius: 0;
  }
  .dkkey .dlim {
    border-top: 1.5px solid var(--bad);
  }
  .key .same {
    border: 1px solid var(--tile-border);
    background: var(--tile);
    opacity: 0.6;
  }
  .kept {
    background: var(--role-follower);
  }
  .in {
    background: var(--role-moving);
  }
  .out {
    background: repeating-linear-gradient(135deg, var(--warn) 0 3px, transparent 3px 5px);
    box-shadow: inset 0 0 0 1px var(--warn);
  }
  .key .cap {
    border: 1px solid var(--warn);
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 40%, transparent) 0 3px, transparent 3px 6px);
  }
  .cap-box {
    display: grid;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid color-mix(in srgb, var(--warn) 55%, transparent);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--warn) 10%, var(--surface));
    overflow-x: auto;
  }
  .cap-note {
    margin: 0;
    font-size: var(--t1);
  }
  .cap-note.nobody {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--accent-ring);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .cap-table {
    width: 100%;
    border-collapse: collapse;
  }
  .cap-table th,
  .cap-table td {
    padding: var(--s1) var(--s2);
    border-bottom: 1px solid var(--border);
    font-size: var(--t1);
    text-align: left;
    white-space: nowrap;
  }
  .cap-table th {
    color: var(--muted);
    font-size: var(--t1);
    font-weight: 500;
  }
  .cap-table .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .cap-table .over {
    color: var(--warn-ink);
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(var(--n), minmax(0, 1fr));
    gap: var(--s2);
    align-items: start;
  }
  .rack {
    min-width: 0;
  }
  h4 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
  }
  .machine {
    padding: var(--s1) var(--s1) var(--s1);
    margin-bottom: var(--s1);
    border-radius: var(--r1);
    background: var(--well);
  }
  h5 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 500;
    color: var(--muted);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 9.5rem), 1fr));
    gap: var(--s1);
    align-items: start;
  }
  .tile {
    container: tile / inline-size;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    column-gap: var(--s2);
    align-items: center;
    min-width: 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background-color: var(--tile);
    border: 1px solid var(--tile-border);
  }
  .tile:not(.same) {
    border-color: var(--role-moving);
  }
  .tile.same {
    opacity: 0.6;
  }
  .tile.lost {
    border-style: dashed;
  }
  .tile.away {
    border-style: dashed;
  }
  .away-tag {
    display: block;
    font-size: var(--t1);
    font-weight: 600;
  }
  .tile.lost,
  .tile.emptied {
    border-color: var(--bad);
  }
  /* Out of the destinations by a ceiling: hatched, as what a plan leaves out is on the map. */
  .tile.capped {
    opacity: 1;
    border: 1.5px solid var(--warn);
    background-image: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 22%, transparent) 0 4px, transparent 4px 8px);
  }
  .line.cap {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .tile.full {
    border-color: var(--bad);
    box-shadow: 0 0 0 1px var(--bad);
  }
  .id {
    align-self: start;
    font-weight: 600;
    font-size: var(--t3);
    line-height: 1.2;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .tile.same .id {
    font-size: var(--t1);
  }
  .body {
    display: grid;
    row-gap: var(--s1);
    min-width: 0;
    font-size: var(--t1);
    line-height: 1.25;
    font-variant-numeric: tabular-nums;
  }
  .count b {
    font-size: var(--t1);
  }
  .tile.same .count {
    font-size: var(--t1);
  }
  /* What stays, what leaves, what arrives, on the scale of the fullest broker. */
  .bar {
    display: flex;
    height: 7px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .tile.same .bar {
    height: 4px;
  }
  .bar i {
    display: block;
  }
  .bar .out {
    box-shadow: none;
  }
  .flows {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    font-weight: 600;
  }
  .plus {
    color: var(--role-moving);
  }
  .minus {
    color: var(--warn-ink);
  }
  .line {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    color: var(--muted);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .line .lead {
    display: inline-block;
    flex: none;
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 0;
    background: var(--role-leader);
  }
  .line.warn {
    color: var(--warn-ink);
    font-weight: 500;
  }
  .line.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .undo {
    font-size: var(--t1);
  }
  .undo .was {
    display: block;
    font-size: var(--t1);
  }
  .undo .strong {
    font-weight: 700;
  }
  .undo tr.since td {
    background: color-mix(in srgb, var(--warn) 9%, transparent);
  }
  .badge.warn {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
  .badge.ok {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  summary {
    cursor: pointer;
    font-size: var(--t1);
    color: var(--muted);
  }
  ol {
    list-style: none;
    margin: var(--s1) 0 0;
    padding: 0;
    max-height: 18rem;
    overflow-y: auto;
  }
  li {
    display: grid;
    grid-template-columns: minmax(0, 16rem) auto minmax(0, 1fr);
    align-items: center;
    gap: var(--s2);
    padding: 0 0;
    font-size: var(--t1);
  }
  .who {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .size {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  @media (max-width: 900px) {
    .racks {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .est {
    align-items: center;
    color: var(--accent);
  }
  .estp {
    display: inline-flex;
    padding: 0 var(--s1);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 600;
    border: 1px dashed var(--accent);
    background: var(--accent-soft);
    white-space: nowrap;
  }
  .scope {
    margin-bottom: var(--s1);
  }
  .scope-name {
    display: inline-block;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  .topics {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s1);
    align-items: baseline;
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .topic {
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .share {
    display: grid;
    grid-template-columns: 7rem minmax(0, 1fr) 14rem;
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
    margin: var(--s1) 0;
    font-variant-numeric: tabular-nums;
  }
  .share .sb {
    position: relative;
    height: 10px;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--role-follower) 22%, transparent);
  }
  .share .sb i {
    position: absolute;
    inset: 0 auto 0 0;
    border-radius: var(--r1);
    background: var(--series-1);
  }
  .partial {
    margin: 0 0 var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-left: 4px solid var(--accent);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--accent) 7%, var(--panel));
    font-size: var(--t1);
  }
  @media (max-width: 760px) {
    .share {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
