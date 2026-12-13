<script lang="ts">
  // What is notified on a cluster: the problems that last, whether they were
  // sent, and the silences running. A silence stops the notifications, not the
  // diagnosis: the problem stays on the home screen.
  import { tick, untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import type { Groupe } from '../components/frame/FilterDrawer.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import AlertsTable from '../components/exploitation/AlertsTable.svelte';
  import AlertsFrieze from '../components/exploitation/AlertsFrieze.svelte';
  import AlertSheet from '../components/exploitation/AlertSheet.svelte';
  import AlertsLegend from '../components/exploitation/AlertsLegend.svelte';
  import SilenceFrieze from '../components/exploitation/SilenceFrieze.svelte';
  import AlertRules from '../components/AlertRules.svelte';
  import AlertCard from '../components/alerts/AlertCard.svelte';
  import AlertChannels from '../components/alerts/AlertChannels.svelte';
  import AlertHistory from '../components/alerts/AlertHistory.svelte';
  import Blocks from '../components/Blocks.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { api, type AlertEpisode, type AlertHistory as HistoryList, type AlertList, type FollowedAlert, type Issue, ApiError } from '../lib/api';
  import { alertFigures } from '../lib/alertsFigures';
  import { friezeSpan } from '../lib/alertsFrieze';
  import type { Etat } from '../lib/frame.svelte';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import { alertError, alertFailure, channelLabel, COMPRESS_OVER, countAlerts, cutMiddle, alertFilterPatch, ALERT_OBJECTS, ALERT_SEVS, episodeAsAlert, groupByKind, isCompressed, isFolded, matchesFilters, nextVisit, orderAlerts, outcomeOf, periodRange, untakenLinked, writeRefused, type AlertFilter, type AlertObject, type AlertSev } from '../lib/alerts';
  import { render } from '../lib/assistant.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format, type Job } from '../lib/export';
  import { dateTime, num, timeOfDay } from '../lib/format';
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
  let list = $state.raw<AlertList | null>(null);
  let object = $state('');
  let minutes = $state(60);
  let reason = $state('');
  let failure = $state('');
  // One request at a time: a double click must not post two silences.
  let busy = $state(false);

  const canSilence = $derived(clusters.operates(cluster));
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
  let silenceInput = $state<HTMLInputElement>();
  // The form of a silence is folded: « Ajouter un silence » (the bar) opens it and puts the focus on the object.
  let adding = $state(false);
  async function openSilence() {
    adding = true;
    await tick();
    silenceInput?.focus();
  }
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
  $effect(() => {
    if (router.query.get('silence') !== 'cluster' || !canSilence) return;
    untrack(() => {
      const m = Number(router.query.get('minutes'));
      if (Number.isInteger(m) && m > 0) minutes = m;
      reason = router.query.get('reason') ?? '';
      adding = true;
      // Filled once: the address no longer holds it, or the form would open again over what is typed.
      router.set({ silence: null, minutes: null, reason: null });
    });
  });
  // The bar of each pane: the gestures of the pane and nothing else (the export button comes after them).
  const barItems = $derived<ActionItem[]>(
    pane === 'now'
      ? [
          { id: 'set', libelle: t('al.channels.set'), href: paneHref('channels'), testid: 'alerts-set' },
          ...(canSilence ? [{ id: 'mute-hour', libelle: t('al.muteHour'), onclick: askMute, testid: 'alerts-mute-hour' }] : []),
          { id: 'seen-all', libelle: t('al.seenAll'), onclick: seenAll, ferme: unseenByMe ? undefined : t('al.seenAll.none'), testid: 'alerts-seen-all' },
        ]
      : pane === 'rules'
        ? [
            ...(rulesWritable ? [{ id: 'new', libelle: t('rules.new'), primaire: true, onclick: () => router.set({ new: 1 }), testid: 'rules-new' }] : []),
            ...(canSilence ? [{ id: 'mute-hour', libelle: t('al.muteHour'), onclick: askMute, testid: 'alerts-mute-hour' }] : []),
            ...(canSilence ? [{ id: 'silence', libelle: t('al.silence.open'), onclick: openSilence, testid: 'silence-open' }] : []),
          ]
        : [],
  );
  // The views of the alerts that go on: the frieze (the cards, `as` absent) and the table (`as=table`).
  const table = $derived(router.query.get('as') === 'table');
  const views = $derived([
    { id: 'frieze', titre: t('al.view.frieze'), picto: 'events' as const, testid: 'alerts-as-frieze' },
    { id: 'table', titre: t('al.view.table'), picto: 'configuration' as const, testid: 'alerts-as-table' },
  ]);
  // The filter of the status is in the address (`status`), so that an indicator of the band leads to it.
  const STATUSES: AlertFilter[] = ['not_seen', 'seen', 'taken'];
  const filter = $derived<AlertFilter>(STATUSES.find((v) => v === router.query.get('status')) ?? 'all');
  // The severity and the object of the alert are in the address too (`sev`, `obj`); the list is read whole, the filtering is local.
  const sev = $derived<AlertSev | undefined>(ALERT_SEVS.find((v) => v === router.query.get('sev')));
  const obj = $derived<AlertObject | undefined>(ALERT_OBJECTS.find((v) => v === router.query.get('obj')));
  // Koncierge cannot write (a full disk): the views and the takings are not noted, and the page says so.
  let writeBlocked = $state(false);
  const failingChannels = $derived((list?.channel_settings ?? []).filter((c) => c.failing));
  // The alert being taken and its word.
  let claiming = $state<number | null>(null);
  let word = $state('');
  let claimFailure = $state('');
  /** Said under the card of a root that was taken alone, because an alert linked to it had closed. */
  let takeNote = $state<{ ep: number; text: string } | null>(null);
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
  const aloneSince = $derived(closedSince.filter((e) => outcomeOf(e) === 'alone'));
  // The age of the alerts is read at each answer of the poll.
  const now = $derived(list ? Date.now() : 0);
  const counts = $derived(countAlerts(list?.items ?? []));
  const fig = $derived(alertFigures(list, now));
  const takers = $derived([...new Set((list?.items ?? []).flatMap((a) => (a.episode?.taken ? [a.episode.taken.by] : [])))]);
  const shown = $derived(orderAlerts(list?.items ?? []).filter((a) => matchesFilters(a, { status: filter, sev, obj })));
  const groups = $derived(groupByKind(shown));
  const compressed = $derived(isCompressed(shown, groups));
  let groupOpen = $state<Record<string, boolean>>({});
  // In the frieze, one scale for all: the alerts of the types that are not folded make one frieze, each folded type its own.
  const looseAlerts = $derived(groups.filter((g) => !isFolded(g)).flatMap((g) => g.alerts));
  const friezeSpanOf = $derived(friezeSpan(shown, now));
  let claimingKind = $state<string | null>(null);
  const allOpen = $derived(groups.some(isFolded) && groups.filter(isFolded).every((g) => groupOpen[g.kind]));
  // The line « Filtrer »: three groups of toggle blocks in the drawer, one option at a time each. The identifiers of the v33 blocks
  // (`alerts-filter-not_seen`, `-seen`, `-taken`, and `-all` for no status) are kept; the two new groups take theirs.
  const groupes = $derived<Groupe[]>([
    { id: 'status', titre: t('al.filter.st'), options: [
      { id: 'not_seen', titre: `${t('al.filter.not_seen')} (${counts.notSeen})` },
      { id: 'seen', titre: `${t('al.filter.seen')} (${counts.seen})` },
      { id: 'taken', titre: `${t('al.filter.taken')} (${counts.taken})` },
    ] },
    { id: 'sev', titre: t('al.filter.sev'), options: [
      { id: 'severe', titre: t('al.filter.sev.severe') },
      { id: 'watch', titre: t('al.filter.sev.watch') },
    ] },
    { id: 'obj', titre: t('al.filter.obj'), options: [
      { id: 'topic', titre: t('al.filter.obj.topic') },
      { id: 'group', titre: t('al.filter.obj.group') },
      { id: 'broker', titre: t('al.filter.obj.broker') },
    ] },
  ]);
  const FILTER_TESTIDS: Record<string, string> = {
    'status:not_seen': 'alerts-filter-not_seen',
    'status:seen': 'alerts-filter-seen',
    'status:taken': 'alerts-filter-taken',
    'sev:severe': 'alerts-filter-sev-severe',
    'sev:watch': 'alerts-filter-sev-watch',
    'obj:topic': 'alerts-filter-obj-topic',
    'obj:group': 'alerts-filter-obj-group',
    'obj:broker': 'alerts-filter-obj-broker',
  };
  const actifs = $derived([...(filter !== 'all' ? [`status:${filter}`] : []), ...(sev ? [`sev:${sev}`] : []), ...(obj ? [`obj:${obj}`] : [])]);
  // The band: each indicator leads to what it counts (the alerts at its status, the history, the rules where the silences are, the channels).
  const alertsAt = (status?: string) => href(base + '/alerts', status ? { status } : {});
  const band = $derived<Indicateur[]>([
    { id: 'running', valeur: num(fig.running), libelle: [t('al.sum.running'), counts.severe ? t('al.sum.severe', { n: num(counts.severe) }) : ''].filter(Boolean).join(' · '), bulle: t('al.sum.running.tip'), href: alertsAt(), testid: 'summary-alerts-running' },
    { id: 'not-seen', valeur: num(fig.notSeen), libelle: t('al.sum.notSeen'), niveau: fig.notSeen ? 'warn' : undefined, bulle: t('al.sum.notSeen.tip'), href: alertsAt('not_seen'), testid: 'summary-alerts-not-seen' },
    { id: 'taken', valeur: num(fig.taken), libelle: [t('al.sum.taken'), takers.length ? t('al.sum.by', { who: takers.join(', ') }) : ''].filter(Boolean).join(' · '), bulle: t('al.sum.taken.tip'), href: alertsAt('taken'), testid: 'summary-alerts-taken' },
    { id: 'closed', valeur: num(closedSince.length), libelle: [t('al.sum.closed'), sinceVisit?.from ? t('al.sum.closed.d', { from: dateTime(sinceVisit.from) }) : ''].filter(Boolean).join(' · '), bulle: t('al.sum.closed.tip'), href: paneHref('history'), testid: 'summary-alerts-closed' },
    { id: 'alone', valeur: num(aloneSince.length), libelle: [t('al.sum.alone'), aloneSince.length ? t('al.sum.alone.d', { n: num(aloneSince.filter((e) => !e.seen.length).length) }) : ''].filter(Boolean).join(' · '), bulle: t('al.sum.alone.tip'), href: paneHref('history'), testid: 'summary-alerts-alone' },
    { id: 'silenced', valeur: num(fig.silenced), libelle: t('al.sum.silenced'), href: paneHref('rules'), testid: 'summary-alerts-silenced' },
    { id: 'failing', valeur: num(fig.failingChannels), libelle: t('al.sum.failing'), niveau: fig.failingChannels ? 'bad' : 'ok', href: paneHref('channels'), testid: 'summary-alerts-failing' },
  ]);

  // The state and what to do. AL-13 (what keeps the alerts from reaching anyone) is said here, with the identifiers of the four banners
  // of v33; a source that does not answer heads the advice (SO-15), with the link to the health page.
  const sourceCells = $derived(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets') && (x.level === 'warn' || x.level === 'bad')) ?? []);
  const frozen = $derived(sourceCells.length > 0);
  // The identifiers of the four banners of v33, which the advice keeps (as `lib/topics/state.ts` does).
  const BANNER = { noChannel: { testid: 'alerts-no-channel' }, blocked: { testid: 'alerts-write-blocked' }, failed: { testid: 'alerts-read-failed' }, failing: { testid: 'alerts-channel-failing' } };
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list) return undefined;
    const mute = sourceCells.length > 0;
    const noChannel = !list.channels?.length;
    const readFailed = poll.status === 'failed';
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute) conseils.push({ texte: t('al.advice.mute'), texteTestid: 'alerts-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), lien: t('al.advice.muteLink'), testid: 'alerts-advice-mute-link' });
    if (noChannel) conseils.push({ texte: t('alerts.noChannel'), texteTestid: BANNER.noChannel.testid });
    if (writeBlocked) conseils.push({ texte: t('al.write.banner'), texteTestid: BANNER.blocked.testid });
    if (readFailed) conseils.push({ texte: t('al.read.failed', { why: poll.message }), texteTestid: BANNER.failed.testid, action: { texte: t('al.read.retry'), run: () => poll.reload() }, testid: 'alerts-read-retry' });
    for (const c of failingChannels) {
      conseils.push({
        texte: t('al.ch.failing', { name: channelLabel(c.channel), at: timeOfDay(c.failing?.since ?? 0), why: t(`al.reason.${c.failing?.reason || 'other'}` as Key), n: c.failing?.not_reached ?? 0 }),
        texteTestid: BANNER.failing.testid,
        ...(pane !== 'channels' ? { href: paneHref('channels'), lien: t('al.channels.set'), testid: 'alerts-channel-failing-link' } : {}),
      });
    }
    if (counts.severe) conseils.push({ texte: tn('al.advice.severe', counts.severe, { n: counts.severe }), texteTestid: 'alerts-advice-severe' });
    if (canSilence && counts.running > counts.taken) conseils.push({ texte: t('al.advice.take'), texteTestid: 'alerts-advice-take' });
    if (!conseils.length) conseils.push({ texte: t('al.advice.calm'), texteTestid: 'alerts-advice-calm' });
    const niveau = mute ? 'mute' : counts.severe || failingChannels.length ? 'bad' : counts.running || noChannel || writeBlocked || readFailed ? 'warn' : 'ok';
    const texte = mute ? t('al.state.mute') : counts.running ? tn('al.state.running', counts.notSeen, { total: num(counts.running) }) : t('al.state.ok');
    return { niveau, texte, conseils };
  });

  // The durations offered, in minutes: 1 h, 4 h, 24 h, 7 days.
  const durations = $derived([
    { value: 60, text: t('create.hours', { n: 1 }) },
    { value: 240, text: t('create.hours', { n: 4 }) },
    { value: 1440, text: t('create.hours', { n: 24 }) },
    { value: 10080, text: t('create.days', { n: 7 }) },
  ]);

  /** The live problems of the rules with added conditions, by id of alert. */
  let ruleIssues = $state.raw<Record<string, Issue>>({});

  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        try {
          const r = await api.alerts(c, signal);
          if (signal.aborted) return;
          list = r;
          // The values of the conditions added to a rule are in the live problem: read it only when an alert of a rule is there.
          if ((r.items ?? []).some((a) => a.kind === 'rule_crossed')) {
            const live = await api.issues(c, undefined, signal).catch(() => null);
            if (!signal.aborted && live) ruleIssues = Object.fromEntries((live.items ?? []).filter((i) => i.kind === 'rule_crossed' && i.rule?.and?.length).map((i) => [i.id, i]));
          } else ruleIssues = {};
        } catch (e) {
          throw alertFailure(e); // the page says it in its language: the poll keeps the code
        }
      }, true),
    );
    return () => poll.stop();
  });

  /** Opening the detail of an alert notes that the person saw it, the first time only. */
  async function markSeen(a: FollowedAlert) {
    const ep = a.episode;
    if (!ep) return;
    if (!ep.seen.some((v) => v.user === me)) {
      try {
        await api.alertSeen(ep.id);
        poll.reload();
      } catch (e) {
        // The view is not noted, and the detail still opens: a refusal for want of room is said.
        if (writeRefused(e)) writeBlocked = true;
      }
    }
  }

  /** What the button of a root takes: the root only when nobody has it (taking it again says "Reprendre"), and the linked alerts nobody has taken. */
  const toTake = (a: FollowedAlert) => [...(a.episode && !a.episode.taken ? [a.episode.id] : []), ...untakenLinked(a.linked)];
  const takeLabel = (a: FollowedAlert) => {
    const n = untakenLinked(a.linked).length;
    if (!n) return a.episode?.taken ? t('al.take.again') : t('al.take');
    return a.episode?.taken ? tn('al.take.linked', n, { n }) : tn('al.take.root', n, { n });
  };

  async function take(a: FollowedAlert) {
    const ep = a.episode;
    if (!ep || busy) return;
    if (!word.trim() || [...word.trim()].length > 200) {
      claimFailure = t('al.take.required');
      return;
    }
    busy = true;
    claimFailure = '';
    try {
      // A root taken with the alerts linked to it that nobody has taken (figure 5a); a root already taken is not taken again here.
      const ids = toTake(a);
      try {
        await api.alertTake({ cluster, ids: ids.length ? ids : [ep.id], note: word.trim() });
        takeNote = null;
      } catch (e) {
        // Everything or nothing is taken: a linked alert closed since the list was read refuses all, and the root alone is taken.
        if (!(e instanceof ApiError && e.status === 409 && ids.length > 1 && ids[0] === ep.id)) throw e;
        await api.alertTake({ cluster, ids: [ep.id], note: word.trim() });
        takeNote = { ep: ep.id, text: t('al.take.fallback') };
      }
      claiming = null;
      poll.reload();
    } catch (e) {
      if (writeRefused(e)) writeBlocked = true;
      claimFailure = writeRefused(e) ? t('al.write.off') : alertError(e);
      // An alert that is no longer going on: nothing was taken, and the list is read again.
      if (e instanceof ApiError && e.status === 409) {
        claimFailure = t('al.err.take.conflict');
        poll.reload();
      }
    } finally {
      busy = false;
    }
  }

  /** Takes the alerts of a type that nobody has taken, with one word. */
  async function takeGroup(ids: number[]) {
    if (busy) return;
    if (!word.trim() || [...word.trim()].length > 200) {
      claimFailure = t('al.take.required');
      return;
    }
    busy = true;
    claimFailure = '';
    try {
      await api.alertTake({ cluster, ids, note: word.trim() });
      claimingKind = null;
      poll.reload();
    } catch (e) {
      if (writeRefused(e)) writeBlocked = true;
      claimFailure = writeRefused(e) ? t('al.write.off') : alertError(e);
      // An alert that is no longer going on: nothing was taken, and the list is read again.
      if (e instanceof ApiError && e.status === 409) {
        claimFailure = t('al.err.take.conflict');
        poll.reload();
      }
    } finally {
      busy = false;
    }
  }

  /** A closed alert opened by its address is a view like any other: it is noted, once. */
  async function noteSeenPinned(e: AlertEpisode) {
    try {
      await api.alertSeen(e.id);
      if (pinned && pinned !== 'gone' && pinned.id === e.id) pinned = { ...pinned, seen: [...pinned.seen, { user: me, at: Date.now() }] };
    } catch (err) {
      if (writeRefused(err)) writeBlocked = true;
    }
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
          void markSeen(running);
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
  const closeSheet = () => ((claiming = null), router.set({ a: null }));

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
      adding = false;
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
</script>

<!-- The bar of each pane: setting the channels (alerts that go on), a new rule and a silence (rules), and the export of the pane. -->
{#snippet bar()}
  <ActionBar items={barItems}>
    {#if list?.items?.length && pane === 'now'}
      <ExportButton {cluster} view="alerts" title={t('export.title.alerts')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportAlerts} what={t('export.what.alerts')} />
    {:else if pane === 'history' && historyExport}
      <ExportButton {cluster} view="alerts-history" title={t('al.export.title')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={historyExport} what={t('al.export.what')} />
    {:else if pane === 'rules' && rulesExport}
      <ExportButton {cluster} view="rules" title={t('export.title.rules')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={rulesExport} what={t('export.what.rules')} />
    {/if}
  </ActionBar>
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

<Screen id={screenId} {fil} {etat} aide={`${t('pagehelp.alerts')}\n${t('al.def')}`} actions={bar} volets={panes} droite={pane === 'now' && wanted && (running || pinned) ? sheet : undefined}>
{@render banners?.()}

{#if poll.status === 'failed' && !list}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !list}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  <div class="band" data-testid="alerts-band">
    <div class="line">
      <Indicators items={band} testid="alerts-indicators" />
      <a class="go" href={href(base + '/events')} data-testid="alerts-events-link" title={t('al.events.tip')}>{t('al.events.link')} ↗</a>
    </div>
    {#if list.channels.length}<span class="muted small" data-testid="alerts-channels">{t('al.channels.line', { list: list.channels.join(', ') })}</span>{/if}
  </div>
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
    <p class="small" data-testid="alerts-rules-head">
      <b>{t('al.rules.link')}</b>
      <span class="muted"> · {t('al.rules.tip')}</span>
    </p>
    <AlertRules {cluster} bind:exporter={rulesExport} bind:canWrite={rulesWritable} />

  <section class="panel zone" aria-label={t('alerts.silences')}>
    <h2>{t('alerts.silences')}</h2>
    <SilenceFrieze silences={list.silences} {now} canLift={canSilence} {busy} onlift={lift} />

    {#if canSilence && adding}
      <form class="row add" onsubmit={(e) => (e.preventDefault(), silence())}>
        <label>{t('alerts.object')}<input bind:this={silenceInput} bind:value={object} placeholder={t('alerts.objectHint')} data-testid="silence-object" /></label>
        <Blocks label={t('alerts.duration')} choices={durations} value={minutes} onchange={(v) => (minutes = v)} name="silence-minutes" />
        <label>{t('alerts.reason')}<input bind:value={reason} data-testid="silence-reason" /></label>
        <button type="submit" disabled={busy} data-testid="silence-add">{t('alerts.add')}</button>
      </form>
    {/if}
  </section>
  {:else if pane === 'history'}
    <AlertHistory bind:exporter={historyExport} {cluster} {visits} publicUrl={list.public_url} onopen={(e) => router.set({ a: e.id, view: null })} />
  {:else if pane === 'channels'}
    <AlertChannels {cluster} settings={list.channel_settings ?? []} publicUrl={list.public_url} minDurationMs={list.min_duration_ms} onchanged={() => poll.reload()} onclose={() => router.set({ view: null })} />
  {:else}
  <section class="panel zone" aria-label={t('alerts.running')}>
    <h2>{t('alerts.running')}</h2>
    {#if list.items?.length}
      <div class="viewbar" data-testid="alerts-viewbar">
        <ViewSwitch items={views} valeur={table ? 'table' : 'frieze'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
        <div class="fl">
          <FilterLine {groupes} {actifs} onchange={(next) => router.set(alertFilterPatch(actifs, next))} testids={FILTER_TESTIDS}>
            <button type="button" class="all" aria-pressed={filter === 'all'} onclick={() => router.set({ status: null })} data-testid="alerts-filter-all">{t('al.filter.all')} ({counts.running})</button>
          </FilterLine>
        </div>
      </div>
      {#if table}
        {#if shown.length}<AlertsTable alerts={shown} {cluster} {now} />{/if}
      {:else}
      <div class="cards" data-testid="alerts" data-compressed={compressed}>
        {#if compressed}
          <p class="muted small" data-testid="alerts-compressed">
            {t('al.cmp.over', { max: COMPRESS_OVER })}
            <button type="button" onclick={() => (groupOpen = Object.fromEntries(groups.filter(isFolded).map((g) => [g.kind, !allOpen])))} data-testid="alerts-expand-all">{allOpen ? t('al.cmp.fold') : t('al.cmp.all')}</button>
          </p>
          {#if looseAlerts.length}<AlertsFrieze alerts={looseAlerts} {now} mute={frozen} span={friezeSpanOf} wanted={wanted || undefined} card={friezeCard} onopen={(id) => router.set({ a: id })} />{/if}
          {#each groups as g (g.kind)}
            {#if isFolded(g)}
            <details class="grp" open={groupOpen[g.kind] ?? false} ontoggle={(e) => (groupOpen[g.kind] = e.currentTarget.open)} data-testid="alert-group" data-kind={g.kind}>
              <summary>
                <span class="severity {g.worst}">{t(`events.severity.${g.worst}` as Key)}</span>
                <b>{tk(`alerts.kind.${g.kind}`, {}, g.kind)}</b>
                <span class="muted" data-testid="alert-group-count">{t('al.cmp.count', { n: g.alerts.length })}</span>
                {#if canSilence && g.untaken.length}
                  <button type="button" class="claim" disabled={writeBlocked} title={writeBlocked ? t('al.write.off') : undefined} onclick={(e) => (e.preventDefault(), (claimingKind = g.kind), (groupOpen[g.kind] = true), (word = ''), (claimFailure = ''))} data-testid="group-take">{t('al.cmp.take', { n: g.untaken.length })}</button>
                {/if}
              </summary>
              {#if claimingKind === g.kind}
                <form class="claimform" onsubmit={(e) => (e.preventDefault(), takeGroup(g.untaken))} data-testid="group-claim">
                  <label>{t('al.take.word')}<input bind:value={word} maxlength="200" data-testid="group-claim-word" /></label>
                  <button type="submit" class="go2" disabled={busy} data-testid="group-claim-go">{t('al.cmp.take', { n: g.untaken.length })}</button>
                  <button type="button" onclick={() => (claimingKind = null)}>{t('al.take.cancel')}</button>
                  <p class="muted small">{t('al.cmp.take.help', { n: g.untaken.length })}</p>
                  {#if claimFailure}<p class="banner warn">{claimFailure}</p>{/if}
                </form>
              {/if}
              <AlertsFrieze alerts={g.alerts} {now} mute={frozen} span={friezeSpanOf} wanted={wanted || undefined} card={friezeCard} onopen={(id) => router.set({ a: id })} />
            </details>
            {/if}
          {/each}
        {:else}
          <AlertsFrieze alerts={shown} {now} mute={frozen} wanted={wanted || undefined} card={friezeCard} onopen={(id) => router.set({ a: id })} />
        {/if}
        {#if shown.length}<AlertsLegend />{/if}
      </div>
      {/if}
      {#if !shown.length}<p class="muted none" data-testid="alerts-filter-empty">{t('al.filter.none')}</p>{/if}
    {:else}
      <p class="muted none" data-testid="alerts-empty">
        <b>{t('al.empty')}</b>
        {t('alerts.none')}
        {#if closedSince.length}{t('al.empty.closed', { n: closedSince.length })}{:else}{t('al.empty.none')}{/if}
      </p>
      {#if closedSince.length}
        <a class="go" href={paneHref('history')} data-testid="alerts-empty-history">{t('al.empty.seen')} →</a>
        <ul class="night" data-testid="alerts-night">
          {#each closedSince.slice(0, 6) as e (e.id)}
            <li><span class="severity {e.severity}">{t(`events.severity.${e.severity}` as Key)}</span> {tk(`alerts.kind.${e.kind}`, {}, e.kind)} <span class="mono">{cutMiddle(e.subject || e.items?.[0] || '', 28)}</span> · {dateTime(e.opened)} → {dateTime(e.closed)} · {outcomeOf(e) === 'cut' ? t('al.out.cut') : outcomeOf(e) === 'alone' ? t('al.out.alone') : t('al.out.taken', { who: e.taken?.by ?? '' })}{e.seen.length ? '' : ` · ${t('al.band.never')}`}</li>
          {/each}
        </ul>
      {/if}
    {/if}
  </section>
{/if}
{/if}
</Screen>
{#snippet sheet()}
  {#if running}
    <AlertSheet alert={running} {cluster} channels={list?.channels ?? []} settings={list?.channel_settings ?? []} publicUrl={list?.public_url ?? ''} {now} {writeBlocked} onclose={closeSheet} claim={claimForm} />
  {:else if pinned === 'gone'}
    <div data-testid="alert-pinned">
      <p class="muted none" data-testid="alert-pinned-gone">{t('al.gone')}</p>
      <button type="button" onclick={closeSheet} data-testid="alert-sheet-close">{t('al.sheet.close')}</button>
    </div>
  {:else if pinned}
    <div data-testid="alert-pinned"><AlertSheet alert={episodeAsAlert(pinned)} {cluster} channels={list?.channels ?? []} settings={list?.channel_settings ?? []} publicUrl={list?.public_url ?? ''} {now} closed onclose={closeSheet} /></div>
  {/if}
{/snippet}
{#snippet claimForm(a: FollowedAlert)}
  {@const ep = a.episode}
  {#if ep && claiming === ep.id}
    <form class="claimform" onsubmit={(e) => (e.preventDefault(), take(a))} data-testid="alert-claim">
      <label>{t('al.take.word')}<input bind:value={word} maxlength="200" data-testid="alert-claim-word" /></label>
      <button type="submit" class="go2" disabled={busy} data-testid="alert-claim-go">{t('al.take.go')}</button>
      <button type="button" onclick={() => (claiming = null)} data-testid="alert-claim-cancel">{t('al.take.cancel')}</button>
      <p class="muted small">{t('al.take.help')}</p>
      {#if claimFailure}<p class="banner warn">{claimFailure}</p>{/if}
    </form>
  {/if}
  {#if ep && takeNote?.ep === ep.id}<p class="banner warn" data-testid="alert-take-fallback">{takeNote.text}</p>{/if}
{/snippet}
{#snippet friezeCard(a: FollowedAlert)}{@render alertCard(a)}{/snippet}
{#snippet alertCard(a: FollowedAlert)}
  {@const ep = a.episode}
  <AlertCard alert={a} {cluster} {now} issue={ruleIssues[a.id]}>
    {#snippet actions()}
      {#if ep}
        <button type="button" onclick={() => router.set({ a: wanted === ep.id ? null : ep.id })} data-testid="alert-detail-toggle" aria-expanded={wanted === ep.id}>{wanted === ep.id ? t('al.detail.hide') : t('al.detail')}</button>
        {#if canSilence && claiming !== ep.id}
          <button type="button" class="claim" disabled={writeBlocked} title={writeBlocked ? t('al.write.off') : undefined} onclick={() => ((claiming = ep.id), (word = ''), (claimFailure = ''), router.set({ a: ep.id }))} data-testid="alert-take">{takeLabel(a)}</button>
        {/if}
      {/if}
    {/snippet}
  </AlertCard>
{/snippet}

<style>
  .band {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin: 0 0 var(--s3);
    font-size: var(--t1);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s3);
  }
  .line :global(.indicateurs) {
    flex: 1;
    min-width: 0;
  }
  .go {
    font-weight: 500;
  }
  .viewbar {
    display: flex;
    align-items: flex-start;
    gap: var(--s3);
    margin-bottom: var(--s3);
  }
  .fl {
    flex: 1;
    min-width: 0;
  }
  .grp {
    margin: 0 0 var(--s2);
    padding: var(--s1) var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .grp summary {
    display: flex;
    align-items: center;
    gap: var(--s2);
    cursor: pointer;
    padding: var(--s1) 0;
  }
  .night {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
    font-size: var(--t1);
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
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    overflow-x: auto;
  }
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .small {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .cards {
    display: block;
  }
  .add {
    gap: var(--s2);
    margin-top: var(--s2);
    flex-wrap: wrap;
    align-items: flex-end;
  }
  label {
    display: inline-flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .none {
    margin: 0;
    font-size: var(--t1);
  }
</style>
