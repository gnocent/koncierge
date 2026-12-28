<script lang="ts">
  // Reading the messages of a topic: the sentence, then what it brought. Every reading is logged, so nothing is read when the screen
  // opens unless the address says exactly where (see `readsOnOpen`); « Lire » reads what the sentence says.
  import { untrack, type Snippet, tick as settled } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import SaveRead from '../../../components/messages/SaveRead.svelte';
  import { api, type TopicRow } from '../../../lib/api';
  import type { ReadEstimate, TopicLog } from '../../../lib/api/messages';
  import { bytes, dateTime, duration, fullRate, num, rate, shortCount, shortTime } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { addressOfRequest, goOnRead, NO_FILTER, readsOnOpen } from '../../../lib/messages/address';
  import { keptKeyFormat } from '../../../lib/messages/keyFormat';
  import { remember } from '../../../lib/messages/recall';
  import { faultSaid, fromParams, NO_PARAMS } from '../../../lib/messages/where';
  import { Reader } from '../../../lib/messages/reader.svelte';
  import { router } from '../../../lib/router.svelte';
  import type { TopicDetail, TopicTimeline } from '../../../lib/api/topics';
  import { clusters } from '../../../lib/clusters.svelte';
  import Say from '../Say.svelte';
  import { markRead, readAt, recentTitle } from '../topics';
  import Topics from '../Topics.svelte';
  import { addressOf, costDetail, costOf, lastOf, piecesOf, requestOf } from './ask';
  import Before from './Before.svelte';
  import Chosen from './Chosen.svelte';
  import { again as clicks } from '../../../lib/again.svelte';
  import { choiceOf, groupFacts, partitionNarrow, positionNarrow } from './before';
  import Lanes from './Lanes.svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import Compare from './Compare.svelte';
  import { hiding } from '../../../lib/masking';
  import FigurePanel from './FigurePanel.svelte';
  import Silent from './Silent.svelte';
  import Previous from './Previous.svelte';
  import Refused from './Refused.svelte';
  import Readers from './Readers.svelte';
  import { groupsOf, isLate, waitingAt } from './readers';
  import type { Message } from '../../../lib/api/messages';
  import { fieldColumns, readView, setFieldColumns, setReadView, type ReadView } from '../../../lib/messages/columns.svelte';
  import { idOf as pickId } from '../../../lib/messages/selection';
  import Detail from './Detail.svelte';
  import Export from './Export.svelte';
  import { Tail } from './tail.svelte';
  import Nothing from './Nothing.svelte';
  import { judgedFiltered, toReadAgain } from './filters';
  import { goOnOf, keyAtOf, nothingOf, unprovenOf } from './nothing';
  import Tools from './Tools.svelte';
  import { keptColumns, keptPrevious, lastHandled, oldestFirst, ordered, toggled, type Order, type Two } from './tools';
  import { dayOf, modeOf, shutOf, pick as pickMode } from './what';
  import type { ClusterMap } from '../../../lib/api';
  import { factsOf, jsonByDefault } from './facts';
  import { backFrom, notesOf, offsetRanges, searchesHidden, readToEnd } from './notes';
  import type { TopicMasking } from '../../../lib/api/messages';
  import { session } from '../../../lib/session.svelte';
  import { tip } from '../../../lib/tip';
  import Rows from './Rows.svelte';
  import { rangesOf } from './partitions';
  import Partitions from './Partitions.svelte';
  import { chosenOf, columnsOf, idOf, isJson, newestFirst } from './rows';
  import { advice, refusedAdvice, stopSaid, topline, type Phase, type TopItem } from './top';
  import What from './What.svelte';
  import Where from './Where.svelte';
  import { marksOf, unknownIn } from './back';
  import Undecodable from '../../../components/messages/Undecodable.svelte';

  let { cluster, name, at, recent, onchoose, onadvice, droite = $bindable(), exporter = $bindable(), topic = false }: {
    cluster: string;
    /** The tab of a topic: the sentence does not name it, and says who reads it. */
    topic?: boolean;
    name: string;
    at: number | undefined;
    recent: string[];
    onchoose: (name: string) => void;
    /** The phrase of « Que faire ? », for the screen; null when it has none of its own. */
    onadvice?: (text: string | null, refused?: 'denied' | 'closed') => void;
    /** The column of the screen: the chosen message. */
    droite?: Snippet;
    /** « Exporter », for the foot of the column. */
    exporter?: Snippet;
  } = $props();

  const addr = $derived(addressOf(router.query, keptKeyFormat(cluster, name)));
  // On the tab of a topic, a reading also asks where the consumer groups stand once it is made.
  const request = () => ({ ...requestOf(addr, cluster, name, Date.now()), ...(topic ? { readers: 1 as const } : {}) });

  // The table of before is the list in columns: its view is taken out of the address.
  $effect(() => {
    if (router.query.get('view') === 'table') untrack(() => router.set({ view: null }));
  });

  let open = $state('');

  // What the log says of the topic: its partitions, and whether this account reads it. The collection answers, not the cluster.
  let log = $state.raw<TopicLog | null>(null);
  let logFailure = $state('');
  $effect(() => {
    const [c, n, d] = [cluster, name, at];
    log = null;
    logFailure = '';
    if (!n) return;
    const ctrl = new AbortController();
    api
      .topicLog(c, n, d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (log = r))
      .catch((e) => !ctrl.signal.aborted && (logFailure = (e as Error).message));
    return () => ctrl.abort();
  });

  let estimate = $state.raw<ReadEstimate | null>(null);
  const asked = $derived.by(() => {
    const r = requestOf(addr, cluster, name, Date.now());
    const mode = addr.tail ? 'tail' : r.around !== undefined ? 'around' : r.last !== undefined ? 'last' : r.offset !== undefined ? 'from_offset' : 'date';
    const { key, value, header, field, decoded, where, offset, until, around, before, after, last, limit, keyAs, valueAs } = r;
    // A span moves with the clock: the cost is asked again when the address changes, not at each instant.
    return JSON.stringify({ mode, partition: r.parts ?? r.partition, from: addr.fromSpan ?? r.from, key, value, header, field, decoded, where, offset, until, around, before, after, last, limit, key_as: keyAs || undefined, value_as: valueAs || undefined });
  });
  $effect(() => {
    const [c, n, q] = [cluster, name, asked];
    estimate = null;
    // Who may not read the messages asks nothing: each request would be a refusal in the journal.
    if (!n || !clusters.readsMasking(c)) return;
    const ctrl = new AbortController();
    const { from, ...rest } = JSON.parse(q);
    api
      .messagesEstimate(c, n, { ...rest, from: typeof from === 'string' ? untrack(() => requestOf(addr, c, n, Date.now()).from) : from }, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (estimate = r))
      .catch(() => {});
    return () => ctrl.abort();
  });

  // The day of production, one call per topic, made when a panel first draws it.
  let timeline = $state.raw<TopicTimeline | null | false>(null);
  let drawn = $state(false);
  $effect(() => {
    if (open === 'what' || open === 'partitions' || (reader.page && !reader.page.items?.length) || (log && !log.readable)) drawn = true;
  });
  $effect(() => {
    const [c, n, d, wanted] = [cluster, name, at, drawn];
    timeline = null;
    if (!n || !wanted) return;
    const ctrl = new AbortController();
    api
      .topicTimeline(c, n, { range: '24h', steps: 96, at: d }, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (timeline = r))
      .catch(() => !ctrl.signal.aborted && (timeline = false));
    return () => ctrl.abort();
  });

  // The topic: its leaders, for « broker 11 » and the partition pointed, and its team, for a refusal.
  let detail = $state.raw<TopicDetail | null>(null);
  const leaders = $derived(detail?.partitions ?? null);
  $effect(() => {
    const [c, n, d, wanted] = [cluster, name, at, drawn];
    detail = null;
    if (!n || !wanted) return;
    const ctrl = new AbortController();
    api
      .topic(c, n, d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (detail = r))
      .catch(() => {});
    return () => ctrl.abort();
  });
  // `?group=` alone (the links of a consumer group) places the reading where it has waited the longest.
  $effect(() => {
    const spot = addr.group && log && !addr.placed && addr.offset === undefined && addr.from === undefined && !addr.fromSpan ? waitingAt(log.partitions, addr.group) : null;
    if (spot) untrack(() => router.set(topic ? spot : { partition: spot.partition, around: spot.offset }));
  });
  // Every partition unticked; any change of the address ticks again.
  let none = $state(false);
  // Why the condition being written stops « Lire ».
  let faulty = $state('');
  $effect(() => {
    void [name, addr.partition, addr.parts, addr.everyPart];
    untrack(() => (none = false));
  });

  let masking = $state.raw<TopicMasking | null>(null);
  // The effect depends on this boolean, not on the list of the clusters: a refresh of the list that changes nothing asks nothing again.
  const mayMasking = $derived(clusters.readsMasking(cluster));
  $effect(() => {
    const [c, n, may] = [cluster, name, mayMasking];
    masking = null;
    if (!n || !may) return;
    let gone = false;
    api
      .topicMasking(c, n)
      .then((r) => !gone && (masking = r))
      .catch(() => {});
    return () => (gone = true);
  });

  const maskedHere = $derived.by(() => {
    const rules = masking && !masking.unmasked ? hiding(masking) : [];
    return { key: rules.some((r) => r.field === 'key'), value: rules.some((r) => r.field === 'value' || r.field.startsWith('value.')) };
  });
  let contexts = $state.raw<string[]>([]);
  $effect(() => {
    const c = cluster;
    contexts = [];
    if (!clusters.byId(c)?.schema_registry) return;
    const ctrl = new AbortController();
    api
      .schemas(c, { limit: 1, offset: 0 }, ctrl.signal)
      .then((p) => !ctrl.signal.aborted && (contexts = p.contexts ?? []))
      .catch(() => {});
    return () => ctrl.abort();
  });
  const chosenParts = $derived.by(() => {
    if (addr.parts) return new Set(rangesOf(addr.parts, log?.partitions.map((p) => p.partition) ?? []));
    return addr.partition === undefined ? undefined : new Set([addr.partition]);
  });

  let known = $state.raw(new Map<string, TopicRow>());
  const reader = new Reader();
  const tail = new Tail();
  // Following shows its own messages: the facts of the list are those of what is shown.
  const live = $derived(addr.tail && tail.started);
  const page = $derived(live ? { items: tail.rows, from: 0, next: 0, scanned: tail.read, stopped: 'end' as const, raw_masked: tail.rows.length > 0 && tail.rows.every((m) => !m.raw) } : reader.page);
  const following = $derived(JSON.stringify([cluster, name, at, addr.tail, addr.partition, addr.parts, addr.key, addr.value, addr.header, addr.field, addr.decoded, addr.where, addr.keyAs, addr.valueAs]));
  $effect(() => {
    void following;
    untrack(() => tail.clear());
  });
  $effect(() => () => tail.stop());
  let order = $state<Order>('written');
  const items = $derived(ordered(newestFirst(page?.items ?? []), order));
  const facts = $derived(page ? factsOf(page) : null);
  const covered = $derived(facts && facts.newest !== null && facts.oldest !== null ? facts.newest - facts.oldest : null);
  const fields = $derived(page && facts ? columnsOf(page, facts) : []);
  // Every field can be ticked, those that all messages say the same included.
  const every = $derived(page && facts ? columnsOf(page, { ...facts, same: [] }) : []);
  const columns = $derived(keptColumns(every, fieldColumns(cluster, name), fields));
  let shownColumns = $state.raw<string[]>([]);
  // Columns or JSON text: what the address says, else what this person chose for the topic, else what the documents call for.
  const jsonHere = $derived(items.some(isJson));
  const view = $derived.by((): ReadView => {
    if (!jsonHere || !facts) return 'columns';
    const said = router.query.get('view');
    return said === 'json' || said === 'columns' ? said : (readView(cluster, name) ?? (jsonByDefault(items, facts) ? 'json' : 'columns'));
  });
  function chooseView(v: ReadView) {
    setReadView(cluster, name, v);
    router.set({ view: v });
  }
  // Ticked lines, for « Comparer » and the export; a new page forgets them.
  const picked = new SvelteSet<string>();
  let comparing = $state(false);
  let flip = $state(false);
  let jump = $state.raw<{ i: number } | null>(null);
  let seek = '';
  $effect(() => {
    void [reader.page, live];
    untrack(() => {
      picked.clear();
      comparing = false;
      // The message that a reading was asked for is brought into view.
      const i = seek ? items.findIndex((m) => idOf(m) === seek) : -1;
      jump = i < 0 ? null : { i };
      if (i >= 0) seek = '';
    });
  });
  const ticked = $derived(items.filter((m) => picked.has(pickId(m))));
  // « Comparer au dernier traité »: around a consumer group, its position on the partition read, among all its groups.
  let next = $state<number>();
  // Asked again only when what it asks changes: a message chosen rewrites the address, and the button would leave the page for
  // the time of the answer, under a list being scrolled to that message.
  const nextAsked = $derived(JSON.stringify([cluster, name, at, addr.group, addr.partition]));
  $effect(() => {
    void nextAsked;
    const [c, n, d, group, p] = untrack(() => [cluster, name, at, addr.group, addr.partition] as const);
    next = undefined;
    if (!n || !group || p === undefined) return;
    const ctrl = new AbortController();
    api
      .topicLogOf(c, n, [p], d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (next = r.partitions[0]?.groups?.find((g) => g.group === group)?.offset))
      .catch(() => {});
    return () => ctrl.abort();
  });
  const handled = $derived(addr.partition === undefined ? null : lastHandled(items, addr.partition, next));
  const previous = $derived(keptPrevious(items, page?.structure?.changes?.[0]));
  const isPicked = (two: Two<Message> | null) => !!two && ticked.length === 2 && picked.has(pickId(two.low)) && picked.has(pickId(two.blocking));
  // A pair asked by name reads older first, and says what each side is.
  const named = $derived(isPicked(handled) ? handled : isPicked(previous) ? previous : null);
  const pair = $derived.by((): [Message, Message] | null => {
    if (ticked.length !== 2) return null;
    const [a, b] = named ? [named.low, named.blocking] : oldestFirst(ticked);
    return flip ? [b, a] : [a, b];
  });
  const labels = $derived.by((): [string, string] | undefined => {
    if (!named || named !== handled) return undefined;
    const two: [string, string] = [t(addr.filtered ? 'msgcmp.keptPrev' : 'msgcmp.lastHandled'), t('msgcmp.blocking')];
    return flip ? [two[1], two[0]] : two;
  });
  const note = $derived(!named || !addr.filtered ? undefined : named === handled ? t('msgcmp.filtered', { n: num(named.blocking.offset - named.low.offset) }) : t('msgshape.keptNote'));
  function compareWith(two: Two<Message>) {
    picked.clear();
    picked.add(pickId(two.low));
    picked.add(pickId(two.blocking));
    flip = false;
    comparing = true;
  }
  const tick = (m: Message) => void (picked.delete(pickId(m)) || picked.add(pickId(m)));
  function found(m: Message) {
    router.set({ m: idOf(m) });
    jump = { i: items.indexOf(m) };
  }
  const readable = $derived(!!log?.readable);

  // A click on a partition or on a consumer group of the boxes: the first chooses it (`lu`), the second narrows the sentence to it
  // (that partition alone, or the reading from the position of the group). Nothing is read: « Lire » reads. The page of a consumer
  // group is in another menu, so it never opens by a click.
  const ag = clicks({
    narrow(q, lu) {
      const c = choiceOf(lu);
      if (c?.kind === 'partition') return log?.partitions.some((p) => p.partition === c.id) ? partitionNarrow(q, lu, c.id) : null;
      return c ? positionNarrow(q, lu, log ? groupFacts(log.partitions, c.name, log.offsets_at).at : null) : null;
    },
    widen: () => null,
    chosen: () => (choiceOf(router.query.get('lu')) ? router.query.get('lu') : null),
  });
  const luChoice = $derived(log && choiceOf(router.query.get('lu')) ? router.query.get('lu') : null);

  // An address that does not read leaves what is shown as it is: it fills the sentence, and « Lire » reads.
  const want = $derived(readsOnOpen(addr) ? JSON.stringify(requestOf({ ...addr, limit: 0, keyAs: '', valueAs: '', schemaContext: '' }, cluster, name, 0)) : '');
  $effect(() => {
    if (!want || !readable) return;
    untrack(() => reader.readAddress(request()));
  });
  $effect(() => () => reader.stop());

  // The filters of a reading that was made are kept, for the up arrow of « where » to recall them.
  $effect(() => {
    const done = reader.done?.request;
    if (!done) return;
    const { key = '', value = '', header = '', field = '', decoded = '', where = '' } = done;
    untrack(() => remember(session.info?.user ?? '', done.cluster, done.name, { ...NO_PARAMS, key, value, header, field, decoded, where }));
  });

  // A saved reading opened fills the sentence and reads nothing: said by its name until « Lire ».
  const savedId = $derived(router.num('saved'));
  let opened = $state('');
  $effect(() => {
    const [c, n, id] = [cluster, name, savedId];
    opened = '';
    if (id === undefined || !n) return;
    const ctrl = new AbortController();
    api
      .savedReadings(c, n, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (opened = r.items.find((x) => x.id === id)?.name ?? ''))
      .catch(() => {});
    return () => ctrl.abort();
  });

  // « Enregistrer » keeps the reading that was made, not what the sentence says since.
  let saving = $state(false);
  let saved = $state(false);
  const readBy = $derived(topic && !live ? page?.read_by : undefined);
  // What the list says of itself is of the reading made, not of the sentence written since.
  const filtered = $derived(judgedFiltered(reader.done?.request, addr.filtered));
  const again = $derived(!live && !addr.tail && !!page && !!reader.done && toReadAgain(requestOf(addr, cluster, name, 0), reader.done.request));
  const lateReaders = $derived(readBy ? groupsOf(readBy, items, log?.partitions).filter(isLate).length : 0);
  const pieces = $derived.by(() => {
    const all = piecesOf(addr, { topic: name, partitions: log?.partitions.length, estimate, fields: page?.columns?.length });
    if (!topic) return all;
    const total = readBy?.groups_total ?? log?.groups_total;
    const readers = {
      id: 'readers',
      lead: t('mread.say.readBy'),
      icon: 'people' as const,
      title: total === undefined ? t('mread.say.readersUnknown') : tn('mread.say.groups', total, { n: num(total) }),
      sub: readBy ? (lateReaders ? tn('mread.say.lateOnes', lateReaders, { n: num(lateReaders) }) : '') : t('mread.say.afterReading'),
      shortSub: readBy ? undefined : t('mread.say.afterReadingShort'),
    };
    return [...all.filter((p) => p.id !== 'topic'), readers];
  });
  // While it reads, the time taken so far stands against the most it may take.
  const spent = $derived.by((): [string, string] | null => {
    const p = reader.loading ? reader.progress : null;
    return p && estimate ? [`${num(Math.round(p.elapsed_ms / 100) / 10)} s`, t('mread.say.outOf', { d: duration(estimate.duration_ms) })] : null;
  });
  // « Les derniers » on every partition of a topic that has too many: the server would refuse, a date is asked instead.
  const tooMany = $derived(!!log && modeOf(addr) === 'last' && shutOf('last', addr, log.partitions.length) === 'tooMany');
  // A condition that cannot be read stops « Lire »: one of the address, which the server would refuse, or one still held by the open panel.
  const illegible = $derived([fromParams(addr).and, fromParams(addr).or].flat().map(faultSaid).find(Boolean) || faulty);
  const off = $derived(!reader.loading && !tail.running && (!readable || none || tooMany || !!illegible || (addr.tail && (!!addr.parts || at !== undefined))));
  const why = $derived(!name ? t('donnees.msgs.noTopic') : illegible ? illegible : none ? t('mread.pick.empty') : tooMany ? t('mread.panel.shut.tooMany') : addr.tail && at !== undefined ? t('messages.tailPast') : addr.tail && addr.parts ? t('mread.panel.shut.subset') : log && !log.enabled ? t('messages.disabledScreen') : log && !log.readable ? t('messages.deniedScreen') : undefined);
  const phase = $derived.by((): Phase => {
    if (logFailure) return { kind: 'failed', why: t('common.error', { msg: logFailure }) };
    if (log && !log.enabled) return { kind: 'closed', why: t('messages.disabledScreen') };
    // Short: it stands under the verdict. The sentence that explains is the one of « Lire ».
    if (log && !log.readable) return { kind: 'denied', why: t('mread.refused.myRole', { role: t(`role.${clusters.roleOn(cluster) ?? 'reader'}`).toLowerCase() }) };
    if (reader.failure) return { kind: 'failed', why: reader.failure };
    if (reader.loading) {
      const parts = reader.progress?.partitions;
      return { kind: 'running', done: parts?.filter((p) => p.done).length, total: parts?.length };
    }
    return { kind: 'read' };
  });
  // The bounds of the reading made: the verdict says where it stopped against them, and the line « around » points at is marked.
  const bounds = $derived.by(() => {
    const r = live ? undefined : reader.done?.request;
    if (!r) return undefined;
    const partition = typeof r.partition === 'number' ? r.partition : undefined;
    return { until: r.until, untilOffset: r.untilOffset, around: r.around, merged: partition === undefined, partition, group: addr.group };
  });
  const said = $derived({ phase, facts, topic, readAt: reader.done?.at, single: typeof reader.done?.request.partition === 'number', asked: bounds, next: page?.next, words: { t, tn } });
  // What a reading that found nothing draws, from the reading that was made, not from what the sentence says since.
  const empty = $derived(!!log?.partitions.length && log.partitions.every((p) => p.start === p.end));
  const miss = $derived.by(() => {
    const done = reader.done?.request;
    if (live || !done || !page || page.items?.length) return null;
    const day = timeline ? dayOf(timeline, chosenParts) : null;
    const read = done.partition === 'all' ? undefined : done.partition;
    return { ...nothingOf(page, day, done), keyAt: keyAtOf(estimate?.key_partition, read), goOn: goOnOf(page, read), unproven: unprovenOf(page, done) };
  });
  // Before « Lire »: what it will go through, drawn from the collection. The cluster is not read.
  const ready = $derived(!!name && !!log?.enabled && log.readable && !live && !reader.page && !reader.loading && !reader.failure);
  let map = $state.raw<ClusterMap | null>(null);
  $effect(() => {
    if (ready) drawn = true;
  });
  $effect(() => {
    const [c, d, wanted] = [cluster, at, ready];
    map = null;
    if (!wanted) return;
    const ctrl = new AbortController();
    api
      .map(c, d, ctrl.signal)
      .then((r) => !ctrl.signal.aborted && (map = r))
      .catch(() => {});
    return () => ctrl.abort();
  });
  // How long the production of what will be read lasted; null when the rate is not known.
  const lasts = $derived.by(() => {
    const n = lastOf(addr) ?? addr.limit;
    return estimate?.rate ? (n / estimate.rate) * 1000 : null;
  });
  // Writes the address and reads it: a click on these buttons is a reading asked for.
  function readOn(patch: Record<string, string | number | null>) {
    router.set(patch, false);
    reader.read(request());
  }
  // Goes on from the reading made, not from the sentence.
  function goOnFrom(next: { cursor: string } | { offset: number }) {
    goOnRead(reader.done!.request, addr.group, next);
    reader.read(request());
  }
  const figure = (testid: string, valeur: string, libelle: string): TopItem => ({ id: testid, testid, valeur, libelle });
  const top = $derived.by(() => {
    if (live) {
      return {
        verdict: { niveau: 'note' as const, nom: t(tail.frozen ? 'mread.tail.frozen' : !tail.running ? 'mread.tail.stopped' : tail.opened ? 'mread.tail.running' : 'tail.connecting'), texte: tail.ended || (tail.frozen ? t('tail.frozen', { n: num(tail.held) }) : '') },
        items: [
          figure('tail-stats', num(tail.read), t('mread.tail.read')),
          figure('tail-skipped', num(tail.skipped), t('mread.tail.skipped')),
          ...(tail.passed !== tail.read ? [figure('tail-passed', num(tail.passed), t('mread.tail.passed'))] : []),
          ...(tail.unreadable ? [figure('tail-unreadable', num(tail.unreadable), t('mread.tail.unreadable'))] : []),
        ],
      };
    }
    const line = topline(said);
    if (said.phase.kind === 'denied' || said.phase.kind === 'closed') {
      const e = estimate;
      line.items = [
        ...(e?.rate === undefined ? [] : [figure('messages-top-rate', `${fullRate(e.rate)} msg/s`, t('mread.refused.produced'))]),
        ...(e?.mean_size === undefined ? [] : [figure('messages-top-mean', bytes(e.mean_size), t('mread.refused.mean'))]),
        ...(e ? [figure('messages-top-held', shortCount(e.held), tn('mread.refused.held', e.partitions))] : []),
      ];
    }
    for (const it of line.items) {
      const id = (['size', 'shapes', 'masked'] as const).find((f) => it.id === f);
      if (id && !it.indisponible) it.onclick = () => (figured = figured === id ? '' : id);
    }
    if (miss && !reader.loading && !empty) {
      const first = page?.scanned_first;
      const last = page?.scanned_last;
      line.items = [
        ...(miss.share === null ? [] : [figure('messages-top-share', `${num(Math.round(miss.share * 100))} %`, t('mread.none.share'))]),
        ...(first === undefined || last === undefined ? [] : [figure('messages-top-judged', t('mread.none.range', { from: shortTime(first), to: shortTime(last) }), t('mread.none.period'))]),
        ...(miss.keyAt === null ? [] : [figure('messages-top-key', `p${miss.keyAt}`, t('mread.none.keyPartition'))]),
      ];
    }
    const p = reader.loading ? reader.progress : null;
    if (p) {
      return {
        verdict: { ...line.verdict, texte: [tn('mread.run.messages', p.kept, { n: num(p.kept) }), line.verdict.texte].filter(Boolean).join(', ') },
        items: [
          figure('messages-top-bytes', bytes(p.bytes), t('mread.run.bytes')),
          ...(p.scanned ? [figure('messages-top-mean', `≈ ${bytes(Math.round(p.bytes / p.scanned))}`, t('mread.refused.mean'))] : []),
          figure('messages-top-kept', num(p.kept), t('mread.run.kept')),
        ],
      };
    }
    const missing = page?.read_by?.incomplete || (!!page && log?.groups_incomplete);
    // The broker that the reading still waits for, by its number.
    const waited = !live && page?.stopped === 'connecting' && page.broker !== undefined ? `broker ${page.broker}` : '';
    const more = [waited, missing ? t('mread.top.groupsMissing') : ''].filter(Boolean);
    return more.length ? { ...line, verdict: { ...line.verdict, texte: [line.verdict.texte, ...more].filter(Boolean).join(' · ') } } : line;
  });
  let figured = $state<'' | 'size' | 'shapes' | 'masked'>('');
  $effect(() => {
    void [reader.page, live];
    untrack(() => (figured = ''));
  });
  const refused = $derived(!!log && (!log.enabled || !log.readable));
  const todo = $derived(
    !name ? t('mread.advice.pick') : phase.kind === 'denied' || phase.kind === 'closed' ? refusedAdvice(phase.kind, clusters.byId(cluster)?.name ?? cluster, detail?.summary.team, said.words) : advice(said),
  );
  $effect(() => {
    const [text, shut] = [todo, phase.kind === 'denied' || phase.kind === 'closed' ? phase.kind : undefined];
    untrack(() => onadvice?.(text, shut));
  });
  $effect(() => () => onadvice?.(null));
  const notes = $derived.by(() => {
    const r = live ? undefined : reader.done?.request;
    const askedFrom = r?.around !== undefined ? Math.max(0, r.around - (r.before ?? 0)) : r?.offset;
    const partition = r ? (r.partition === 'all' ? undefined : r.partition) : addr.partition;
    return notesOf({ group: addr.group, partition, askedFrom, bounded: r?.until !== undefined, filtered, searches: searchesHidden(hiding(masking), r ?? addr), merged: r?.partition === 'all', page: page ?? null, log: log?.partitions ?? [], masking, user: session.info?.user ?? '', words: said.words });
  });
  // The format of the key or of the value was changed since the reading made: the list is that of before.
  const reread = $derived.by(() => {
    const done = live ? undefined : reader.done?.request;
    if (!done || !reader.page) return null;
    if ((done.keyAs || 'auto') !== (addr.keyAs || 'auto')) return t('messages.keyAs.reread');
    return (done.valueAs || '') !== (addr.valueAs || '') ? t('messages.readAs.reread') : null;
  });
  const spanLabel = $derived.by(() => {
    const d = top.items.find((i) => i.id === 'covered');
    return d && !d.indisponible ? t('mread.list.readSpan', { d: d.valeur }) : '';
  });
  const chosen = $derived(facts && items.length ? chosenOf(items, facts, router.query.get('m'), addr.around) : -1);
  // Nothing found for a key written on one partition: why it could still be elsewhere.
  const elsewhere = $derived(miss && miss.keyAt !== null && !empty ? reader.done?.request.key : undefined);
  $effect(() => {
    const shown = (refused || chosen >= 0 || elsewhere || luChoice || (!name && recent.length)) && !reader.failure ? column : undefined;
    untrack(() => (droite = shown));
  });
  $effect(() => () => (droite = undefined));
  $effect(() => {
    exporter = exporting;
    return () => (exporter = undefined);
  });
  let lastHost = $state<HTMLElement>();
  const readAtSaid = (n: string) => {
    const at = readAt(cluster, n);
    return at === undefined ? undefined : dateTime(at);
  };
  // Said in the summary for one partition, in its bubble for several.
  const ranges = $derived(offsetRanges(items));
  const rangeSaid = (x: { first: number; last: number }) => t('mread.list.offsets', { first: num(x.first), last: num(x.last) });
  $effect(() => {
    if (name && reader.done) markRead(cluster, name, reader.done.at);
  });
  function go() {
    open = '';
    saving = saved = false;
    if (tail.running) tail.stop();
    else if (reader.loading) reader.stopKeep();
    else if (addr.tail) {
      reader.clear();
      tail.start(requestOf(addr, cluster, name, Date.now()));
    } else {
      // « Lire » starts again: the cursor of « Continuer » leaves the address, and what made it wait for the click: opened again, it reads.
      // The saved reading that filled the sentence leaves it too: named without the wait, it is a link that fills the sentence again and reads nothing.
      if (addr.cursor !== undefined || addr.wait) router.set({ cursor: null, wait: null, saved: null }, false);
      const asked = request();
      reader.read(asked);
      // A duration back from now is counted here, once: the address takes the date read, the request keeps the span for a saved reading.
      if (asked.span) router.set({ from: asked.from! }, false);
    }
  }
  // The registry again (no format), or the values read without it.
  async function forceValue(f: string) {
    router.set({ value_as: f || null }, false);
    await settled();
    reader.read(request());
  }
  // A reading in a context of the registry: the identifiers it does not have are said above the list.
  const context = $derived(live ? '' : (reader.done?.request.schemaContext ?? ''));
  const unknown = $derived(unknownIn(items, context));
  // Around a consumer group: the message it reads next, marked on its line and reached by a button.
  const nextAt = $derived(addr.group && addr.partition !== undefined && next !== undefined ? { partition: addr.partition, offset: next } : undefined);
  const pivot = $derived(bounds?.partition !== undefined && bounds.around !== undefined ? { partition: bounds.partition, offset: bounds.around } : undefined);
  const marks = $derived(marksOf(items, nextAt, pivot));
  const waits = $derived(nextAt && items.find((m) => m.partition === nextAt.partition && m.offset === nextAt.offset));
  function choose(n: string) {
    open = '';
    onchoose(n);
  }
