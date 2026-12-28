<script lang="ts">
  // Broker › Replicas: what does it hold, with whom does it share it, and what happens if it stops? The figures, then the line that chooses
  // the measure and the way to show it, then the card. It reads its own route, while the tab is open.
  import { untrack, type Snippet } from 'svelte';
  import type { ActionBody, BrokerDetail } from '../../../lib/api';
  import { api } from '../../../lib/api';
  import type { BrokerReplicas, BrokerWrite } from '../../../lib/api/home';
  import { closed } from '../../../lib/actions';
  import { curveFoot } from '../../../lib/curveFoot.svelte';
  import Named from '../../../components/frame/Named.svelte';
  import { bytes, fullRate, num, pct, timeOfDay } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import See from '../../../components/frame/See.svelte';
  import type { Way } from '../../../lib/ways';
  import { snapshotJob } from '../../../lib/export';
  import { LIVE_MS, Poll } from '../../../lib/poll.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { unitFoot } from '../../../lib/unitFoot.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { AXES, isNarrowed, readAddress, translate } from './address';
  import { again } from '../../../lib/again.svelte';
  import { replicasUndo, replicasZoom } from '../../../lib/zoomOn';
  import Detail from './Detail.svelte';
  import Crowd from './Crowd.svelte';
  import { adviceOf, type Sentence, giveBody } from './detail';
  import { besideReader } from '../read';
  import Drawing from './Drawing.svelte';
  import { exportRows, filterTopics, isCrowd, openFamily, partialOf, sumSaid, sumsOf } from './facts';
  import Table from './Table.svelte';
  import Time from './Time.svelte';
  import { valueOf } from './frame';
  import { signed, topline, valuesAtOf, writesSaid } from './top';

  let {
    broker,
    id,
    cluster,
    at,
    stale = false,
    win,
    onmove,
    onside,
    onadvice,
    onfoot,
    onways,
    onblind,
  }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    /** The window of the curves, as the address says it. */
    win: string | null;
    /** Set aside by the collection: the figures are the last it heard. */
    stale?: boolean;
    /** Hands the detail of what is chosen to the column on the right. */
    onside?: (detail: Snippet | undefined) => void;
    /** Hands « Que faire ? » of the tab to the head of that column. */
    onadvice?: (advice: Snippet | undefined) => void;
    /** Hands « Exporter » to the foot of that column. */
    onfoot?: (foot: Snippet | undefined) => void;
    /** What could not be read again: the header no longer says the broker is well. */
    onblind?: (said: { words: string; old: boolean } | undefined) => void;
    /** Opens the form of a gesture, filled; without it the gesture is not offered. */
    onmove?: (body: ActionBody) => void;
    /** The ways of the box at the bottom of the column. */
    onways: (ways: Way[]) => void;
  } = $props();

  // A crowd of topics weighs on each reading: it is read again less often.
  const CROWD_MS = 60_000;

  // An old address is turned into the present one, once.
  untrack(() => {
    const moves = translate(router.query);
    if (moves) router.set(moves);
  });
  // A first click chooses, a second one shows the family or the topic alone; Escape and the empty are the page's.
  const { pick: onpick, opens } = again({ narrow: replicasZoom, widen: replicasUndo });
  // A drawing does not hold on a phone.
  const plain = matchMedia('(max-width: 600px)').matches ? 'table' : 'draw';
  const address = $derived(readAddress(router.query, plain));
  const dir = $derived(at === undefined ? address.dir : null);
  // What the route is asked, apart from the address: a choice on the screen must not empty it and read it again.
  const asked = $derived(address.cmp);
  const unit = $derived(address.unit);

  let data = $state.raw<BrokerReplicas | null>(null);
  // The oldest capture, taken when none holds the date compared to; another comparison forgets it.
  let picked = $state<{ of: string; then: number } | null>(null);
  const compared = $derived(`${cluster}/${id}/${address.cmp}`);
  const then = $derived(picked?.of === compared ? picked.then : undefined);
  let written = $state.raw<BrokerWrite | null>(null);
  const poll = new Poll();
  $effect(() => {
    const [c, b, date] = [cluster, id, at];
    const [cmp, perUnit, only, from] = [asked, unit, dir, then];
    untrack(() => {
      data = null;
      written = null;
      poll.reset();
      const writesRead = besideReader<BrokerWrite>();
      poll.start(
        async (signal) => {
          const got = await api.brokerReplicas(c, b, { at: date, cmp: cmp ?? undefined, then: from, unit: perUnit ?? undefined, dir: only ?? undefined }, signal);
          if (signal.aborted) return;
          data = got;
          if (!cmp || got.then_missing || got.state === 'lost') return void (written = null);
          // The writes compared, of the route of the inside, at the pace of the rest but not waited for: late or lost, only they are not said.
          writesRead(
            () => api.brokerInside(c, b, { measure: perUnit ? 'bytes' : 'msgs', cmp, at: date, dir: only ?? undefined, then: from }, AbortSignal.any([signal, AbortSignal.timeout(60_000)])) as Promise<BrokerWrite>,
            (w) => {
              if (!signal.aborted) written = w;
            },
          );
        },
        date === undefined,
        () => (data && isCrowd(data.summary.topics) ? CROWD_MS : LIVE_MS),
      );
    });
    return () => poll.stop();
  });

  // « Comparer à » of the foot, which a screen without a curve asks for itself. A broker gone holds nothing to compare.
  const footId = Symbol();
  $effect(() => {
    if (!data?.topics || data.state === 'lost') return;
    // Rates are kept for 72 h only.
    const off = address.axis === 'produced' ? { '1w': 'kept' as const } : {};
    return untrack(() => curveFoot.inscrire(footId, { off, habituel: false, sansHabituel: 'kind' }));
  });
  const SINCE = { hour: '1h', day: '24h', week: '7d' } as const;

  $effect(() => unitFoot.declare({ options: [{ value: 'msg', text: t('brep.unit.msgs') }, { value: 'bytes', text: t('brep.unit.bytes') }], value: address.unit ?? 'msg' }));

  const shown = $derived(
    data?.topics ? filterTopics(data.topics, address.q).filter((x) => (!address.family || x.family === address.family) && (!address.topic || x.topic === address.topic)) : [],
  );
  // With all the lines the sums are those of the server.
  const sums = $derived(data ? (data.topics && isNarrowed(address) ? sumsOf(shown) : data.summary) : null);
  const words = { t, tn, num, bytes, pct, time: (ms: number, withDate?: boolean) => timeOfDay(ms, withDate) };
  // Unheard or set aside: the drawing is dimmed and says of when its values are.
  const failed = $derived(poll.status === 'failed' && data !== null);
  $effect(() => {
    onblind?.(failed ? { words: t('mhealth.stale.verdict', { time: timeOfDay(data!.at, true) }), old: true } : undefined);
    return () => onblind?.(undefined);
  });
  const old = $derived(failed || data?.state === 'mute' || data?.state === 'isolated');
  const valuesAt = $derived(data ? valuesAtOf(data.state, failed, data.at, broker.values_at) : undefined);
  const writes = $derived(written ? writesSaid(written, (n) => (address.unit ? `≈ ${bytes(n)}/s` : `${fullRate(n)} msg/s`), words) : '');
  // Gone or silent, a broker says so even when it holds nothing.
  const top = $derived(data && sums && (data.summary.replicas > 0 || data.state === 'lost' || data.state === 'mute' || data.state === 'isolated') ? topline({ data, s: sums, cmp: address.cmp, words, valuesAt, lines: shown, failedAt: failed ? data.at : undefined, writes }) : null);
  const items = $derived((top?.items ?? []).map((i) => (stale || failed ? { ...i, niveau: 'mute' as const } : i)));

  const partial = (axis: 'size' | 'growth' | 'produced') => partialOf(shown.flatMap((x) => x.replicas), axis);
  const axes = $derived.by(() => {
    const tags = {
      size: sumSaid(sums?.bytes, partial('size'), 'size', bytes),
      growth: sumSaid(sums?.growth, partial('growth'), 'growth', (n) => signed(n, bytes)),
      produced: sumSaid(sums?.rate, partial('produced'), 'produced', (n) => (address.unit ? `≈ ${bytes(n)}/s` : `${fullRate(n)} msg/s`)),
    };
    return AXES.map((value) => ({ value, text: t(`brep.by.${value}`), tag: tags[value], testid: `broker-replicas-by-${value}` }));
  });
  const views = [
    { id: 'draw', forme: 'drawing' as const, testid: 'broker-replicas-as-draw' },
    { id: 'time', forme: 'time' as const, testid: 'broker-replicas-as-time' },
    { id: 'table', forme: 'table' as const, testid: 'broker-replicas-as-table' },
  ];
  // A crowd is told by family outside its drawing. The family shown alone is open; a link to a topic or a partition opens its own.
  const family = $derived.by(() => {
    if (!data?.topics || address.view === 'draw') return null;
    const lu = address.lu;
    return address.family ?? (isCrowd(data.summary.topics) && (lu?.kind === 'topic' || lu?.kind === 'partition') ? openFamily(lu, data.topics) : null);
  });
  // What is shown alone is said by a chip, which takes it away.
  const alone = $derived(address.family ?? family);
  const filters = $derived([
    ...(dir && data ? [{ id: 'dir', texte: t('brep.dir', { dir }), compte: num(data.summary.replicas), on: true, testid: 'broker-replicas-dir' }] : []),
    ...(alone === null ? [] : [{ id: 'family', texte: `${alone} ×`, compte: num(shown.filter((x) => x.family === alone).length), on: true, testid: 'broker-replicas-family' }]),
    ...(address.topic ? [{ id: 'topic', texte: `${address.topic} ×`, compte: num(shown.reduce((n, x) => n + x.replicas.length, 0)), on: true, testid: 'broker-replicas-topic' }] : []),
  ]);
  // The legend says only the signs that the drawing carries.
  const racks = $derived([...new Set((data?.brokers ?? []).map((b) => b.rack))].sort());
  const rack = $derived(data?.brokers?.find((b) => b.id === id)?.rack);
  const legend = $derived.by(() => {
    if (!data?.topics) return [];
    if (address.view === 'time')
      return [
        ...(address.axis === 'growth'
          ? [{ signe: grewSign, texte: t('brep.time.grew') }, { signe: shrankSign, texte: t('brep.time.shrank') }]
          : address.axis === 'size' ? [{ signe: grewSign, texte: t('brep.time.weighs') }] : [{ signe: producedSign, texte: t('brep.time.produced') }]),
        ...(shown.some((x) => x.replicas.some((r) => r.role === 'out_of_isr')) ? [{ signe: lateSign, texte: t('brep.time.lateCopies') }] : []),
        { signe: missingSign, texte: t('brep.draw.unmeasured') },
      ];
    const all = shown.flatMap((t) => t.replicas);
    const blank = all.filter((r) => valueOf(r, address.axis) === undefined).length;
    const unmeasured = blank ? [{ signe: missingSign, texte: tn('brep.draw.unmeasuredN', blank, { n: num(blank) }) }] : [];
    const apart = !isNarrowed(address) && (all.some((r) => r.apart?.includes(address.axis)) || (address.axis === 'size' && !!data.summary.heavy));
    // A crowd is drawn in squares: their colour and how dark they are.
    if (isCrowd(shown.length))
      return [
        { signe: leadSquare, texte: t('brep.draw.leader') },
        { signe: copySquare, texte: t('brep.draw.copy') },
        ...(all.some((r) => r.role === 'out_of_isr') ? [{ signe: lateSquare, texte: t('brep.draw.late') }] : []),
        { signe: depthSign, texte: t(`brep.crowd.darker.${address.axis}`) },
        { signe: flowSign, texte: t('brep.draw.thickness') },
        ...unmeasured,
      ];
    return [
      { signe: leadSign, texte: t('brep.draw.leader') },
      { signe: copySign, texte: t('brep.draw.copy') },
      ...(apart ? [{ signe: hotSign, texte: t('brep.draw.apart') }] : []),
      ...(all.some((r) => r.role === 'out_of_isr') ? [{ signe: lateSign, texte: t('brep.draw.late') }] : []),
      ...(all.some((r) => r.role === 'adding') ? [{ signe: addingSign, texte: t('brep.draw.adding') }] : []),
      ...(all.some((r) => r.leader === undefined && r.after === 'offline') ? [{ signe: orphanSign, texte: t('brep.draw.noLead') }] : []),
      { signe: widthSign, texte: t(`brep.draw.width.${address.axis}`) },
      { signe: flowSign, texte: t('brep.draw.thickness') },
      ...(address.axis === 'growth' ? [{ signe: downSign, texte: t('brep.draw.shrinks') }] : []),
      ...unmeasured,
    ];
  });
  const advice = $derived(data ? adviceOf(data, isCrowd(data.summary.topics), id, at !== undefined || failed) : null);
  // Its consumer groups are a way out of the broker: in the box at the bottom of the column.
  $effect(() => {
    const n = data?.groups;
    if (!n) return;
    const way: Way = {
      href: href(`/c/${enc(cluster)}/org`, { tab: 'groups', as: 'topology', side: 'brokers', pick: String(id), at: at === undefined ? undefined : String(at) }),
      name: tn('brep.side.groups', n, { n: num(n) }),
      icon: 'people',
      testid: 'broker-to-topology',
    };
    untrack(() => onways([way]));
    return () => onways([]);
  });
  $effect(() => {
    onside?.(data ? detail : undefined);
    onadvice?.(advice?.say.length ? todo : undefined);
    onfoot?.(data?.topics ? exported : undefined);
    return () => {
      onside?.(undefined);
      onadvice?.(undefined);
      onfoot?.(undefined);
    };
  });
  /** A sentence of the catalogue with what fills it in bold. */
  const sentence = (s: Sentence) => {
    const vars = Object.fromEntries(Object.entries(s.vars ?? {}).map(([k, v]) => [k, k === 'partition' ? `p${v}` : typeof v === 'number' ? num(v) : v]));
    return s.n === undefined ? t(s.key as Key, vars) : tn(s.key as Parameters<typeof tn>[0], s.n, vars);
  };
  const namesOf = ({ vars = {} }: Sentence) => [vars.partition === undefined ? null : `p${vars.partition}`, vars.topic === undefined ? null : String(vars.topic), vars.id === undefined ? null : `broker ${vars.id}`];
  const given = $derived(data ? giveBody(data, id) : null);
  const give = $derived(onmove && !failed && given && closed(cluster, at) === null ? () => onmove(given as ActionBody) : undefined);
