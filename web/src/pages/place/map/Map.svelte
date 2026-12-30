<script lang="ts">
  import { room as measured } from '../../../lib/room';
  import type { Way } from '../../../lib/ways';
  // The map of a cluster: its racks and its brokers.
  import { silentSources } from '../../../lib/collection';
  import { untrack } from 'svelte';
  import ActionBar, { type ActionItem } from '../../../components/frame/ActionBar.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import PhotoButton from '../../../components/compose/PhotoButton.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import ObjectActs from '../../../components/ObjectActs.svelte';
  import RestartReady from '../../../components/versions/RestartReady.svelte';
  import Indicators, { type Indicateur } from '../../../components/frame/Indicators.svelte';
  import Screen from '../../../components/frame/Screen.svelte';
  import PlacementAction from '../../../components/PlacementAction.svelte';
  import { closed } from '../../../lib/actions';
  import { escapes, inVoid, placePath, pressOn } from '../../../lib/zoomOn';
  import { menuOuvert } from '../../../lib/menu';
  import { clusters } from '../../../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { screenPhoto } from '../../../lib/photoObjects';
  import { num, sinceClock } from '../../../lib/format';
  import { t, tn, tnk, type Key } from '../../../lib/i18n';
  import { exchangeCriteres } from '../../../lib/criteres';
  import { href, router } from '../../../lib/router.svelte';
  import { unitFoot } from '../../../lib/unitFoot.svelte';
  import { addressPatch, AXES, readAddress, type BoardAxis, type BoardView, type Read } from '../board/address';
  import { boardAxes } from '../board/axes';
  import { axisTag, writeTop } from '../../../lib/writes/said';
  import { facts as factsOf } from '../board/facts';
  import Plan from '../board/Plan.svelte';
  import { BoardReading } from '../board/read.svelte';
  import { canStop, staleIn } from '../board/loss';
  import { unreadSaid } from '../board/placeTop';
  import { messagesNow, messagesUnread } from '../board/tiles';
  import type { PlaceProps } from '../screen';
  import Detail from './Detail.svelte';
  import WriteCommand from './WriteCommand.svelte';
  import { writeEtat, writeOld } from './writeSide';
  import Problems from './Problems.svelte';
  import Sim from './Sim.svelte';
  import { simSubject, simTop } from './sim';
  import { adviceHref } from '../board/placeTop';
  import { objectEtat, type AdviceGesture } from '../../../lib/objectAdvice';
  import type { Judged } from '../../../lib/api/advice';
  import { prefs } from '../../../lib/prefs.svelte';
  import { api, type ActionBody } from '../../../lib/api';
  import IssuesPanel from '../../../components/IssuesPanel.svelte';
  import { health as konciergeHealth } from '../../../lib/health.svelte';
  import { ageText, originBubble } from '../../../lib/healthText';
  import { link } from '../../../lib/links';
  import { homeState } from '../../../lib/physique/state';
  import { preparedPlan } from '../../../lib/plan.svelte';
  import { issueTitle, mapFocus } from '../../../lib/issues';
  import { formatSim, parseSim } from '../../../lib/reading.svelte';
  import ExchangeDetail from './ExchangeDetail.svelte';
  import Exchanges from './Exchanges.svelte';
  import { pickedOf } from './exchanges';
  import Table from './Table.svelte';
  import Time from './Time.svelte';
  import { fitted, pending, elsewhereOf, gesturesOpen, readOnMap, severeDisks, wholeCluster } from './top';

  let props: PlaceProps = $props();

  const address = $derived(readAddress(router.query, 'map'));
  const unit = $derived(address.unit);
  // Copies and exchanges are not followed over time: the rate stands for them there.
  const still = (a: BoardAxis) => a === 'replication' || a === 'exchanges';
  const axis = $derived(address.as === 'time' && still(address.by) ? 'flow' : address.by);
  const board = new BoardReading();

  $effect(() => {
    const [c, d, win, by, withAgents] = [props.cluster, props.at, router.query.get('win'), axis, agents];
    return untrack(() => board.watch(c, d, { win, axis: by, agents: withAgents }));
  });
  // The frame reads the banners and the way back from the common reading, and is told of both polls.
  $effect(() => {
    return untrack(() => {
      props.register(props.reading.poll);
      props.register(board.poll);
      props.onreading?.(props.reading);
      return () => props.onreading?.(null);
    });
  });
  $effect(() => {
    return unitFoot.declare({ options: [{ value: 'bytes', text: t('pb.unit.bytes') }, { value: 'msgs', text: t('pb.unit.msgs') }], value: unit });
  });

  const facts = $derived(board.map && factsOf(board.map, board.lot, clusters.diskTarget(props.cluster)));

  const gone = $derived(facts?.brokers.filter((b) => b.lost).map((b) => b.id));
  // What a stop would cost is an advice of now: not given at a past date.
  const exposed = $derived(props.at === undefined ? board.exposure : null);
  let lineWidth = $state(0);
  let room = $state({ w: 0, h: 0 });
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const live = $derived(facts?.brokers.filter((b) => !b.lost).map((b) => b.id) ?? []);
  const whole = $derived(wholeCluster(board.issues?.items ?? []));
  // The map stays drawn while that of another date is read: nothing of it is said under this date.
  const behind = $derived(!!board.map && board.date !== props.at);
  const ratesOld = $derived(board.lotFailed ? { at: board.lotAt } : undefined);
  const calm = $derived(!!board.map?.racks.length && board.map.racks.every((r) => r.state?.level === 'ok' && r.machines.every((m) => m.state?.level === 'ok')));
  const judged = $derived(facts && board.map ? fitted({ now: props.at ?? Date.now(), calm, ratesOld, facts, counts: board.map.counts, technical: board.map.technical, groupsStopped: board.map.groups_stopped, clusterRates: board.map.rates, messages: messagesNow(board.grids, 'messages_in', gone), unit, messagesRead: messagesNow(board.grids, 'messages_out', gone), messagesMissing: messagesUnread(board.grids, 'messages_in', live), messagesReadMissing: messagesUnread(board.grids, 'messages_out', live), quorum: whole.quorum && issueTitle(whole.quorum), incomplete: whole.incomplete && issueTitle(whole.incomplete), disksSevere: severeDisks(board.issues?.items ?? []), words }, lineWidth) : null);
  // On the axis Write the head says how long a write takes; a map of another date is not said under this one.
  const writing = $derived(axis === 'write' && !behind ? writeOld(board.writes ? writeTop(board.writes, words) : null, board.writesFailed, board.writesAt, words) : null);
  const top = $derived(writing ?? (judged && behind ? pending(judged, words.t) : judged));
  // A stop played: its exposure comes with the common reading, which reads `sim` from the address.
  const sim = $derived(parseSim(router.query.get('sim')));
  const exposure = $derived(sim && props.reading.exposure?.scope === sim.scope && props.reading.exposure.name === sim.name ? props.reading.exposure : null);
  const played = $derived(exposure ? simTop(exposure, simSubject(exposure, words.t), words, props.at !== undefined, staleIn(facts?.brokers ?? [], exposure.brokers)) : null);
  const leave = () => router.set({ sim: null }, false);
  const focusId = $derived(router.query.get('focus'));
  const issue = $derived(board.issues?.items?.find((i) => i.id === focusId));
  // A problem that names no broker (a consumer group, a rule) lights nothing: the map stays as it is, never pale all over.
  const lit = $derived.by(() => {
    const named = !sim && issue && board.map ? mapFocus(issue.focus, board.map).brokers : null;
    return named?.size ? named : null;
  });

  // The broker the map speaks of (the absent one, else that of the verdict): its advice as its own page says it, read once a minute and live only.
  let served = $state.raw<{ id: number; broker: Judged } | null>(null);
  const about = $derived(gone?.[0] ?? top?.about);
  $effect(() => {
    const [c, id, live] = [props.cluster, about, props.at === undefined];
    if (id === undefined || !live) return;
    const read = () => api.broker(c, id, undefined, undefined, false).then((r) => (served = { id, broker: r }), () => {});
    void read();
    const timer = setInterval(read, 60_000);
    return () => clearInterval(timer);
  });
  // The form opens on the map; a move of one partition has none here: its broker prepares it.
  const gesture = (g: AdviceGesture) => {
    if (shut !== null || whole.quorum) return undefined;
    if (g.do === 'elect') return () => (acting = 'leaders');
    if (g.do !== 'give') return undefined;
    return () => {
      initial = { kind: 'placement.rebalance', avoid: facts?.brokers.filter((b) => b.id !== g.broker && !b.lost).map((b) => b.id) };
      acting = 'rebalance';
    };
  };
  const ofBroker = $derived.by(() => {
    if (props.at !== undefined || behind || sim || !served || served.id !== about || !served.broker.advice?.length || (ratesOld && top?.verdict.nom === t('pb.ratesNotRead'))) return [];
    const to = (x: Parameters<typeof adviceHref>[0]) => adviceHref(x, props.base, props.keep);
    const said = objectEtat(served.broker, 'broker', { href: to, gesture, tr: { t, tn, num, since: (ms) => sinceClock(ms, board.map!.at), lang: prefs.lang } }).conseils ?? [];
    const cause = served.broker.advice.find((a) => a.code === 'issue')?.kind;
    const issue = board.issues?.items?.find((i) => i.kind === cause);
    return readOnMap(said, to({ to: 'map' }) ?? '', cause, {
      issue: issue && { href: props.keep(props.base, { focus: issue.id }), name: issueTitle(issue) },
      replicas: props.keep(`${props.base}/b/${served.id}`, { tab: 'replicas' }),
      generic: t('oadv.issue'),
      words: { issue: t('pb.advice.issue'), uneven: t('pb.advice.uneven', { id: served.id }) },
    });
  });
  const advice = $derived.by(() => {
    // No advice on a past date: it would be read as one of now.
    if (props.at !== undefined) return null;
    if (behind) return t('pb.notReadYet');
    // A stop asked and not read gives no advice of the cluster in its place.
    if (sim && !exposure) return props.reading.exposureFailed ? t('pb.advice.simUnknown') : null;
    if (exposure) {
      const stop = canStop(exposure);
      if (stop === 'unknown') return t('pb.advice.simUnknown');
      const unread = stop === 'yes' && facts ? unreadSaid(facts.brokers.filter((b) => exposure.brokers.includes(b.id)), exposure.scope, words.tn) : null;
      if (unread) return unread;
      if (stop === 'yes') return exposure.offline_before ? t('pb.advice.simNoMore') : t(`pb.advice.simSafe.${exposure.scope}` as Key);
      return exposure.offline_added || exposure.under_min_isr_added ? t(`pb.advice.simKeep.${exposure.scope}` as Key) : t('pb.advice.simQuorum');
    }
    return null;
  });

  // With nothing asked: the absent broker, else that of the verdict, else the one that takes the most.
  const first = $derived.by(() => {
    if (!facts) return null;
    const b = facts.brokers.find((x) => x.lost)?.id ?? about ?? (axis === 'write' && !behind ? board.writes?.cause?.broker : undefined) ?? [...facts.brokers].sort((x, y) => (y.cells.bytes_in?.value ?? 0) - (x.cells.bytes_in?.value ?? 0))[0]?.id;
    return b === undefined ? null : ({ kind: 'broker', name: String(b) } as Read);
  });
  let listed = $state(false);
  // Under an object on the right in place of the list of the problems.
  const elsewhere = $derived(elsewhereOf(board.issues?.items ?? [], board.issues?.operations?.length ?? 0, behind));
  // What the column does not list: a line that opens the problems.
  const elsewhereWay = $derived<Way[]>([{
    icon: 'bell',
    name: t('pb.elsewhere.points'),
    more: t('pb.elsewhere'),
    under: elsewhere.map((e) => ({ text: tnk(`pb.elsewhere.${e.key}`, e.n, { n: e.n }), tone: e.key === 'severe' ? ('bad' as const) : e.key === 'warn' ? ('warn' as const) : undefined })),
    onclick: () => list(),
    testid: 'board-elsewhere',
  }]);

  const HREFS: Record<string, () => string> = {
    'summary-topics': () => props.keep(`${props.base}/org`, { tab: 'topics' }),
    'summary-groups': () => props.keep(`${props.base}/org`, { tab: 'groups' }),
    'summary-produced': () => props.keep(`${props.base}/flow`),
    'summary-read': () => props.keep(`${props.base}/flow`),
    'summary-storage': () => props.keep(`${props.base}/spread`, { measure: 'disk' }),
  };
  const items = $derived<Indicateur[]>(top?.items.map((i) => { const href = HREFS[i.testid]?.(); return { ...i, href, valeur: i.indisponible || !href ? i.valeur : `${i.valeur} ↗` }; }) ?? []);
  // The brokers, machines and racks an advice may cite.
  const cited = $derived((facts?.brokers ?? []).flatMap((b) => [`broker ${b.id}`, `Broker ${b.id}`, b.machine, b.rack]));
  // « Que faire ? » of the axis Write: an advice of now, never of a past date.
  const moveOf = (id: number) => (shut !== null || whole.quorum ? undefined : () => { initial = { kind: 'placement.rebalance', avoid: [id] }; acting = 'rebalance'; });
  const writeSaid = $derived(axis === 'write' && board.writes && !behind && !sim && !exposure && props.at === undefined ? writeEtat(board.writes, words, live, moveOf, command, { batches: props.keep(`${props.base}/org`, { tab: 'topics', by: 'batches' }) }) : null);
  const etat = $derived.by(() => {
    if (!top) return undefined;
    const niveau = top.verdict.niveau === 'note' ? ('ok' as const) : top.verdict.niveau;
    // Judged calm: the reasons, when both are known.
    // The broker spoken of was not judged: said, rather than that there is no advice.
    const unjudged = served !== null && served.id === about && served.broker.advice === undefined;
    const rien = unjudged ? t('oadv.unjudged') : niveau === 'ok' && about === undefined && board.map?.counts.under_replicated === 0 ? t('pb.advice.calm') : undefined;
    const said = [...(writeSaid?.conseils ?? []), ...(advice ? [{ texte: advice, gras: cited }] : []), ...ofBroker, ...origin];
    return { niveau, texte: t(`pb.state.${niveau}` as Key), rien: writeSaid && !writeSaid.conseils.length && writeSaid.rien ? writeSaid.rien : rien, conseils: said.length ? said : writeSaid?.calme ? [writeSaid.calme] : [] };
  });

  // What the figures come from when it is not normal (late, silent brokers, silent agents), each with the way to Koncierge's own health.
  const origin = $derived.by(() => {
    if (props.at !== undefined || behind) return [];
    const cl = konciergeHealth.data?.clusters.find((c) => c.id === props.cluster);
    const cells = cl?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets' || x.source === 'agents') && (x.level === 'warn' || x.level === 'bad')) ?? [];
    if (!cl || !cells.length) return [];
    const late = silentSources(cells).filter((c) => c.age_ms > 0);
    const cellOf: Record<string, (typeof cells)[number] | undefined> = {
      'phys-home-stale': late[0],
      'phys-home-mute': cells.find((c) => c.muted?.length),
      'phys-home-agents': cells.find((c) => c.source === 'agents'),
    };
    const said = homeState(
      { past: false, empty: false, first: false, bad: 0, warn: 0, stale: late.length ? { age: ageText(Math.max(...late.map((c) => c.age_ms))) } : undefined, mute: [...new Set(cells.flatMap((c) => c.muted ?? []))].sort((a, b) => a - b), brokers: board.map?.counts.brokers ?? 0, agents: cells.some((c) => c.source === 'agents') },
      (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)),
    );
    const bulle = originBubble(cl.cells.filter((c) => c.level === 'warn' || c.level === 'bad').map((cell) => ({ cl, cell })));
    let linked = 0;
    return (said.conseils ?? []).flatMap((c) => {
      const cell = cellOf[c.texteTestid ?? ''];
      return cell ? [{ ...c, bulle, href: href('/koncierge/health', { cluster: props.cluster, source: cell.source }), testid: linked++ ? `phys-home-origin-link-${cell.source}` : 'phys-home-origin-link' }] : [];
    });
  });

  const agents = $derived(!!clusters.byId(props.cluster)?.agents);
  const onaxis = (v: string) => router.set(addressPatch({ ...address, by: v as BoardAxis }));
  const onview = (v: string) => router.set(addressPatch({ ...address, as: v as BoardView }));
  const axes = $derived(boardAxes(AXES, facts?.brokers ?? null, board.grids, agents, facts?.compared, axisTag(board.writes)).map((a) => (address.as === 'time' && still(a.value) ? { ...a, tag: undefined, off: true, why: t('pb.axis.noTime') } : a)));
  const views = $derived([
    { forme: 'drawing' as const, id: 'drawing', testid: 'board-view-drawing' },
    { forme: 'time' as const, id: 'time', testid: 'board-view-time' },
    { forme: 'table' as const, id: 'table', testid: 'board-view-table' },
  ]);

  const shut = $derived(closed(props.cluster, props.at));
  let acting = $state<'rebalance' | 'leaders' | null>(null);
  // A plan of the assistant on the whole cluster: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  $effect(() => {
    void props.cluster;
    return () => ([acting, initial] = [null, undefined]);
  });
  preparedPlan(
    () => props.cluster,
    (kind, body) => {
      if (!(kind === 'placement.rebalance' || (kind === 'placement.leaders' && !body.topic))) return false;
      initial = body;
      acting = kind === 'placement.rebalance' ? 'rebalance' : 'leaders';
      return true;
    },
  );
  // A link of the home or of a problem opens the election of the preferred leaders. The address is consumed: closing the
  // form does not open it again, and at a past date it does not wait behind the date.
  $effect(() => {
    if (router.query.get('act') !== 'leaders') return;
    untrack(() => {
      if (props.at === undefined) acting = 'leaders';
      router.set({ act: null });
    });
  });
  // The address asks to prepare the move of a broker (from the page of a rack or of a machine): the form opens on the map.
  $effect(() => {
    if (router.query.get('act') !== 'rebalance') return;
    const avoid = Number(router.query.get('avoid'));
    untrack(() => {
      if (props.at === undefined && Number.isInteger(avoid)) [initial, acting] = [{ kind: 'placement.rebalance', avoid: [avoid] }, 'rebalance'];
      router.set({ act: null, avoid: null });
    });
  });
  const toggle = (kind: 'rebalance' | 'leaders') => () => ([initial, acting] = [undefined, acting === kind ? null : kind]);
  // « Restart? » of a machine, asked on its detail; the simulation of a broker, chosen from the bar.
  let ready = $state<string | null>(null);
  let picking = $state(false);
  $effect(() => {
    void [props.cluster, props.at, sim];
    return () => ([ready, picking] = [null, false]);
  });
  const up = $derived(facts?.brokers.filter((b) => !b.lost).map((b) => b.id) ?? []);
  const simulate = (id: number) => router.set({ sim: formatSim({ scope: 'broker', name: String(id) }), focus: null }, false);

  let noteHost = $state<HTMLElement>();
  const takePhoto = () => screenPhoto(props.cluster, '', t('phys.title.racks'), board.map!.at, top!.verdict, top!.items);
  const exportMap = (_as: Format, when: number) => snapshotJob({ cluster: props.cluster, view: 'map', at: when, filters: {}, format: 'json', items: () => props.reading.map });

  const actions = $derived<ActionItem[]>([
    ...(facts && !sim ? [{ id: 'sim-open', libelle: t('phys.home.sim.open'), presse: picking, onclick: () => (picking = !picking), testid: 'sim-open', icone: 'bolt' }] : []),
    ...(gesturesOpen(shut === null, whole.quorum)
      ? [
          { id: 'rebalance', libelle: t('action.rebalance'), presse: acting === 'rebalance', onclick: toggle('rebalance'), testid: 'cluster-rebalance-action', icone: 'balance' },
          { id: 'leaders', libelle: t('pb.act.leaders'), presse: acting === 'leaders', onclick: toggle('leaders'), testid: 'cluster-leaders-action', icone: 'crown' },
        ]
      : []),
  ]);
  // What the address asks for, when the map holds it; a second click on it closes the column.
  const chosen = $derived.by(() => {
    if (sim) return { kind: sim.scope, name: sim.name } as Read;
    if (focusId || (listed && !address.lu) || pickedOf(xlu)) return null;
    const lu = address.lu;
    if (!lu || !facts) return first;
    const there = lu.kind === 'broker' ? facts.brokers.some((b) => String(b.id) === lu.name) : lu.kind === 'machine' ? facts.machines.some((m) => m.name === lu.name) : facts.racks.some((r) => r.name === lu.name);
    return there ? lu : first;
  });
  // A family, a topic or a consumer group chosen on the exchanges: its own column.
  const xlu = $derived(axis === 'exchanges' && address.as === 'drawing' && !sim && !focusId ? router.query.get('lu') : null);
  const keyOf = (r: Read) => `${r.kind}:${r.name}`;
  // Chosen by the person: the default of the column is not.
  const own = $derived(address.lu && !listed && !sim && !focusId ? address.lu : null);
  const open = $derived(own && placePath(null, own) !== null ? own : null);
  const choose = (lu: Read) => {
    const path = placePath(null, lu);
    const act = pressOn(keyOf(lu), own && keyOf(own), path);
    if (act === 'filter') {
      // The page of a broker is another screen: `by`, `as` and `unit` of this one mean nothing there; only the date and the window go.
      const kept = lu.kind === 'broker' ? {} : Object.fromEntries([...router.query].filter(([k]) => !['lu', 'focus', 'sim', 'q', 'hl'].includes(k)));
      return router.go(props.keep(`${props.base}${path}`, kept));
    }
    if (act === 'none') return;
    listed = false;
    router.set({ ...addressPatch({ ...address, lu }), focus: null, sim: null });
  };
  // The assistant points at the problems: the column lists them in place of the chosen object.
  $effect(() => {
    if (router.query.get('hl') === 'problems') listed = true;
  });
  const list = () => {
    listed = true;
    router.set(addressPatch({ ...address, lu: null }));
  };
  const onkeydown = (e: KeyboardEvent) => {
    if (!escapes(e) || menuOuvert()) return;
    if (sim) leave();
    else if (focusId) router.set({ focus: null });
    else if (own) list();
    else return;
    // One Escape takes one thing back: the drawing inside leaves this one.
    e.preventDefault();
  };