</script>

{#if at !== undefined}
  <p class="banner" data-testid="messages-past">{t('messages.past', { date: dateTime(at) })}</p>
{/if}

<svelte:window onkeydown={ag.escape} />

<Say {pieces} cost={spent ?? costOf(name, estimate)} go={reader.loading || tail.running ? t('mread.say.stop') : t('mread.say.go')} {off} {why} bubble={costDetail(estimate, addr.tail)} bind:open ongo={go}>
  {#snippet panel(id)}
    {#if id === 'what' && name}
      <What {cluster} topic={name} {addr} ids={log?.partitions.map((p) => p.partition) ?? []} {chosenParts} end={log?.partitions.find((p) => p.partition === addr.partition)?.end} {timeline} {covered} {contexts} keyMasked={!!facts?.keys.masked || maskedHere.key} valueMasked={maskedHere.value} />
      <div bind:this={lastHost}></div>
    {:else if id === 'partitions' && log}
      <Partitions mean={detail?.summary.mean_size} groupsMissing={!!log.groups_incomplete} log={log.partitions} {leaders} {timeline} chosen={none ? new Set() : (chosenParts ?? new Set(log.partitions.map((p) => p.partition)))} onnone={(v) => (none = v)} />
    {:else if id === 'where' && name}
      <Where onfault={(w) => (faulty = w)} {cluster} topic={name} params={addr} {page} {estimate} partitions={log?.partitions.length} anyMasked={!!facts?.masked.length || (!!masking && !masking.unmasked && hiding(masking).length > 0)} hiddenFields={masking && !masking.unmasked ? hiding(masking).flatMap((r) => (r.field.startsWith('value.') ? [r.field.slice(6)] : [])) : []} />
    {:else if id === 'readers' && readBy}
      <Readers mode="panel" by={readBy} {items} {cluster} {log} onat={(partition, offset) => ((open = ''), (seek = `${partition}-${offset}`), readOn({ ...NO_FILTER, partition, offset, m: `${partition}-${offset}`, around: null, before: null, after: null, from: null, until: null, until_offset: null, cursor: null, last: null, wait: null, tail: null }))} />
    {:else if id === 'topic'}
      <Topics {cluster} {recent} chosen={name} panel onchoose={choose} />
    {:else}
      <p class="muted">{pieces.find((p) => p.id === id)?.sub}</p>
    {/if}
  {/snippet}
</Say>
<Previous {cluster} {name} {reader} group={addr.group} host={lastHost} onbrought={() => (open = '')} />

{#snippet column()}
  {#if !name}
    <div class="lately" data-testid="messages-topic">
      <h4>{t('mread.side.recent')}</h4>
      {#each recent as n (n)}<button type="button" title={recentTitle(n, known.get(n), { t, tn, rate }, readAtSaid(n))} onclick={() => choose(n)} data-testid={`messages-topic-recent-${n}`}>{n}</button>{/each}
    </div>
  {/if}
  {#if refused}<Refused side {cluster} {name} enabled={!!log?.enabled} team={detail?.summary.team} />{/if}
  {#if luChoice && log}<Chosen {cluster} lu={luChoice} {log} {detail} {timeline} {at} />{/if}
  <div class="chosen">
  {#if facts && items[chosen]}
    <Detail {cluster} topic={name} message={items[chosen]} {facts} {addr} rawMasked={!!page?.raw_masked} readers={[...new Set((log?.partitions ?? []).flatMap((p) => (p.groups ?? []).map((g) => g.group)))]} />
    {#if readBy}<Readers mode="message" by={readBy} {items} message={items[chosen]} />{/if}
  {/if}
  {#if elsewhere}
    <div data-testid="messages-elsewhere">
      <h4>{t('mread.none.elsewhere', { key: elsewhere })}</h4>
      <p>{t('mread.none.elsewhereWhy')}</p>
    </div>
  {/if}
  </div>
{/snippet}

{#snippet exporting()}
  {#if reader.done && !addr.tail && items.length}
    <Export {items} picked={ticked} onclear={() => picked.clear()} done={reader.done} masked={!!facts?.masked.length} />
  {/if}
{/snippet}

{#if name}
  <Indicators items={top.items} verdict={top.verdict} testid="messages-top" />
  {#if figured && page && facts}<FigurePanel id={figured} {cluster} {name} {page} {facts} onclose={() => (figured = '')} />{/if}
{/if}

{#snippet head()}
  <div class="tools">
  <p class="status" role="status" data-testid="messages-status" data-stopped={page?.stopped}>{filtered && page && !live ? tn('messages.found', items.length, { n: num(items.length), scanned: num(page.scanned) }) : items.length ? tn('mread.top.read', items.length) : t('mread.top.nothing')}{#if !live && page && facts}{stopSaid(facts, bounds, page.next, said.words).map((s) => ` · ${s}`).join('')}{/if}</p>
  <Tools {items} {facts} fields={every.map((c) => c.name).filter(Boolean)} shown={shownColumns.filter(Boolean)} picked={ticked.length} {comparing} {saving} onfound={found} oncompare={() => (comparing = !comparing)} onhandled={handled ? () => compareWith(handled) : undefined} onprevious={previous ? () => compareWith(previous) : undefined} oncolumn={(n) => setFieldColumns(cluster, name, toggled(shownColumns, n))} onsave={() => ((saving = !saving), (saved = false))} live={live ? { running: tail.running, frozen: tail.frozen } : undefined} onfreeze={() => tail.freeze()} view={jsonHere ? view : undefined} onview={chooseView} />
  </div>
{/snippet}

{#snippet progress()}
  {@const p = reader.progress}
  {@const parts = p?.partitions ?? []}
  {@const done = parts.filter((x) => x.done).length}
  <div class="run" data-testid="messages-running">
    <span class="bar"><i style={`width:${parts.length ? (100 * done) / parts.length : 0}%`}></i></span>
    {#if p}
      <b data-testid="messages-run-parts">{tn('mread.list.progress', done, { done, total: parts.length })}</b>
      <span class="muted" title={t('messages.run.scanned', { n: num(p.scanned), budget: num(200_000) })} data-testid="messages-run-scanned">{t('mread.run.scanned', { n: num(p.scanned) })}</span>
      <span class="muted" data-testid="messages-run-kept">{t('messages.run.kept', { n: num(p.kept), limit: num(reader.limit) })}</span>
    {/if}
    <span class="gap"></span>
    <button type="button" class="btn" disabled={reader.stopping} onclick={() => reader.stopKeep()} data-testid="messages-stop">{t('mread.list.keepStop')}</button>
  </div>
{/snippet}

<Card testid="messages-list" outils={name && page && !reader.failure && !miss ? head : undefined} plein>
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions (a click in the empty lets go of the choice: Escape does the same) -->
  <div class="inside" onclick={ag.outside}>
    {#if reader.slow}{@render progress()}{/if}
    {#if !live && page?.partitions_failed?.length}
      {@const failed = page.partitions_failed}
      <p class="note failed" role="alert" data-testid="messages-failed">{t('mread.list.failed', { list: failed.map((f) => `p${f.partition}`).join(', '), error: failed[0].error })}</p>
    {/if}
    {#if saving && reader.done}
      <SaveRead {cluster} {name} addr={addressOfRequest(reader.done.request, addr.group)} onsaved={() => ((saving = false), (saved = true))} />
    {/if}
    {#if opened && !reader.done && !reader.loading}<p class="muted note" role="status" data-testid="saved-opened">{t('msgsaved.opened', { name: opened })}</p>{/if}
    {#if again}<p class="note" role="status" data-testid="messages-again">{t('mread.say.again')}</p>{/if}
    {#if saved}<p class="muted note" role="status" data-testid="messages-saved-done">{t('mread.list.saved')}</p>{/if}
    {#if reread}<p class="muted note" role="status" data-testid="messages-reread">{reread}</p>{/if}
    {#each notes as n (n.testid)}<p class="muted note" data-testid={n.testid} use:tip={n.bulle ?? ''}>{n.text}</p>{/each}
    {#if !live && page?.scanned_bytes}
      <p class="muted note" data-testid="messages-scanned-bytes">{t('messages.scannedBytes', { size: bytes(page.scanned_bytes) })}{#if reader.done?.ms !== undefined}{' '}<span data-testid="messages-run-time">{t('mread.list.took', { d: reader.done.ms < 1000 ? `${num(reader.done.ms)} ms` : `${num(Math.round(reader.done.ms / 100) / 10)} s` })}</span>{/if}{#if ranges.length}{' '}<span data-testid="messages-offsets" title={ranges.length > 1 ? ranges.map((x) => `p${x.partition} : ${rangeSaid(x)}`).join('\n') : undefined}>{ranges.length === 1 ? rangeSaid(ranges[0]) : t('mread.list.offsetsBy')}.</span>{/if}</p>
    {/if}
    {#if !name}
      <div class="note" data-testid="messages-pick"><Topics {cluster} {recent} aside onchoose={choose} onknown={(rows) => (known = new Map(rows.map((r) => [r.name, r])))} /></div>
    {:else if logFailure}
      <p class="note" role="alert" data-testid="messages-error">{t('common.error', { msg: logFailure })}</p>
    {:else if log && refused}
      <Refused {cluster} {name} enabled={log.enabled} team={detail?.summary.team} {timeline} />
    {:else if reader.failureCode === 'value_as_masked'}
      <div class="note" role="alert" data-testid="messages-valueas-refused">
        <p>{t('messages.valueAs.refused')}</p>
        <button type="button" class="btn primary" onclick={() => forceValue('')} data-testid="messages-valueas-clear">{t('messages.valueAs.clear')}</button>
      </div>
    {:else if reader.failure}
      <p class="note" role="alert" data-testid="messages-error">{reader.failure}</p>
    {:else if reader.loading && !page}
      {#if !reader.slow}<p class="muted note" data-testid="messages-running">{t('mread.top.running')}</p>
      {:else if reader.progress}<Lanes partitions={reader.progress.partitions} />{/if}
    {:else if miss}
      <Nothing found={miss} {timeline} {chosenParts} {empty} judged={page!.scanned} why={t(`mread.top.stopped.${page!.stopped}` as Parameters<typeof t>[0])} groups={log?.groups_total ?? 0} notJson={page!.not_json ?? 0} keyAt={miss.keyAt} {filtered} unproven={miss.unproven}
        ongoOn={miss.goOn ? () => goOnFrom(miss.goOn!) : undefined}
        onkey={() => readOn({ partition: miss.keyAt, cursor: null })}
        onclear={() => router.set({ key: null, value: null, header: null, field: null, decoded: null, where: null, cursor: null, wait: 1 }, false)}
        onfromdate={() => (router.set(pickMode('date'), false), (open = 'what'))}
        onwait={() => router.set({ tail: 1, wait: 1 }, false)} />
    {:else if ready}
      <Before ag={ag} log={log!} {detail} {map} {timeline} {estimate} {lasts} mode={modeOf(addr)} {chosenParts} from={addr.fromSpan ? requestOf(addr, cluster, name, Date.now()).from : addr.from} />
    {:else if page && facts}
      {#if !live && reader.done}
        {@const as = reader.done.request.valueAs ?? ''}
        <Silent {items} forced={as === 'kafka' ? '' : as} masked={!!masking && !masking.unmasked && hiding(masking).some((r) => r.field === 'value' || r.field.startsWith('value.'))} onforce={forceValue} />
      {/if}
      {#each unknown as u (u.m.schema_id)}<div class="note"><Undecodable m={u.m} ctx={context} n={u.n} /></div>{/each}
      {#if waits}<p class="note"><button type="button" class="btn" onclick={() => found(waits)} data-testid="messages-next-of-group">{t('log.next', { group: addr.group! })} ↓</button></p>{/if}
      {#if !items.length}
        <p class="muted note" data-testid="messages-empty">{t(live && tail.running ? 'mread.tail.waiting' : 'mread.top.nothing')}</p>
      {:else}
        {#if comparing && pair}<Compare {pair} {labels} {note} structure={page.structure} onclose={() => (comparing = false)} oninvert={() => (flip = !flip)} />{/if}
        <div class="rows" data-testid={live ? 'tail' : undefined}><Rows {items} {facts} {marks} group={addr.group} by={readBy} {log} {ag} {columns} {chosen} json={view === 'json'} partitions={log?.partitions.map((p) => p.partition) ?? []} {spanLabel} {order} picked={new Set(ticked.map(idOf))} {jump} onorder={(by) => (order = by)} onpick={(m) => tick(m)} onshown={(n) => (shownColumns = n)} /></div>
        {#if !live && reader.done}
          {@const goOn = goOnOf(page, reader.done.request.partition === 'all' ? undefined : reader.done.request.partition)}
          {@const made = reader.done.request}
          {@const start = log?.partitions.find((p) => p.partition === made.partition)?.start}
          {@const back = backFrom(made, page.from, start)}
          {#if goOn || back !== null}
            <p class="note">
              {#if back !== null}<button type="button" class="btn" onclick={() => goOnFrom({ offset: back })} data-testid="messages-prev">{t('messages.prev')}</button>{/if}
              {#if goOn}<button type="button" class="btn" onclick={() => goOnFrom(goOn)} data-testid="messages-next">{t('mread.none.goOn')}</button>{/if}
            </p>
          {/if}
        {/if}
      {/if}
    {/if}
    {#if !live && page && reader.done && !reader.loading && !reader.failure && !empty}
      {@const ended = readToEnd(reader.done.request, page)}
      {#if ended}
        <p class="muted note" data-testid="messages-end">{ended === 'all' ? t('messages.endAll') : t('messages.end', { offset: num(page.next) })}</p>
      {/if}
    {/if}
  </div>
</Card>

<style>
  /* The status is for the reader of the page: the verdict above says it to the eye. */
  .status {
    position: absolute;
    left: -10000px;
  }
  p {
    margin: 0;
  }
  /* The chosen message scrolls in its own place: the links and the foot of the column stay in sight. */
  :global(.droite section[data-testid='side-detail']:has(> .chosen)) {
    flex: 0 1 auto;
    min-height: 12rem;
  }
  .chosen {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-height: 0;
    overflow: auto;
  }
  .chosen > :global(*) {
    flex: none;
  }
  .lately {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--s2);
    min-width: 0;
  }
  .lately h4 {
    margin: 0;
    font-size: var(--t3);
  }
  .lately button {
    max-width: 100%;
    overflow: hidden;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tools {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
    min-width: 0;
  }
  .banner {
    margin-bottom: var(--s2);
  }
  .inside {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    overflow: hidden auto;
    position: relative;
  }
  .failed {
    color: var(--warn-ink);
  }
  /* The list keeps the height it needs: the card scrolls rather than lay its foot on it. */
  .rows {
    flex: 1 0 auto;
    display: flex;
    flex-direction: column;
  }
  .run {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    font-size: var(--t2);
  }
  .bar {
    flex: 0 1 28rem;
    height: 10px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--accent-soft);
    border-right: 2px solid var(--accent);
  }
  .gap {
    flex: 1;
  }
  .note {
    padding: var(--s2) var(--s3);
  }
</style>