</script>

{#if top}<Indicators testid="broker-replicas-indicators" verdict={top.verdict} {items} />{/if}
{#if poll.status === 'failed'}
  <p class="note bad" role="alert" data-testid="broker-replicas-failed">
    {data ? t('brep.stale', { time: timeOfDay(data.at, true) }) : t('brep.failed')}
    <button type="button" onclick={() => poll.reload()}>{t('brep.retry')}</button>
  </p>
{/if}
{#if at !== undefined && address.dir}<p class="note" data-testid="broker-replicas-dir-past">{t('brep.dirPast')}</p>{/if}

{#if data?.then_missing && address.cmp && data.state !== 'lost'}
  <p class="note" data-testid="compare-missing">
    {t('brep.compare.none')}
    {#if data.oldest_at}
      {@const oldest = data.oldest_at}
      <button type="button" data-testid="broker-replicas-oldest" onclick={() => (picked = { of: compared, then: oldest })}>{t('brep.compare.oldest')} ({timeOfDay(oldest, true)})</button>
    {/if}
  </p>
{/if}

{#if !data}
  {#if poll.status !== 'failed'}<Empty testid="broker-replicas-reading" phrase={t('common.loading')} />{/if}
{:else if data.summary.replicas === 0 && !dir}
  <Card testid="broker-replicas-card">
    <div class="none">
      <svg width="64" height="64" aria-hidden="true"><DrawPicto name="broker" x={0} y={0} size={64} /></svg>
      <Empty testid="broker-replicas-none" phrase={t('brep.empty')} action={give ? { texte: t('brep.give'), testid: 'broker-replicas-give', onclick: give } : undefined} />
    </div>
  </Card>
{:else}
  <ChoiceLine
    name="broker-replicas"
    question={t('brep.by')}
    {axes}
    axe={address.axis}
    onaxe={(v) => router.set({ by: v === 'size' ? null : v })}
    vues={views}
    vue={address.view}
    onvue={(v) => router.set({ as: v === plain ? null : v })}
  />
  <!-- The drawing lays the search beside its title. A search that leaves few topics of a crowd draws them one by one. -->
  {@const drawn = address.view === 'draw' && !!data.topics}
  <Card testid="broker-replicas-card" filtres={filters} onfiltre={(f) => router.set(f === 'dir' ? { dir: null } : { [f]: null, lu: null })} outils={drawn ? undefined : address.view === 'table' ? counted : search} plein={drawn} legende={drawn || address.view === 'time' ? legend : undefined}>
    {#if drawn && sums && isCrowd(shown.length)}
      <Crowd {data} {id} topics={shown} {sums} {address} {search} {old} {valuesAt} {onpick} {opens} />
    {:else if drawn && sums}
      <Drawing {data} {id} topics={shown} {sums} {address} {search} {old} {valuesAt} {onpick} {opens} />
    {:else if address.view === 'time' && data.topics}
      <Time {cluster} {id} {at} {win} {data} topics={shown} {address} {dir} {family} {old} {onpick} {opens} onparts={(on) => router.set({ parts: on ? '1' : null, lu: null })} />
    {:else if isNarrowed(address) && !shown.length}
      <Empty testid="broker-replicas-filtered-out" phrase={t('brep.filteredOut')} />
    {:else if address.view === 'table' && data.topics}
      <Table {data} topics={shown} {address} {family} {old} {onpick} {opens} />
      {#if address.cmp && !data.then_missing && data.state !== 'lost'}
        <p class="events"><a data-go href={href(`/c/${enc(cluster)}/events`, { subject: id, win: SINCE[address.cmp], at: router.query.get('at') })}>{t('brep.compare.events')}</a></p>
      {/if}
    {/if}
  </Card>
{/if}

{#snippet todo()}
  {#each advice?.say ?? [] as s (s.key)}<Named text={sentence(s)} names={namesOf(s)} />{' '}{/each}
  {#if advice?.health !== undefined}<div class="go"><See href={keep(`/c/${enc(cluster)}/b/${advice.health}`, { tab: 'health' })} /></div>{/if}
{/snippet}
{#snippet exported()}
  <ExportButton
    {cluster}
    view={`broker-${id}-replicas`}
    title={t('export.title.list')}
    {at}
    filters={{ q: address.q.trim(), ...(address.family ? { family: address.family } : {}), ...(address.topic ? { topic: address.topic } : {}) }}
    formats={[{ id: 'csv' }, { id: 'json' }]}
    start={(format, stamp) => snapshotJob({ cluster, view: `broker-${id}-replicas`, at: stamp, filters: { broker: id, q: address.q.trim(), family: address.family, topic: address.topic }, format: format as 'csv' | 'json', items: () => exportRows(shown, data!) })}
  />
{/snippet}
{#snippet detail()}
  {#if data}<Detail {data} {broker} {id} {cluster} {at} {address} topics={shown} {onmove} {failed} />{/if}
{/snippet}

{#snippet square(opacity: number, fill: string)}
  <svg width="10" height="12" aria-hidden="true"><rect y="1" width="10" height="10" rx="2" {fill} fill-opacity={opacity} /></svg>
{/snippet}
{#snippet leadSquare()}{@render square(0.85, rackPaint(rack, racks))}{/snippet}
{#snippet copySquare()}{@render square(0.34, rackPaint(rack, racks))}{/snippet}
{#snippet lateSquare()}{@render square(0.85, 'var(--bad)')}{/snippet}
{#snippet depthSign()}{@render square(0.2, rackPaint(rack, racks))}{@render square(0.9, rackPaint(rack, racks))}{/snippet}
{#snippet leadSign()}
  <svg width="24" height="14" aria-hidden="true"><rect x="0.6" y="0.6" width="22.8" height="12.8" rx="4" fill={tint(rackTint(rack, racks), 'chip')} stroke={rackPaint(rack, racks)} /><DrawPicto name="crown" x={6} y={1} size={12} /></svg>
{/snippet}
{#snippet copySign()}
  <svg width="24" height="14" aria-hidden="true"><rect x="0.6" y="0.6" width="22.8" height="12.8" rx="4" fill="var(--surface)" stroke={rackPaint(rack, racks)} /></svg>
{/snippet}
{#snippet hotSign()}<Sign kind="chip" tint="warn" />{/snippet}
{#snippet lateSign()}<Sign kind="stripe-bad" />{/snippet}
{#snippet addingSign()}
  <svg width="24" height="14" aria-hidden="true"><rect x="0.6" y="0.6" width="22.8" height="12.8" rx="4" fill="var(--surface)" stroke="var(--accent)" stroke-width="1.6" stroke-dasharray="3.5 2.5" /></svg>
{/snippet}
{#snippet orphanSign()}<Sign kind="shut" />{/snippet}
{#snippet swatch(color: string)}
  <svg width="24" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="23" height="11" rx="3" fill={color} fill-opacity="0.22" stroke={color} /></svg>
{/snippet}
{#snippet grewSign()}{@render swatch('var(--kept)')}{/snippet}
{#snippet shrankSign()}{@render swatch('var(--mute)')}{/snippet}
{#snippet producedSign()}{@render swatch('var(--series-1)')}{/snippet}
{#snippet missingSign()}
  <svg width="24" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="23" height="11" rx="3" fill="url(#gd-missing)" stroke="var(--border-strong)" /></svg>
{/snippet}
{#snippet widthSign()}<Sign kind="chip" tint={rackTint(rack, racks)} />{/snippet}
{#snippet flowSign()}<Sign kind="ribbon" />{/snippet}
{#snippet downSign()}<span aria-hidden="true">▾</span>{/snippet}

{#snippet counted()}
  {#if data}
    {@const n = shown.reduce((a, x) => a + (family === null || x.family === family ? x.replicas.length : 0), 0)}
    <span class="count">{tn(family === null && isCrowd(shown.length) ? 'brep.table.byFamily' : 'brep.table.byTopic', n, { n: num(n) })}</span>
  {/if}
  {@render search()}
{/snippet}
{#snippet search()}
  <input type="search" value={address.q} placeholder={t('brep.search')} aria-label={t('brep.search')} data-testid="broker-replicas-search" oninput={(e) => router.set({ q: e.currentTarget.value })} />
{/snippet}

<style>
  .note {
    margin: 0 0 var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t2);
  }
  .note.bad {
    border-color: var(--bad);
  }
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    min-height: 100%;
    padding: var(--s5) 0;
  }
  .none :global(.vide) {
    flex: none;
    height: auto;
  }
  /* The one gesture of an empty broker. */
  .none :global(.vide button) {
    border-color: var(--accent);
    background: var(--accent);
    color: var(--surface);
    font-weight: 600;
  }
  .events {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
  }
  .count {
    color: var(--muted);
    font-size: var(--t2);
  }
  input {
    margin-left: auto;
    width: 220px;
    max-width: 100%;
  }
</style>
