<script lang="ts">
  // The requests for approval of a cluster: an action of a family that the cluster submits waits here for
  // a second operator. The list is by state, with how many there are in each; a request opens in the address
  // (`?approval=N`). Its author can only withdraw it. Another operator sees the preview as it was when asked
  // and the preview of now, which is the one approved, and approves (the action then runs under their name,
  // the name typed again if it is destructive) or refuses, with a reason. Nothing here decides for the server:
  // it recomputes and checks everything again.
  import { onMount, tick, untrack, type Snippet } from 'svelte';
  import Opened from '../components/approvals/Opened.svelte';
  import Around from '../components/frame/Around.svelte';
  import { targetOfGesture } from '../lib/around';
  import Row from '../components/approvals/Row.svelte';
  import { allRead } from './approvals/lanes';
  import { accountOf, copyOf, fromPlan, fromSummary, gates, targetOf, worst, type ReadDetail } from './approvals/shape';
  import { nextToDecide, oldestOfMine, pills, topline, waiting as waitingOf, familiesSaid } from './approvals/top';
  import { approvedOutcome, focusOf, gate as gateOf, send } from './approvals/decide';
  import { readAddress, serverState, stateParam, translate } from './approvals/address';
  import { merge, ofCluster, outdated, readPending } from './approvals/reading';
  import type { Etat } from '../lib/frame.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Column from '../components/approvals/Column.svelte';
  import ActionPanel from '../components/ActionPanel.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import Summary from '../components/approvals/Summary.svelte';
  import { screenPhoto } from '../lib/photoObjects';
  import Indicators from '../components/frame/Indicators.svelte';
  import Lanes from '../components/approvals/Lanes.svelte';
  import Tables from '../components/approvals/Tables.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { approvalGesture, approvalSentence, errorText, noteText } from '../lib/actions';
  import { api, ApiError, type ActionBody, type ApprovalDetail, type ApprovalRequest, type ActionNote, type ActionPlan, type ApprovalCheck, type ApprovalStats, type BulkResult, type BulkView } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { bytes, dateTime, duration, num } from '../lib/format';
  import type { Words } from './topics/top';
  import { de, t, tk, tn, type Key, type PluralKey } from '../lib/i18n';
  import { refusalGroupsOf, refusedGesture } from '../lib/refusals';
  import { notice } from '../lib/notice.svelte';
  import { prefs } from '../lib/prefs.svelte';
  import { LIVE_MS, Poll, reloadAll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { assistant } from '../lib/assistant.svelte';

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
  /** Who asks, who decides, what changes: the drawing of an empty screen. */
  const LEGEND = { due: ['cut', 'new', 'kept', 'read'], lanes: ['todo', 'blocked', 'cut', 'kept'] } as const;
  const FLOW = [['person', 'ask'], ['stamp', 'decide'], ['cluster', 'change']] as const;

  const info = $derived(clusters.byId(cluster));
  const operates = $derived(clusters.operates(cluster));
  const me = $derived(session.info?.user);
  const wanted = $derived(router.num('approval'));
  const address = $derived(readAddress(router.query));
  // The state read: the three kinds of requests that wait are one reading.
  const status = $derived(serverState(address.state) as State);
  onMount(() => {
    const old = translate(router.query);
    if (old) router.set(old);
  });

  // --- the list ------------------------------------------------------------------------------
  const poll = new Poll();
  /** The cluster runs no action: the server serves no request of it. */
  let closedCluster = $state(false);
  /** The source does not answer: what is shown dates from the last reading. */
  const mute = $derived(poll.status === 'failed');
  // One reading of the list, with the cluster it is of. `everything` is all the requests, for the band (`items` keeps to the state chosen).
  let held = $state.raw<{ cluster: string; items: ApprovalRequest[]; everything: ApprovalRequest[]; counts: Record<string, number>; stats?: ApprovalStats; partial: boolean } | null>(null);
  const current = $derived(ofCluster(held, cluster));
  const items = $derived(current?.items ?? null);
  const everything = $derived(current?.everything ?? null);
  const counts = $derived(current?.counts ?? {});
  const partial = $derived(current?.partial ?? false);
  // The instant the frieze is drawn at: the one of the last reading.
  let at = $state(Date.now());
  // How the waiting requests stand now, by a second reading that holds nothing back; one with no entry was not read again.
  let checks = $state.raw<Record<number, ApprovalCheck | undefined>>({});
  let checking = '';
  async function check(c: string) {
    if (checking === c) return;
    checking = c;
    try {
      const r = await api.approvalsCheck(c);
      if (c === cluster) checks = Object.fromEntries((r.items ?? []).map((i) => [i.id, i.check]));
    } catch {
      if (c === cluster) checks = {};
    } finally {
      if (checking === c) checking = '';
    }
  }
  $effect(() => {
    void cluster;
    checks = {};
  });

  $effect(() => {
    void cluster;
    closedCluster = false;
    // The failure of the cluster left behind is not the one of the cluster shown.
    untrack(() => poll.reset());
  });

  $effect(() => {
    const [c, s, ok] = [cluster, status, operates];
    if (!ok) {
      untrack(() => poll.stop());
      return;
    }
    untrack(() =>
      poll.start(async (signal) => {
        let read;
        try {
          read = await Promise.all([
            readPending((before) => api.approvals(c, 'pending', signal, before)),
            api.approvals(c, 'all', signal),
            s === 'pending' || s === 'all' ? null : api.approvals(c, s, signal),
          ]);
        } catch (e) {
          if (!(e instanceof ApiError && e.code === 'actions_disabled')) throw e;
          closedCluster = true;
          return;
        }
        const [pending, every, other] = read;
        if (signal.aborted) return;
        closedCluster = false;
        const all = merge(every.items ?? [], pending.items);
        held = { cluster: c, items: s === 'pending' ? pending.items : s === 'all' ? all : (other?.items ?? []), everything: all, counts: every.counts ?? {}, stats: every.stats, partial: pending.partial };
        at = Date.now();
        void check(c);
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });

  const fig = $derived({
    toDecide: waitingOf(everything ?? []).todo.length,
    failed: (everything ?? []).filter((r) => r.state === 'failed' && !cut(r) && !unsure(r)).length,
    check: (everything ?? []).filter((r) => cut(r) || unsure(r)).length,
  });
  const words: Words = { t: (k, v) => t(k as Key, v), tn: (k, n, v) => tn(k as PluralKey, n, v) };
  const seen = $derived(mute ? {} : checks);
  const head = $derived(everything ? topline({ requests: everything, counts, stats: current?.stats, checks: seen, stale: mute ? at : undefined, partial, now: at, words }) : null);
  const figures = $derived(
    (head?.items ?? []).map((i) => ({ ...i, href: ['mine', 'notmine', 'failed'].includes(i.id) ? keep(`${base}/approvals`, { state: i.id, as: view === 'table' ? 'table' : undefined }) : i.id === 'destructive' ? keep(`${base}/approvals`, { as: view === 'table' ? 'table' : undefined, nature: 'destructive' }) : undefined })),
  );

  const chips = $derived(pills(everything ?? [], counts, address.state, partial));
  const answered = $derived(!['todo', 'mine', 'notmine', 'running'].includes(address.state));

  // The requests of the state shown, as the API serves them (what the request kept of its preview is not in the file).
  const exportRows = () =>
    (items ?? []).map((r) => ({ id: r.id, kind: r.kind, target: r.target, destructive: r.destructive, author: r.author, reason: r.reason, state: r.state, created: r.created, expires: r.expires, decided_by: r.decided_by, decided: r.decided, decision_reason: r.decision_reason, result: r.result }));
  const exportApprovals = (as: Format, when: number) => snapshotJob({ cluster, view: 'approvals', at: when, filters: { state: status === 'all' ? undefined : status }, format: as === 'csv' ? 'csv' : 'json', items: exportRows });

  // The view of the list, kept in the address (`as=table`): the deadlines are the one without it.
  const view = $derived(address.view === 'table' ? 'table' : address.by === 'kind' ? 'kinds' : address.by);
  const vues = [
    { forme: 'drawing' as const, id: 'draw', testid: 'approvals-view-due' },
    { forme: 'table' as const, id: 'table', testid: 'approvals-view-table' },
  ];
  const kept = $derived({ state: stateParam(address.state) ?? undefined, as: view === 'table' ? 'table' : undefined, by: view === 'kinds' ? 'kind' : view === 'who' ? 'who' : undefined, kind: address.kind, who: address.who, nature: address.destructive ? 'destructive' : undefined, q: address.q || undefined });
  const to = (id: number) => keep(`${base}/approvals`, { approval: String(id), ...kept });
  const list = $derived(keep(`${base}/approvals`, kept));
  // --- what the list says of a request, and how it is narrowed and sorted (in the browser: the list is the state chosen, already read) ---
  /** The words of an action ("Supprimer un topic"); a kind that has none is shown by its code. */
  const kindWord = (k: string, away?: number[], balance?: boolean, summary?: ApprovalRequest['summary']) => {
    const copy = k === 'acl.create' ? copyOf(summary) : null;
    return copy ? t('approval.copy.title', { from: copy.from }) : approvalGesture(k, { away, balance }, tk);
  };
  /** The same words where the target does not come right after them. */
  const gestureWord = (r: ApprovalRequest) => {
    const copy = r.kind === 'acl.create' ? copyOf(r.summary) : null;
    return copy ? t('approval.copy.alone', { from: copy.from }) : kindWord(r.kind, r.away, r.balance);
  };
  const GENRE: Record<string, string> = { group: 'offsets', quota: 'acl', scram: 'acl', task: 'connector' };
  const genreOf = (k: string) => {
    const p = k.split('.')[0];
    return GENRE[p] ?? p;
  };
  const genre = $derived(address.kind ?? '');
  const who = $derived(address.who ?? '');
  let sortBy = $state<'created' | 'kind' | 'target' | 'author' | 'expires'>('created');
  let down = $state(true);
  const actifs = $derived([
    ...(genre ? [{ param: 'kind', testid: `approval-genre-${genre}`, label: tk(`approval.genre.${genre}`, {}, genre) }] : []),
    ...(who ? [{ param: 'who', testid: `approval-who-${who}`, label: who }] : []),
    ...(address.destructive ? [{ param: 'nature', testid: 'approval-nature-destructive', label: t('approval.destructive') }] : []),
  ]);
  // A click on the name of a lane sets (or clears, on the one already set) the choice.
  const flip = (cur: string, v: string) => (cur === v ? null : v);
  const matches = (r: ApprovalRequest) => {
    const q = address.q.trim().toLowerCase();
    return (!genre || genreOf(r.kind) === genre) && (!who || r.author === who) && (!address.destructive || r.destructive) && (!q || r.target.toLowerCase().includes(q) || targetOf(r).toLowerCase().includes(q) || (copyOf(r.summary)?.from ?? '').toLowerCase().includes(q) || (r.reason ?? '').toLowerCase().includes(q) || r.author.toLowerCase().includes(q));
  };
  const shown = $derived.by(() => {
    const by = waitingOf(items ?? []);
    // « To decide » is what the caller may decide; with nothing of the kind, all that waits.
    const narrowed = address.state === 'mine' || address.state === 'notmine' ? by[address.state] : address.state === 'todo' && by.todo.length ? by.todo : (items ?? []);
    const rows = narrowed.filter((r) => matches(r));
    const key = (r: ApprovalRequest) => (sortBy === 'kind' ? kindWord(r.kind, r.away, r.balance, r.summary).toLowerCase() : sortBy === 'target' ? targetOf(r).toLowerCase() : sortBy === 'author' ? r.author.toLowerCase() : sortBy === 'expires' ? r.expires : r.created);
    const sign = down ? -1 : 1;
    return rows.slice().sort((a, b) => (key(a) < key(b) ? -sign : key(a) > key(b) ? sign : b.id - a.id));
  });
  const axes = $derived([
    { value: 'due', testid: 'approvals-by-due', text: t('aps.view.due') },
    { value: 'kind', testid: 'approvals-view-kinds', text: t('aps.view.kind'), tag: String(new Set(shown.map((r) => genreOf(r.kind))).size) },
    { value: 'who', testid: 'approvals-view-who', text: t('aps.view.who'), tag: String(new Set(shown.map((r) => r.author)).size) },
  ]);
  const ago = (ms: number) => duration(Date.now() - ms);
  const left = (r: ApprovalRequest) => (r.state === 'pending' ? duration(r.expires - Date.now()) : '');

  let noteHost = $state<HTMLElement>();

  // --- one request -----------------------------------------------------------------------------
  let detail = $state.raw<ReadDetail | null>(null);
  let missing = $state(false);
  let typed = $state('');
  let why = $state('');
  let busy = $state<'approve' | 'refuse' | 'withdraw' | null>(null);
  let failure = $state('');
  let moved = $state(false);
  let reading = $state(false);
  let unreadable = $state(false);
  let asked = 0;

  async function open(id: number, quiet = false) {
    const n = ++asked;
    const failed = untrack(() => unreadable);
    if (!quiet) {
      detail = null;
      missing = false;
    }
    reading = true;
    unreadable = false;
    try {
      const d = await api.approval(cluster, id);
      if (n !== asked) return;
      detail = { ...d, read_at: Date.now() };
      if (failed) failure = '';
    } catch (e) {
      if (n !== asked) return;
      if (e instanceof ApiError && e.status === 404) missing = true;
      else failure = errorText(e);
      unreadable = true;
    } finally {
      if (n === asked) reading = false;
    }
  }

  $effect(() => {
    const [id, ok] = [wanted, operates];
    void cluster;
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

  // The open request is read again, what is typed kept, when the list or the second reading no longer agree with it.
  $effect(() => {
    const [r, found] = [current, checks];
    if (!r || mute) return;
    untrack(() => {
      const d = detail;
      if (!d || d.id !== wanted || d.cluster !== cluster || busy || reading) return;
      if (outdated(d, r.everything.find((x) => x.id === d.id), found[d.id], !r.partial)) void open(d.id, true);
    });
  });

  const request = $derived(detail);
  const now = $derived(detail?.preview_now);
  const mine = $derived(!!detail && !!me && detail.author === me);
  const waiting = $derived(detail?.state === 'pending');
  const gate = $derived(gateOf({ wanted, cluster, detail, me, now: at, mute, reading, unreadable, check: detail ? seen[detail.id] : undefined }));
  const deciding = $derived(gate.view === 'decide');
  const nowPlan = $derived(gate.plan);
  const ask = $derived(detail?.preview as ActionPlan | undefined);
  /** The error that stopped the preview of now, in words. */
  const errorWords = (e: { code: string; error: string }) => tk(`action.error.${e.code}`, { msg: e.error }, e.error);
  /** What stops a request that waits, in words; empty when nothing does, or when its preview of now is not read. */
  function stops(d: ApprovalDetail | null | undefined): string {
    const p = d?.state === 'pending' ? d.preview_now : undefined;
    const from = (d?.preview?.after as { copy?: { from?: string } } | undefined)?.copy?.from;
    const said = (n: ActionNote) => (n.code === 'copy_source_changed' && from ? t('approval.copy.changed', { from: accountOf(from) }) : noteText('blocker', n));
    const text = p?.blockers?.length ? p.blockers.map(said).join(' ; ') : p?.error ? errorWords(p.error) : '';
    return text && text.replace(/[.\s]*$/, '.');
  }
  const blockedWhy = $derived(detail?.can_decide && !detail.can_approve ? stops(detail) : '');

  // The gesture itself is in `send`: here, what it calls, and what the page says of its answer.
  async function decide(what: 'approve' | 'refuse' | 'withdraw') {
    if (!detail || busy) return;
    const { id, kind } = detail;
    const c = cluster;
    busy = what;
    let outcome: 'executed' | 'failed' | 'unknown' = 'executed';
    failure = '';
    moved = false;
    try {
      await send(what, gate, { id, typed, why }, {
        approve: async (n, fingerprint, confirm) => {
          const r = await api.approve(c, n, fingerprint, confirm);
          outcome = approvedOutcome(r?.approval);
          return r;
        },
        refuse: (n, reason) => api.refuse(c, n, reason),
        withdraw: (n) => api.withdraw(c, n),
        done: async () => {
          notice.show({ text: t(`approval.done.${what === 'approve' ? outcome : what === 'refuse' ? 'refused' : 'withdrawn'}` as Key, { id }) });
          if (wanted === id) {
            typed = why = '';
            await open(id, true);
          }
          void clusters.load();
          if (what === 'approve') void reloadAll();
        },
        wanted: () => wanted,
        code: (e) => (e instanceof ApiError ? e.code : ''),
        say: (e, stale) => {
          failure = e ? tk(`approval.error.${e instanceof ApiError ? e.code : ''}`, { msg: (e as Error).message }, errorText(e, kind)) : '';
          moved = stale;
        },
        reread: (n) => open(n, true),
      });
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
  const unsure = (r: { state: string; result?: string }) => r.state === 'failed' && !!r.result?.startsWith('unknown:');
  const stateWord = (r: { state: string; result?: string }) => (unsure(r) ? t('approval.badge.unknown') : cut(r) ? t('approval.badge.interrupted') : tk(`approval.badge.${r.state}`, {}, r.state));
  const when = (ms?: number) => (ms ? dateTime(ms) : '');
  const families = $derived(info?.approval ?? []);
  const last = $derived((everything ?? []).filter((r) => r.decided).sort((a, b) => b.decided! - a.decided!)[0]);

  // --- the drawing: one request open (the one of the address, else the first to expire), the others a line each.
  const drawn = $derived([...shown].sort((a, b) => Number(b.state === 'pending') - Number(a.state === 'pending') || (a.state === 'pending' ? a.expires - b.expires : (b.decided ?? b.expires) - (a.decided ?? a.expires))));
  const opened = $derived<ApprovalRequest | undefined>(wanted === undefined ? drawn[0] : (drawn.find((r) => r.id === wanted) ?? detail ?? undefined));
  // Without one in the address, the detail of the first is read for its drawing, once a minute; a preview that holds messages is left alone.
  let peek = $state.raw<ReadDetail | null>(null);
  const peeked = $derived(view !== 'table' && wanted === undefined && opened && opened.kind !== 'message.produce' && opened.kind !== 'topic.replay' ? opened.id : undefined);
  const minute = $derived(Math.floor(at / 60_000));
  $effect(() => {
    const [c, id] = [cluster, peeked];
    void minute;
    if (id === undefined) return;
    const stop = new AbortController();
    api.approval(c, id, stop.signal).then(
      (d) => (peek = { ...d, read_at: Date.now() }),
      () => {
        if (!stop.signal.aborted) peek = null;
      },
    );
    return () => stop.abort();
  });
  // The box of the links of what the request acts on; a request still to be decided keeps it even when it deletes.
  // What a creation asks for is not there until it has run.
  const boxed = $derived(opened && (opened.state === 'executed' || !/[._]create$/.test(opened.kind)) ? targetOfGesture(opened.state === 'executed' ? opened.kind : opened.kind.replace(/delete$/, 'change'), opened.target, cluster) : undefined);
  const read = $derived(opened ? [detail, peek].find((d) => d?.id === opened.id && d.cluster === cluster) ?? null : null);
  const size = (n: number) => bytes(n);
  const openedChange = $derived.by(() => {
    if (!opened) return null;
    const plan = read?.preview_now?.fingerprint ? read.preview_now : read?.preview;
    return (plan && fromPlan(opened.kind, plan, words, size)) || fromSummary(opened.kind, opened.summary, words, size);
  });

  // --- the state and what to do: the worst of a silent source, a request that waits for the caller and the requests that failed; else sound.
  // The sentences carry the figures of all the requests read (the list narrowed by a state is not the whole).
  // (`testid` beside `texteTestid` on the two v33 identifiers: the guard of the identifiers reads `testid:`; the DOM carries `texteTestid`.)
  const etat = $derived.by<Etat | undefined>(() => {
    const conseils: NonNullable<Etat['conseils']> = [];
    if (!operates) {
      conseils.push({ texte: t('approval.operators'), texteTestid: 'approvals-operators', testid: 'approvals-operators' });
      return { niveau: 'warn', texte: t('approval.etat.operators'), conseils };
    }
    if (!everything) {
      if (!mute) return undefined;
      conseils.push({ texte: t('aps.failed', { msg: poll.message }), texteTestid: 'approvals-advice-mute' });
      return { niveau: 'mute', texte: t('aps.failed.short'), conseils };
    }
    const time = dateTime(at);
    const next = nextToDecide(everything);
    if (mute) conseils.push({ texte: t('approval.advice.mute', { time }), texteTestid: 'approvals-advice-mute' });
    if (fig.toDecide && next) conseils.push({ texte: tn(partial ? 'approval.advice.atleast' : 'approval.advice.todecide', fig.toDecide, { n: num(fig.toDecide) }), texteTestid: 'approvals-advice-todecide', href: to(next.id), voir: { more: t('xway.toDecide') }, testid: 'approvals-advice-todecide-link' });
    if (fig.failed) conseils.push({ texte: tn('approval.advice.failed', fig.failed, { n: num(fig.failed) }), texteTestid: 'approvals-advice-failed', href: keep(`${base}/approvals`, { ...kept, state: 'failed' }), voir: { more: t('xway.failed') }, testid: 'approvals-advice-failed-link' });
    if (fig.check) conseils.push({ texte: tn('approval.advice.check', fig.check, { n: num(fig.check) }), texteTestid: 'approvals-advice-check', href: keep(`${base}/approvals`, { ...kept, state: 'failed' }), voir: { more: t('xway.failed') }, testid: 'approvals-advice-check-link' });
    if (families.length) conseils.push({ texte: familiesSaid(families, t, tk, prefs.lang), texteTestid: 'approvals-families', testid: 'approvals-families' });
    if (partial) conseils.push({ texte: t('aps.top.partial.why'), texteTestid: 'approvals-advice-partial' });
    if (!conseils.length) conseils.push({ texte: t('approval.advice.calm'), texteTestid: 'approvals-advice-calm' });
    const niveau = mute ? 'mute' : fig.failed ? 'bad' : fig.toDecide || partial || fig.check ? 'warn' : 'ok';
    const texte = mute ? t('approval.etat.mute', { time }) : fig.failed ? tn('approval.etat.failed', fig.failed, { n: num(fig.failed) }) : partial ? (fig.toDecide ? tn('approval.etat.atleast', fig.toDecide, { n: num(fig.toDecide) }) : t('aps.top.partial')) : fig.toDecide ? tn('approval.etat.late', fig.toDecide, { n: num(fig.toDecide) }) : fig.check ? tn('approval.advice.check', fig.check, { n: num(fig.check) }) : t('approval.etat.ok');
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
    const approveShut = !open || !gate.approve ? '' : gate.approve === 'mute' ? t('approval.bar.mute') : gate.approve === 'nopreview' ? t('approval.nopreview', { why: '' }).replace(/[\s:]+$/, '.') : busy ? t('approval.approving') : t('approval.bar.cannotApprove');
    const decide1 = (what: 'approve' | 'refuse') => () => {
      if (open) focusIn(focusOf(what, gate));
      else if (toDecide) router.go(to(toDecide.id));
    };
    const closed = loading ? t('common.loading') : broken ? failure : open ? noDecide : toDecide ? '' : t('approval.bar.none');
    const withdraw = (): { ferme: string; onclick?: () => void } => {
      if (loading) return { ferme: t('common.loading') };
      if (broken) return { ferme: failure };
      if (open && mine && waiting) return { ferme: '', onclick: () => focusIn(focusOf('withdraw', gate)) };
      return theirs ? { ferme: '', onclick: () => router.go(to(theirs.id)) } : { ferme: t('approval.bar.nomine') };
    };
    const w = withdraw();
    return [
      { id: 'approve', libelle: t('approval.bar.approve'), primaire: true, testid: 'approvals-bar-approve', ferme: closed || (open && blockedWhy ? t('approval.blocked', { why: blockedWhy }) : '') || approveShut || (mute ? t('approval.bar.mute') : '') || undefined, onclick: decide1('approve') },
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

{#snippet stateChips()}
    <div class="pills filtres">
      {#each chips as p (p.id)}
        <button type="button" class="pill" aria-pressed={address.state === p.id} data-testid={`approval-state-${serverState(p.id) === 'pending' && p.id !== 'todo' ? p.id : serverState(p.id)}`} onclick={() => router.set({ state: stateParam(p.id) })}>{t(`aps.pill.${p.id}` as Key)} <b>{p.least ? '≥ ' : ''}{p.n}</b></button>
      {/each}
    </div>
{/snippet}

{#snippet foot()}
  {#if head}<PhotoButton photo={() => screenPhoto(cluster, '/approvals', t('export.what.approvals'), at, head.verdict, head.items)} title={info?.name ?? cluster} object={{ cluster, name: cluster }} testid="approvals-photo" />{/if}
  <ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />
  <ExportButton {cluster} view="approvals" title={t('export.title.approvals')} at={undefined} filters={{ state: status === 'all' ? undefined : status }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportApprovals} what={t('export.what.approvals')} />
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems} />
{/snippet}

{#snippet side()}
  {#if wanted !== undefined && !(mute && items === null && !detail)}
    <Column {list} {missing} {failure} {detail} {mine} {waiting} {moved} {kindWord} {stateWord} {when} {left} {cut} {unsure} {refusedGroups} {bulk} {onretry} retryShut={mute ? t('approval.bar.mute') : ''} {retrying} {gate} {blockedWhy} {ownNote} {requiredBy} {cluster} {ask} {now} {errorWords} bind:typed bind:why {busy} {decide} touches={openedChange?.say} />
  {:else if opened}
    <Summary {cluster} request={opened} kind={kindWord(opened.kind, opened.away, opened.balance, opened.summary)} {when} now={at} touches={openedChange?.say} />
  {/if}
  {#if boxed}<Around {cluster} target={boxed} {keep} at={undefined} />{/if}
{/snippet}

<!-- The sheet of a request is in the column of the right, the list stays behind it; the way back (`approval-back`) closes the sheet and keeps the state and the view. -->
<Screen id={screenId} {fil} {etat} aide={t('pagehelp.approvals')} actions={operates && !closedCluster && (items?.length || wanted !== undefined) ? acts : undefined} droite={operates && !closedCluster ? side : undefined} droiteSansTitre pied={operates && !closedCluster ? foot : undefined} voies={operates && !closedCluster && !boxed ? [{ href: keep(`${base}/flow`, { view: 'physical' }), testid: 'approvals-flow-physical', title: t('flow.viewHelp') }] : undefined} conseilsEnTete tient>
{@render banners?.()}
{#if operates && closedCluster}
  <div class="empty panel" data-testid="approvals-shut"><CurveIcon name="lock" size={28} /><p><b>{t('aps.shut', { cluster: info?.name ?? cluster })}</b></p></div>
{:else if operates && mute && items === null}
  <section class="panel none">
    <Empty testid="approvals-failed" phrase={t('aps.failed', { msg: poll.message })} action={{ texte: t('aps.retry'), testid: 'approvals-retry', onclick: () => poll.reload() }} />
  </section>
{:else if operates}
  <div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
  {#if head}<Indicators items={figures} verdict={head.verdict} testid="approvals-indicators" />{/if}
  {#if items?.length === 0}
    <section class="panel none">
      <Empty testid="approvals-empty" picto="stamp" phrase={t(status === 'pending' ? 'approval.empty.pending' : 'approval.empty.other')}>
        {#snippet exemple()}
          <ol class="flow" data-testid="approvals-empty-flow">
            {#each FLOW as [icon, step] (step)}
              <li><CurveIcon name={icon} size={28} /><span><b>{t(`aps.flow.${step}`)}</b><span class="muted">{t(`aps.flow.${step}.sub`)}</span></span></li>
            {/each}
          </ol>
          {#if (counts.executed ?? 0) + (counts.refused ?? 0) + (counts.withdrawn ?? 0) + (counts.expired ?? 0) + (counts.failed ?? 0) > 0 && address.state !== 'all'}
            <a class="closed" href={keep(`${base}/approvals`, { state: 'all' })} data-testid="approvals-empty-closed">{t('aps.empty.closed')}</a>
          {/if}
          {#if last}<p><a href={to(last.id)} data-testid="approvals-empty-last">{t('aps.empty.last', { target: last.target, state: stateWord(last).toLowerCase(), time: dateTime(last.decided!) })}</a></p>{/if}
        {/snippet}
      </Empty>
      {#if chips.some((p) => p.n)}{@render stateChips()}{/if}
    </section>
  {:else}
  <ChoiceLine
    name="approvals-choice"
    question={address.state === 'all' ? undefined : t(`aps.pill.${address.state}` as Key)}
    {axes}
    axe={address.by}
    onaxe={(v) => router.set({ as: null, by: v === 'due' ? null : v })}
    {vues}
    vue={view === 'table' ? 'table' : 'draw'}
    onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })}
  />
  <section class="panel frame">
    <div class="heads" data-testid="approvals-filters">
      {#if view === 'due'}
        <span>{t('aps.head.who')}</span>
        <span>{t('aps.head.what')}</span>
      {/if}
      <span class="third">
        {#if view === 'due' && !mute}<span class="name">{t(answered ? 'aps.head.answer' : 'aps.head.gate')}</span>{/if}
        <input type="search" value={address.q} oninput={(e) => router.set({ q: e.currentTarget.value })} placeholder={t('aps.find')} aria-label={t('aps.find')} data-testid="approval-search" />
      </span>
    </div>
    {#if actifs.length}
      <div class="chips">
        {#each actifs as a (a.param)}
          <button type="button" class="pill" aria-pressed="true" data-testid={a.testid} onclick={() => router.set({ [a.param]: null })}>{a.label} ×</button>
        {/each}
      </div>
    {/if}
    {#if items === null}
      <p class="muted loading">{t('common.loading')}</p>
    {:else if shown.length === 0}
      <div class="empty" data-testid="approvals-nothing"><p><b>{t('approval.nothing')}</b></p></div>
    {:else if view === 'table'}
    <div class="scroll" data-testid="approvals-block-table">
      <Tables
        rows={shown}
        sort={sortBy}
        {down}
        onsort={(c, d) => {
          sortBy = c as typeof sortBy;
          down = d;
        }}
        href={to}
        word={gestureWord}
        change={(r) => fromSummary(r.kind, r.summary, words, size)?.say ?? '—'}
        held={(r) => (r.state === 'pending' ? t(`aps.gate.${worst(gates(r, null, seen[r.id]))!.code}` as Key) : (r.decision_reason ?? r.decided_by ?? '—'))}
        state={stateWord}
        since={(r) => ago(r.created)}
        {left}
        heldTone={(r) => (r.state === 'pending' ? { allow: 'ok', deny: 'bad', unread: 'unk' }[worst(gates(r, null, seen[r.id]))!.state] : undefined)}
        {me}
        stale={mute}
      />
    </div>
    {:else}
    <div class="drawn" data-testid={`approvals-block-${view}`}>
      {#if opened}
        <Opened {cluster} request={opened} detail={mute ? null : read} change={openedChange} gates={gates(opened, mute ? null : read, seen[opened.id], at)} word={kindWord(opened.kind, opened.away, opened.balance, opened.summary)} state={stateWord(opened)} now={at} href={to(opened.id)} calm={cut(opened) || unsure(opened)} why={stops(mute ? null : read)} />
      {/if}
      {#if view === 'due'}
        {#each drawn.filter((r) => r.id !== opened?.id) as r (r.id)}
          <Row request={r} change={fromSummary(r.kind, r.summary, words, size)} gates={gates(r, null, seen[r.id])} word={kindWord(r.kind, r.away, r.balance, r.summary)} state={stateWord(r)} now={at} href={to(r.id)} calm={cut(r) || unsure(r)} />
        {/each}
      {:else}
        <Lanes
          requests={shown}
          all={everything ?? []}
          people={view === 'who'}
          keyOf={(r) => (view === 'kinds' ? genreOf(r.kind) : r.author)}
          label={(k) => (view === 'kinds' ? tk(`approval.genre.${k}`, {}, k) : k === me ? `${k} (${t('approval.you')})` : k)}
          word={gestureWord}
          checks={seen}
          complete={allRead(counts, (everything ?? []).length)}
          opened={opened?.id}
          now={at}
          href={to}
          onlane={(k) => router.set(view === 'kinds' ? { kind: flip(genre, k) } : { who: flip(who, k) })}
        />
      {/if}
    </div>
    {/if}
    <div class="foot">
      {@render stateChips()}
      {#if view !== 'table' && shown.length}
        <ul class="legend" data-testid="approvals-legend">
          {#each view === 'due' ? LEGEND.due : LEGEND.lanes as k (k)}<li><i class={k}></i>{t(`aps.legend.${k}`)}</li>{/each}
        </ul>
      {/if}
    </div>
  </section>
  {/if}
{/if}
</Screen>

<style>
  /* However many requests wait, they scroll in their frame, under its heads and over its foot. */
  .frame {
    container-type: inline-size;
    display: flex;
    flex-direction: column;
    padding: var(--s3);
  }
  .frame > * {
    flex: none;
  }
  .frame > .drawn,
  .frame > .scroll {
    flex: 0 1 auto;
    min-height: 0;
    overflow: auto;
  }
  /* The same columns as the requests below. */
  .heads {
    display: grid;
    grid-template-columns: minmax(8rem, 10rem) minmax(0, 1fr) minmax(12rem, 16rem);
    align-items: center;
    gap: var(--s5);
    margin-bottom: var(--s2);
    color: var(--muted);
    font-size: var(--t2);
  }
  .third {
    grid-column: 3;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: var(--s2);
    min-width: 0;
  }
  .third .name {
    margin-right: auto;
    white-space: nowrap;
  }
  .third input {
    min-width: 0;
    flex: 0 1 11rem;
  }
  @container (max-width: 760px) {
    .heads {
      grid-template-columns: minmax(0, 1fr);
    }
    .heads > span:not(.third),
    .third .name {
      display: none;
    }
    .third {
      grid-column: 1;
    }
  }
  .chips,
  .pills {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .chips {
    margin-bottom: var(--s2);
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2) var(--s4);
    margin-top: var(--s3);
  }
  .none .pills {
    margin-top: var(--s3);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
    color: var(--muted);
    font-size: var(--t2);
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .legend i {
    --c: var(--accent);
    width: 1.5rem;
    height: 0.8rem;
    border: 1px solid var(--c);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--c) 12%, var(--surface)), color-mix(in srgb, var(--c) 35%, var(--surface)));
  }
  .legend .read {
    --c: var(--series-2);
  }
  .legend .blocked {
    --c: var(--bad);
    border-width: 2px;
  }
  .legend .cut {
    --c: var(--bad);
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--bad) 55%, var(--surface)) 0 2px, var(--surface) 2px 5px);
  }
  .legend .new {
    border-style: dashed;
    background: none;
  }
  .flow {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: var(--s5);
    margin: var(--s3) 0 var(--s4);
    padding: 0;
    list-style: none;
    font-size: var(--t2);
  }
  .flow li {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-width: 13rem;
    padding: var(--s4);
    border: 1px dashed var(--accent);
    border-radius: var(--r2);
    text-align: left;
  }
  .flow li > span {
    display: grid;
  }
  .flow b {
    color: var(--text);
  }
  .closed {
    display: inline-block;
    padding: var(--s2) var(--s4);
    border-radius: var(--r2);
    background: var(--accent);
    color: var(--surface);
    font-size: var(--t2);
    font-weight: 600;
    text-decoration: none;
  }
  .pill {
    border-radius: 999px;
    font-size: var(--t2);
  }
  .pill[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .none {
    display: flex;
    flex: 1;
    flex-direction: column;
    padding: var(--s3);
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
</style>
