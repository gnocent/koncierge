<script lang="ts">
  // Physical view › Versions: where do the versions stand, and what can come next? Read from the collection and the base by the route
  // `versions`; the screen writes nothing.
  import { provideZoom } from '../../lib/zoomContext';
  import { untrack, type Snippet } from 'svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawMark from '../../components/group/draw/DrawMark.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { api, type ClusterFeature, type ClusterMap, type Versions } from '../../lib/api';
  import { copyText } from '../../lib/clipboard';
  import { snapshotJob, type Format } from '../../lib/export';
  import { duration, num, shortDate, timeOfDay } from '../../lib/format';
  import { endedAt, when } from '../../lib/groupSay';
  import type { Etat } from '../../lib/frame.svelte';
  import { t, tk, tn, tnk, type Key } from '../../lib/i18n';
  import { versionsState } from '../../lib/physique/state';
  import { versionsFacts as stateFacts } from '../../lib/physique/versions';
  import { LIVE_MS, Poll } from '../../lib/poll.svelte';
  import { again } from '../../lib/again.svelte';
  import { router } from '../../lib/router.svelte';
  import { compareLabels, tally } from '../../lib/versionsPure';
  import { adviceOf, checks, climbFacts, finalizeCommand, gateFacts, tableRows, versionsFacts, type Mark } from './facts';
  import Climb, { climbHeight, climbUnder } from './Climb.svelte';
  import ClimbCrowd, { crowdHeight, crowdLayout } from './ClimbCrowd.svelte';
  import Detail from './Detail.svelte';
  import Features from './Features.svelte';
  import History from './History.svelte';
  import Gate, { GATE_H } from './Gate.svelte';
  import Next from './Next.svelte';
  import Same, { CROWD, sameHeight } from './Same.svelte';
  import Table from './Table.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at?: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const EVERY_MS = 60_000;
  // A climb is read from far enough for the period of the page not to cut it.
  const RECALL_MS = 30 * 86_400_000;

  // The former addresses open the drawing; `view=table` is the table.
  const tabled = $derived(router.query.get('as') === 'table' || router.query.get('view') === 'table');
  const timed = $derived(router.query.get('as') === 'time');
  const locked = $derived(router.query.get('lock') === '1');
  const lock = () => router.set({ lock: locked ? null : '1', b: null });
  $effect(() => {
    if (router.query.get('view') === null && router.query.get('features') === null) return;
    const as = tabled ? 'table' : null;
    untrack(() => router.set({ as, view: null, features: null }));
  });

  type Quorum = { leader_id: number; voters: number[] | null };
  type Seen = { under?: number; quorum: Quorum | null; features: ClusterFeature[] | null; away?: number };
  let read = $state.raw<{ cluster: string; at: number | undefined; v: Versions; now: number } | null>(null);
  let seen = $state.raw<({ cluster: string; at: number | undefined } & Seen) | null>(null);
  const poll = new Poll();
  const seenPoll = new Poll();
  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const v = await api.versions(c, to - RECALL_MS, d === undefined ? 0 : to, signal);
        if (!signal.aborted) read = { cluster: c, at: d, v, now: to };
      }, true, LIVE_MS);
      // The features, the copies, the quorum and the leaders away: once a minute. What does not answer stays unread.
      seenPoll.start(async (signal) => {
        const [s, a] = await Promise.all([api.features(c, d, signal).catch(() => null), d === undefined ? api.leadershipAway(c, signal).catch(() => null) : null]);
        const more = s as { counts?: { under_replicated?: number }; quorum?: Quorum } | null;
        if (!signal.aborted)
          seen = { cluster: c, at: d, features: s ? s.features : null, quorum: more?.quorum ?? null, under: more?.counts?.under_replicated, ...(a && !a.unknown ? { away: a.away_leaders } : {}) };
      }, d === undefined, EVERY_MS);
    });
    return () => {
      poll.stop();
      seenPoll.stop();
    };
  });
  const shown = $derived(read && read.cluster === cluster && read.at === at ? read : null);
  const extra = $derived(seen && seen.cluster === cluster && seen.at === at ? seen : null);
  const facts = $derived(shown ? versionsFacts(shown.v, shown.now) : null);
  const climb = $derived(shown && facts?.kind === 'climb' ? climbFacts(shown.v, shown.now) : null);
  // Under ZooKeeper there is no quorum of the metadata to read.
  const points = $derived(facts ? checks(facts, { under: extra?.under, quorum: !!extra?.quorum || shown?.v.nexts_why === 'zookeeper' }) : null);

  // The cluster that does not answer and has no reading: said, with the last contact the home screen shows.
  let lastContact = $state<number | undefined>(undefined);
  const unreadable = $derived(poll.status === 'waiting');
  $effect(() => {
    const c = cluster;
    if (!unreadable) return;
    const ctrl = new AbortController();
    api
      .fleet({ q: c }, ctrl.signal)
      .then((f) => {
        const x = f.items?.find((i) => i.id === c);
        if (!ctrl.signal.aborted) lastContact = x?.state === 'unreachable' ? x.last_contact : undefined;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  // « à 01:57 » and « depuis 23:25 » on the day of the view, with the date before it.
  const viewed = () => (shown?.now ?? Date.now()) / 1000;
  const since = (ms: number) => when(ms / 1000, viewed());
  const ended = (ms: number) => endedAt(ms / 1000, viewed());
  const fmt = { at: ended, since, age: duration };
  const say = (key: string, params?: Record<string, string | number>, n?: number) => (n === undefined ? t(key as Key, params) : tnk(key, n, params));
  const etat = $derived.by<Etat | undefined>(() => {
    if (!shown || !facts) return unreadable ? versionsState(stateFacts(null, Date.now(), lastContact, fmt), say) : undefined;
    const said = stateFacts(shown.v, shown.now, undefined, fmt);
    const base0 = versionsState(said, say);
    // What the history does not say asks nothing: it is under the column, not in the advice.
    let conseils = (base0.conseils ?? []).filter((c) => c.texteTestid !== 'phys-versions-none' && c.texte !== t('phys.versions.advice.history'));
    // A past date advises nothing on the mix.
    if (at !== undefined) conseils = conseils.filter((c) => c.texteTestid !== 'phys-versions-mixed');
    // A broker not read asks nothing either: the advice on a climb still heads the column.
    if (!conseils.some((c) => c.texteTestid !== 'versions-partial') && extra && points && facts.kind === 'same' && at === undefined && !blind) conseils.unshift({ texte: t(points.ready ? 'versionsScreen.advice.ready' : 'versionsScreen.advice.check'), texteTestid: 'phys-versions-none' });
    if (extra?.away) conseils.push({ texte: tn('versionsScreen.advice.leaders', extra.away), href: keep(`${base}/operations`), testid: 'versions-leaders' });
    if (climb) {
      const who = climb.nextName;
      const next = adviceOf(climb, { past: at !== undefined, blind, held, finalized });
      const downSaid = (ids: number[]) => {
        const said = tn('versionsScreen.climb.advice.down', ids.length, { who: theBrokers(ids) });
        return said.charAt(0).toUpperCase() + said.slice(1);
      };
      let advice = next === 'none' ? ''
        : next === 'blind' ? t('versionsScreen.climb.advice.lost', { at: readTime })
        : next === 'held' ? heldSaid
        : next === 'finalize' ? finalizeSaid
        : next === 'down' ? downSaid(climb.down)
        : next === 'nextDown' ? downSaid(climb.nextDown)
        : next === 'unsure' ? t('versionsScreen.climb.advice.unsure', { who: theUnit(who!) })
        : t(`versionsScreen.climb.advice.${next}`, { who: theUnit(who!), v: climb.to });
      if (advice) {
        // One advice on the climb: the next act, and what the former one on the mix said of a climb nobody declared.
        const mix = !blind && at === undefined && conseils.some((c) => c.texteTestid === 'phys-versions-mixed') && !climb.declared && climb.state === 'going';
        if (mix) advice = `${advice} ${tn('versionsScreen.climb.advice.undeclared', said.versions, { since: said.mixedSince ?? '' })}`;
        conseils = [{ texte: advice, texteTestid: mix ? 'phys-versions-mixed' : 'phys-versions-next' }, ...conseils.filter((c) => c.texteTestid !== 'phys-versions-mixed')];
      }
      const stuck = climb.nextDown.length > 0;
      const unsure = climb.unsure && !stuck;
      const kind = unsure ? 'unsure' : held || stuck ? 'wait' : climb.state === 'to_finalize' ? 'finalize' : climb.wait ? 'wait' : !climb.declared ? 'two' : 'going';
      return { niveau: blind || unsure ? 'mute' : kind === 'going' ? 'ok' : 'warn', texte: t(`versionsScreen.climb.pill.${kind}`), bulle: readSaid, conseils: bold(conseils) };
    }
    const fine = facts.kind === 'same' && facts.level === 'ok' && !blind;
    return { niveau: fine ? 'ok' : blind ? 'mute' : base0.niveau, texte: fine ? t('versionsScreen.pill.same') : base0.texte, bulle: readSaid, conseils: bold(conseils) };
  });

  // A reading that failed, or one the server says is old: no act is advised or offered from it.
  const blind = $derived(poll.status === 'failed' || !!shown?.v.stale);
  // The brokers and the machines an advice may cite stand out.
  const bold = (conseils: NonNullable<Etat['conseils']>) => {
    const brokers = shown?.v.brokers ?? [];
    const gras = [...brokers.flatMap((b) => [`broker ${b.broker}`, `Broker ${b.broker}`]), ...brokers.map((b) => b.host)];
    return conseils.map((c) => ({ ...c, gras }));
  };
  const readTime = $derived(shown ? ended(shown.v.stale && shown.v.read_at ? shown.v.read_at : shown.now) : '');
  const finalized = $derived(!!climb && !!facts?.finalized && compareLabels(facts.finalized.line, climb.to.split('.').slice(0, 2).join('.')) >= 0);
  const brokersSaid = (ids: number[]) => ids.map((id) => t('versionsScreen.broker', { id })).join(', ');
  // In a sentence: « le broker 12 », « les brokers 1, 2 et 3 »; a machine keeps its name alone.
  const theBrokers = (ids: number[]) =>
    ids.length === 1 ? t('versionsScreen.theBroker', { id: ids[0] }) : t('versionsScreen.theBrokers', { ids: t('versionsScreen.and', { a: ids.slice(0, -1).join(', '), b: ids[ids.length - 1] }) });
  const theUnit = (n: { kind: 'broker' | 'unit'; name: string }) => (n.kind === 'broker' ? t('versionsScreen.theBroker', { id: n.name }) : n.name);
  // Every broker read on an older version has climbed, but one is stopped or not read: finalising has no way back.
  const held = $derived(!!climb && !!facts && facts.down.length + facts.unread.length > 0 && (climb.left === 0 || climb.state === 'to_finalize'));
  const heldSaid = $derived.by(() => {
    if (!climb || !facts) return '';
    return [
      tn('versionsScreen.climb.advice.held', climb.done, { total: climb.total, v: climb.to }),
      facts.down.length ? tn('versionsScreen.climb.advice.held.down', facts.down.length, { who: brokersSaid(facts.down) }) : '',
      facts.unread.length ? tn('versionsScreen.climb.advice.held.unread', facts.unread.length, { who: brokersSaid(facts.unread) }) : '',
    ].filter(Boolean).join(' ');
  });
  // Finalising: the line every broker reaches, and whether Kafka says it can be undone; said only when documented.
  const can = $derived(climb?.state === 'to_finalize' && !held && !blind && !finalized && at === undefined ? shown?.v.finalized?.can : undefined);
  const finalizeSaid = $derived(
    !can ? t('versionsScreen.climb.advice.finalize')
      : [t('versionsScreen.climb.advice.finalizeOn', { v: can }), shown?.v.back === undefined ? '' : t(shown.v.back ? 'versionsScreen.climb.advice.back' : 'versionsScreen.climb.advice.noBack')].filter(Boolean).join(' '),
  );
  let copied = $state<boolean | null>(null);
  const copy = async () => (copied = await copyText(finalizeCommand(can!)));

  const gate = $derived(shown && facts && facts.kind !== 'empty' ? gateFacts(shown.v, shown.now) : null);
  const partial = $derived(shown?.v.partial ? (tally(shown.v, shown.now).unread ? 'versions-history' : 'versions-partial') : null);

  const readSaid = $derived(shown ? [partial ? t('phys.versions.advice.history') : '', t('versions.readAt', { at: timeOfDay(shown.v.read_at || shown.now) })].filter(Boolean).join(' ') : '');

  let noteHost = $state<HTMLElement>();
  // The photo is dated by the reading; none without one.
  const photo = () => {
    const r = router.route;
    const when = router.num('at') ?? shown?.v.read_at ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };

  const unitName = (n: { kind: 'broker' | 'unit'; name: string }) => (n.kind === 'broker' ? t('versionsScreen.broker', { id: n.name }) : n.name);
  const climbed = $derived.by(() => {
    if (!climb) return null;
    const c = climb;
    const v = c.to;
    const count = { done: c.done, total: c.total, v };
    const who = c.nextName ? unitName(c.nextName) : '';
    let nom: string;
    let texte = '';
    if (c.state === 'to_finalize') {
      nom = tn('versionsScreen.climb.name.finalize', c.total, { v });
      if (c.arrived) texte = t('versionsScreen.climb.text.last', { at: ended(c.arrived) });
    } else if (c.forgotten !== undefined && !c.wait) {
      const said = t('versionsScreen.climb.name.forgotten', { who: t('versionsScreen.theBroker', { id: c.forgotten }), v: c.from ?? '' });
      nom = said.charAt(0).toUpperCase() + said.slice(1);
      if (c.arrived) texte = tn('versionsScreen.climb.text.others', c.done, { v, at: since(c.arrived) });
    } else if (c.next) {
      nom = t(c.wait ? 'versionsScreen.climb.name.wait' : 'versionsScreen.climb.name.next', { ...count, who: theUnit(c.nextName!) });
      if (c.unsure || blind || c.nextDown.length) nom = t('versionsScreen.climb.name.past', count);
      const why = c.unsure ? (c.next.ready.reasons ?? []).map((code) => tk(`ready.r.${code}`, {}, '')).filter(Boolean).join(', ') : '';
      texte = blind ? t('versionsScreen.climb.text.read', { at: readTime })
        : c.nextDown.length ? tn('versionsScreen.climb.text.nextDown', c.nextDown.length, { who: theBrokers(c.nextDown) })
        : c.late ? t('versionsScreen.climb.text.late', { id: c.late.broker }) : [`${c.unsure ? `${who} : ` : ''}${t(`versionsScreen.climb.text.${c.next.ready.verdict}`)}`, why].filter(Boolean).join(', ');
    } else nom = t('versionsScreen.climb.name.past', count);
    const down = facts?.down.length ?? 0;
    if (held && down) texte = [texte, tn('versionsScreen.verdict.down', down)].filter(Boolean).join(', ');
    if (c.unread) texte = [texte, tn('versionsScreen.verdict.noVersion', c.unread)].filter(Boolean).join(', ');
    const items: Indicateur[] = [];
    const fig = (id: string, valeur: string, libelle: string, more?: Partial<Indicateur>) => items.push({ id, valeur, libelle, testid: `versions-figure-${id}`, ...more });
    if (c.left) fig('left', tn('versionsScreen.climb.fig.left', c.left), t('versionsScreen.climb.fig.left.label', { v: c.from ?? '' }));
    if (c.began) fig('began', timeOfDay(c.began), c.declared ? t('versionsScreen.climb.fig.declared', { by: c.declared.by }) : t(c.atLeast ? 'versionsScreen.climb.fig.beganAtLeast' : 'versionsScreen.climb.fig.began'));
    if (c.end && c.every) fig('end', timeOfDay(c.end), t('versionsScreen.climb.fig.end', { d: duration(c.every) }));
    // The leaders away are read live only; not answered is said, never counted as none.
    if (at === undefined && extra) fig('leaders', extra.away === undefined ? t('versionsScreen.climb.fig.unread') : num(extra.away), t('versionsScreen.climb.fig.leaders'), { href: keep(`${base}/operations`), ...(extra.away ? { niveau: 'warn' as const } : {}) });
    const final = shown?.v.finalized;
    fig('final', final?.line ?? t(at === undefined ? 'versionsScreen.climb.fig.unread' : 'versionsScreen.climb.fig.past'), t('versionsScreen.climb.fig.final'));
    if (c.state === 'to_finalize' && final?.can) fig('can', final.can, t('versionsScreen.climb.fig.can'));
    return { verdict: { niveau: blind || (c.unsure && !c.nextDown.length) ? ('mute' as const) : c.state === 'going' && !c.wait && !held && !c.nextDown.length && c.forgotten === undefined ? ('note' as const) : ('warn' as const), nom, texte }, items };
  });
  const verdict = $derived.by(() => {
    if (!facts || facts.kind === 'empty') return null;
    const niveau = blind ? ('mute' as const) : facts.level;
    if (facts.kind === 'unread') return { niveau, nom: t('versionsScreen.verdict.unread'), texte: tn('versionsScreen.verdict.noVersion', facts.unread.length) };
    const all = facts.onVersion === facts.total;
    const nom = all ? tn('versionsScreen.verdict.all', facts.total, { v: facts.version }) : tn('versionsScreen.verdict.some', facts.onVersion, { v: facts.version, total: facts.total });
    const parts = [
      facts.down.length ? tn('versionsScreen.verdict.down', facts.down.length) : '',
      facts.unread.length ? tn('versionsScreen.verdict.noVersion', facts.unread.length) : '',
      facts.since === undefined ? '' : t(facts.atLeast ? 'versionsScreen.verdict.atLeast' : 'versionsScreen.verdict.since', { date: shortDate(facts.since) }),
    ];
    return { niveau, nom, texte: parts.filter(Boolean).join(', ') };
  });

  // ── the broker open in the column: `b` in the address
  const openId = $derived.by(() => {
    const raw = router.query.get('b');
    return raw !== null && /^\d+$/.test(raw) ? Number(raw) : null;
  });
  const lines = $derived(shown ? tableRows(shown.v, shown.now) : []);
  const opened = $derived(lines.find((l) => l.broker === openId) ?? null);
  const detailed = $derived(opened ?? lines.find((l) => l.broker === climb?.next?.brokers[0]) ?? null);
  // What the brokers hold is read from the map, when one of them is shown in the column.
  let map = $state.raw<{ cluster: string; at: number | undefined; m: ClusterMap } | null>(null);
  const mapPoll = new Poll();
  const wanted = $derived(detailed !== null);
  $effect(() => {
    const [c, d, w] = [cluster, at, wanted];
    if (!w) return;
    untrack(() =>
      mapPoll.start(async (signal) => {
        const m = await api.map(c, d, signal);
        if (!signal.aborted) map = { cluster: c, at: d, m };
      }, d === undefined, EVERY_MS),
    );
    return () => mapPoll.stop();
  });
  const holds = $derived.by(() => {
    if (!map || map.cluster !== cluster || map.at !== at || !detailed) return undefined;
    const b = map.m.racks.flatMap((r) => r.machines).flatMap((h) => h.brokers).find((x) => x.id === detailed.broker);
    return b && !b.lost ? { replicas: b.replicas, leaders: b.leaders } : undefined;
  });
  // No drawing here narrows to one broker: a second click opens its page, when the menu holds it; Escape and a click in the empty close the card.
  const gestures = again({ narrow: () => null, widen: () => null, params: ['b'], thing: (id) => `broker:${id}`, choose: (id) => router.set({ b: id, lock: null }) });
  const pick = (id: number) => gestures.pick(String(id));
  provideZoom((id) => gestures.next(String(id), `broker ${id}`));

  const declareHref = $derived(keep(`${base}/operations`, { declare: '1', block: 'declared' }));
  const barItems = $derived<ActionItem[]>([{ id: 'declare', libelle: t('operation.declare'), court: t('operation.declare.short'), primaire: true, href: declareHref, testid: 'versions-declare', icone: 'plus' }]);
  const exportRows = (_as: Format, when: number) => snapshotJob({ cluster, view: 'versions', at: when, filters: {}, format: 'json', items: () => lines.map((l) => ({ ...l, stops: l.stops.length })) });

  const signs = { yes: 'ok', no: 'bad', unknown: 'unknown' } as const satisfies Record<Mark, string>;
  const before = $derived.by(() => {
    if (!facts || !points || !extra || facts.kind !== 'same') return [];
    const v = facts.finalized?.line ?? '';
    return [
      { mark: points.versions, text: points.versions === 'yes' ? tn('versionsScreen.before.versions.yes', facts.total) : t(`versionsScreen.before.versions.${points.versions}` as Key) },
      { mark: points.finalized, text: t(`versionsScreen.before.finalized.${points.finalized}`, { v }) },
      { mark: points.copies, text: points.copies === 'no' ? tn('versionsScreen.before.copies.no', extra.under ?? 0) : t(`versionsScreen.before.copies.${points.copies}` as Key) },
      { mark: points.quorum, text: t(`versionsScreen.before.quorum.${points.quorum === 'yes' ? 'yes' : 'unknown'}`) },
    ];
  });
</script>

{#snippet bar()}
  <ActionBar items={barItems} />
{/snippet}


{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="versions-photo" />{/if}
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />{/if}
  {#if shown}
    <ExportButton {cluster} view="versions" title={t('phys.versions.export.title')} {at} filters={{}} formats={[{ id: 'json' }]} start={exportRows} />
  {/if}
{/snippet}

{#snippet side()}
<div class="col">
  {#if locked && shown}
    <Features features={extra?.features} past={at !== undefined} onclose={lock} />
  {:else if detailed && shown && !(can && !opened)}
    <Detail {cluster} {at} line={detailed} leader={extra?.quorum?.leader_id} {holds} {climb} order={shown.v.climb?.order ?? []} now={shown.now} {base} {keep} past={at !== undefined} onclose={opened ? () => router.set({ b: null }) : undefined} />
  {:else if can}
    <section class="before" data-testid="versions-finalize">
      <h2>{t('versionsScreen.finalize.title')}</h2>
      <p>{t('versionsScreen.finalize.run')}</p>
      <code>{finalizeCommand(can)}</code>
      <button type="button" class="act" onclick={copy} data-testid="versions-finalize-copy">{t(copied ? 'versionsScreen.finalize.copied' : 'versionsScreen.finalize.copy')}</button>
      {#if copied === false}<p class="small" role="status">{t('versionsScreen.finalize.failed')}</p>{/if}
    </section>
  {:else if before.length}
    <section class="before" data-testid="versions-before">
      <h2>{t('versionsScreen.before.title')}</h2>
      <ul>
        {#each before as l (l.text)}<li data-mark={l.mark}><svg width="16" height="16" viewBox="0 0 18 18"><DrawMark x={9} y={9} state={signs[l.mark]} label={t(`versionsScreen.mark.${l.mark}`)} /></svg> {l.text}</li>{/each}
      </ul>
      <p>{t('versionsScreen.before.patch')}</p>
      <a class="act" data-go href={declareHref}>{t('versionsScreen.before.declare')}</a>
    </section>
  {/if}
</div>
{/snippet}

<svelte:window onkeydown={gestures.escape} />

<Screen id={screenId} {fil} {etat} actions={bar} pied={foot} voies={[{ href: keep(base), testid: 'versions-physical' }]} droite={gate ? side : undefined} droiteSansTitre conseilsEnTete tient>
    {@render banners?.()}
    <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
    {#if climbed}<Indicators testid="versions-indicators" verdict={climbed.verdict} items={climbed.items} />{:else if verdict}<Indicators testid="versions-indicators" {verdict} items={[]} />{/if}
    {#if poll.status === 'failed' && shown}<p class="banner warn" data-testid="versions-refailed">{t('versions.refail', { at: timeOfDay(shown.now) })} <button type="button" onclick={() => poll.reload()}>{t('versionsScreen.retry')}</button></p>
    {:else if poll.status === 'failed'}<p class="banner warn" data-testid="versions-failed">{t('versions.failed')}</p>{/if}
    {#if facts && facts.kind !== 'empty'}
      <ChoiceLine
        name="versions-by"
        question={climb ? t(`versionsScreen.climb.title.${climb.state === 'to_finalize' ? 'done' : climb.declared ? 'going' : 'open'}`) : t('versionsScreen.title')}
        vues={[
          { forme: 'drawing', id: 'map', testid: 'versions-view-map' },
          // Outside a climb, the drawing says today only: the time is its own view.
          ...(climb ? [] : [{ forme: 'time' as const, id: 'time', testid: 'versions-view-time' }]),
          { forme: 'table', id: 'table', testid: 'versions-view-table' },
        ]}
        vue={tabled ? 'table' : timed && !climb ? 'time' : 'map'}
        onvue={(id) => router.set({ as: id === 'map' ? null : id, view: null, b: null }, false)}
      />
    {/if}
    <Card testid="versions-block" plein>
      {#if !facts || !shown}
        {#if !unreadable && poll.status !== 'failed'}<Empty testid="versions-loading" phrase={t('common.loading')} />{/if}
      {:else if facts.kind === 'empty'}
        <Empty testid="versions-empty" phrase={t('versions.empty')} />
      {:else if tabled}
        <Table {lines} features={extra?.features} leader={extra?.quorum?.leader_id} to={shown.v.climb?.to} now={shown.now} {openId} onpick={pick} />
      {:else if timed && !climb}
        <History versions={{ ...shown.v, to: shown.v.to || shown.now }} brokerHref={(id) => keep(`${base}/b/${id}`)} />
      {:else if climb && climb.total >= CROWD}
        {@const unfolded = router.query.get('m')}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="sheet" onclick={gestures.outside}>
          <DrawBox label={t('versionsScreen.climb.draw')} minH={crowdHeight(climb, unfolded) + GATE_H}>
            {#snippet children(w, h)}
              {@const split = climb.next ? Math.round(w * 0.545) : w - 14}
              {@const layout = crowdLayout(climb, h - GATE_H, unfolded)}
              <ClimbCrowd facts={climb} now={shown.now} past={at !== undefined} x1={split} h={h - GATE_H} legendY={h - 16} open={unfolded} {openId} onopen={(m) => router.set({ m, b: null }, false)} onpick={pick} />
              {#if climb.next}<Next facts={climb} {blind} from={split} x0={split + 26} x1={w - 14} h={h - GATE_H} quorum={extra?.quorum} crowd={{ next: layout.next, foot: layout.foot }} />{/if}
              {#if gate}<Gate {gate} on={locked} onlock={lock} features={extra?.features} past={at !== undefined} {w} y={h - GATE_H - 24} />{/if}
            {/snippet}
          </DrawBox>
        </div>
      {:else if climb}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="sheet" onclick={gestures.outside}>
          <DrawBox label={t('versionsScreen.climb.draw')} minH={climbHeight(climb) + GATE_H}>
            {#snippet children(w, h)}
              {@const split = climb.next ? Math.round(w * 0.545) : w - 14}
              <Climb facts={climb} now={shown.now} past={at !== undefined} x1={split} h={h - GATE_H} legendY={h - 16} leader={extra?.quorum?.leader_id} {openId} onpick={pick} />
              {#if climb.next}<Next facts={climb} {blind} from={split} x0={split + 26} x1={w - 14} h={h - GATE_H} quorum={extra?.quorum} />{/if}
              {#if gate}<Gate {gate} on={locked} onlock={lock} features={extra?.features} past={at !== undefined} {w} y={h - GATE_H - climbUnder(climb, h - GATE_H)} />{/if}
            {/snippet}
          </DrawBox>
        </div>
      {:else}
        <DrawDefs />
        <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
        <div class="sheet" onclick={gestures.outside}>
          <DrawBox label={t('versionsScreen.draw')} minH={sameHeight(facts.racks, shown.v.nexts?.length ?? 0) + GATE_H}>
            {#snippet children(w, h)}
              <Same {facts} nexts={shown.v.nexts ?? []} why={shown.v.nexts_why} past={at !== undefined} {w} h={h - GATE_H} {openId} onpick={pick} />
              {#if gate}<Gate {gate} on={locked} onlock={lock} features={extra?.features} past={at !== undefined} {w} y={h - GATE_H} />{/if}
            {/snippet}
          </DrawBox>
        </div>
      {/if}
    </Card>
</Screen>

<style>
  .sheet {
    display: contents;
  }
  .col {
    font-size: var(--t2);
  }
  .before h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  .before ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .before li {
    margin-bottom: var(--s1);
  }
  code {
    display: block;
    padding: var(--s2);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
    overflow-wrap: anywhere;
    margin-bottom: var(--s2);
  }
</style>
