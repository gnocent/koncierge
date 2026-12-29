<script lang="ts">
  import type { Way } from '../lib/ways';
  // What is notified on a cluster: the problems that last, whether they were
  // sent, and the silences running. A silence stops the notifications, not the
  // diagnosis: the problem stays on the home screen.
  import { silentSources } from '../lib/collection';
  import { neverRead } from './alerts/past/top';
  import { untrack, type Snippet } from 'svelte';
  import Channels from './alerts/Channels.svelte';
  import { Take } from './alerts/take.svelte';
  import Rules from './alerts/Rules.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Table from './alerts/now/Table.svelte';
  import Search from './alerts/Search.svelte';
  import Board from './alerts/now/Board.svelte';
  import Detail from './alerts/now/Detail.svelte';
  import { chosen, type Line } from './alerts/now/rows';
  import { objectOfAlert } from '../lib/alertKinds';
  import { objectSaid, topline, unjudged } from './alerts/now/top';
  import type { WriteWords } from '../lib/writes/said';
  import { writesApi, type Writes } from '../lib/api/writes';
  import { writeEtat } from './place/map/writeSide';
  import WriteCommand from './place/map/WriteCommand.svelte';
  import { brokerOf, factsOf, factsOfRoute, isWriteAlert, type WriteFacts } from '../lib/writes/alertSaid';
  import { onOf, readAddress, shows, silenceAsked, translate } from './alerts/address';
  import { aboutAny, onParam } from '../lib/alertsOn';
  import { onCriteres } from '../lib/criteres';
  import { again } from '../lib/again.svelte';
  import { alertsUndo, alertsZoom } from '../lib/zoomOn';
  import More from './alerts/now/More.svelte';
  import SilencePanel from './alerts/now/SilencePanel.svelte';
  import PastBoard from './alerts/past/Board.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import Emphasised from './alerts/Emphasised.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import { viewPhoto } from '../lib/photoView';
  import { api, type AlertEpisode, type AlertHistory as HistoryList, type AlertList, type FollowedAlert, type Issue } from '../lib/api';
  import type { Etat } from '../lib/frame.svelte';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import { alertError, alertFailure, channelLabel, countAlerts, episodeAsAlert, nextVisit, objectOf, ofCluster, orderAlerts, periodRange, writeRefused } from '../lib/alerts';
  import { assistant, render } from '../lib/assistant.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format, type Job } from '../lib/export';
  import { num, timeOfDay } from '../lib/format';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { readVisits, writeVisits } from '../lib/prefs.svelte';
  import { session } from '../lib/session.svelte';
  import { enc, href, router } from '../lib/router.svelte';

  let {
    cluster,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const poll = new Poll();
  // The list is held with its cluster: the one of another cluster is never shown under this name.
  let held = $state.raw<{ cluster: string; value: AlertList } | null>(null);
  const list = $derived(ofCluster(held, cluster));
  let object = $state('');
  let minutes = $state(60);
  let reason = $state('');
  let failure = $state('');
  // One request at a time: a double click must not post two silences.
  let busy = $state(false);

  const canSilence = $derived(clusters.operates(cluster));
  // The silences in the column: opened by the bar, the figure and « Que faire ? ».
  let silencing = $state(false);
  $effect(() => {
    if (router.query.get('silences') !== '1') return;
    untrack(() => {
      silencing = true;
      router.set({ silences: null });
    });
  });
  // The panes of line 2, by `view`: none is the alerts that go on, then the history, the rules and the channels.
  const PANES = ['now', 'history', 'rules', 'channels'] as const;
  type Pane = (typeof PANES)[number];
  const base = $derived(`/c/${enc(cluster)}`);
  const pane = $derived<Pane>(PANES.find((v) => v !== 'now' && v === router.query.get('view')) ?? 'now');
  // A pane keeps the date and the window of the page, as every link of line 2 does.
  const paneHref = (v: Pane) => href(base + '/alerts', { view: v === 'now' ? undefined : v, at: router.query.get('at'), win: router.query.get('win') });
  // What the panes of the bar are given by their blocks: the file of the history and of the rules, and the right to write rules.
  let historyExport = $state.raw<((as: Format, when: number) => Job) | null>(null);
  let rulesExport = $state.raw<((as: Format, when: number) => Job) | null>(null);
  let rulesWritable = $state(false);
  const me = $derived(session.info?.user ?? '');
  // « Tout marquer comme vu »: the alerts going on that this person has not opened yet; the button is closed when there are none.
  const unseenByMe = $derived((list?.items ?? []).filter((a) => a.episode && !a.episode.seen.some((v) => v.user === me)).length);
  async function seenAll() {
    if (busy || !unseenByMe) return;
    busy = true;
    try {
      await api.alertsSeenAll(cluster);
      poll.reload();
    } catch (e) {
      if (writeRefused(e)) writeBlocked = true;
      else failure = alertError(e);
    } finally {
      busy = false;
    }
  }

  // « Mettre en sourdine 1 h »: a silence of the whole cluster (no object), one hour, traced and lifted as any other.
  // It stops every notification of the cluster: the bar asks first (`muteAsk`), then the page says what was done, with « Lever ».
  let muteAsk = $state(false);
  let muted = $state<{ id: number; until: number } | null>(null);
  const askMute = () => {
    failure = '';
    muted = null;
    muteAsk = true;
  };
  async function muteHour() {
    if (busy) return;
    busy = true;
    failure = '';
    muteAsk = false;
    try {
      muted = await api.silence({ cluster, object: '', minutes: 60, reason: '' });
      poll.reload();
    } catch (e) {
      failure = alertError(e);
    } finally {
      busy = false;
    }
  }
  // The address of a silence prepared elsewhere (the assistant): `silence=cluster` opens the form filled, nothing is posted.
  // A former link named the rules: the silences are no longer there.
  $effect(() => {
    const away = translate(router.query);
    const asked = silenceAsked(router.query);
    if (!away && !(asked && canSilence)) return;
    untrack(() => {
      if (asked && canSilence) {
        if (asked.minutes) minutes = asked.minutes;
        reason = asked.reason;
        object = asked.object ?? '';
        silencing = true;
      }
      // Filled once: the address no longer holds it, or the form would open again over what is typed.
      router.set({ ...away, ...(asked && canSilence ? { silence: null, minutes: null, reason: null, object: null } : {}) });
    });
  });
  // The bar of each pane: the gestures of the pane and nothing else (the export button comes after them).
  const barItems = $derived<ActionItem[]>(
    pane === 'now'
      ? [
          ...(canSilence ? [{ id: 'mute-hour', libelle: t('al.muteHour'), onclick: askMute, testid: 'alerts-mute-hour', picto: { name: 'bell-off' as const, testid: 'alerts-mute-hour-picto' } }] : []),
          ...(canSilence ? [{ id: 'silence', libelle: t('al.silence.open'), onclick: () => (silencing = true), testid: 'silence-open', picto: { name: 'hourglass' as const, testid: 'silence-open-picto' } }] : []),
          { id: 'seen-all', libelle: unseenByMe ? `${t('al.seenAll')} (${num(unseenByMe)})` : t('al.seenAll'), onclick: seenAll, ferme: unseenByMe ? undefined : t('al.seenAll.none'), testid: 'alerts-seen-all', picto: { name: 'checklist' as const, testid: 'alerts-seen-all-picto' } },
        ]
      : pane === 'rules' && rulesWritable
        ? [{ id: 'new', libelle: t('rules.new'), primaire: true, onclick: () => router.set({ new: 1 }), testid: 'rules-new' }]
        : [],
  );
  // The view and the filters of the alerts going on are in the address; the list is read whole, the filtering is local.
  const address = $derived(readAddress(router.query));
  const table = $derived(address.table);
  // Koncierge cannot write (a full disk): the views and the takings are not noted, and the page says so.
  let writeBlocked = $state(false);
  const failingChannels = $derived((list?.channel_settings ?? []).filter((c) => c.failing));
  // The alert that the address asks for (?a=<n>): going on, it opens in the list; closed, it is read apart and kept.
  const wanted = $derived(router.num('a'));
  let pinned = $state<AlertEpisode | 'gone' | null>(null);
  let pinnedFor = 0;

  // This visit and the one before it, noted once when the page opens (this browser only).
  let visits = $state({ visit: 0, previous: 0 });
  $effect(() => {
    const c = cluster;
    untrack(() => {
      visits = nextVisit(readVisits(c), Date.now());
      writeVisits(c, visits);
    });
  });
  // What closed since the visit before: the counters of the band.
  let sinceVisit = $state.raw<HistoryList | null>(null);
  const sincePoll = new Poll();
  $effect(() => {
    const [c, from] = [cluster, periodRange('visit', Date.now(), visits.previous, false).from];
    if (!visits.visit) return;
    untrack(() => sincePoll.start(async (signal) => {
      const h = await api.alertHistory(c, from, Date.now(), signal);
      if (!signal.aborted) sinceVisit = h;
    }, true, 60_000));
    return () => sincePoll.stop();
  });
  const closedSince = $derived((sinceVisit?.episodes ?? []).filter((e) => e.closed > 0));
  // The age of the alerts is read at each answer of the poll.
  const now = $derived(list ? Date.now() : 0);
  const counts = $derived(countAlerts(list?.items ?? []));
  const kept = (a: FollowedAlert, over = address) => shows(a, over, objectOf, [tk(`alerts.kind.${a.kind}`, {}, a.kind)]);
  const shown = $derived(orderAlerts(list?.items ?? []).filter((a) => kept(a)));
  // The pills at the foot of the card: each with what it counts alone; one that counts nothing is left out, unless it is on, and so
  // are the seen ones while others are not: they are the rest.
  const filtres = $derived.by(() => {
    const items = (list?.items ?? []).filter((a) => a.episode);
    const none = { ...address, sev: undefined, obj: undefined, status: 'all' as const, q: '' };
    const pill = (key: 'sev' | 'status' | 'obj', value: string, texte: string, testid: string) => ({ id: `${key}:${value}`, texte, compte: String(items.filter((a) => kept(a, { ...none, [key]: value })).length), on: address[key] === value, testid });
    return [
      pill('sev', 'severe', t('al.filter.sev.severe'), 'alerts-filter-sev-severe'),
      pill('sev', 'watch', t('al.filter.sev.watch'), 'alerts-filter-sev-watch'),
      pill('status', 'untaken', t('anow.filter.untaken'), 'alerts-filter-untaken'),
      pill('status', 'taken', t('al.filter.taken'), 'alerts-filter-taken'),
      pill('status', 'not_seen', t('al.filter.not_seen'), 'alerts-filter-not_seen'),
      pill('status', 'seen', t('al.filter.seen'), 'alerts-filter-seen'),
      pill('obj', 'topic', t('al.filter.obj.topic'), 'alerts-filter-obj-topic'),
      pill('obj', 'group', t('al.filter.obj.group'), 'alerts-filter-obj-group'),
      pill('obj', 'broker', t('al.filter.obj.broker'), 'alerts-filter-obj-broker'),
    ].filter((p, _, all) => p.on || (p.compte !== '0' && !(p.id === 'status:seen' && all.some((o) => o.id === 'status:not_seen' && o.compte !== '0'))));
  });
  function onfiltre(id: string) {
    const [key, value] = id.split(':') as ['sev' | 'status' | 'obj', string];
    router.set({ [key]: address[key] === value ? null : value });
  }
  // The verdict and the figures, each leading to what it counts; a server that says no summary gives neither.
  // With an object in the title they are those of its alerts, and the count of the cluster is said beside them.
  const named = $derived((list?.items ?? []).filter((a) => aboutAny(a, address.on ?? [])));
  const top = $derived(list?.summary ? topline({ items: named, summary: list.summary, silences: list.silences ?? [], channels: list.channel_settings, now, words: { t, tn } }) : undefined);
  const wholeSaid = $derived(`${tn('anow.open', (list?.items ?? []).filter((a) => a.episode && !a.gone).length)} ${t('again.cluster')}`);
  const topItems = $derived.by<Indicateur[]>(() => {
    const first = list?.items?.find((a) => a.id === list?.summary?.first)?.episode?.id;
    const to: Record<string, string> = {
      severe: href(base + '/alerts', { sev: 'severe' }),
      untaken: href(base + '/alerts', first ? { a: first } : {}),
      silenced: href(base + '/alerts', { silences: 1 }),
      channel: paneHref('channels'),
    };
    return (top?.items ?? []).map((i) => ({ ...i, href: to[i.id] }));
  });

  // The state and what to do. AL-13 (what keeps the alerts from reaching anyone) is said here, with the identifiers of the four banners
  // of v33; a source that does not answer heads the advice (SO-15), with the link to the health page.
  const sourceCells = $derived(silentSources(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells ?? []));
  const frozen = $derived(sourceCells.length > 0);
  const blind = $derived(list && !list.items?.length ? unjudged({ mute: sourceCells, failed: poll.status === 'failed', readAt: now, now: Date.now() }, { t, tn }) : undefined);
  // The identifiers of the four banners of v33, which the advice keeps (as `lib/topics/state.ts` does).
  const BANNER = { noChannel: { testid: 'alerts-no-channel' }, blocked: { testid: 'alerts-write-blocked' }, failed: { testid: 'alerts-read-failed' }, failing: { testid: 'alerts-channel-failing' } };
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list) return undefined;
    const mute = sourceCells.length > 0;
    const noChannel = !list.channels?.length;
    const readFailed = poll.status === 'failed';
    const conseils: NonNullable<Etat['conseils']> = [];
    // The advice of the route of the writes, for the alert of the writes that is chosen.
    if (pane === 'now' && writeSaid) conseils.push(...writeSaid.conseils);
    // What the channels and a frozen collection call for is said in full below.
    for (const c of top?.conseils ?? []) {
      if (c.id === 'channels' || (c.id === 'frozen' && mute) || (c.id === 'sendings' && blind)) continue;
      const to = c.link === 'channels' ? { href: paneHref('channels') } : c.link === 'health' ? { href: href('/koncierge/health', { cluster }) } : c.link === 'silences' ? { action: { texte: t('anow.silence.see'), run: () => (silencing = true) } } : {};
      if (c.strong) {
        if (!conseils.some((x) => x.suite)) conseils.push({ texte: '', suite: advised });
      } else conseils.push({ texte: c.texte, texteTestid: `alerts-advice-${c.id}`, ...to });
    }
    if (mute) conseils.push({ texte: t(list.items?.length ? 'al.advice.mute' : 'al.advice.mute.none'), texteTestid: 'alerts-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), testid: 'alerts-advice-mute-link' });
    if (!list.summary) conseils.push({ texte: t('anow.nosummary'), texteTestid: 'alerts-advice-nosummary' });
    if (noChannel) conseils.push({ texte: t('alerts.noChannel'), texteTestid: BANNER.noChannel.testid, ...(pane !== 'channels' ? { href: paneHref('channels'), testid: 'alerts-channel-set' } : {}) });
    if (writeBlocked) conseils.push({ texte: t('al.write.banner'), texteTestid: BANNER.blocked.testid });
    if (readFailed) conseils.push({ texte: t('al.read.failed', { why: poll.message }), texteTestid: BANNER.failed.testid, action: { texte: t('al.read.retry'), run: () => poll.reload() }, testid: 'alerts-read-retry' });
    for (const c of failingChannels) {
      conseils.push({
        texte: t('al.ch.failing', { name: channelLabel(c.channel), at: timeOfDay(c.failing?.since ?? 0), why: t(`al.reason.${c.failing?.reason || 'other'}` as Key), n: c.failing?.not_reached ?? 0 }),
        texteTestid: BANNER.failing.testid,
        ...(pane !== 'channels' ? { href: paneHref('channels'), testid: 'alerts-channel-failing-link' } : {}),
      });
    }
    if (!conseils.length) conseils.push({ texte: t('al.advice.calm'), texteTestid: 'alerts-advice-calm' });
    if (pane === 'now' && closedSaid) conseils.push({ texte: closedSaid, texteTestid: 'alerts-night', href: href(base + '/alerts', { view: 'history', since: 'visit' }) });
    const niveau = mute ? 'mute' : counts.severe || failingChannels.length ? 'bad' : counts.running || noChannel || writeBlocked || readFailed ? 'warn' : 'ok';
    const texte = blind ? blind : mute ? t('al.state.mute') : top ? top.etat.texte : counts.running ? tn('al.state.running', counts.notSeen, { total: num(counts.running) }) : t('al.state.ok');
    return { niveau, texte, conseils };
  });

  // The history and the rules say their own state and advice; what keeps the alerts from being read or sent stays under them.
  let pastEtat = $state.raw<Etat>();
  let rulesEtat = $state.raw<Etat>();
  let rulesColumn = $state.raw<Snippet>();
  let channelsEtat = $state.raw<Etat>();
  let channelsColumn = $state.raw<Snippet>();
  const FAILURES = new Set(['alerts-advice-mute', ...Object.values(BANNER).map((b) => b.testid)]);
  const screenEtat = $derived.by(() => {
    const own = pane === 'history' ? pastEtat : pane === 'rules' ? rulesEtat : pane === 'channels' ? channelsEtat : undefined;
    if (!own) return etat;
    // « Ajouter un canal » of the rules already says that there is none.
    const added = own.conseils?.some((c) => c.href?.includes('view=channels'));
    return { ...own, conseils: [...(own.conseils ?? []), ...(etat?.conseils ?? []).filter((c) => FAILURES.has(c.texteTestid ?? '') && !(added && c.texteTestid === BANNER.noChannel.testid) && !(pane === 'channels' && c.texteTestid === BANNER.failing.testid))] };
  });

  /** The live problems of the rules with added conditions, by id of alert. */
  let ruleIssues = $state.raw<Record<string, Issue>>({});
  /** What makes the writes wait, by id of alert of the writes, from the live problem. */
  let writeInfos = $state.raw<Record<string, WriteFacts>>({});

  // The objects asked for go to the server, which looks for them among all those an alert names.
  const askedOn = $derived(address.on ? onParam(address.on) : '');

  $effect(() => {
    const [c, on] = [cluster, askedOn];
    untrack(() =>
      poll.start(async (signal) => {
        try {
          const r = await api.alerts(c, signal, on);
          if (signal.aborted) return;
          held = { cluster: c, value: r };
          // The values of the conditions added to a rule are in the live problem: read it only when an alert of a rule is there.
          if ((r.items ?? []).some((a) => a.kind === 'rule_crossed')) {
            const live = await api.issues(c, undefined, signal).catch(() => null);
            if (!signal.aborted && live) {
              ruleIssues = Object.fromEntries((live.items ?? []).filter((i) => i.kind === 'rule_crossed' && i.rule?.and?.length).map((i) => [i.id, i]));
              writeInfos = Object.fromEntries((live.items ?? []).flatMap((i) => (i.kind === 'rule_crossed' && factsOf(i.writes, brokerOf(i.items?.[0]?.name, i.total)) ? [[i.id, factsOf(i.writes, brokerOf(i.items?.[0]?.name, i.total))!]] : [])));
            }
          } else ruleIssues = writeInfos = {};
        } catch (e) {
          throw alertFailure(e); // the page says it in its language: the poll keeps the code
        }
      }, true),
    );
    return () => poll.stop();
  });

  // Seeing and taking: the page lends them its busy and full disk marks, its reader and the reading it makes again.
  const take = new Take({
    get cluster() { return cluster; },
    get me() { return me; },
    get busy() { return busy; },
    set busy(v) { busy = v; },
    set writeBlocked(v: boolean) { writeBlocked = v; },
    reload: () => poll.reload(),
  });

  // A choice made by default is shown without being noted as seen: only the address does that (below).
  // Declared before the effect that empties them, which runs at once.
  let picked = $state('');
  let packed = $state<string[]>([]);
  // Reached with the arrows: shown, not opened.
  let browsed = $state(false);

  // What was typed, asked or read for a cluster does not follow to another. Run before the effects that fill the form again.
  $effect.pre(() => {
    cluster;
    untrack(() => {
      poll.reset();
      held = null;
      object = reason = failure = picked = '';
      minutes = 60;
      silencing = muteAsk = writeBlocked = false;
      muted = null;
      packed = [];
      ruleIssues = writeInfos = {};
      sinceVisit = null;
      pinned = null;
      pinnedFor = 0;
      take.claiming = take.claimingKind = null;
    });
  });

  /** A closed alert opened by its address is a view like any other: it is noted, once. */
  async function noteSeenPinned(e: AlertEpisode) {
    if (await take.seen(e.id)) if (pinned && pinned !== 'gone' && pinned.id === e.id) pinned = { ...pinned, seen: [...pinned.seen, { user: me, at: Date.now() }] };
  }

  // The address of an alert opens it: a running one is opened in the list, a closed one is read apart.
  $effect(() => {
    const n = wanted;
    const l = list;
    if (!n || !l) {
      pinned = null;
      pinnedFor = 0;
      return;
    }
    untrack(() => {
      const running = l.items?.find((a) => a.episode?.id === n);
      if (running) {
        pinned = null;
        if (pinnedFor !== n) {
          pinnedFor = n;
          void take.markSeen(running);
        }
        return;
      }
      if (pinnedFor === n) return;
      pinnedFor = n;
      api.alertEpisode(cluster, n).then(
        (e) => {
          pinned = e.closed ? e : null;
          if (e.closed && !e.seen.some((v) => v.user === me)) void noteSeenPinned(e);
        },
        () => (pinned = 'gone'),
      );
    });
  });

  // The sheet in the column on the right: the alert that the address asks for, going on or (read apart) closed.
  const running = $derived(wanted ? list?.items?.find((a) => a.episode?.id === wanted) : undefined);
  const closeSheet = () => ((take.claiming = null), (packed = []), (picked = ''), router.set({ a: null }));
  const choice = $derived(chosen(shown, wanted, picked, list?.summary?.first));
  const wwords = { t, tn } as unknown as WriteWords;
  /** The route of the writes, read for the alert of the writes that is chosen and open, for its advice. */
  let writesRoute = $state.raw<Writes | null>(null);
  $effect(() => {
    const a = choice.alert;
    const c = cluster;
    if (!a || a.subject !== 'slow_writes' || !isWriteAlert(a) || a.gone || !a.episode) {
      writesRoute = null;
      return;
    }
    const ctl = new AbortController();
    writesApi.writes(c, undefined, ctl.signal).then((r) => { if (!ctl.signal.aborted) writesRoute = r; }).catch(() => { if (!ctl.signal.aborted) writesRoute = null; });
    return () => ctl.abort();
  });
  const writeSaid = $derived(writesRoute ? writeEtat(writesRoute, wwords, (writesRoute.brokers ?? []).map((b) => b.id), () => undefined, command, { short: true }) : null);
  const writeFacts = $derived(factsOfRoute(writesRoute, choice.alert ? brokerOf(choice.alert.items?.[0], choice.alert.total) : undefined) ?? (choice.alert ? writeInfos[choice.alert.id] : undefined));
  const pack = $derived(shown.filter((a) => packed.includes(a.id)));
  const untakenPack = $derived(pack.flatMap((a) => (a.episode && !a.episode.taken && !a.gone ? [a.episode.id] : [])));
  // The alert that was clicked: by its address, else the young one picked, which has none. A packet and a line only reached with
  // the arrows are not their alert: a click on it, or Enter, opens it.
  const chosenId = () => (wanted ? running?.id : !picked ? undefined : browsed ? `browsed:${picked}` : packed.length ? `pack:${picked}` : picked);
  // A second click shows the alerts of its object alone; a pack is about several.
  const zoomed = $derived(packed.length ? undefined : onOf(choice.alert && objectOfAlert(choice.alert)));
  const press = again({
    narrow: (q) => (zoomed ? alertsZoom(q, zoomed.on) : null),
    widen: alertsUndo,
    chosen: chosenId,
    choose: (id) => select(packs.get(id)),
    close: () => closeSheet(),
  });
  const zoom = $derived.by(() => {
    const id = chosenId();
    return id && zoomed && press.opens(id) ? { id, name: zoomed.name } : undefined;
  });
  const packs = new Map<string, Line>();
  function pick(line: Line) {
    const [a] = line.alerts;
    const lu = line.alerts.length > 1 ? `pack:${a.id}` : a.id;
    packs.set(lu, line);
    press.pick(lu);
  }
  // `pick` keeps the line under its name just before: that of a packet is not the name of an alert.
  function select(line: Line | undefined) {
    if (!line) return;
    silencing = false;
    take.claiming = take.claimingKind = null;
    const [a] = line.alerts;
    packed = line.alerts.length > 1 ? line.alerts.map((x) => x.id) : [];
    picked = a.id;
    browsed = false;
    router.set({ a: line.alerts.length > 1 ? null : (a.episode?.id ?? null) });
    // The sheet is always drawn, by default on the first line: an open assistant would hide what was just chosen.
    if (assistant.open) assistant.toggle(false);
  }
  // Browsing with the arrows shows an alert without its address: nothing is noted as seen.
  function browse(line: Line) {
    silencing = false;
    take.claiming = take.claimingKind = null;
    packed = line.alerts.length > 1 ? line.alerts.map((x) => x.id) : [];
    picked = line.alerts[0].id;
    browsed = true;
    if (wanted) router.set({ a: null });
  }
  // In a low window the rules hold in it too: their card scrolls, not the page.
  let innerHeight = $state(900);
  const drawn = $derived((pane === 'now' && !table && !!list?.items?.length) || (pane === 'rules' && !router.query.get('edit') && router.query.get('new') !== '1') || pane === 'channels' || (pane === 'history' && innerHeight < 900));
  const aside = $derived(pane === 'now' && (silencing ? !!list : wanted ? !!(running || pinned) : !!list?.items?.length && !!choice.alert));

  // The photo of the screen, dated by the reading; none before the first one.
  const photo = () => {
    const r = router.route;
    return now > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: router.num('at') ?? now }) : null;
  };
  const unseenClosed = $derived(closedSince.filter((e) => !e.seen.length).length);
  const closedSaid = $derived(
    !closedSince.length ? '' : `${tn('anow.closed', closedSince.length)}${unseenClosed ? tn('anow.closed.unseen', unseenClosed) : ''}`,
  );

  const phase = (a: FollowedAlert) => (a.gone ? 'ending' : a.notified ? 'notified' : 'waiting');

  // The alerts followed, as the API serves them (the diagnosis and the comment are not in the file); the objects are in one cell.
  const alertRows = () =>
    (list?.items ?? []).map((a) => ({
      cluster: a.cluster,
      id: a.id,
      kind: a.kind,
      severity: a.severity,
      subject: a.subject,
      objects: (a.items ?? []).join(' '),
      total: a.total,
      since: a.since,
      notified: a.notified,
      gone: a.gone,
      state: phase(a),
    }));
  const exportAlerts = (as: Format, when: number) => snapshotJob({ cluster, view: 'alerts', at: when, filters: {}, format: as === 'csv' ? 'csv' : 'json', items: alertRows });

  async function silence() {
    if (busy) return;
    busy = true;
    failure = '';
    try {
      await api.silence({ cluster, object: object.trim(), minutes, reason: reason.trim() });
      object = '';
      reason = '';
      silencing = false;
      poll.reload();
    } catch (e) {
      failure = alertError(e);
    } finally {
      busy = false;
    }
  }

  async function lift(id: number) {
    if (busy) return;
    busy = true;
    failure = '';
    try {
      await api.silenceEnd(id);
      if (muted?.id === id) muted = null;
      poll.reload();
    } catch (e) {
      failure = alertError(e);
    } finally {
      busy = false;
    }
  }

  // The ways out of the screen; the channels of the alerts going on are counted, their names in the bubble.
  // The detail of one alert carries its own way to the events: the foot of the column has it when no such detail is shown.
  const detailShown = $derived(aside && !silencing && !(pack.length && !wanted) && (!!choice.alert || (!!pinned && pinned !== 'gone')));
  const ways = $derived<Way[]>([
    ...(pane === 'now' && list && !detailShown ? [{ href: href(base + '/events'), title: t('al.events.tip'), testid: 'alerts-events-link' }] : []),
    ...(pane === 'now' && list?.channels.length ? [{ href: paneHref('channels'), count: list.channels.length, title: [...new Set(list.channels.map(channelLabel))].join(', '), testid: 'alerts-channels' }] : []),
    // The detail of an alert leads to its object, in the physical view when there are several: not said twice.
    ...(detailShown ? [] : [{ href: href(base) }]),
  ]);