</script>

{#snippet command()}<WriteCommand command={writeSaid?.command} />{/snippet}

{#snippet bar()}
  <ActionBar items={actions}>
    {#if shut === 'past'}<p class="muted past" data-testid="actions-past">{t('action.past')}</p>{/if}
  </ActionBar>
{/snippet}

{#snippet find(brokers: number)}
  {#if brokers > 14}
    <input class="find" type="search" data-testid="board-find" placeholder={t('pb.crowd.find')} aria-label={t('pb.crowd.find')} value={address.q} oninput={(e) => router.set(addressPatch({ ...address, q: e.currentTarget.value }))} />
  {/if}
{/snippet}

{#snippet side()}
  {#if behind}
    <p class="muted">{t('pb.notReadYet')}</p>
  {:else if exposure && facts}
    <Sim {exposure} {facts} keep={props.keep} base={props.base} onleave={leave} />
  {:else if pickedOf(xlu) && facts}
    <ExchangeDetail cluster={props.cluster} lu={xlu!} {unit} at={props.at} keep={props.keep} onclose={() => router.set({ lu: null })} />
  {:else if chosen && facts && !sim}
    <Detail read={chosen} {facts} {board} {unit} {axis} writes={behind ? null : board.writes} at={props.at} keep={props.keep} base={props.base} {ready} onready={(name) => (ready = ready === name ? null : name)} extra={own && elsewhere.length ? elsewhereWay.map((w) => ({ ...w, name: t('pb.elsewhere.own'), more: undefined })) : undefined} onclose={own ? list : undefined} />
  {:else}
    <div data-anchor="problems"><Problems issues={board.issues} selected={focusId} keep={props.keep} base={props.base} cluster={props.cluster} past={props.at !== undefined} canElect={shut === null} onselect={(id) => router.set({ focus: id })} /></div>
  {/if}
{/snippet}

<svelte:window {onkeydown} />

{#snippet foot()}
  {#if top && board.map}<PhotoButton photo={takePhoto} title={t('phys.title.racks')} object={{ cluster: props.cluster, name: t('phys.title.racks') }} testid="cluster-photo" />{/if}
  {#if props.at === undefined}<ObjectActs cluster={props.cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />{/if}
  {#if props.reading.map}<ExportButton cluster={props.cluster} view="map" title={t('export.title.map')} at={props.at} filters={{}} formats={[{ id: 'json' }]} start={exportMap} />{/if}
{/snippet}

  <Screen id="brokers" criteres={axis === 'exchanges' ? exchangeCriteres(router.query) : []} fil={props.fil} {etat} actions={bar} tient droite={facts ? side : undefined} pied={facts ? foot : undefined} voies={chosen && !own && !sim && elsewhere.length ? elsewhereWay : undefined} droiteSansTitre>
    {@render props.banners?.()}
    {#if shut === null && acting}
      {#key acting}<PlacementAction cluster={props.cluster} kind={acting} {initial} onclose={() => ([acting, initial] = [null, undefined])} />{/key}
    {/if}
    <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
    {#if picking && !sim}
      <div class="pick" role="group" aria-label={t('phys.home.sim.pick')} data-testid="sim-pick">
        {#each up as id (id)}<button type="button" class="act" onclick={() => simulate(id)} data-testid={`sim-pick-${id}`}>{t('phys.home.sim.broker', { id })}</button>{/each}
      </div>
    {/if}
    {#if ready && props.at === undefined}
      {#key ready}<RestartReady cluster={props.cluster} unit={{ machine: ready }} onclose={() => (ready = null)} />{/key}
    {/if}
    <div class="line" bind:clientWidth={lineWidth}>
      {#if played}<div data-testid="sim-verdict"><Indicators items={played.items} verdict={played.verdict} testid="summary-band" /></div>
      {:else if top}<Indicators {items} verdict={top.verdict} testid="summary-band" />{/if}
    </div>
    <ChoiceLine
      name="board"
      question={t('pb.see')}
      {axes}
      axe={axis}
      onaxe={onaxis}
      vues={views}
      vue={address.as}
      onvue={onview}
    />
    <Card testid="board-card" plein>
      <div class="room" data-anchor="map" {@attach measured((w, h) => { room.w = w; room.h = h; })}>
        {#if !facts}
          <div class="state" data-testid={props.reading.poll.status === 'nodata' ? 'no-data' : undefined}>
            {#if props.reading.poll.status === 'nodata'}
              <strong>{t('panel.noData')}</strong>
              <p class="muted">{t('panel.noDataHelp')}</p>
            {:else if board.poll.status === 'failed'}
              <strong>{t('common.error', { msg: board.poll.message })}</strong>
            {:else if board.poll.status === 'waiting'}
              <strong class="loading" data-testid="first-reading">{t('panel.firstReading')}</strong>
              <p class="muted">{t('panel.firstReadingHelp')}</p>
              {#if props.reading.early?.items?.length}
                <div data-testid="early-issues">
                  <IssuesPanel waiting issues={props.reading.early} selected={null} base={props.base} {link} keep={props.keep} onselect={() => {}} ongroup={() => {}} onstopped={() => {}} />
                </div>
              {/if}
            {:else}
              <p class="muted loading">{t('common.loading')}</p>
            {/if}
          </div>
        {:else if facts && room.w && address.as === 'table'}
          <div class="drawn">
            <Table exposure={exposed} {facts} {board} {unit} {axis} writes={behind ? null : board.writes} {chosen} {open} onchoose={choose} />
          </div>
        {:else if facts && room.w && axis === 'exchanges'}
          <div class="drawn">
            <Exchanges cluster={props.cluster} at={props.at} {unit} {facts} width={room.w} height={Math.max(room.h, 460)} onchoose={(kind, name) => choose({ kind, name })} />
          </div>
        {:else if facts && room.w && address.as === 'time'}
          {@render find(facts.brokers.length)}
          <div class="drawn">
            {#if board.grids}
              <Time cluster={props.cluster} at={props.at} writes={axis === 'write' ? board.writes : null} {facts} grids={board.grids} {unit} {axis} disks={board.disks} q={address.q} width={room.w} height={Math.max(room.h, 460)} {chosen} {open} onchoose={choose} />
            {:else}
              <p class="muted wait">{t('pb.time.loading')}</p>
            {/if}
          </div>
        {:else if facts && room.w}
          {@render find(facts.brokers.length)}
          <div class="drawn">
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="void" onclick={(e) => own && inVoid(e) && list()}>
              <Plan {facts} now={props.at ?? Date.now()} grids={board.grids} exposure={exposed} {unit} {axis} disks={board.disks} win={router.query.get('win') ?? '24h'} q={address.q} width={room.w} height={room.w < 600 ? facts.racks.length * 420 : Math.max(room.h, 460)} {chosen} {open} {lit} stopped={exposure ? new Set(exposure.brokers) : null} verdict={top?.about} writes={behind ? null : board.writes} onchoose={choose} />
            </div>
          </div>
        {/if}
      </div>
    </Card>
  </Screen>

<style>
  .void {
    display: contents;
  }
  /* Empty, the host of the note would still take a gap of the column and push the figures down. */
  .note-host:empty {
    display: none;
  }
  .pick {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .room {
    position: relative;
    height: 100%;
    min-height: 460px;
  }
  .wait {
    padding: var(--s3);
  }
  .find {
    position: absolute;
    top: 8px;
    right: 14px;
    z-index: 1;
    width: min(260px, 40%);
  }
  .state {
    padding: var(--s4);
  }
  .drawn {
    position: absolute;
    inset: 0;
    overflow: auto;
  }
  @media (max-width: 599px) {
    .drawn {
      position: static;
    }
  }
</style>
