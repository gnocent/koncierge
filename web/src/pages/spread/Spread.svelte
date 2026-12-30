<script lang="ts">
  import { provideZoom } from '../../lib/zoomContext';
  import See from '../../components/frame/See.svelte';
  // Physical view › Gaps: which broker does not hold what the others hold? The verdict, the figures and the drawing of the lines are read from
  // `/brokers/lot`.
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import Named from '../../components/frame/Named.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import { api, type BrokerLot, type ConfigGaps, type Versions } from '../../lib/api';
  import { bytes, dateTime, num, pct, shortDate, timeOfDay } from '../../lib/format';
  import type { Etat } from '../../lib/frame.svelte';
  import { tint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { endedAt, span, when as since } from '../../lib/groupSay';
  import { tip } from '../../lib/tip';
  import Icon from '../../components/Icon.svelte';
  import { Poll } from '../../lib/poll.svelte';
  import { Reading } from '../../lib/reading.svelte';
  import { again, openPage } from '../../lib/again.svelte';
  import { pageOf } from '../../lib/objectPage';
  import { enc, router } from '../../lib/router.svelte';
  import { rankClass, rankOf, sinceLine, standingAt, tally } from '../../lib/versions';
  import ByRack, { rackHeight } from './ByRack.svelte';
  import Crowd, { crowdHeight } from './Crowd.svelte';
  import { COLUMNS, advice, blind, moveSaid, columnOf, crowdFacts, faint, isFlow, isShare, counted, measureWord, rackFacts, range, readFacts, underOn, verdictLevel, type Column, type SpreadFacts } from './facts';
  import Detail from './Detail.svelte';
  import Table from './Table.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { snapshotJob } from '../../lib/export';
  import Measure, { measureHeight } from './Measure.svelte';
  import Lines, { heightOf } from './Lines.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // From here the brokers in the norm have to share lines: the drawing of one line a broker would scroll.
  const CROWD = 25;
  const EVERY_MS = 60_000;

  const asked = $derived(router.query.get('as') === 'table');
  const byRack = $derived(router.query.get('by') === 'rack');
  const column = $derived(columnOf(router.query.get('measure')));

  let lot = $state.raw<BrokerLot | null>(null);
  let gaps = $state.raw<ConfigGaps | null>(null);
  let versions = $state.raw<{ v: Versions; now: number } | null>(null);
  const poll = new Poll();
  const gapsPoll = new Poll();
  const versionsPoll = new Poll();
  const crowd = $derived((lot?.brokers?.length ?? 0) >= CROWD);

  let rackLot = $state.raw<BrokerLot | null>(null);
  const rackPoll = new Poll();
  $effect(() => {
    const [c, d, on] = [cluster, at, byRack];
    if (!on) return;
    untrack(() => {
      rackLot = null;
      rackPoll.reset();
      rackPoll.start(async (signal) => {
        const r = await api.brokerLot(c, 'rack', d, signal);
        if (!signal.aborted) rackLot = r;
      }, d === undefined);
    });
    return () => rackPoll.stop();
  });
  const racks = $derived(rackLot ? rackFacts(rackLot) : null);

  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      lot = null;
      gaps = null;
      versions = null;
      poll.reset();
      gapsPoll.reset();
      versionsPoll.reset();
      register(poll);
      poll.start(async (signal) => {
        const r = await api.brokerLot(c, 'broker', d, signal);
        if (!signal.aborted) lot = r;
      }, d === undefined);
      gapsPoll.start(async (signal) => {
        const r = await api.configGaps(c, d, signal);
        if (!signal.aborted) gaps = r;
      }, d === undefined, EVERY_MS);
      versionsPoll.start(async (signal) => {
        const now = d ?? Date.now();
        const v = await api.versions(c, now - EVERY_MS, d === undefined ? 0 : now, signal);
        if (!signal.aborted) versions = { v, now };
      }, d === undefined, EVERY_MS);
    });
    return () => {
      poll.stop();
      gapsPoll.stop();
      versionsPoll.stop();
    };
  });

  const facts = $derived(readFacts(lot, gaps));
  const vsum = $derived(versions ? tally(versions.v, versions.now) : null);

  // Versions mixed or not read are said in the column, with or without a broker in it.
  const apart = $derived(!!vsum && (vsum.mixed || !vsum.versions.length));

  // One block a broker and since when they are mixed, under the detail.
  const blocks = $derived(
    versions && vsum
      ? (versions.v.brokers ?? [])
          .map((b) => {
            const st = standingAt(b, versions!.now);
            return { id: b.broker, kind: st.kind, label: st.kind === 'version' ? st.label : '', cls: st.kind === 'version' ? rankClass(rankOf(vsum, st.label)) : st.kind };
          })
          .sort((a, b) => a.id - b.id)
      : [],
  );

  const say = (m: Column, v: number | undefined) => (v === undefined ? '—' : isShare(m) ? pct(Math.round(v * 100)) : isFlow(m) ? `${bytes(v)}/s` : num(Math.round(v)));
  const name = (m: Column) => t(`spreadScreen.col.${m}`).toLowerCase();

  // The measure drawn alone, with no value at all: no green on it.
  const unseen = $derived(facts && !byRack && !asked && blind(facts, column) ? column : undefined);

  const verdict = $derived.by(() => {
    if (!facts) return null;
    const w = facts.worst;
    if (facts.kind === 'lost') {
      const l = facts.lost[0]!;
      return { niveau: facts.level, nom: l.lost_since ? t('spreadScreen.verdict.lostSince', { id: l.id, time: since(l.lost_since / 1000, (at ?? Date.now()) / 1000) }) : t('spreadScreen.verdict.lost', { id: l.id }), texte: t('spreadScreen.verdict.lostText') };
    }
    if (w) {
      const verb = t(`spreadScreen.verb.${w.measure}`);
      const nothing = faint(w.measure, w.median);
      const nom =
        !nothing && w.cell.times !== undefined && w.cell.times >= 2
          ? t('spreadScreen.verdict.times', { id: w.id, verb, n: num(Math.floor(w.cell.times)) })
          : w.median === 0
            ? t('spreadScreen.verdict.alone', { id: w.id, verb })
            : t('spreadScreen.verdict.full', { id: w.id, what: name(w.measure), v: say(w.measure, w.cell.value) });
      return { niveau: facts.level, nom, texte: t(nothing ? 'spreadScreen.verdict.faint' : 'spreadScreen.verdict.text', { v: w.cell.partial ? t('spreadScreen.floor', { v: say(w.measure, w.cell.value) }) : say(w.measure, w.cell.value), median: say(w.measure, w.median) }) };
    }
    if (facts.kind === 'few') return { niveau: facts.level, nom: t('spreadScreen.verdict.few'), texte: t('spreadScreen.verdict.fewText') };
    const named = [
      ...facts.empty.map((l) => (l.drained_at ? t('spreadScreen.same.drained', { id: l.id, day: shortDate(l.drained_at) }) : t('spreadScreen.same.empty', { id: l.id }))),
      ...facts.under.map((l) => t('spreadScreen.same.under', { id: l.id, what: underOn(l).map(name).join(', ') })),
    ];
    const texte = [
      ...(facts.peers ? [tn(named.length ? 'spreadScreen.verdict.others' : 'spreadScreen.verdict.sameText', facts.peers)] : []),
      ...(facts.unread ? [tn('spreadScreen.unread', facts.unread)] : []),
    ].join(' · ');
    const more = named.length > 3 ? ` ${tn('spreadScreen.same.more', named.length - 3)}` : '';
    if (unseen) return { niveau: 'mute' as const, nom: t('spreadScreen.pill.blind', { what: t(`spreadScreen.col.${unseen}`) }), texte: '' };
    const nom = named.length ? named.slice(0, 3).join(' · ') + more : t(facts.unread ? 'spreadScreen.verdict.sameRead' : 'spreadScreen.verdict.same');
    return { niveau: facts.level, nom: nom.charAt(0).toUpperCase() + nom.slice(1), texte };
  });

  const items = $derived.by<Indicateur[]>(() => {
    if (!facts) return [];
    const out: Indicateur[] = [];
    const w = facts.worst;
    const toBroker = (id: number) => keep(`${base}/spread`, { b: String(id) });
    if (w && facts.kind === 'lost') out.push({ id: 'worst', valeur: t('spreadScreen.fig.broker', { id: w.id }), libelle: `${name(w.measure)} ${say(w.measure, w.cell.value)}`, niveau: 'warn', href: toBroker(w.id), testid: 'spread-ind-worst' });
    if (w && w.share !== undefined) out.push({ id: 'share', valeur: pct(Math.round(w.share * 100)), libelle: t(w.measure === 'bytes_in' ? 'spreadScreen.fig.writes' : 'spreadScreen.fig.reads'), href: toBroker(w.id), testid: 'spread-ind-share' });
    if (w && w.leaders !== undefined && facts.kind !== 'lost') out.push({ id: 'leaders', valeur: tn('spreadScreen.fig.leaders', w.leaders), libelle: t('spreadScreen.fig.takeover'), bulle: t('spreadScreen.fig.takeover.tip'), href: toBroker(w.id), testid: 'spread-ind-leaders' });
    const empty = facts.empty[0];
    if (!empty && crowd && (facts.out || facts.high)) out.push({ id: 'out', valeur: tn('spreadScreen.fig.brokers', facts.out || facts.high), libelle: t(facts.out ? 'spreadScreen.fig.outOf' : 'spreadScreen.fig.overOf', { total: facts.brokers }), ...(facts.out && facts.high ? { bulle: tn('spreadScreen.fig.alsoOver', facts.high) } : {}), niveau: 'warn', href: keep(`${base}/spread`, { as: 'table' }), testid: 'spread-ind-out' });
    if (empty) out.push({ id: 'empty', valeur: t('spreadScreen.fig.broker', { id: empty.id }), libelle: t('spreadScreen.fig.empty'), href: toBroker(empty.id), testid: 'spread-ind-empty' });
    const s = facts.settings;
    const mixed = vsum?.mixed ?? false;
    const version = vsum && !mixed ? vsum.versions[0]?.label : undefined;
    const checks = keep(`${base}/checks`, { control: 'broker_config_differs' });
    if (!s) out.push({ id: 'cfg', valeur: '—', libelle: t('spreadScreen.col.settings'), bulle: t('spreadScreen.fig.noSettings'), indisponible: true, href: checks, testid: 'spread-ind-cfg' });
    else if (s.differ) out.push({ id: 'cfg', valeur: tn('spreadScreen.fig.settings', s.differ), libelle: tn('spreadScreen.fig.differ', s.differ, { total: s.tracked }), niveau: 'warn', href: checks, testid: 'spread-ind-cfg' });
    else out.push({ id: 'cfg', valeur: tn('spreadScreen.fig.settings', s.tracked), libelle: version ? t('spreadScreen.fig.alikeIn', { v: version }) : t('spreadScreen.fig.alike'), href: checks, testid: 'spread-ind-cfg' });
    // The versions are said with the settings when all are alike; else they have their own figure.
    if (vsum && vsum.versions.length && (mixed || s?.differ)) out.push({ id: 'ver', valeur: mixed ? tn('spreadScreen.fig.versions', vsum.versions.length) : vsum.versions[0]!.label, libelle: t('spreadScreen.fig.inService'), niveau: mixed ? 'warn' : 'ok', href: keep(`${base}/versions`), testid: 'spread-ind-ver' });
    return out;
  });

  // The heaviest partition of the broker open, told by its detail.
  let heaviest = $state.raw<{ id: number; topic: string | undefined } | null>(null);
  const moved = $derived.by((): { texte: string; names: (string | undefined)[] } => {
    const to = facts ? advice(facts) : undefined;
    if (!to) return { texte: '', names: [] };
    if (to.kind === 'rebalance') return { texte: t('spreadScreen.advice.rebalance', { id: to.id, empty: to.empty }), names: [`broker ${to.id}`, `broker ${to.empty}`] };
    if (to.kind === 'look') return { texte: t(`spreadScreen.advice.look.${to.measure}`, { id: to.id, v: say(to.measure, to.value) }), names: [`broker ${to.id}`] };
    return moveSaid(to, heaviest?.id === to.id ? heaviest.topic : undefined, t, (v) => say('cpu', v));
  });

  const etat = $derived.by<Etat | undefined>(() => {
    if (!facts || !lot) return undefined;
    // A reading that fails after one that worked leaves the old figures drawn: no green and no advice on them.
    if (poll.status === 'failed') return { niveau: 'mute', texte: t('spreadScreen.pill.old', { time: timeOfDay(lot.at) }), conseils: [] };
    const conseils: NonNullable<Etat['conseils']> = [];
    const w = facts.worst;
    if (w && !facts.lost.length) {
      conseils.push({ texte: '', suite: advised });
    }
    const differs = facts.racks.flatMap((r) => r.lines).find((l) => l.settings.length);
    if (!w && !facts.lost.length && differs) conseils.push({ texte: t('spreadScreen.advice.align', { id: differs.id }) });
    if (facts.racks.some((r) => r.lines.some((l) => COLUMNS.some((m) => l.cells[m]?.partial)))) conseils.push({ texte: t('spreadScreen.advice.partial') });
    for (const l of facts.lost) conseils.push({ texte: t('spreadScreen.advice.lost', { id: l.id }) });
    for (const l of facts.racks.flatMap((r) => r.lines)) {
      if (l.state === 'stale' && l.values_at) conseils.push({ texte: t('spreadScreen.advice.stale', { id: l.id, when: endedAt(l.values_at / 1000, (at ?? Date.now()) / 1000) }) });
      if (l.agent?.state === 'down' && l.agent.since) conseils.push({ texte: t('spreadScreen.advice.silent', { id: l.id, time: since(l.agent.since / 1000, (at ?? Date.now()) / 1000) }) });
    }
    for (const why of new Set(lot.measures.flatMap((m) => (m.why ? [m.why] : [])))) conseils.push({ texte: t(`spreadScreen.why.${why}`) });
    if (!conseils.length && facts.kind === 'same' && facts.level === 'ok') conseils.push({ texte: t('spreadScreen.advice.ok') });
    const texte =
      facts.kind === 'lost' ? tn('spreadScreen.pill.lost', facts.lost.length) : facts.out ? tn('spreadScreen.pill.out', facts.out) : facts.high ? tn('spreadScreen.pill.over', facts.high) : facts.kind === 'few' ? t('spreadScreen.pill.few') : facts.unread ? tn('spreadScreen.unread', facts.unread) : t('spreadScreen.pill.same');
    // At a past date nothing is advised: the broker of then may not be that of now.
    const gras = facts.racks.flatMap((r) => r.lines).flatMap((l) => [`broker ${l.id}`, `Broker ${l.id}`]);
    if (unseen && facts.level === 'ok') return { niveau: 'mute', texte: t('spreadScreen.pill.blind', { what: t(`spreadScreen.col.${unseen}`) }), conseils: at === undefined ? conseils.filter((c) => c.texte !== t('spreadScreen.advice.ok')).map((c) => ({ ...c, gras })) : [] };
    return { niveau: facts.level, texte, conseils: at === undefined ? conseils.map((c) => ({ ...c, gras })) : [] };
  });

  // ── the broker open in the column: `b` in the address
  const openId = $derived.by(() => {
    const raw = router.query.get('b');
    return raw !== null && /^\d+$/.test(raw) ? Number(raw) : null;
  });
  // Without a choice, the broker that is lost, else the one that stands out the most.
  const shownId = $derived(openId ?? facts?.lost[0]?.id ?? facts?.worst?.id);
  const shownLine = $derived(facts?.racks.flatMap((r) => r.lines).find((l) => l.id === shownId));

  // The settings are read again on demand, live only; the map says when they were.
  const reading = new Reading();
  $effect(() => {
    const [c, d] = [cluster, at];
    if (d !== undefined) return;
    return untrack(() => reading.watch(c, d, undefined));
  });
  const config = $derived(at === undefined ? reading.map?.config : undefined);
  let refreshing = $state(false);
  let refreshed = $state<number | null>(null);
  $effect(() => {
    void cluster;
    refreshing = false;
    refreshed = null;
  });
  async function refresh() {
    refreshing = true;
    const r = await api.refresh(cluster).catch(() => null);
    if (r) refreshed = r.at;
    refreshing = false;
  }
  // The note is on the broker of the column; the photo is dated by the reading of the versions.
  let noteHost = $state<HTMLElement>();
  const noted = $derived(at === undefined && shownId !== undefined ? String(shownId) : undefined);
  const photo = () => {
    const r = router.route;
    const when = at ?? versions?.now ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
  // No drawing here narrows to one broker: a second click opens its page, when the menu holds it; Escape and a click in the empty close the choice.
  const gestures = again({ narrow: () => null, widen: () => null, params: ['b'], thing: (id) => `broker:${id}` });
  // A line of a machine stands for one of its brokers: its second click opens the machine it names.
  const pick = (id: number, machine?: string) => {
    const own = machine && router.query.get('b') === String(id) ? pageOf(router.path, router.query, `machine:${machine}`) : null;
    if (own) openPage(own);
    else gestures.pick(String(id));
  };
  provideZoom((id) => gestures.next(String(id), `broker ${id}`));
  const onmeasure = (m: Column) => router.set({ measure: measureWord(m) }, false);

  const crowded = $derived(facts && crowd ? crowdFacts(facts) : null);
  let width = $state(0);
  const bad = $derived(!!facts?.cols.some((c) => facts.racks.some((r) => r.lines.some((l) => l.cells[c.id]?.level === 'bad'))));
  const missing = $derived(!!facts?.racks.some((r) => r.lines.some((l) => l.state !== 'lost' && l.state !== 'fenced' && l.state !== 'empty' && facts.cols.some((c) => !l.cells[c.id]))));
  const legend = $derived.by(() => {
    if (byRack) {
      const signs = [{ signe: usual, texte: t('spreadScreen.sign.racks') }, { signe: over, texte: t('spreadScreen.sign.over') }];
      const has = (out: 'under' | 'bad') => !!racks?.rows.some((r) => COLUMNS.some((m) => (out === 'bad' ? r.cells[m]?.level === 'bad' : r.cells[m]?.out === 'under')));
      if (has('bad')) signs.push({ signe: full, texte: t('spreadScreen.sign.full') });
      if (has('under')) signs.push({ signe: under, texte: t('spreadScreen.sign.under') });
      return signs;
    }
    if (column && facts) {
      const median = facts.cols.find((c) => c.id === column)?.measure?.median;
      const signs = median === undefined ? [] : [{ signe: stripe, texte: t('spreadScreen.sign.median', { v: say(column, median) }) }];
      signs.push({ signe: dot, texte: t('spreadScreen.sign.dot') }, { signe: over, texte: t('spreadScreen.sign.over') });
      if (isShare(column)) signs.push({ signe: full, texte: t('spreadScreen.sign.full') });
      return signs;
    }
    const all: [boolean, Snippet, string][] = [
      [true, stripe, t('spreadScreen.sign.stripe')],
      [true, dot, t('spreadScreen.sign.dot')],
      [true, over, t('spreadScreen.sign.over')],
      [bad, full, t('spreadScreen.sign.full')],
      [true, under, t('spreadScreen.sign.under')],
      [missing, hatched, t('spreadScreen.sign.missing')],
    ];
    return all.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
  });
</script>

{#snippet stripe()}<Sign paint="color-mix(in srgb, var(--muted) 11%, transparent)" />{/snippet}
{#snippet dot()}<Sign kind="dot" />{/snippet}
{#snippet over()}<Sign paint={tint('warn', 'chip')} />{/snippet}
{#snippet full()}<Sign paint={tint('bad', 'chip')} />{/snippet}
{#snippet under()}<Sign paint={tint('plain', 'chip')} />{/snippet}
{#snippet hatched()}<Sign kind="missing" />{/snippet}
{#snippet usual()}<Sign kind="estimate" />{/snippet}

{#snippet advised()}
  <Named text={moved.texte} names={moved.names} />
{/snippet}

{#snippet side()}
  {#if facts && shownLine}
    {#key shownLine.id}
      <!-- The table has no empty to touch: the choice is closed by its cross. -->
      <Detail {facts} line={shownLine} {gaps} {cluster} {base} {at} {keep} {say} ontop={(id, topic) => (heaviest = { id, topic })} onclose={openId !== undefined && openId !== null ? gestures.close : undefined} />
    {/key}
  {/if}
  {#if apart && vsum && versions}
    <div class="vers" data-testid="spread-versions">
      {#if vsum.mixed}<h5>{t('phys.spread.ver.title')}</h5>{/if}
      <div class="strip" data-testid="spread-versions-strip">
        {#each blocks as b (b.id)}
          <i class="blk {b.cls}" data-broker={b.id} data-version={b.label} use:tip={t('phys.spread.ver.broker', { id: b.id, state: b.label || b.kind })}></i>
        {/each}
      </div>
      <p data-testid="spread-versions-line">{vsum.versions.length ? `${t('phys.spread.ver.mixed', { parts: vsum.versions.map((x) => `${x.n} × ${x.label}`).join(', ') })} ${sinceLine(vsum, versions.now, versions.v.upgrade)}` : t('phys.spread.ver.unread')}</p>
      <See href={keep(`${base}/versions`)} testid="spread-versions-link" />
    </div>
  {/if}
{/snippet}


{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="spread-photo" />{/if}
  {#if noted}{#key noted}<ObjectActs {cluster} object={{ kind: 'broker', name: noted }} host={noteHost} />{/key}{/if}
  {#if facts && lot}
    <ExportButton
      {cluster}
      view="broker-gaps"
      title={t('export.title.list')}
      {at}
      filters={{}}
      formats={[{ id: 'csv' }, { id: 'json' }]}
      start={(format, stamp) => snapshotJob({ cluster, view: 'broker-gaps', at: stamp, filters: {}, format: format as 'csv' | 'json', items: () => facts.racks.flatMap((r) => r.lines).map((l) => ({ broker: l.id, rack: l.rack, machine: l.machine, state: l.state, ...Object.fromEntries(COLUMNS.flatMap((m) => { const of = range(counted(facts.racks.flatMap((r) => r.lines), m)); const v = l.cells[m]?.value; return [[m, v ?? null], [`${m}_gap`, of?.mean && v !== undefined && l.state === 'ok' ? v / of.mean - 1 : null]]; })), ...Object.fromEntries((['bytes_in', 'bytes_out'] as const).map((m) => [`${m}_estimated`, l.cells[m]?.estimated ?? false])), settings_differ: facts.settings && l.state !== 'lost' && l.state !== 'fenced' ? l.settings.join(' ') : null })) })}
    />
  {/if}
{/snippet}

{#snippet actions()}
  {#if config}
    {@const readAt = t('config.readAt', { date: dateTime(refreshed ?? config.at) })}
    <!-- The date of the reading is said by the bubble: the header holds the gesture alone. -->
    <span use:tip={`${readAt}\n${t('config.pace', { every: span(config.every_ms / 1000), advice: span(config.advice_ms / 1000) })}`} data-testid="config-state" class="reread">
      <button type="button" class="act" disabled={refreshing} onclick={refresh} data-testid="config-refresh"><Icon name="replay" size={16} /> {t(refreshing ? 'config.refreshing' : 'spreadScreen.refresh')}</button>
    </span>
  {/if}
{/snippet}

<svelte:window onkeydown={gestures.escape} />

<Screen id={screenId} {fil} {etat} droite={shownLine || apart ? side : undefined} droiteSansTitre conseilsEnTete tient {actions} pied={facts ? foot : undefined} voies={shownLine ? undefined : [{ href: keep(base), testid: 'spread-on-map' }]}>
    {@render banners?.()}
    <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
    {#if verdict}<div class="figures" bind:clientWidth={width}><Indicators testid="spread-indicators" verdict={{ ...verdict, niveau: verdictLevel(verdict.niveau as SpreadFacts['level'], poll.status === 'failed') }} {items} /></div>{/if}
    {#if poll.status === 'failed' && facts}<p class="banner warn" role="alert">{t('panel.failed', { msg: poll.message })} <button type="button" onclick={() => poll.reload()} data-testid="spread-retry">{t('lagtrend.state.retry')}</button></p>{/if}
    {#if byRack && racks && rackPoll.status === 'failed'}<p class="banner warn">{t('panel.failed', { msg: rackPoll.message })}</p>{/if}
    {#if facts}
      <ChoiceLine
        name="spread-by"
        question={t('spreadScreen.question')}
        axes={[
          { value: 'broker', text: t('spreadScreen.by.broker'), tag: String(facts.brokers), testid: 'spread-by-broker' },
          { value: 'rack', text: t('spreadScreen.by.rack'), tag: String(facts.racks.length), testid: 'spread-by-rack' },
        ]}
        axe={byRack ? 'rack' : 'broker'}
        onaxe={(v) => router.set({ by: v === 'rack' ? 'rack' : null, measure: null }, false)}
        vues={[
          { forme: 'drawing', id: 'bars', testid: 'spread-view-bars' },
          { forme: 'table', id: 'table', testid: 'spread-view-table' },
        ]}
        vue={asked ? 'table' : 'bars'}
        onvue={(id) => router.set({ as: id === 'table' ? 'table' : null }, false)}
      />
    {/if}
    <Card testid="spread" plein legende={facts && !asked ? legend : undefined}>
      {#if !facts && poll.status === 'failed'}
        <Empty testid="spread-failed" phrase={t('spreadScreen.failed', { msg: poll.message })} action={{ texte: t('lagtrend.state.retry'), testid: 'spread-retry', onclick: () => poll.reload() }} />
      {:else if byRack && !racks && rackPoll.status === 'failed'}
        <Empty testid="spread-failed" phrase={t('spreadScreen.failed', { msg: rackPoll.message })} action={{ texte: t('lagtrend.state.retry'), testid: 'spread-retry', onclick: () => rackPoll.reload() }} />
      {:else if !facts || (byRack && !racks)}
        <Empty testid="spread-loading" phrase={t('spreadScreen.reading')} />
      {:else if asked}
        <Table {facts} racks={byRack ? racks : null} {say} openId={shownId} onpick={pick} />
      {:else}
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="sheet" onclick={gestures.outside}>
          <DrawDefs />
          {#if byRack && racks}
            <DrawBox label={t('spreadScreen.drawRacks')} minH={rackHeight(racks.rows.length)}>
              {#snippet children(w, h)}
                <ByRack facts={racks} {w} {h} {say} rackHref={(rack) => keep(`${base}/rack/${enc(rack)}`)} />
              {/snippet}
            </DrawBox>
          {:else if column}
            <DrawBox label={t('spreadScreen.drawMeasure', { what: t(`spreadScreen.col.${column}`) })} minH={measureHeight(facts, crowd)}>
              {#snippet children(w, h)}
                <Measure {facts} {column} {crowd} {w} {h} {openId} {say} onpick={pick} />
              {/snippet}
            </DrawBox>
          {:else if crowded}
            <DrawBox label={t('spreadScreen.draw')} minH={crowdHeight(crowded)}>
              {#snippet children(w, h)}
                <Crowd {facts} racks={crowded} {w} {h} {openId} {say} onpick={pick} {onmeasure} />
              {/snippet}
            </DrawBox>
          {:else}
            <DrawBox label={t('spreadScreen.draw')} minH={heightOf(facts)}>
              {#snippet children(w, h)}
                <Lines {facts} {w} {h} {openId} {say} onpick={pick} {onmeasure} />
              {/snippet}
            </DrawBox>
          {/if}
        </div>
      {/if}
    </Card>
</Screen>

<style>
  .sheet {
    display: contents;
  }
  .reread {
    display: inline-flex;
    align-self: center;
  }
  .vers h5 {
    margin: var(--s3) 0 var(--s2);
    font-size: var(--t2);
  }
  .vers p {
    margin: var(--s2) 0 0;
    font-size: var(--t2);
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .blk {
    width: 14px;
    height: 14px;
    border-radius: var(--r1);
    border: 1px solid var(--border);
  }
  .blk.r0 {
    background: color-mix(in srgb, var(--role-moving) 35%, var(--panel));
  }
  .blk.r1 {
    background: color-mix(in srgb, var(--role-follower) 45%, var(--panel));
  }
  .blk.r2 {
    background: color-mix(in srgb, var(--role-leader) 35%, var(--panel));
  }
  .blk.r3 {
    background: color-mix(in srgb, var(--role-out) 30%, var(--panel));
  }
  .blk.down {
    background: var(--role-out-pattern);
    border-color: var(--role-out);
  }
  .blk.unread {
    border: 1px dashed var(--muted);
  }
</style>
