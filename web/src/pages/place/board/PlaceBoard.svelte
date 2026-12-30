<script lang="ts">
  import { room as measured } from '../../../lib/room';
  import Around from '../../../components/frame/Around.svelte';
  import type { Way } from '../../../lib/ways';
  // The page of a rack or of a machine: its Description (what it holds and what its stop would cost), its Activity and
  // the Health of a machine share this frame.
  import Absent from '../../../components/Absent.svelte';
  import { absentState } from '../../../lib/absent';
  import { wholeSize } from '../../through/bands';
  import { untrack, type Snippet } from 'svelte';
  import ActionBar, { type ActionItem } from '../../../components/frame/ActionBar.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur } from '../../../components/frame/Indicators.svelte';
  import Named from '../../../components/frame/Named.svelte';
  import PanelTabs from '../../../components/frame/PanelTabs.svelte';
  import Screen from '../../../components/frame/Screen.svelte';
  import Icon from '../../../components/Icon.svelte';
  import PhotoButton from '../../../components/compose/PhotoButton.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import ObjectActs from '../../../components/ObjectActs.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { screenPhoto } from '../../../lib/photoObjects';
  import type { Exposure } from '../../../lib/api/home';
  import { dateTime, num, sinceClock } from '../../../lib/format';
  import { span } from '../../../lib/groupSay';
  import { escapes, inVoid, placePath, pressOn } from '../../../lib/zoomOn';
  import { menuOuvert } from '../../../lib/menu';
  import { tip } from '../../../lib/tip';
  import { clusters } from '../../../lib/clusters.svelte';
  import { t, tn, tnk, type Key } from '../../../lib/i18n';
  import { formatSim, parseSim } from '../../../lib/reading.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { unitFoot } from '../../../lib/unitFoot.svelte';
  import Detail from '../map/Detail.svelte';
  import WriteCommand from '../map/WriteCommand.svelte';
  import { writeEtat, writeOld } from '../map/writeSide';
  import Sim from '../map/Sim.svelte';
  import { simSubject, simTop, topicsHit } from '../map/sim';
  import Drawing from '../machine/Drawing.svelte';
  import type { MachineRoom } from '../machine/disks';
  import { electionDue, objectEtat, type AdviceGesture } from '../../../lib/objectAdvice';
  import { prefs } from '../../../lib/prefs.svelte';
  import MachineHealth from '../../health/machine/Machine.svelte';
  import { issueTitle } from '../../../lib/issues';
  import { placeBrokers } from '../../../lib/placeFil';
  import { groupsHref } from '../../../lib/topology';
  import type { PlaceProps } from '../screen';
  import { closed } from '../../../lib/actions';
  import { placeIssues } from '../../../lib/placeState';
  import { addressPatch, AXES, readAddress, type BoardAxis, type Read, letGo } from './address';
  import Through from '../../through/Through.svelte';
  import Aside from './Aside.svelte';
  import { boardAxes } from './axes';
  import { axisTag, writeTop } from '../../../lib/writes/said';
  import { facts as factsOf } from './facts';
  import { lossLines, staleIn } from './loss';
  import Loss from './Loss.svelte';
  import Floor from '../rack/Floor.svelte';
  import { rackTint, TINTS } from '../../../lib/groupDraw';
  import type { Box } from './plan';
  import Plan from './Plan.svelte';
  import { adviceHref, placeGestures, placeOf, placeTopline, type PlaceKind } from './placeTop';
  import { BoardReading } from './read.svelte';
  import { pending, gesturesOpen, wholeCluster } from '../map/top';

  let props: PlaceProps & { kind: PlaceKind; name: string } = $props();

  // The health of a machine and the Activity take the frame of this screen, the Description is drawn here.
  const asked = $derived(router.query.get('sim') || router.query.get('focus') ? '' : router.query.get('pane'));
  const healthPane = $derived(asked === 'health' && props.kind === 'machine');
  const activity = $derived(!healthPane && (asked === 'activity' || asked === 'health'));
  const address = $derived(readAddress(router.query, props.kind));
  const axis = $derived(address.by);
  const unit = $derived(address.unit);
  const board = new BoardReading();

  $effect(() => {
    const [c, d, win, by, withAgents] = [props.cluster, props.at, router.query.get('win'), axis, agents];
    return untrack(() => board.watch(c, d, { win, axis: by, agents: withAgents }));
  });
  $effect(() => {
    return untrack(() => {
      props.register(props.reading.poll);
      props.register(board.poll);
      props.onreading?.(props.reading);
      return () => props.onreading?.(null);
    });
  });
  $effect(() => {
    if (healthPane || activity) return;
    return unitFoot.declare({ options: [{ value: 'bytes', text: t('pb.unit.bytes') }, { value: 'msgs', text: t('pb.unit.msgs') }], value: unit });
  });

  // When the settings of the brokers were last read and how often: the gaps themselves are on their own screen.
  const config = $derived(props.at === undefined ? board.map?.config : undefined);

  const facts = $derived(board.map && factsOf(board.map, board.lot, clusters.diskTarget(props.cluster)));
  const place = $derived(facts ? placeOf(facts, props.kind, props.name) : undefined);
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const exposureOf = $derived((props.at === undefined ? board.exposure : null)?.[props.kind === 'rack' ? 'racks' : 'machines'].find((e) => e.name === props.name));
  // As on the map: the problems of the whole cluster, the rates not read again, and a map of another date.
  const behind = $derived(!!board.map && board.date !== props.at);
  const whole = $derived.by(() => {
    const { quorum, incomplete } = wholeCluster(board.issues?.items ?? []);
    return { quorum: quorum ? issueTitle(quorum) : undefined, incomplete: incomplete ? issueTitle(incomplete) : undefined, ratesOld: board.lotFailed ? { at: board.lotAt } : undefined };
  });
  // The server judges the place once: the same pill and the same advice on every tab. A map of another date says nothing of it.
  const object = $derived(behind ? undefined : (props.kind === 'rack' ? board.map?.racks : board.map?.racks.flatMap((r) => r.machines))?.find((o) => o.name === props.name));
  const judged = $derived(facts && board.map ? placeTopline({ now: props.at ?? Date.now(), facts, kind: props.kind, name: props.name, counts: board.map.counts, loss: exposureOf, state: object?.state?.level, ...whole, words }) : null);
  // On the axis Write the head says how long a write takes in the cluster.
  const writing = $derived(axis === 'write' && !behind ? writeOld(board.writes ? writeTop(board.writes, words, place?.brokers.map((b) => b.id)) : null, board.writesFailed, board.writesAt, words) : null);
  const top = $derived(writing ?? (judged && behind ? pending(judged, words.t) : judged));

  // A stop played, from the bar of this page: its exposure comes with the common reading, as on the map.
  const sim = $derived(parseSim(router.query.get('sim')));
  const exposure = $derived(sim && props.reading.exposure?.scope === sim.scope && props.reading.exposure.name === sim.name ? props.reading.exposure : null);
  const played = $derived(exposure ? simTop(exposure, simSubject(exposure, words.t), words, props.at !== undefined, staleIn(facts?.brokers ?? [], exposure.brokers)) : null);
  const leave = () => router.set({ sim: null }, false);
  function onkeydown(e: KeyboardEvent) {
    if (!escapes(e) || menuOuvert()) return;
    if (sim) return leave();
    if (chosen) return close();
    // What the Activity has chosen or opened (a topic, a group, a family) is let go of first.
    const off = letGo(router.query);
    if (off) return router.set(off, false);
    // One level up, from the description only: from a machine to its rack, from a rack to the cluster.
    if (activity || healthPane) return;
    const rack = props.kind === 'machine' ? place?.rack : undefined;
    router.go(props.keep(rack ? `${props.base}/rack/${enc(rack)}` : props.base));
  }

  // A click in the empty of the Activity or the Health takes the choice back; the scale of a frieze is not the empty.
  const onempty = (e: Event) => router.query.get('lu') && !(e.target as Element).closest('tr, [role="slider"]') && inVoid(e) && router.set({ lu: null });

  let agentState = $state<'ok' | 'mute' | 'none' | null>(null);

  // The foot of the column, the same everywhere: the map, then the photo, the note and the export of what is read.
  let noteHost = $state<HTMLElement>();
  const takePhoto = () => screenPhoto(props.cluster, '', t(props.kind === 'rack' ? 'zoom.rack' : 'zoom.machine', { name: props.name }), board.map!.at, top!.verdict, top!.items);
  const exportMap = (_as: Format, when: number) => snapshotJob({ cluster: props.cluster, view: 'map', at: when, filters: {}, format: 'json', items: () => props.reading.map });

  const HREFS: Record<string, () => string> = {
    'summary-produced': () => props.keep(`${props.base}/flow`),
    'summary-read': () => props.keep(`${props.base}/flow`),
  };
  const items = $derived<Indicateur[]>(top?.items.map((i) => ({ ...i, href: HREFS[i.testid]?.() })) ?? []);
  const severe = $derived(!!place && !!board.issues?.items?.some((i) => i.severity === 'severe' && (i.focus?.rack === props.name || i.focus?.brokers?.some((id) => place.brokers.some((b) => b.id === id)))));
  const gestures = $derived(place && facts && !behind ? placeGestures(placeIssues(board.issues?.items ?? [], { scope: props.kind, name: props.name }, facts.brokers).own, gesturesOpen(closed(props.cluster, props.at) === null, whole.quorum), words) : {});
  const elect = (g: AdviceGesture) => (g.do === 'elect' && gesturesOpen(closed(props.cluster, props.at) === null, whole.quorum) ? () => router.go(props.keep(props.base, { act: 'leaders' })) : undefined);
  const writeSaid = $derived(axis === 'write' && board.writes && !behind && !sim && !exposure && props.at === undefined && place ? writeEtat(board.writes, words, place.brokers.map((b) => b.id), (id) => (gesturesOpen(closed(props.cluster, props.at) === null, whole.quorum) ? () => router.go(props.keep(props.base, { act: 'rebalance', avoid: String(id) })) : undefined), command, { batches: props.keep(`${props.base}/org`, { tab: 'topics', by: 'batches' }) }) : null);
  const etat = $derived.by(() => {
    if (!top) return undefined;
    const said = objectEtat(object ?? {}, props.kind, {
      href: (to) => adviceHref(to, props.base, props.keep),
      gesture: elect,
      notices: behind && props.at === undefined ? [{ texte: t('pb.notReadYet') }] : [],
      tr: { t, tn, num, since: (ms) => sinceClock(ms, props.at ?? board.map!.at), lang: prefs.lang },
    });
    const conseils = (said.conseils ?? []).map((c, i) => (i === 0 && c.texteTestid?.startsWith('advice-') ? { ...c, texteTestid: 'board-advice' } : c));
    // « Elect the leaders » keeps its way when the two graver pieces of advice leave it out.
    const run = gestures.leaders && electionDue(object?.advice) ? elect({ do: 'elect' }) : undefined;
    if (run) conseils.push({ texte: gestures.leaders!, action: { texte: t('pb.act.leaders'), run }, testid: 'issue-leaders-link' });
    conseils.unshift(...(writeSaid?.conseils ?? []));
    const rien = writeSaid && !conseils.length && writeSaid.rien ? { rien: writeSaid.rien } : {};
    if (!conseils.length && writeSaid?.calme) conseils.push(writeSaid.calme);
    if (object?.state) return { ...said, ...rien, conseils };
    const niveau = severe && !behind ? ('bad' as const) : top.verdict.niveau === 'note' ? ('ok' as const) : top.verdict.niveau;
    return { ...said, ...rien, niveau, texte: t(`pb.state.${niveau}` as Key), conseils };
  });

  const agents = $derived(!!clusters.byId(props.cluster)?.agents);
  // The brokers of the place, for its Activity.
  const inPlace = $derived(board.map?.racks.flatMap((r) => r.machines.filter((m) => (props.kind === 'rack' ? r.name : m.name) === props.name).flatMap((m) => m.brokers)).map((b) => ({ id: b.id, total: wholeSize(b), lost: !!b.lost, leaders: b.leaders })) ?? []);
  const hrefOfBroker = (id: number) => props.keep(`${props.base}/b/${id}`, { at: props.at === undefined ? undefined : String(props.at), win: router.query.get('win') ?? undefined });
  const placeWays = $derived({
    leaders: board.map?.racks.reduce((s, r) => s + r.machines.reduce((n, m) => n + m.brokers.reduce((k, b) => k + b.leaders, 0), 0), 0) ?? 0,
    broker: hrefOfBroker,
    machine: (name: string) => props.keep(`${props.base}/m/${enc(name)}`, { pane: 'activity' }),
    exchanges: props.keep(props.base, { by: 'exchanges' }),
    groups: groupsHref(props.keep, props.base, { broker: inPlace.map((b) => b.id) }),
  });
  let thruSide = $state.raw<Snippet | undefined>(undefined);
  let thruWays = $state.raw<Way[]>([]);
  let thruFoot = $state.raw<Snippet | undefined>(undefined);
  // The exchanges are those between racks: the map alone shows them.
  const axes = $derived(boardAxes(AXES.filter((a) => a !== 'exchanges'), place?.brokers ?? null, board.grids, agents, facts?.compared, axisTag(board.writes)));
  const onaxis = (v: string) => router.set(addressPatch({ ...address, by: v as BoardAxis }));

  const at = $derived(`${props.base}/${props.kind === 'rack' ? 'rack' : 'm'}/${enc(props.name)}`);
  const panes = $derived(
    (props.kind === 'machine' ? (['map', 'activity', 'health'] as const) : (['map', 'activity'] as const)).map((id) => ({ id, titre: t(`phys.zoom.pane.${id}` as Key), href: props.keep(at, { pane: id === 'map' ? undefined : id }), testid: `${props.kind}-pane-${id}` })),
  );
  const actions = $derived<ActionItem[]>(
    place && !place.lost ? [{ id: 'sim', libelle: t('sim.stop'), onclick: () => router.set({ sim: formatSim({ scope: props.kind, name: props.name }), focus: null }, false), testid: 'sim-this', icone: 'bolt' }] : [],
  );

  // The health of the machine: what it reads of the map and of the problems, and the column it brings.
  const hasMachine = $derived(board.map?.racks.flatMap((r) => r.machines).find((m) => m.name === props.name));
  const cause = $derived.by(() => {
    const kind = hasMachine?.level?.cause;
    if (!healthPane || !kind || !board.map) return null;
    const own = placeIssues(board.issues?.items ?? [], { scope: 'machine', name: props.name }, placeBrokers(board.map)).own.find((i) => i.kind === kind);
    return own ? issueTitle(own, props.at) : null;
  });
  const ways = $derived.by(() => {
    const ids = (hasMachine?.brokers ?? []).map((b) => b.id);
    const map = props.keep(props.base);
    const points = (board.issues?.items ?? []).filter((i) => (i.severity === 'warn' || i.severity === 'severe') && i.focus?.brokers?.some((id) => ids.includes(id))).length;
    return { map, points: { n: points, href: map }, groups: groupsHref(props.keep, props.base, { broker: ids }), replicas: (id: number) => props.keep(`${props.base}/b/${id}`, { tab: 'replicas' }) };
  });
  let column = $state.raw<{ todo: string; names?: string[]; droite: Snippet; voies: Way[]; pied: Snippet; stale?: string } | null>(null);
  const own = $derived(healthPane ? column : null);
  const gone = $derived(!!facts && !place);
  const shownState = $derived.by(() => {
    if (gone) return absentState(props.keep(props.base));
    if (!own || !etat) return etat;
    // An old reading of the machine says neither that it is well nor that there is nothing to do.
    const common = own.stale !== undefined && !object?.advice?.length ? [] : (etat.conseils ?? []);
    const conseils = [...common, ...(own.todo ? [{ texte: '', suite: healthAdvised }] : [])];
    if (own.stale === undefined) return { ...etat, conseils };
    return { ...etat, ...(etat.niveau === 'ok' ? { niveau: 'mute' as const, texte: own.stale } : {}), conseils, rien: t('csheet.side.stale') };
  });

  let room = $state({ w: 0, h: 0 });
  // A broker or a machine of the drawing, when the address asks for it; a second click gives the column of the place back.
  const chosen = $derived.by(() => {
    const lu = address.lu;
    if (!lu || !place) return null;
    const there = lu.kind === 'broker' ? place.brokers.some((b) => String(b.id) === lu.name) : lu.kind === 'machine' && place.brokers.some((b) => b.machine === lu.name);
    return there ? lu : null;
  });
  const keyOf = (r: Read) => `${r.kind}:${r.name}`;
  const here = $derived({ kind: props.kind, name: props.name });
  const open = $derived(chosen && placePath(here, chosen) !== null ? chosen : null);
  const close = () => router.set(addressPatch({ ...address, lu: null }));
  const choose = (lu: Read) => {
    const path = placePath(here, lu);
    const act = pressOn(keyOf(lu), chosen && keyOf(chosen), path);
    if (act === 'choose') router.set(addressPatch({ ...address, lu }));
    // The page of a broker is another screen: only the date and the window go along.
    else if (act === 'filter') router.go(props.keep(`${props.base}${path}`, lu.kind === 'broker' ? {} : Object.fromEntries([...router.query].filter(([k]) => !['lu', 'sim', 'pane'].includes(k)))));
  };
  // The column of the place itself draws its own box of ways out, with « Vue physique » in it.
  const aside = $derived(!activity && !healthPane && !exposure && !chosen && !!board.map);
  // The other ways of the column, that the box of its object takes in.
  const others = $derived<Way[]>([...(activity ? thruWays : []), { href: props.keep(props.base), testid: 'board-to-map' }]);
  const hosts = $derived(props.kind === 'rack' ? board.map?.racks.filter((r) => r.name === props.name).flatMap((r) => r.machines.map((m) => m.name)) : undefined);
  const around = $derived({ kind: props.kind as 'rack' | 'machine', name: props.name, ids: inPlace.map((b) => b.id), hosts });
  // The sizes of the window at which `Screen` holds in it.
  const view = $state({ w: 0, h: 0 });
  const held = $derived(view.w >= 1101 && view.h >= 700);
