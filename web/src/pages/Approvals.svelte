<script lang="ts">
  // The requests for approval of a cluster: an action of a family that the cluster submits waits here for
  // a second operator. The list is by state, with how many there are in each; a request opens in the address
  // (`?approval=N`). Its author can only withdraw it. Another operator sees the preview as it was when asked
  // and the preview of now, which is the one approved, and approves (the action then runs under their name,
  // the name typed again if it is destructive) or refuses, with a reason. Nothing here decides for the server:
  // it recomputes and checks everything again.
  import { tick, untrack, type Snippet } from 'svelte';
  import type { Etat } from '../lib/frame.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ApprovalSheet from '../components/exploitation/ApprovalSheet.svelte';
  import ActionPanel from '../components/ActionPanel.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import { approvalsFigures, nextToDecide, oldestOfMine, APPROVALS_PAGE, MEDIAN_DAYS } from '../lib/approvalsFigures';
  import ApprovalsFrieze from '../components/exploitation/ApprovalsFrieze.svelte';
  import ApprovalsByKind from '../components/exploitation/ApprovalsByKind.svelte';
  import ApprovalsBulk from '../components/exploitation/ApprovalsBulk.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { approvalSentence, errorText, leadersAway, noteText } from '../lib/actions';
  import { api, ApiError, type ActionBody, type ApprovalDetail, type ApprovalRequest, type ActionPlan, type BulkResult, type BulkView } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { dateTime, duration, num } from '../lib/format';
  import { de, t, tk, tn, type Key } from '../lib/i18n';
  import { refusalGroupsOf, refusedGesture } from '../lib/refusals';
  import { notice } from '../lib/notice.svelte';
  import { prefs } from '../lib/prefs.svelte';
  import { LIVE_MS, Poll, reloadAll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { assistant } from '../lib/assistant.svelte';
  import { tip } from '../lib/tip';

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

  const STATES = ['pending', 'running', 'executed', 'refused', 'withdrawn', 'expired', 'failed', 'all'] as const;
  type State = (typeof STATES)[number];

  const info = $derived(clusters.byId(cluster));
  const operates = $derived(clusters.operates(cluster));
  const me = $derived(session.info?.user);
  const wanted = $derived(router.num('approval'));
  const status = $derived<State>((STATES as readonly string[]).includes(router.query.get('state') ?? '') ? (router.query.get('state') as State) : 'pending');

  // --- the list ------------------------------------------------------------------------------
  const poll = new Poll();
  /** The source does not answer: what is shown dates from the last reading. */
  const mute = $derived(poll.status === 'failed');
  let items = $state.raw<ApprovalRequest[] | null>(null);
  let counts = $state.raw<Record<string, number>>({});
  // The instant the frieze is drawn at: the one of the last reading.
  let at = $state(Date.now());
  // All the requests, for the band (the list keeps its reading by state).
  let everything = $state.raw<ApprovalRequest[] | null>(null);

  $effect(() => {
    const [c, s, ok] = [cluster, status, operates];
    if (!ok) {
      untrack(() => poll.stop());
      return;
    }
    untrack(() =>
      poll.start(async (signal) => {
        const [r, every] = await Promise.all([api.approvals(c, s, signal), s === 'all' ? null : api.approvals(c, 'all', signal)]);
        if (signal.aborted) return;
        items = r.items ?? [];
        everything = (every ?? r).items ?? [];
        at = Date.now();
        counts = r.counts ?? {};
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });

  // The band: the figures of all the requests read, each indicator leading to the list that explains it.
  const fig = $derived(approvalsFigures(everything, at, me));
  const band = $derived.by<Indicateur[]>(() => {
    const cap = fig.capped ? t('approval.fig.capped', { n: APPROVALS_PAGE }) : undefined;
    const link = (state?: State) => keep(`${base}/approvals`, { state, as: view === 'table' ? 'table' : undefined });
    const d = fig.decided;
    const make = (id: string, valeur: string, o: Partial<Indicateur> & { state?: State }): Indicateur => {
      const { state, ...rest } = o;
      return { id, valeur, libelle: t(`approval.fig.${id}` as Key), bulle: t(`approval.fig.${id}.tip` as Key) + (cap ? ` ${cap}.` : ''), href: link(state), testid: `approvals-figure-${id}`, ...rest };
    };
    return [
      make('todecide', num(fig.toDecide), { niveau: fig.toDecide ? 'warn' : undefined, detail: cap }),
      make('next', fig.next ? (fig.next.left < 0 ? t('approval.fig.late') : duration(fig.next.left)) : '—', {
        niveau: fig.next && fig.next.left < 3_600_000 ? 'bad' : undefined,
        detail: fig.next ? `${fig.next.share} %` : undefined,
      }),
      make('mine', num(fig.mine), { detail: cap }),
      make('decided', num(d.total), { state: 'all', suite: d.total ? stack : undefined, detail: cap }),
      make('median', fig.median === null ? '—' : duration(fig.median), {
        state: 'all',
        serie: { cells: fig.medianCells, from: (at - MEDIAN_DAYS * 86_400_000) / 1000, step: 86_400 },
      }),
      make('failed', num(fig.failed), { state: 'failed', niveau: fig.failed ? 'bad' : undefined, detail: cap }),
    ];
  });

  const choices = $derived<Choice<State>[]>(
    STATES.map((s) => ({ value: s, testid: `approval-state-${s}`, text: t(`approval.state.${s}` as Key), tag: String(s === 'all' ? Object.values(counts).reduce((a, b) => a + b, 0) : (counts[s] ?? 0)) })),
  );

  // The requests of the state shown, as the API serves them (what the request kept of its preview is not in the file).
  const exportRows = () =>
    (items ?? []).map((r) => ({ id: r.id, kind: r.kind, target: r.target, destructive: r.destructive, author: r.author, reason: r.reason, state: r.state, created: r.created, expires: r.expires, decided_by: r.decided_by, decided: r.decided, decision_reason: r.decision_reason, result: r.result }));
  const exportApprovals = (as: Format, when: number) => snapshotJob({ cluster, view: 'approvals', at: when, filters: { state: status === 'all' ? undefined : status }, format: as === 'csv' ? 'csv' : 'json', items: exportRows });

  // The view of the list, kept in the address (`as=table`): the deadlines are the one without it.
  const view = $derived(router.query.get('as') === 'table' ? 'table' : router.query.get('as') === 'kinds' ? 'kinds' : 'due');
  const views = $derived([
    { id: 'due', titre: t('approval.view.due'), picto: 'events' as const, testid: 'approvals-view-due' },
    { id: 'kinds', titre: t('approval.view.kinds'), picto: 'configuration' as const, testid: 'approvals-view-kinds' },
    { id: 'table', titre: t('approval.view.table'), picto: 'configuration' as const, testid: 'approvals-view-table' },
  ]);
  const as = $derived(view === 'due' ? undefined : view);
  const to = (id: number) => keep(`${base}/approvals`, { approval: String(id), state: status === 'pending' ? undefined : status, as });
  const list = $derived(keep(`${base}/approvals`, { state: status === 'pending' ? undefined : status, as }));
  // --- what the list says of a request, and how it is narrowed and sorted (in the browser: the list is the state chosen, already read) ---
  /** The words of an action ("Supprimer un topic"); a kind that has none is shown by its code. */
  const kindWord = (k: string, away?: number[]) => (leadersAway(k, { away }) ? t('approval.kind.placement.leadersAway') : tk(`approval.kind.${k}`, {}, k));
  const GENRE: Record<string, string> = { group: 'offsets', quota: 'acl', scram: 'acl', task: 'connector' };
  const genreOf = (k: string) => {
    const p = k.split('.')[0];
    return GENRE[p] ?? p;
  };
  let genre = $state('');
  let who = $state('');
  let search = $state('');
  let sortBy = $state<'created' | 'kind' | 'target' | 'author' | 'expires'>('created');
  let down = $state(true);
  const sortOn = (c: typeof sortBy) => {
    if (sortBy === c) down = !down;
    else {
      sortBy = c;
      down = c === 'created';
    }
  };
  const countBy = (vals: string[]) => vals.reduce<Record<string, number>>((m, v) => ((m[v] = (m[v] ?? 0) + 1), m), {});
  const genreCounts = $derived(countBy((items ?? []).map((r) => genreOf(r.kind))));
  const whoCounts = $derived(countBy((items ?? []).map((r) => r.author)));
  // The line « Filtrer »: kind and requester are one choice each, the nature (destructive) a toggle. Choices are the ones of the list read.
  let destructiveOnly = $state(false);
  const groupes = $derived([
    { id: 'genre', titre: t('approval.genre.label'), options: Object.keys(genreCounts).sort().map((g) => ({ id: g, titre: tk(`approval.genre.${g}`, {}, g) })) },
    { id: 'who', titre: t('approval.who.label'), options: Object.keys(whoCounts).sort().map((a) => ({ id: a, titre: a })) },
    { id: 'nature', titre: t('approval.nature.label'), options: [{ id: 'destructive', titre: t('approval.destructive') }] },
  ]);
  const actifs = $derived([...(genre ? [`genre:${genre}`] : []), ...(who ? [`who:${who}`] : []), ...(destructiveOnly ? ['nature:destructive'] : [])]);
  const TESTIDS: Record<string, string> = { genre: 'approval-genre-{v}', who: 'approval-who-{v}', nature: 'approval-nature-{v}' };
  const FILTER_TESTIDS = $derived<Record<string, string>>(Object.fromEntries(groupes.flatMap((gr) => gr.options.map((o) => [`${gr.id}:${o.id}`, TESTIDS[gr.id].replace('{v}', o.id)]))));
  // A group of one choice keeps the option that was just added; the others are as they were.
  function pick(next: string[]) {
    const added = next.filter((a) => !actifs.includes(a));
    const one = (g: string) => {
      const mine = next.filter((a) => a.startsWith(`${g}:`));
      return (added.find((a) => a.startsWith(`${g}:`)) ?? mine[0])?.slice(g.length + 1) ?? '';
    };
    genre = one('genre');
    who = one('who');
    destructiveOnly = next.includes('nature:destructive');
  }
  // A click in the view by kind sets (or clears, on the one already set) the choice of the line.
  const flip = (cur: string, v: string) => (cur === v ? '' : v);
  const matches = (r: ApprovalRequest, skip?: 'genre' | 'who') => {
    const q = search.trim().toLowerCase();
    return (skip === 'genre' || !genre || genreOf(r.kind) === genre) && (skip === 'who' || !who || r.author === who) && (!destructiveOnly || r.destructive) && (!q || r.target.toLowerCase().includes(q) || (r.reason ?? '').toLowerCase().includes(q));
  };
  const shown = $derived.by(() => {
    const rows = (items ?? []).filter((r) => matches(r));
    const key = (r: ApprovalRequest) => (sortBy === 'kind' ? kindWord(r.kind, r.away).toLowerCase() : sortBy === 'target' ? r.target.toLowerCase() : sortBy === 'author' ? r.author.toLowerCase() : sortBy === 'expires' ? r.expires : r.created);
    const sign = down ? -1 : 1;
    return rows.slice().sort((a, b) => (key(a) < key(b) ? -sign : key(a) > key(b) ? sign : b.id - a.id));
  });
  const ago = (ms: number) => duration(Date.now() - ms);
  const left = (r: ApprovalRequest) => (r.state === 'pending' ? duration(r.expires - Date.now()) : '');

  // --- one request -----------------------------------------------------------------------------
  let detail = $state.raw<ApprovalDetail | null>(null);
  let missing = $state(false);
  let typed = $state('');
  let why = $state('');
  let busy = $state<'approve' | 'refuse' | 'withdraw' | null>(null);
  let failure = $state('');
  let moved = $state(false);
  let asked = 0;

  async function open(id: number, quiet = false) {
    const n = ++asked;
    if (!quiet) {
      detail = null;
      missing = false;
    }
    try {
      const d = await api.approval(cluster, id);
      if (n === asked) detail = d;
    } catch (e) {
      if (n !== asked) return;
      if (e instanceof ApiError && e.status === 404) missing = true;
      else failure = errorText(e);
    }
  }

  $effect(() => {
    const [id, ok] = [wanted, operates];
    untrack(() => {
      typed = why = failure = '';
      moved = false;
      retry = null;
      asked++;
      detail = null;
      missing = false;
      if (id !== undefined && ok) void open(id);
    });
  });

  const request = $derived(detail);
  const now = $derived(detail?.preview_now);
  const nowPlan = $derived(now && now.fingerprint ? (now as ActionPlan) : null);
  const mine = $derived(!!detail && !!me && detail.author === me);
  const waiting = $derived(detail?.state === 'pending');
  // Every caller is an operator, but not every one who cannot decide a request that waits is its author
  // (a replay onto a cluster that the caller does not operate): only the author withdraws.
  const deciding = $derived(waiting && !!detail?.can_decide);
  const confirmName = $derived(nowPlan?.confirm ?? detail?.confirm ?? '');
  const destructive = $derived(!!(nowPlan?.destructive ?? detail?.destructive));
  const named = $derived(!destructive || (!!confirmName && typed === confirmName));
  const canApprove = $derived(!!detail?.can_approve && !!nowPlan && named && busy === null);
  const ask = $derived(detail?.preview as ActionPlan | undefined);
  // The preview of the request has a fingerprint to compare: otherwise, the sentence says it may have changed.
  // The fingerprint does not move for what follows the log (a replay of the whole log): the content of the two previews is compared too.
  // A gesture to produce is compared by the server (plan_moved): what the preview of now adds for who may read it (the content, the key) and what the one
  // that the request kept has of the digests are no change, and the two previews are not served alike.
  const sameContent = (a: ActionPlan, b: ActionPlan) => JSON.stringify([a.before, a.after, a.changes, a.changes_total]) === JSON.stringify([b.before, b.after, b.changes, b.changes_total]);
  const changed = $derived(
    !!ask?.fingerprint && !!nowPlan && (detail?.plan_moved ?? (ask.fingerprint !== nowPlan.fingerprint || !sameContent(ask, nowPlan))),
  );
  const unknown = $derived(!ask?.fingerprint && !!nowPlan);
  /** The error that stopped the preview of now, in words. */
  const errorWords = (e: { code: string; error: string }) => tk(`action.error.${e.code}`, { msg: e.error }, e.error);
  const blockedWhy = $derived.by(() => {
    if (!waiting || !detail?.can_decide || detail.can_approve || !now) return '';
    const text = now.blockers?.length ? now.blockers.map((n) => noteText('blocker', n)).join(' ; ') : now.error ? errorWords(now.error) : '';
    return text.replace(/[.\s]*$/, '.');
  });

  /** What the server said, in words; a request decided or an aperçu that moved says so, and the view is read again. */
  async function fail(e: unknown) {
    const code = e instanceof ApiError ? e.code : '';
    failure = tk(`approval.error.${code}`, { msg: (e as Error).message }, errorText(e, detail?.kind));
    moved = code === 'plan_stale' || code === 'plan_blocked';
    if (detail) await open(detail.id, true);
    if (code === 'plan_stale' || code === 'plan_blocked') failure = '';
  }

  async function decide(what: 'approve' | 'refuse' | 'withdraw') {
    if (!detail || busy) return;
    const d = detail;
    busy = what;
    failure = '';
    moved = false;
    try {
      if (what === 'approve') await api.approve(cluster, d.id, nowPlan!.fingerprint, destructive ? typed : undefined);
      else if (what === 'refuse') await api.refuse(cluster, d.id, why.trim());
      else await api.withdraw(cluster, d.id);
      notice.show({ text: t(`approval.done.${what === 'approve' ? 'executed' : what === 'refuse' ? 'refused' : 'withdrawn'}` as Key, { id: d.id }) });
      if (wanted === d.id) {
        typed = why = '';
        await open(d.id, true);
      }
      void clusters.load();
      if (what === 'approve') void reloadAll();
    } catch (e) {
      // The request open is no longer this one: its error and its reopening are not for the one in front of the eyes.
      if (wanted === d.id) await fail(e);
    } finally {
      busy = null;
    }
  }

  // The target of a replay may not be in the store of the clusters (an operator of the source alone does not list it): the server gives its name.
  const nameOf = (id: string) => clusters.byId(id)?.name ?? (id === detail?.target_cluster ? detail.target_cluster_name : undefined) ?? id;
  /** « Exigée par la famille messages de Lyon » : which family of which cluster asks for the approval of a replay onto another cluster. */
  const requiredBy = (list: { cluster: string; families: string[] }[]) =>
    t('approval.d.requiredBy', {
      parts: new Intl.ListFormat(prefs.lang, { type: 'conjunction' }).format(
        // The families are named as in the configuration (actions.approval).
        list.map((r) => tn('approval.d.requiredFamily', r.families.length, { families: new Intl.ListFormat(prefs.lang, { type: 'conjunction' }).format(r.families), de: de(nameOf(r.cluster)) })),
      ),
    });
  // A replay onto another cluster is decided by an operator of both.
  const ownNote = $derived(
    detail?.target_cluster
      ? t('approval.d.ownNoteBoth', { de: de(info?.name ?? cluster), de2: de(nameOf(detail.target_cluster)) })
      : t('approval.d.ownNote', { cluster: info?.name ?? cluster, de: de(info?.name ?? cluster) }),
  );
  // A stop of Koncierge in the middle of a run fails the request with a result that begins so (store.InterruptedResult): the
  // action may have run, in whole or in part, which "failed" does not say. The state of the API stays failed.
  const refusedGroups = $derived(detail && detail.state === 'failed' && refusedGesture(detail.kind) ? refusalGroupsOf(detail.result) : null);
  const cut = (r: { state: string; result?: string }) => r.state === 'failed' && !!r.result?.startsWith('interrupted:');
  const stateWord = (r: { state: string; result?: string }) => (cut(r) ? t('approval.badge.interrupted') : tk(`approval.badge.${r.state}`, {}, r.state));
  const when = (ms?: number) => (ms ? dateTime(ms) : '');
  const families = $derived(info?.approval ?? []);

  // --- the state and what to do: the worst of a silent source, a request that waits for the caller and the requests that failed; else sound.
  // The sentences carry the figures of all the requests read (the list narrowed by a state is not the whole).
  // (`testid` beside `texteTestid` on the two v33 identifiers: the guard of the identifiers reads `testid:`; the DOM carries `texteTestid`.)
  const etat = $derived.by<Etat | undefined>(() => {
    const conseils: NonNullable<Etat['conseils']> = [];
    if (!operates) {
      conseils.push({ texte: t('approval.operators'), texteTestid: 'approvals-operators', testid: 'approvals-operators' });
      return { niveau: 'warn', texte: t('approval.etat.operators'), conseils };
    }
    if (!everything) return undefined;
    const time = dateTime(at);
    const next = nextToDecide(everything);
    if (mute) conseils.push({ texte: t('approval.advice.mute', { time }), texteTestid: 'approvals-advice-mute' });
    if (fig.toDecide && next) conseils.push({ texte: tn('approval.advice.todecide', fig.toDecide, { n: num(fig.toDecide) }), texteTestid: 'approvals-advice-todecide', href: to(next.id), lien: `${t('approval.advice.open')} ↗`, testid: 'approvals-advice-todecide-link' });
    if (fig.failed) conseils.push({ texte: tn('approval.advice.failed', fig.failed, { n: num(fig.failed) }), texteTestid: 'approvals-advice-failed', href: keep(`${base}/approvals`, { state: 'failed', as }), lien: `${t('approval.advice.open')} ↗`, testid: 'approvals-advice-failed-link' });
    if (families.length) conseils.push({ texte: t('approval.empty.families', { families: families.join(', ') }), texteTestid: 'approvals-families', testid: 'approvals-families' });
    if (!conseils.length) conseils.push({ texte: t('approval.advice.calm'), texteTestid: 'approvals-advice-calm' });
    const niveau = mute ? 'mute' : fig.failed ? 'bad' : fig.toDecide ? 'warn' : 'ok';
    const texte = mute ? t('approval.etat.mute', { time }) : fig.failed ? tn('approval.etat.failed', fig.failed, { n: num(fig.failed) }) : fig.toDecide ? tn('approval.etat.late', fig.toDecide, { n: num(fig.toDecide) }) : t('approval.etat.ok');
    return { niveau, texte, conseils };
  });

  // The balance of a bulk of connectors that was approved, shown from the request: the one who asked finds it here, and prepares from it
  // the retry of the refused ones (a new request, which asks for its own approval).
  const bulk = $derived.by(() => {
    if (detail?.kind !== 'connector.bulk' || detail.state !== 'executed' || !detail.result) return null;
    try {
      const res = JSON.parse(detail.result) as BulkResult;
      return Array.isArray(res.items) ? res : null;
    } catch {
      return null;
    }
  });
  const onretry = (names: string[]) => {
    if (bulk && !mute) retry = { op: bulk.op, connect: bulk.connect, names };
  };
  let retry = $state<{ op: BulkResult['op']; connect: string; names: string[] } | null>(null);
  const retryRequest = $derived<ActionBody | null>(retry ? { kind: 'connector.bulk', op: retry.op, connect: retry.connect, connectors: retry.names } : null);
  // --- the bar: no button writes. With a request open, it gives the focus to the field of the sheet; without one, it opens the request to decide
  // (the earliest deadline that the caller may decide) or the oldest of the caller. The decision stays with the buttons of the sheet.
  // The assistant open hides the sheet (the column shows its block): it is folded first, and the focus goes once the sheet is drawn.
  const focusIn = async (testid: string) => {
    if (assistant.open) {
      assistant.toggle(false);
      await tick();
    }
    document.querySelector<HTMLElement>(`[data-testid="side-panel"] [data-testid="${testid}"]`)?.focus();
  };
  const barItems = $derived.by((): ActionItem[] => {
    const loading = wanted !== undefined && !detail && !missing && !failure;
    const broken = wanted !== undefined && !detail && !missing && !!failure;
    const toDecide = nextToDecide(everything);
    const theirs = oldestOfMine(everything, me);
    const open = wanted !== undefined && !!detail;
    // Why the open request cannot be decided by this caller: the reason of its sheet.
    // (a request that this caller may not decide always has a reason: the one of its sheet, else the plain sentence)
    const noDecide = !open ? '' : !waiting ? t('approval.bar.over') : !detail?.can_decide ? ownNote || t('approval.bar.cannot') : '';
    // « Approuver… » gives the focus to the decision section of the sheet (never a button that writes) when there is no name to retype: closed too, with the reason of the sheet, when
    // that button is (no preview of now, a preview that cannot be approved, a decision under way).
    const approveShut =
      open && deciding && !(destructive && !blockedWhy) && !canApprove
        ? nowPlan
          ? busy
            ? t('approval.approving')
            : t('approval.bar.cannotApprove')
          : t('approval.nopreview', { why: '' }).replace(/[\s:]+$/, '.')
        : '';
    const decide1 = (field: 'typed' | 'refuse') => () => {
      if (open) {
        if (field === 'refuse') focusIn('approval-refuse-reason');
        else focusIn(destructive && !blockedWhy ? 'approval-typed' : 'approval-decide');
      } else if (toDecide) router.go(to(toDecide.id));
    };
    const closed = loading ? t('common.loading') : broken ? failure : open ? noDecide : toDecide ? '' : t('approval.bar.none');
    const withdraw = (): { ferme: string; onclick?: () => void } => {
      if (loading) return { ferme: t('common.loading') };
      if (broken) return { ferme: failure };
      if (open && mine && waiting) return { ferme: '', onclick: () => focusIn('approval-withdraw-zone') };
      return theirs ? { ferme: '', onclick: () => router.go(to(theirs.id)) } : { ferme: t('approval.bar.nomine') };
    };
    const w = withdraw();
    return [
      { id: 'approve', libelle: t('approval.bar.approve'), primaire: true, testid: 'approvals-bar-approve', ferme: closed || (open && blockedWhy ? t('approval.blocked', { why: blockedWhy }) : '') || approveShut || (mute ? t('approval.bar.mute') : '') || undefined, onclick: decide1('typed') },
      { id: 'refuse', libelle: t('approval.bar.refuse'), testid: 'approvals-bar-refuse', ferme: closed || undefined, onclick: decide1('refuse') },
      { id: 'withdraw', libelle: t('approval.withdraw'), testid: 'approvals-bar-withdraw', ferme: w.ferme || undefined, onclick: w.onclick },
    ];
  });
</script>

{#snippet retrying()}
    {#if retry && retryRequest}
      {#key retry}
        <ActionPanel
          {cluster}
          title={tn(`connect.bulk.title.${retry.op}`, retry.names.length, { connect: retry.connect })}
          help={t(`connect.bulk.help.${retry.op}` as Key)}
          request={retryRequest}
          label={(plan) => tn(`connect.bulk.confirm.${retry!.op}`, ((plan.after as BulkView | undefined)?.items ?? []).length)}
          notify={false}
          onclose={() => (retry = null)}
        />
      {/key}
    {/if}
{/snippet}

{#snippet stack()}
  <span class="stack" role="img" aria-label={t('approval.fig.decided.tip')} data-testid="approvals-figure-decided-stack">
    {#each [{ k: 'executed', n: fig.decided.executed }, { k: 'refused', n: fig.decided.refused }, { k: 'failed', n: fig.decided.failed }, { k: 'withdrawn', n: fig.decided.withdrawn }] as { k, n } (k)}
      {#if n}<i class={k} style="flex-grow: {n}"></i>{/if}
    {/each}
  </span>
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems}>
    <ExportButton {cluster} view="approvals" title={t('export.title.approvals')} at={undefined} filters={{ state: status === 'all' ? undefined : status }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportApprovals} what={t('export.what.approvals')} />
  </ActionBar>
{/snippet}

{#snippet side()}
  <ApprovalSheet {list} {missing} {failure} {detail} {mine} {waiting} {moved} {kindWord} {stateWord} {when} {left} {cut} {refusedGroups} {bulk} {onretry} retryShut={mute ? t('approval.bar.mute') : ''} {retrying} {deciding} {nowPlan} {blockedWhy} {changed} {unknown} {ownNote} {requiredBy} {cluster} {ask} {now} {errorWords} bind:typed bind:why {busy} {destructive} {confirmName} {canApprove} {decide} />
{/snippet}

<!-- The sheet of a request is in the column of the right, the list stays behind it; the way back (`approval-back`) closes the sheet and keeps the state and the view. -->
<Screen id={screenId} {fil} {etat} aide={t('pagehelp.approvals')} actions={operates && (items?.length || wanted !== undefined) ? acts : undefined} droite={operates && wanted !== undefined ? side : undefined}>
{@render banners?.()}
{#if operates}
  <div class="bar">
    <Blocks label={t('approval.filter')} {choices} value={status} onchange={(v) => router.set({ state: v === 'pending' ? null : v })} name="approvals-state" />
    <ViewSwitch items={views} valeur={view} onchange={(v) => router.set({ as: v === 'table' || v === 'kinds' ? v : null })} />
  </div>
  {#if everything}<Indicators items={band} testid="approvals-indicators" />{/if}
  {#if items === null}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if items.length === 0}
    <div class="panel empty" data-testid="approvals-empty">
      <CurveIcon name="stamp" size={28} />
      <p><b>{t(status === 'pending' ? 'approval.empty.pending' : 'approval.empty.other')}</b></p>
    </div>
  {:else}
    <section class="panel flt" data-testid="approvals-filters">
      <div class="fl"><FilterLine {groupes} {actifs} onchange={pick} testids={FILTER_TESTIDS} /></div>
      <label class="search"><span class="muted small">{t('approval.search')}</span><input type="search" bind:value={search} placeholder={t('approval.search.hint')} data-testid="approval-search" /></label>
    </section>
    {#if shown.length === 0}
      <div class="panel empty" data-testid="approvals-nothing"><p><b>{t('approval.nothing')}</b></p></div>
    {:else}
    {#if view === 'due'}
    <div class="panel" data-testid="approvals-block-due">
      <ApprovalsFrieze requests={shown} now={at} kindWord={(r) => kindWord(r.kind, r.away)} stateWord={(r) => stateWord(r)} href={to} onopen={(id) => router.go(to(id))} />
    </div>
    {:else if view === 'kinds'}
    <div class="panel" data-testid="approvals-block-kinds">
      <ApprovalsByKind
        byGenre={(items ?? []).filter((r) => matches(r, 'genre'))}
        byWho={(items ?? []).filter((r) => matches(r, 'who'))}
        {genre}
        {who}
        genreOf={genreOf}
        genreWord={(g) => tk(`approval.genre.${g}`, {}, g)}
        stateWord={(s) => tk(`approval.state.${s}`, {}, s)}
        {me}
        ongenre={(g) => (genre = flip(genre, g))}
        onwho={(a) => (who = flip(who, a))}
      />
    </div>
    {:else}
    <div class="panel" data-testid="approvals-block-table">
      <table class="data dense" data-testid="approvals-list">
        <thead>
          <tr>
            {#each [['kind', 'approval.col.action'], ['target', 'approval.col.target'], ['author', 'approval.col.author'], ['created', 'approval.col.asked'], ['expires', 'approval.col.expires']] as [c, label] (c)}
              <th aria-sort={sortBy === c ? (down ? 'descending' : 'ascending') : undefined}>
                <button type="button" class="sortb" data-testid={`approval-sort-${c}`} onclick={() => sortOn(c as typeof sortBy)}>{t(label as Key)}{sortBy === c ? (down ? ' ▼' : ' ▲') : ''}</button>
              </th>
            {/each}
            <th>{t('approval.col.reason')}</th>
            <th>{t('approval.col.state')}</th>
          </tr>
        </thead>
        <tbody>
          {#each shown as r (r.id)}
            <tr data-testid={`approval-row-${r.id}`} data-id={r.id} data-state={r.state} data-target={r.target} data-kind={r.kind}>
              <td><b>{kindWord(r.kind, r.away)}</b>{#if r.destructive} <span class="badge refused">{t('approval.destructive')}</span>{/if}</td>
              <td><a class="mono cut" href={to(r.id)} use:tip={r.target} data-testid="approval-open">{r.target}</a></td>
              <td>{r.author}{#if r.author === me} <span class="me">{t('approval.you')}</span>{/if}</td>
              <td>{ago(r.created)}</td>
              <td>{#if r.state === 'pending'}{left(r)}{:else}<span class="muted">—</span>{/if}</td>
              <td>{#if r.reason}<span class="cut" use:tip={r.reason}>{r.reason}</span>{:else}<span class="muted">—</span>{/if}</td>
              <td><span class="badge {r.state}">{stateWord(r)}</span></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {/if}
    {/if}
  {/if}
  <ApprovalsBulk requests={everything ?? []} href={to} onopen={(id) => router.go(to(id))} {mute} />
{/if}
</Screen>

<style>
  .flt {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--s2) var(--s4);
    padding: var(--s2) var(--s2);
    margin-bottom: var(--s2);
  }
  .search {
    display: grid;
    gap: var(--s1);
  }
  .fl {
    flex: 1 1 20rem;
    min-width: 0;
  }
  .sortb {
    all: unset;
    cursor: pointer;
    font-weight: inherit;
  }
  .sortb:hover,
  .sortb:focus-visible {
    text-decoration: underline;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  .empty {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s3) var(--s4);
  }
  .empty p {
    margin: 0 0 var(--s1);
  }
  .cut {
    display: inline-block;
    max-width: 22rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }
  .me {
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--accent);
    color: var(--accent);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .stack {
    display: inline-flex;
    width: 2.4rem;
    height: 0.5rem;
    vertical-align: middle;
  }
  .stack i {
    flex-basis: 0;
    min-width: 2px;
    background: var(--muted);
  }
  /* The hairline between two parts of the stack: a border, the scale of the charter has no step under 4 px. */
  .stack i + i {
    border-left: 1px solid var(--surface);
  }
  .stack i.executed {
    background: var(--ok);
  }
  .stack i.refused,
  .stack i.failed {
    background: var(--bad);
  }
  .stack i.withdrawn {
    background: var(--warn);
  }
  .badge.pending,
  .badge.running {
    color: var(--accent);
    border-color: var(--accent);
  }
  .badge.executed {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .badge.refused,
  .badge.failed {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .badge.expired {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
</style>