</script>

<!-- The sentences that name an object, their name in bold. -->
{#snippet command()}<WriteCommand command={writeSaid?.command} />{/snippet}

{#snippet advised()}
  {#each (top?.conseils ?? []).filter((c) => c.strong) as c (c.id)}
    <p class="advised" data-testid="alerts-advice-{c.id}"><Emphasised texte={c.texte} strong={c.strong!} /></p>
  {/each}
{/snippet}

<!-- The bar of each pane: its gestures and nothing else; the export is at the foot of the column. -->
{#snippet bar()}
  <ActionBar items={barItems} />
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="alerts-photo" />{/if}
  {#if list?.items?.length && pane === 'now'}
    <ExportButton {cluster} view="alerts" title={t('export.title.alerts')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportAlerts} what={t('export.what.alerts')} />
  {:else if pane === 'history' && historyExport}
    <ExportButton {cluster} view="alerts-history" title={t('al.export.title')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={historyExport} what={t('al.export.what')} />
  {:else if pane === 'rules' && rulesExport}
    <ExportButton {cluster} view="rules" title={t('export.title.rules')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={rulesExport} what={t('export.what.rules')} />
  {/if}
{/snippet}

{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'now', titre: t('alerts.running'), href: paneHref('now'), testid: 'alerts-back' },
      { id: 'history', titre: t('al.hist.title'), href: paneHref('history'), testid: 'alerts-tab-history' },
      { id: 'rules', titre: t('al.rules.link'), href: paneHref('rules'), testid: 'alerts-rules-link' },
      { id: 'channels', titre: t('al.pane.channels'), href: paneHref('channels'), testid: 'alerts-tab-channels' },
    ]}
    courant={pane}
  />
{/snippet}

<svelte:window bind:innerHeight onkeydown={(e) => pane === 'now' && press.escape(e)} />

<Screen id={screenId} criteres={pane === 'now' || pane === 'history' ? onCriteres(address.on, ['on']) : []} {fil} etat={screenEtat} aide={`${t('pagehelp.alerts')}\n${t('al.def')}`} actions={bar} volets={panes} droite={aside ? sheet : pane === 'rules' ? rulesColumn : pane === 'channels' ? channelsColumn : undefined} droiteSansTitre pied={foot} tient={drawn} conseilsEnTete={pane === 'now' || pane === 'rules' || pane === 'channels'} voies={ways}>
{@render banners?.()}

{#if poll.status === 'failed' && !list}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !list}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  {#if pane === 'now' && top && list.items?.length}
    <div data-testid="alerts-band"><Indicators items={topItems} verdict={address.on && !list.summary?.frozen ? { ...top.verdict, texte: wholeSaid, bulle: named.length ? top.verdict.texte : undefined } : top.verdict} testid="alerts-indicators" /></div>
  {/if}
  {#if canSilence && muteAsk}
    <p class="banner warn mute" data-testid="mute-ask">
      {t('al.mute.ask')}
      <button type="button" onclick={muteHour} disabled={busy} data-testid="mute-yes">{t('al.mute.yes')}</button>
      <button type="button" onclick={() => (muteAsk = false)} data-testid="mute-no">{t('al.mute.no')}</button>
    </p>
  {/if}
  {#if canSilence && muted && muted.until > now}
    <p class="banner mute" data-testid="mute-done">
      {t('al.mute.done', { time: timeOfDay(muted.until) })}
      <button type="button" onclick={() => lift(muted!.id)} disabled={busy} data-testid="mute-lift">{t('alerts.lift')}</button>
    </p>
  {/if}
  {#if failure}<p class="banner warn" data-testid="alerts-failure">{t('common.error', { msg: failure })}</p>{/if}
  {#if pane === 'rules'}
    <Rules {cluster} bind:exporter={rulesExport} bind:canWrite={rulesWritable} bind:etat={rulesEtat} bind:column={rulesColumn} />
  {:else if pane === 'history'}
    <PastBoard never={neverRead(sourceCells)} bind:exporter={historyExport} bind:etat={pastEtat} {cluster} {visits} publicUrl={list.public_url} />
  {:else if pane === 'channels'}
    <Channels {cluster} {list} bind:etat={channelsEtat} bind:column={channelsColumn} onchanged={() => poll.reload()} />
  {:else if list.items?.length}
    <ChoiceLine
      name="alerts-now"
      question={t('anow.question')}
      vues={[
        { forme: 'drawing', id: 'drawing', testid: 'alerts-as-frieze' },
        { forme: 'table', id: 'table', testid: 'alerts-as-table' },
      ]}
      vue={table ? 'table' : 'drawing'}
      onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
    />
    {#if shown.length && !table}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div style="display: contents" onclick={press.outside}>
        <Board items={shown} summary={list.summary} {now} minDuration={list.min_duration_ms} channels={list.channel_settings} chosen={packed.length ? undefined : choice.alert?.id} onpick={pick} onbrowse={browse} filtre={search} writeFacts={writeInfos} {filtres} {onfiltre} {zoom} />
      </div>
    {:else}
      <Card testid="alerts-card" filtre={search} {filtres} {onfiltre}>
        {#if shown.length}
          <Table alerts={shown} {cluster} {now} channels={list.channel_settings ?? []} chosen={packed.length ? undefined : choice.alert?.id} onchoose={(a) => pick({ key: a.id, alerts: [a] })} zoom={zoom && { key: zoom.id, name: zoom.name }} />
        {:else}
          <Empty testid="alerts-filter-empty" picto="bell" phrase={t('apast.none')} action={{ texte: t('apast.none.clear'), testid: 'alerts-filter-clear', onclick: () => router.set({ q: null, on: null, sev: null, obj: null, status: null }) }} />
        {/if}
      </Card>
    {/if}
  {:else}
    <section class="panel empty" aria-label={t('alerts.running')}>
      <Empty
        testid="alerts-empty"
        picto="bell"
        phrase={blind ?? (top?.verdict.niveau === 'bad' ? top.verdict.nom : t('anow.nothing'))}
        action={closedSaid ? { texte: tn('anow.empty.seen', closedSince.length) + (unseenClosed ? tn('anow.closed.unseen', unseenClosed) : ''), href: href(base + '/alerts', { view: 'history', since: 'visit' }), testid: 'alerts-empty-history' } : undefined}
      />
    </section>
  {/if}
{/if}
</Screen>
{#snippet search()}
  <Search q={address.q} testid="alerts-search" />
{/snippet}
{#snippet sheet()}
  {#if silencing}
    <SilencePanel silences={list?.silences ?? null} {now} canSilence={canSilence} {busy} bind:object bind:minutes bind:reason onadd={silence} onlift={lift} onclose={() => (silencing = false)} />
  {:else if pack.length && !wanted}
    <h3>{tk(`alerts.kind.${pack[0].kind}`, {}, pack[0].kind)} · {tn('anow.pack', pack.length)}</h3>
    <ul class="pack" data-testid="alert-pack">
      {#each pack as a (a.id)}
        <li><button type="button" onclick={() => pick({ key: a.id, alerts: [a] })}>{objectSaid(a, { t, tn })}</button></li>
      {/each}
    </ul>
    {#if canSilence && untakenPack.length}
      <button type="button" class="claim" disabled={writeBlocked} title={writeBlocked ? t('al.write.off') : undefined} onclick={() => take.openGroup(pack[0].kind)} data-testid="group-take">{t('al.cmp.take', { n: untakenPack.length })}</button>
      {#if take.claimingKind === pack[0].kind}
        <form class="claimform" onsubmit={(e) => (e.preventDefault(), take.group(untakenPack))} data-testid="group-claim">
          <label>{t('al.take.word')}<input bind:value={take.word} maxlength="200" data-testid="group-claim-word" /></label>
          <button type="submit" class="go2" disabled={busy} data-testid="group-claim-go">{t('al.cmp.take', { n: untakenPack.length })}</button>
          <button type="button" onclick={() => (take.claimingKind = null)}>{t('al.take.cancel')}</button>
          <p class="muted small">{t('al.cmp.take.help', { n: untakenPack.length })}</p>
          {#if take.failure}<p class="banner warn">{take.failure}</p>{/if}
        </form>
      {/if}
    {/if}
  {:else if choice.alert}
    {#key choice.alert.id}
      <Detail alert={choice.alert} {cluster} {now} channels={list?.channel_settings ?? []} issue={ruleIssues[choice.alert.id]} facts={writeFacts} {take} {busy} {writeBlocked} canTake={canSilence} onopen={(episode) => router.set({ a: episode })} />
    {/key}
    {#if choice.alert.episode}
      {#key choice.alert.episode.id}
        <More alert={choice.alert} {cluster} channels={list?.channels ?? []} settings={list?.channel_settings ?? []} publicUrl={list?.public_url ?? ''} {now} />
      {/key}
    {/if}
  {:else if pinned === 'gone'}
    <div data-testid="alert-pinned">
      <p class="muted none" data-testid="alert-pinned-gone">{t('al.gone')}</p>
      <button type="button" onclick={closeSheet} data-testid="alert-sheet-close">{t('al.sheet.close')}</button>
    </div>
  {:else if pinned}
    {@const over = { ...episodeAsAlert(pinned), object: pinned.object }}
    <div data-testid="alert-pinned" data-id={pinned.id}>
      {#key pinned.id}
        <Detail alert={over} {cluster} {now} channels={list?.channel_settings ?? []} {take} {busy} {writeBlocked} canTake={false} onopen={() => {}} closed />
        <More alert={over} {cluster} channels={list?.channels ?? []} settings={list?.channel_settings ?? []} publicUrl={list?.public_url ?? ''} {now} />
      {/key}
      <button type="button" onclick={closeSheet} data-testid="alert-sheet-close">{t('al.sheet.close')}</button>
    </div>
  {/if}
{/snippet}

<style>
  .pack {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  .empty {
    display: flex;
    min-height: 16rem;
  }
  .claimform {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s2);
    align-items: flex-end;
    border-top: 1px solid var(--border);
    padding-top: var(--s2);
  }
  .claimform label {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    flex: 1 1 24rem;
    font-size: var(--t1);
    color: var(--muted);
  }
  .claimform p {
    flex-basis: 100%;
    margin: 0;
  }
  .advised {
    margin: 0;
  }
  .small {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .none {
    margin: 0;
    font-size: var(--t1);
  }
</style>