</script>

{#snippet healthAdvised()}
  <span data-testid="machine-health-advice"><Named text={own?.todo ?? ''} names={own?.names} /></span>
{/snippet}

{#snippet title()}
  <h1><Icon name={props.kind} size={20} /> {t(props.kind === 'rack' ? 'zoom.rack' : 'zoom.machine', { name: props.name })}</h1>
{/snippet}

{#snippet tabs()}
  <PanelTabs items={panes} courant={healthPane ? 'health' : activity ? 'activity' : 'map'} />
{/snippet}

{#snippet bar()}
  <ActionBar items={actions} />
{/snippet}

{#snippet loss(e: Exposure)}
  <Loss machine={props.kind === 'machine'} lines={lossLines({ scope: props.kind, e, exposed: topicsHit(e)?.n ?? 0, exposedText: topicsHit(e)?.text, here: true, unread: staleIn(facts?.brokers ?? [], e.brokers), words })} />
{/snippet}

{#snippet disks(room: MachineRoom)}
  {#if facts}<Drawing cluster={props.cluster} at={props.at} name={props.name} {facts} {room} healthHref={(id: number) => props.keep(`${props.base}/b/${id}`, { tab: 'health' })} machineHealth={props.keep(at, { pane: 'health' })} onhost={(a: 'ok' | 'mute' | 'none') => (agentState = a)} />{/if}
{/snippet}

{#snippet floor(boxes: (Box & { id: number })[])}
  <Floor cluster={props.cluster} base={props.base} at={props.at} keep={props.keep} rack={props.name} {boxes} colour={TINTS[rackTint(props.name, facts?.racks.map((r) => r.name) ?? [])]} />
{/snippet}

{#snippet read()}
  {#if config}
    {@const said = t('config.readAt', { date: dateTime(config.at) })}
    <a data-testid="config-state" href={props.keep(`${props.base}/spread`)} use:tip={`${said}\n${t('config.pace', { every: span(config.every_ms / 1000), advice: span(config.advice_ms / 1000) })}`}>{said} ↗</a>
  {/if}
{/snippet}

{#snippet side()}
  {#if exposure && facts && !activity && !healthPane}
    <Sim {exposure} {facts} keep={props.keep} base={props.base} onleave={leave} />
  {:else if chosen && facts && !activity && !healthPane}
    <Detail read={chosen} {facts} {board} {unit} {axis} writes={behind ? null : board.writes} keep={props.keep} base={props.base} extra={others} onclose={close} />
  {:else if facts && board.map}
    <Aside cluster={props.cluster} base={props.base} at={props.at} keep={props.keep} kind={props.kind} name={props.name} map={board.map} {facts} issues={board.issues?.items ?? []} all={address.all} {loss} lost={board.lost} kept={board} />
  {/if}
{/snippet}

{#snippet command()}<WriteCommand command={writeSaid?.command} />{/snippet}

{#snippet foot()}
  {#if top && board.map}<PhotoButton photo={takePhoto} title={props.name} object={{ cluster: props.cluster, name: props.name }} testid="cluster-photo" />{/if}
  {#if props.at === undefined}<ObjectActs cluster={props.cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />{/if}
  {#if activity}{@render thruFoot?.()}{:else if props.reading.map}<ExportButton cluster={props.cluster} view="map" title={t('export.title.map')} at={props.at} filters={{}} formats={[{ id: 'json' }]} start={exportMap} />{/if}
{/snippet}

<svelte:window bind:innerWidth={view.w} bind:innerHeight={view.h} {onkeydown} />

<Screen id={props.kind} fil={props.fil} etat={shownState} titre={title} volets={gone ? undefined : tabs} actions={gone ? undefined : bar} tient droite={gone ? undefined : own ? own.droite : activity ? thruSide : place ? side : undefined} droiteSansTitre  pied={gone ? undefined : own ? own.pied : place ? foot : undefined} conseilsEnTete={gone || (own ? true : !!place)}>
  {#snippet liens()}
    {#if !gone && place && !aside && (own || activity || !chosen)}<Around cluster={props.cluster} target={around} keep={props.keep} at={props.at} titled testids={{ groupsTestid: 'board-groups' }} extra={own ? own.voies : others} />{/if}
  {/snippet}
  <div bind:this={noteHost} data-testid="note-host"></div>
  {@render props.banners?.()}
  {#if !facts}
    <div class="state panel">
      {#if props.reading.poll.status === 'nodata'}
        <Empty testid="no-data" picto={props.kind === 'rack' ? 'rack' : 'host'} phrase={t('panel.noData')}>
          {#snippet exemple()}<p class="muted">{t('panel.noDataHelp')}</p>{/snippet}
        </Empty>
      {:else if board.poll.status === 'failed'}
        <strong>{t('common.error', { msg: board.poll.message })}</strong>
      {:else if board.poll.status === 'waiting'}
        <strong class="loading" data-testid="first-reading">{t('panel.firstReading')}</strong>
        <p class="muted">{t('panel.firstReadingHelp')}</p>
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    </div>
  {:else if !place}
    <Absent testid="place-unknown" live={t(props.kind === 'rack' ? 'absent.rack' : 'absent.machine', { name: props.name })} past={t(props.kind === 'rack' ? 'zoom.unknownRack' : 'zoom.unknownMachine', { name: props.name })} list={props.keep(props.base)} />
  {:else if healthPane}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="void" onclick={onempty}>
    <MachineHealth name={props.name} brokers={hasMachine?.brokers ?? []} agent={agents} cluster={props.cluster} at={props.at} win={router.query.get('win')} level={hasMachine?.level} {cause} hrefOf={hrefOfBroker} {ways} bind:column />
    </div>
  {:else if activity}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="void" onclick={onempty}>
    <Through cluster={props.cluster} scope={props.kind} name={props.name} at={props.at} win={router.query.get('win')} place={inPlace} {placeWays} healthHref={props.kind === 'machine' ? props.keep(at, { pane: 'health' }) : undefined} onside={(s) => (thruSide = s)} onfoot={(s) => (thruFoot = s)} onways={(w) => (thruWays = w)} />
    </div>
  {:else}
    {#if played}<div data-testid="sim-verdict"><Indicators items={played.items} verdict={played.verdict} testid="summary-band" /></div>
    {:else if top}<div><Indicators {items} verdict={top.verdict} testid="summary-band" /></div>{/if}
    <ChoiceLine name="board" question={t('pb.see')} {axes} axe={axis} onaxe={onaxis} />
    <Card testid="board-card" plein apres={config ? read : undefined}>
      <div class="room" data-anchor="map" {@attach measured((w, h) => { room.w = w; room.h = h; })}>
        {#if room.w}
          <div class="drawn">
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="void" onclick={(e) => chosen && inVoid(e) && close()}>
              <Plan {facts} now={props.at ?? Date.now()} grids={board.grids} exposure={props.at === undefined ? board.exposure : null} {unit} {axis} disks={board.disks} win={router.query.get('win') ?? '24h'} q="" width={room.w} height={Math.max(room.h, props.kind === 'machine' && room.w < 560 ? 790 : held ? 400 : props.kind === 'machine' ? 530 : 460)} {chosen} {open} verdict={undefined} writes={behind ? null : board.writes} only={props.kind === 'rack' ? props.name : place.rack} onchoose={choose} machine={props.kind === 'machine' ? props.name : undefined} agent={agentState ? t(`pb.machine.agent.${agentState}` as Key) : undefined} inside={disks} under={props.kind === 'rack' ? floor : undefined} />
            </div>
          </div>
        {/if}
      </div>
    </Card>
  {/if}
</Screen>

<style>
  .void {
    display: contents;
  }
  .room {
    position: relative;
    height: 100%;
    min-height: 460px;
  }
  /* Where the screen holds in the window, the drawing follows the height it is given. */
  @media (min-width: 1101px) and (min-height: 700px) {
    .room {
      min-height: 400px;
    }
  }
  .drawn {
    position: absolute;
    inset: 0;
    overflow: auto;
  }
</style>
