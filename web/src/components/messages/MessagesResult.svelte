<script lang="ts">
  import { tick } from 'svelte';
  // What a reading found: the way it stopped, the messages in one of three views, and where to go on.
  import { ApiError, type KeyFormat, type Message, type MessagePage, type TopicLog, type ValueFormat } from '../../lib/api';
  import { bytes, dateTime, duration, num, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { tip } from '../../lib/tip';
  import { undecodedWords } from '../../lib/undecoded';
  import { router } from '../../lib/router.svelte';
  import { goOn, goOnAll, restate, type Address } from '../../lib/messages/address';
  import type { ReadRequest } from '../../lib/messages/reader.svelte';
  import { fromParams, LIMITS, newBlock, phrase, toParams, type Block } from '../../lib/messages/where';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ToolsSlot from '../frame/ToolsSlot.svelte';
  import ViewSwitch, { type ViewItem } from '../frame/ViewSwitch.svelte';
  import MessageRaw from '../MessageRaw.svelte';
  import MessageRow from '../MessageRow.svelte';
  import MessageTable from '../MessageTable.svelte';
  import ResultColumns from './ResultColumns.svelte';
  import Compare from './Compare.svelte';
  import Shape from './Shape.svelte';
  import Undecodable from './Undecodable.svelte';
  import KeyFormatBlocks from './KeyFormat.svelte';
  import { INTERNAL_FORMATS, isInternalTopic, VALUE_FORMATS } from '../../lib/messages/valueFormat';
  import PageSearch from './PageSearch.svelte';
  import SchemaCounts from './SchemaCounts.svelte';
  import SizeHistogram from './SizeHistogram.svelte';
  import { filterNamesOf, whatOf } from '../../lib/messages/summary';
  import { messagesHolding } from '../../lib/messages/find';
  import { exportSelection, toExport } from '../../lib/messages/selection';
  import { SvelteSet } from 'svelte/reactivity';
  import { SORTS, sorted, type Sort } from '../../lib/messages/sort';
  import { columns, gridOf, headerColumns, headerNamesOf } from '../../lib/messages/columns.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { enc, href } from '../../lib/router.svelte';

  let {
    addr,
    page,
    loading,
    failure,
    failureCode = '',
    log,
    pivot,
    nextOf,
    searchMasked,
    onread,
    onedit,
    done,
    keyAs,
    keyMasked,
    onkeyas,
    valueMasked,
    onforce,
    readAs,
    onreadas,
    exportOff,
    onexport,
    name,
    screen = false,
  }: {
    /** The reading that the page answers (not the form's address: a partition chosen since waits for « Lire »), and the gestures go on with it. */
    addr: Address;
    page: MessagePage | null;
    loading: boolean;
    failure: string;
    /** The code of the refusal behind `failure`: `value_as_masked` is said here, in the words of the screen, with a way out. */
    failureCode?: string;
    log: TopicLog;
    /** The message the reading is about: the offset asked around, or the one a group reads next. */
    pivot: number | undefined;
    /** The offset the group reads next on the partition read, whatever the reading was asked around. */
    nextOf: number | undefined;
    /** A filter looks into what a rule hides: it says why nothing was found. */
    searchMasked: boolean;
    /** A gesture that goes on (« Suivant », « Continuer ») moved the address: read what it says. */
    onread: () => void;
    /** « Modifier la lecture » (and what the result offers to change): back to the form, on the mode that was read or on the dates. */
    onedit: (focus?: 'date') => void;
    /** What the page answers, and when it was read. */
    done: { request: ReadRequest; at: number } | null;
    /** The format that the keys are asked in: the reading shown may have been made in another (« à relire »). */
    keyAs: KeyFormat | '';
    /** A rule hides the key for this account: the format is ignored by the server. */
    keyMasked: boolean;
    onkeyas: (f: KeyFormat) => void;
    /** A rule hides the value for this account: its decoding cannot be forced (the server refuses). */
    valueMasked: boolean;
    /** « Lire quand même, sans le registre » (a format), « Réessayer le registre » (none). */
    onforce: (f: ValueFormat | '') => void;
    /** « Lire comme » (internal topics): the choice waits for « Lire ». */
    onreadas: (f: ValueFormat) => void;
    /** The format chosen in « Lire comme » (the address), read at the next « Lire ». */
    readAs: ValueFormat | '';
    /** Why the Export button of the form is off, when it is. */
    exportOff?: string;
    /** Takes the focus to the Export button of the form. */
    onexport: () => void;
    name: string;
    screen?: boolean;
  } = $props();

  const partition = $derived(addr.partition);
  const everyPart = $derived(addr.everyPart);
  const offset = $derived(addr.offset);
  const from = $derived(addr.from);
  const until = $derived(addr.until);
  const untilOffset = $derived(addr.untilOffset);
  const around = $derived(addr.around);
  const aroundBefore = $derived(addr.aroundBefore);
  const key = $derived(addr.key);
  const value = $derived(addr.value);
  const group = $derived(addr.group);
  const header = $derived(addr.header);
  const filtered = $derived(addr.filtered);
  const limit = $derived(addr.limit);

  // The view of what was read: the same reading, drawn three ways, so that a change of view reads nothing.
  const VIEWS = ['json', 'raw', 'table'] as const;
  type View = (typeof VIEWS)[number];
  // An offset is only one on its partition: a message is told by both.
  let opened = $state<string | null>(null);
  const idOf = (m: { partition: number; offset: number }) => `${m.partition}:${m.offset}`;
  // A new reading closes the message that was open.
  $effect(() => {
    if (loading) opened = null;
  });
  const clock = $derived(prefs.zone === 'utc' ? t('messages.clockUtc') : t('messages.clockLocal', { zone: Intl.DateTimeFormat().resolvedOptions().timeZone }));

  // The sort of the page read (not of the topic): the search, the selection and the next message follow it. It is forgotten with the page.
  let sortBy = $state<Sort>('read');
  $effect(() => {
    void page;
    sortBy = 'read';
  });
  const sorts = $derived<Choice<Sort>[]>(SORTS.map((v) => ({ value: v, text: t(`messages.sort.${v}` as Key) })));
  const items = $derived(page?.items ?? []);
  // The sort is only for the lines of the JSON view and the search in them: the counts, the range and the export keep the order of reading.
  const shown = $derived(sorted(items, sortBy));
  // The selection of the lines: a page forgets it. « Exporter » takes the selected messages, or without a selection the whole reading on screen; the server is told
  // first (the audit trail), and a refusal writes no file.
  const picked = new SvelteSet<string>();
  $effect(() => {
    void page;
    picked.clear();
    exportNote = exportFail = '';
  });
  // The comparison of two selected lines (v33, C4a): it reads nothing, the page already holds the shapes and the cells. A new page closes it.
  let cmpOpen = $state(false);
  let flip = $state(false);
  const pickedItems = $derived(items.filter((m) => picked.has(idOf(m))));
  const cmpPair = $derived<[(typeof items)[number], (typeof items)[number]] | null>(pickedItems.length === 2 ? (flip ? [pickedItems[1], pickedItems[0]] : [pickedItems[0], pickedItems[1]]) : null);
  $effect(() => {
    void page;
    cmpOpen = false;
    flip = false;
  });
  // « Comparer au dernier traité »: around a group, the message it reads next (the pivot) and the last one of its partition below it, both read already.
  const lastPair = $derived.by(() => {
    if (!group || nextOf === undefined) return null;
    const blocking = items.find((m) => m.offset === nextOf && (partition === undefined || m.partition === partition));
    if (!blocking) return null;
    let low: (typeof items)[number] | undefined;
    for (const m of items) if (m.partition === blocking.partition && m.offset < nextOf && (!low || m.offset > low.offset)) low = m;
    return low ? { low, blocking } : null;
  });
  const handled = $derived(!!lastPair && picked.size === 2 && picked.has(idOf(lastPair.low)) && picked.has(idOf(lastPair.blocking)));
  const labelOf = (m: (typeof items)[number]) => (handled && lastPair ? (m === lastPair.low ? t(filtered ? 'msgcmp.keptPrev' : 'msgcmp.lastHandled') : t('msgcmp.blocking')) : undefined);
  function compareLast() {
    if (!lastPair) return;
    picked.clear();
    picked.add(idOf(lastPair.low));
    picked.add(idOf(lastPair.blocking));
    flip = false;
    cmpOpen = true;
  }
  // « Comparer au précédent gardé »: the message of the first change of shape and the one before it among the kept messages; with a filter, it is not its neighbour and the panel says so.
  let keptPick = $state<{ low: string; blocking: string } | null>(null);
  function compareKept(low: (typeof items)[number], blocking: (typeof items)[number]) {
    picked.clear();
    picked.add(idOf(low));
    picked.add(idOf(blocking));
    keptPick = { low: idOf(low), blocking: idOf(blocking) };
    flip = false;
    cmpOpen = true;
  }
  const keptHere = $derived(!!keptPick && picked.size === 2 && picked.has(keptPick.low) && picked.has(keptPick.blocking));
  function goTo(b: { partition: number; offset: number }) {
    // The line of the message, in whichever view is open: the cards, the table or the raw bytes.
    const at = [`[data-testid="message-${b.offset}"][data-partition="${b.partition}"]`, `[data-testid="trow-${b.offset}"][data-partition="${b.partition}"]`, `[data-testid="trow-${b.offset}"]`, `[data-testid="raw-${b.offset}"]`];
    for (const q of at) {
      const el = document.querySelector(q);
      if (el) {
        el.scrollIntoView({ block: 'center' });
        break;
      }
    }
  }
  let expFormat = $state<'csv' | 'json'>('csv');
  let exporting = $state(false);
  let exportNote = $state('');
  let exportFail = $state('');
  const toMake = $derived(toExport(items, picked));
  const formats = $derived<Choice<'csv' | 'json'>[]>([{ value: 'csv', text: 'CSV' }, { value: 'json', text: 'JSON' }]);
  async function makeExport() {
    if (!done || !toMake.length || exporting) return;
    exporting = true;
    exportNote = exportFail = '';
    try {
      const n = await exportSelection({ cluster: done.request.cluster, topic: name, items: toMake, format: expFormat, filters: { ...(({ cluster: _c, name: _n, ...rest }) => rest)(done.request) }, at: done.at });
      exportNote = tn('messages.sel.done', n);
    } catch (e) {
      // The journal that does not take the entry: nothing was exported, said in French (the server's own words are English).
      exportFail = e instanceof ApiError && e.code === 'audit_unavailable' ? t('messages.sel.auditDown') : (e as Error).message;
    } finally {
      exporting = false;
    }
  }
  // « Exporter la lecture entière pour traiter à froid »: the export of the form, the whole reading of its address, up to the cap of the server. The link takes
  // the focus to its button when it can be used; when it is off, the note says why.
  let coldNote = $state(false);
  function goCold() {
    if (exportOff) coldNote = !coldNote;
    else {
      coldNote = false;
      onexport();
    }
  }
  // The search in the page that was read: no new reading, the text on the screen. A new page forgets it.
  let query = $state('');
  let at = $state(0);
  const holding = $derived(messagesHolding(shown, query));
  const holds = $derived(new Set(holding.map((i) => idOf(shown[i]))));
  $effect(() => {
    void page;
    query = '';
  });
  $effect(() => {
    void query;
    at = 0;
    if (holding.length) void jump();
  });
  async function jump() {
    await tick();
    document.querySelector(`[data-testid="message-${shown[holding[at]]?.offset}"][data-partition="${shown[holding[at]]?.partition}"]`)?.scrollIntoView({ block: 'center' });
  }
  function step(by: 1 | -1) {
    if (!holding.length) return;
    at = (at + by + holding.length) % holding.length;
    void jump();
  }
  // State 6e: the registry did not answer, so values that name a schema stay in bytes. Reading them without it is offered, in one format, and is another
  // reading (value_as); the registry can be asked again too. Where a rule hides the value the server refuses it, and the blocks are off.
  const silent = $derived(items.filter((m) => m.value.undecoded_why === 'registry'));
  const silentIds = $derived([...new Set(silent.map((m) => m.schema_id).filter((id): id is number => id !== undefined))].sort((a, b) => a - b));
  // A reading made in a context of the registry: an identifier that it does not have leaves its messages in bytes, and the banner says so once for each.
  const inContext = $derived(done?.request.schemaContext ?? '');
  const unknownIn = $derived.by(() => {
    if (!inContext) return [];
    const by = new Map<number, { m: Message; n: number }>();
    for (const m of items) {
      if (m.value.undecoded_why !== 'message' || m.schema_id === undefined || !/is not in the Schema Registry/.test(m.value.undecoded ?? '')) continue;
      const e = by.get(m.schema_id);
      if (e) e.n++;
      else by.set(m.schema_id, { m, n: 1 });
    }
    return [...by.values()];
  });
  const forced = $derived(done?.request.valueAs === 'kafka' ? '' : (done?.request.valueAs ?? ''));
  let forceAs = $state<ValueFormat>('json');
  const forceChoices = $derived<Choice<ValueFormat>[]>(VALUE_FORMATS.map((f) => ({ value: f, text: t(`messages.valueAs.${f}` as Key), off: valueMasked, why: valueMasked ? t('messages.valueAs.masked') : undefined })));
  // « Lire comme » (figure 5 of restes-v32): on an internal topic of Kafka, the records can be read in Kafka's own format. A rule on the key or the
  // value refuses it (the server does too); the choice is another reading, made at « Lire ».
  const internal = $derived(isInternalTopic(name));
  const readAsChoices = $derived<Choice<ValueFormat>[]>(INTERNAL_FORMATS.map((f) => {
    const off = f === 'kafka' ? keyMasked || valueMasked : valueMasked;
    return { value: f, text: t(`messages.valueAs.${f}` as Key), off, why: off ? t(f === 'kafka' ? 'messages.valueAs.kafkaMasked' : 'messages.valueAs.masked') : undefined };
  }));
  const rereadAs = $derived(internal && !!done && (done.request.valueAs ?? '') !== readAs);
  // The format of the keys is a parameter of the reading: the one asked now is not the one the page was read in.
  const reread = $derived(!!done && !keyMasked && (done.request.keyAs ?? '') !== keyAs);
  // The highest version of each subject among the messages of the reading: a lower one is an old schema (no call to the registry).
  const latest = $derived.by(() => {
    const top = new Map<string, number>();
    for (const m of items) {
      const sc = m.value.schema;
      if (sc?.subject && sc.version !== undefined) top.set(sc.subject, Math.max(top.get(sc.subject) ?? 0, sc.version));
    }
    return top;
  });

  // RAW is the bytes as Kafka gave them: where a masking rule aims at the topic, they would show what it hides, so the
  // server sends none and the block is off, whatever the address asks.
  const rawOff = $derived(!!page?.raw_masked);
  // The columns of the headers: those the person kept for this topic, and the names the page read offers. The origin links to a group that
  // reads the topic (the log, already loaded) or to a team (the clusters, already loaded): nothing is asked for a line.
  const headerNames = $derived(headerNamesOf(items));
  const kept = $derived(headerColumns(done?.request.cluster ?? '', name));
  const originGroups = $derived(new Set((log?.partitions ?? []).flatMap((p) => (p.groups ?? []).map((g) => g.group))));
  const originTeams = $derived(new Set(clusters.byId(done?.request.cluster ?? '')?.teams ?? []));
  function originLink(who: string): { href: string; why: string } | undefined {
    const c = done?.request.cluster ?? '';
    if (originGroups.has(who)) return { href: href(`/c/${enc(c)}/g/${enc(who)}`), why: t('messages.col.originGroup') };
    if (originTeams.has(who)) return { href: href(`/c/${enc(c)}/org`, { tab: 'topics', team: who }), why: t('messages.col.originTeam') };
    return undefined;
  }
  const asked = $derived<View>(VIEWS.find((v) => v === router.query.get('view')) ?? 'json');
  const view = $derived<View>(asked === 'raw' && rawOff ? 'json' : asked);
  const PICTOS = { json: 'events', raw: 'note', table: 'configuration' } as const;
  const views = $derived<ViewItem[]>(VIEWS.map((v) => ({ id: v, titre: t(`messages.view.${v}` as Key), picto: PICTOS[v], testid: `messages-view-${v}`, off: v === 'raw' && rawOff, why: v === 'raw' && rawOff ? t('messages.rawMasked') : undefined })));


  // Asked at an offset the retention has already taken: the log starts later.
  // Around an offset, the window starts `before` messages earlier, or at the start of the log, which then bounds the first message.
  const askedFrom = $derived(around !== undefined ? Math.max(0, around - aroundBefore) : offset);
  const gone = $derived(!!page && !filtered && askedFrom !== undefined && items.length > 0 && items[0].offset > askedFrom);
  const atEnd = $derived(page?.stopped === 'end');
  // A filter that looks in the fields (the field filter, the decoded values, a block of `where` on a field or « un champ contient », in
  // the group OU as well) keeps nothing of a value that is not JSON: the server counts them, and only then says so (`not_json`).
  const notJson = $derived(page ? (page.not_json ?? 0) : 0);
  const allText = $derived(!!page && notJson > 0 && notJson === page.scanned && !items.length);
  // Every value of the reading is bytes that the registry could not decode: one word for all of them, with the first reason.
  const undecodedAll = $derived(items.length > 0 && items.every((m) => !!m.value.undecoded));
  // A window with nothing in it: said with its dates, and where the log of the partition starts.
  const emptyWindow = $derived(!!page && !everyPart && !filtered && until !== undefined && !items.length && (page.stopped === 'until' || page.stopped === 'end'));
  const logStart = $derived(log?.partitions.find((x) => x.partition === partition)?.start);

  // --- the reading of every partition ----------------------------------------------------------
  const total = $derived(log?.partitions.length ?? 0);
  const failed = $derived(page?.partitions_failed ?? []);
  const failedSet = $derived(new Set(failed.map((f) => f.partition)));
  // The partitions that were read, and the first and last dates of what they gave: the order of a page is the order of the dates.
  const partsRead = $derived(page?.partitions_read ?? Math.max(0, total - failed.length));
  const span = $derived(items.length ? { first: items[0].timestamp, last: items[items.length - 1].timestamp } : null);
  // The window of dates was covered, whatever the page holds: nothing is left to read, or no message of it exists.
  const covered = $derived(page?.stopped === 'end' || page?.stopped === 'until');
  // The reading stopped on a budget, not on the end of the window: it says so before the table, and why.
  // The cut of the last N on its 8 MiB is told as a page cut, on its own (see `status`).
  const budget = $derived(!!page && (page.stopped === 'scan' || page.stopped === 'time' || page.stopped === 'bytes') && !(page.last && !everyPart) ? page.stopped : null);
  const failures = $derived.by(() => {
    if (!failed.length) return '';
    const list = failed.slice(0, 6).map((f) => `${f.partition} : ${f.error}`).join(', ') + (failed.length > 6 ? '…' : '');
    return failed.length === 1 ? t('messages.failed.one', { p: failed[0].partition, error: failed[0].error }) : t('messages.failed.other', { n: num(failed.length), list });
  });
  const retryList = $derived(failed.slice(0, 6).map((f) => f.partition).join(', ') + (failed.length > 6 ? '…' : ''));
  const budgetText = $derived.by(() => {
    if (!budget || !page) return '';
    // One partition: what the reading went through, and that the rest of the partition was not read.
    if (!everyPart) return `${tn('messages.found', items.length, { scanned: num(page.scanned) })} : ${t(`messages.allStop.${budget}` as Key)}. ${t('messages.stop.restOne')}`;
    const at = span ? t('messages.allStop.at', { date: dateTime(span.last, true) }) : '';
    const upto = until !== undefined ? t('messages.allStop.upto', { date: dateTime(until, true) }) : '';
    // The last N cut on its 8 MiB keep the newest of its window: what is left is the oldest, not what comes after.
    if (page.last && budget === 'bytes') return `${tn('messages.found', items.length, { scanned: num(page.scanned) })} : ${t('messages.allStop.bytesLast')}${at}.`;
    return `${tn('messages.found', items.length, { scanned: num(page.scanned) })} : ${t(`messages.allStop.${budget}` as Key)}${at}${upto}. ${t('messages.allStop.rest', { limit: num(limit), parts: tn('messages.partsOf', total) })}`;
  });
  const statusAll = $derived.by(() => {
    if (!page) return '';
    const parts = `${tn('messages.partsOf', partsRead)}${failed.length ? ` ${t('messages.ofTotal', { total: num(total) })}` : ''}`;
    const count = items.length ? tn(filtered ? 'messages.foundAll' : 'messages.readAll', items.length, { parts }) + (span ? ` ${t('messages.fromTo', { first: dateTime(span.first, true), last: dateTime(span.last, true) })}` : '') : '';
    const text = notJson > 0 && !allText ? tn('messages.notJson', notJson) : '';
    const stop = page.stopped === 'until' && until !== undefined ? t('messages.stopped.until', { date: dateTime(until, true) }) : page.stopped === 'limit' ? t('messages.stopped.limit', { n: num(items.length) }) : page.stopped === 'stopped' ? `${t('messages.stopped.stoppedAll')}${span ? t('messages.allStop.at', { date: dateTime(span.last, true) }) : ''}` : '';
    return [count, text, stop].filter(Boolean).join(' · ');
  });

  // --- what was read, in one line, and what the last ones went over -------------------------------
  // The reading that the page answers is the request that was made, not the address: a partition chosen since waits for « Lire ».
  const summary = $derived.by(() => {
    if (!page || !done) return '';
    const r = done.request;
    const filterNames = filterNamesOf(r);
    const what = whatOf(r, !!page.last, page.last?.asked);
    const where = r.partition === 'all' ? t('messages.sum.all') : t('messages.sum.partition', { p: r.partition });
    return [what, where, filterNames.length ? t('messages.sum.filters', { on: filterNames.join(', ') }) : '', t('messages.sum.at', { time: timeOfDay(done.at, true) })].filter(Boolean).join(' · ');
  });
  // « Les derniers »: N is a number of offsets; what the window held, and what it could not read.
  const lastNotes = $derived.by(() => {
    const l = page?.last;
    if (!l) return [];
    const r = done?.request;
    const filtered = !!(r?.key || r?.value || r?.header || r?.field || r?.decoded || r?.where);
    const count = [t('messages.last.offsets', { offsets: num(l.offsets) }), !filtered && items.length < l.offsets ? t('messages.last.messages', { n: num(items.length) }) : ''].filter(Boolean).join(', ');
    const notes = [count];
    if (l.one_per_partition) notes.push(t('messages.last.onePer', { asked: num(l.asked) }));
    else if (!filtered && items.length < l.offsets && l.offsets === l.asked) notes.push(t('messages.last.holes'));
    else if (l.offsets < l.asked && !l.unread) notes.push(t('messages.last.short', { offsets: num(l.offsets), asked: num(l.asked) }));
    if (l.unread) notes.push(tn('messages.last.unread', l.unread));
    return notes;
  });

  // --- a filter that finds nothing (state 6a) ---------------------------------------------------
  // It proves little when the reading did not cover its window: two ways out, written to the form (which says the reading that was made, changed)
  // and left to « Lire »: the filter without its last block, or the same place read from a date.
  // The last N is a window of offsets: nothing found in them proves nothing further back either.
  const unproven = $derived(!!page && filtered && !items.length && (!covered || !!page.last));
  const lastBlock = $derived.by(() => {
    const b = fromParams(addr);
    return b.or.length ? b.or[b.or.length - 1] : b.and[b.and.length - 1];
  });
  function dropLastBlock() {
    const b = fromParams(addr);
    const g = b.or.length ? 'or' : 'and';
    b[g] = b[g].slice(0, -1);
    const p = toParams(b);
    restate(addr, { key: p.key || null, value: p.value || null, header: p.header || null, field: p.field || null, decoded: p.decoded || null, where: p.where || null });
    onedit();
  }
  // What the counts of the reading propose: the block that says it (« taille ≥ », « schéma »), added to the filter of the reading that was made and left
  // to « Lire », as the other ways out of a result are.
  const full = $derived(fromParams(addr).and.length >= LIMITS.and);
  function propose(block: Block) {
    const b = fromParams(addr);
    if (b.and.length >= LIMITS.and) return;
    b.and.push(block);
    const p = toParams(b);
    restate(addr, { key: p.key || null, value: p.value || null, header: p.header || null, field: p.field || null, decoded: p.decoded || null, where: p.where || null });
    onedit();
  }
  const pickSize = (edge: number) => propose({ ...newBlock('message'), op: 'size_ge', value: String(edge / 1024), unit: 'KiB' });
  const pickSchema = (id: number | 'none') => propose({ ...newBlock('message'), op: 'schema_id', value: String(id) });
  function readFromDate() {
    const end = Math.floor(Date.now() / 1000) * 1000;
    restate(addr, { offset: null, until_offset: null, around: null, before: null, after: null, last: null, from: end - 3_600_000, until: end });
    onedit('date');
  }

  // The stretch of time that the messages judged cover, by the dates the producers gave: « Les derniers » and a filter that finds nothing do not
  // go back further than that, and say it. « Les derniers » on one partition: the recent seconds that were gone through; any other: from the oldest to the newest.
  const cover = $derived.by(() => {
    const [first, last] = [page?.scanned_first, page?.scanned_last];
    if (!page || !first || !last || !(page.last || unproven)) return '';
    const n = num(page.stats?.sizes.count ?? page.scanned);
    // « Les N derniers » on one partition went back from the end of it: « the most recent seconds ». Any other reading (from an offset, stopped by its
    // budget, or on several partitions) did not begin at the end, so it says from where to where it went, never that it covers the most recent.
    if (everyPart || !page.last) return t('messages.cover.all', { n, first: dateTime(first, true), last: dateTime(last, true) });
    const ms = last - first;
    const span = ms < 1000 ? `${(ms / 1000).toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 2 })} s` : duration(ms);
    return t('messages.cover.one', { n, span });
  });

  const status = $derived.by(() => {
    if (!page) return '';
    if (everyPart) return statusAll;
    if (page.last && page.stopped === 'bytes') {
      // The last N cut on its 8 MiB keep the newest of the window: said as a page cut, with the offsets that are kept.
      const kept = t('messages.stopped.bytesLast', { n: num(items.length), first: num(items[0]?.offset), last: num(items[items.length - 1]?.offset) });
      return [kept, notJson > 0 && !allText ? tn('messages.notJson', notJson) : ''].filter(Boolean).join(' · ');
    }
    const cut = page.stopped === 'scan' || page.stopped === 'time' || page.stopped === 'idle' || page.stopped === 'disconnected' || page.stopped === 'connecting' || page.stopped === 'bytes' || page.stopped === 'stopped' ? t(`messages.stopped.${page.stopped}`, { broker: page.broker ?? '?', n: num(items.length), first: num(items[0]?.offset), last: num(items[items.length - 1]?.offset) }) : '';
    const stop =
      page.stopped === 'until'
        ? until !== undefined
          ? t('messages.stopped.until', { date: dateTime(until, true) })
          : t('messages.stopped.untilOffset', { offset: num(page.next - 1) })
        : page.stopped === 'limit' && (until !== undefined || around !== undefined || untilOffset !== undefined)
          ? t('messages.stopped.limit', { n: num(items.length) })
          : cut && (until !== undefined || around !== undefined || untilOffset !== undefined)
            ? `${cut} ${t('messages.beforeEnd')}`
            : cut;
    const text = notJson > 0 && !allText ? tn('messages.notJson', notJson) : '';
    const count = emptyWindow
      ? ''
      : filtered
        ? tn('messages.found', items.length, { scanned: num(page.scanned) })
        : items.length
          ? t('messages.range', { n: num(items.length), first: num(items[0].offset), last: num(items[items.length - 1].offset) })
          : t('messages.nothing');
    return [count, text, stop].filter(Boolean).join(' · ');
  });
</script>

{#snippet picWarn()}
  <svg class="pic" viewBox="0 0 16 16" aria-hidden="true"><path d="M8 2 14.5 13.5h-13z" fill="#f0bf63" stroke="var(--pic-line)" stroke-width="1.2" stroke-linejoin="round" /><path d="M8 6.5v3.3" stroke="#942e79" stroke-width="1.5" stroke-linecap="round" /><circle cx="8" cy="11.7" r=".9" fill="#942e79" /></svg>
{/snippet}
{#snippet picError()}
  <svg class="pic" viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="6.3" style="fill: var(--bad)" stroke="var(--pic-line)" stroke-width="1" /><path d="M5.6 5.6l4.8 4.8M10.4 5.6l-4.8 4.8" fill="none" stroke-linecap="round" stroke-linejoin="round" stroke="#fff" stroke-width="1.8" /></svg>
{/snippet}

      {#if failureCode === 'value_as_masked'}
        <div class="banner warn" data-testid="messages-valueas-refused">
          <p>{t('messages.valueAs.refused')}</p>
          <div class="acts"><button type="button" class="act primary" onclick={() => onforce('')} data-testid="messages-valueas-clear">{t('messages.valueAs.clear')}</button></div>
        </div>
      {:else if failure}
        <p class="banner warn" data-testid="messages-error">{t('common.error', { msg: failure })}</p>
      {:else if page}
        <p class="summary" data-testid="messages-summary">
          <span>{summary}</span>
          <button type="button" class="link" onclick={() => onedit()} data-testid="messages-edit">{t('messages.sum.edit')}</button>
        </p>
        {#if everyPart && failed.length}
          <div class="alert bad" role="alert" data-testid="messages-failed">
            {@render picError()}
            <span>{failures}</span>
          </div>
        {/if}
        {#if budget}
          <div class="alert stop" data-testid="messages-budget" data-stopped={page.stopped}>
            {@render picWarn()}
            <div>
              <b>{t('messages.allStop.title')}</b>
              <p>{budgetText}</p>
              <p><b>{t(everyPart ? 'messages.allStop.advice' : 'messages.stop.adviceOne')}</b></p>
            </div>
            {#if page.cursor}<button type="button" class="act primary" onclick={() => (goOnAll(addr, page?.cursor ?? ''), onread())} data-testid="messages-next">{t('messages.continueAll')}</button>{/if}
          </div>
        {/if}
        <div class="state" data-testid="messages-status" data-stopped={page.stopped}>
          <span>{status}</span>
          {#if atEnd && everyPart}<span class="end" data-testid="messages-end">{t('messages.endAll')}</span>{:else if atEnd}<span class="end" data-testid="messages-end">{t('messages.end', { offset: num(page.next) })}</span>{/if}
          <span class="spacer"></span>
          {#if !everyPart && !filtered && until === undefined && untilOffset === undefined && around === undefined && partition !== undefined && (offset ?? 0) > 0}
            <button class="act" onclick={() => (goOn(addr, partition ?? 0, Math.max(0, (offset ?? 0) - limit)), onread())} data-testid="messages-prev">{t('messages.prev')}</button>
          {/if}
          {#if !everyPart && page.stopped !== 'end' && page.stopped !== 'until' && !(page.last && page.stopped === 'bytes')}
            <button class="act" class:primary={page.stopped !== 'limit'} onclick={() => (goOn(addr, partition ?? 0, page?.next), onread())} data-testid="messages-next">{page.stopped === 'limit' ? t('messages.next') : t('messages.continue', { offset: num(page.next) })}</button>
          {/if}
        </div>
        {#if lastNotes.length}
          <p class="muted small lastnote" data-testid="messages-last-note">{lastNotes.join(' · ')}</p>
        {/if}
        {#if cover}
          <p class="muted small cover" data-testid="messages-cover">{cover}</p>
        {/if}
        {#if page.scanned_bytes}
          <p class="muted small scannedbytes" data-testid="messages-scanned-bytes">{t('messages.scannedBytes', { size: bytes(page.scanned_bytes) })}</p>
        {/if}
        {#if gone}
          <div class="alert stop" data-testid="messages-gone">
            {@render picWarn()}
            <span>{t('messages.gone', { asked: num(askedFrom), first: num(items[0].offset) })}</span>
          </div>
        {/if}
        {#if emptyWindow && partition !== undefined}
          <div class="nomatch" data-testid="messages-window-empty">
            <p><b>{from === undefined ? t('messages.windowEmptyTo', { until: dateTime(until, true), p: partition }) : t('messages.windowEmpty', { from: dateTime(from, true), until: dateTime(until, true), p: partition })}</b></p>
            {#if logStart !== undefined}<p class="muted small" data-testid="messages-log-start">{logStart === 0 ? t('messages.logStartsAtZero') : t('messages.logStarts', { first: num(logStart) })}</p>{/if}
          </div>
        {/if}
        {#if allText}
          <p class="banner warn nojson" data-testid="messages-not-json">{tn('messages.notJsonAll', page?.scanned ?? 0)}</p>
        {/if}
        {#if filtered && !items.length && searchMasked && !allText}
          <div class="nomatch" data-testid="masking-no-match">
            <p><b>{t('masking.noMatch')}</b></p>
            <p class="muted small">{t('masking.noMatchHelp')}</p>
          </div>
        {/if}
        {#if silent.length && !forced}
          <div class="alert stop" data-testid="messages-registry-silent">
            {@render picWarn()}
            <div>
              <b>{t('messages.registryDown')}</b>
              <p>{tn('messages.registryDownCount', silent.length, { ids: silentIds.map((id) => `#${id}`).join(', ') || '—' })}</p>
              <p class="muted small">{t('messages.valueAs.ask')}</p>
              <Blocks label={t('messages.valueAs.label')} name="messages-valueas" choices={forceChoices} value={forceAs} onchange={(f) => (forceAs = f)} />
              <div class="acts">
                <button type="button" class="act primary" disabled={valueMasked} onclick={() => onforce(forceAs)} data-testid="messages-force">{t('messages.valueAs.go', { f: t(`messages.valueAs.${forceAs}` as Key) })}</button>
                <button type="button" class="act" onclick={() => onforce('')} data-testid="messages-retry-registry">{t('messages.valueAs.retry')}</button>
              </div>
            </div>
          </div>
        {/if}
        {#if forced}
          <p class="banner warn forcedread" data-testid="messages-forced">{t('messages.valueAs.forced', { f: t(`messages.valueAs.${forced}` as Key) })} <button type="button" class="act" onclick={() => onforce('')} data-testid="messages-forced-back">{t('messages.valueAs.retry')}</button></p>
        {/if}
        {#each unknownIn as u (u.m.schema_id)}
          <Undecodable m={u.m} ctx={inContext} n={u.n} />
        {/each}
        {#if undecodedAll}
          <p class="banner warn" use:tip={items[0].value.undecoded} data-testid="messages-undecoded-all">{tn('messages.undecodedAll', items.length, { reason: undecodedWords(items[0].value) })}</p>
        {/if}
        {#if !items.length && everyPart && covered && !filtered && !failed.length}
          <div class="nomatch" data-testid="messages-empty">
            <p><b>{tn('messages.allEmpty', partsRead)}</b> {t('messages.emptyScanned', { n: num(page.scanned) })}</p>
            {#if from !== undefined}
              <p class="muted small" data-testid="messages-window-empty">{until === undefined ? t('messages.allEmptyFrom', { from: dateTime(from, true), clock }) : t('messages.allEmptyWindow', { from: dateTime(from, true), until: dateTime(until, true), clock })}</p>
            {/if}
          </div>
        {:else if !items.length && !emptyWindow && !allText && !(filtered && searchMasked)}
          <div class="nomatch" data-testid="messages-empty">
            <p><b>{t('messages.emptyAll')}</b> {t('messages.emptyScanned', { n: num(page.scanned) })}</p>
            {#if unproven}<p class="muted small" data-testid="messages-empty-advice">{t('messages.emptyFiltered', { n: num(page.scanned) })}</p>{/if}
            {#if unproven}
              <div class="acts" data-testid="messages-empty-acts">
                {#if lastBlock}<button type="button" class="act" onclick={dropLastBlock} data-testid="messages-empty-drop">{t('messages.nomatch.dropLast', { what: phrase(lastBlock) })}</button>{/if}
                <button type="button" class="act primary" onclick={readFromDate} data-testid="messages-empty-date">{t('messages.nomatch.date')}</button>
              </div>
            {/if}
            {#if logStart !== undefined && partition !== undefined}<p class="muted small" data-testid="messages-log-start-empty">{logStart === 0 ? t('messages.logStartsAtZero') : t('messages.logStarts', { first: num(logStart) })}</p>{/if}
          </div>
        {/if}
        {#if items.length}
          <div class="viewrow">
            <span data-testid="messages-view"><ViewSwitch items={views} valeur={view} onchange={(v) => router.set({ view: v === 'json' ? null : v })} /></span>
            {#if internal}<Blocks label={t('messages.readAs')} name="messages-readas" choices={readAsChoices} value={readAs || ('' as ValueFormat)} onchange={onreadas} />{/if}
            <KeyFormatBlocks topic={name} value={keyAs} masked={keyMasked} onchange={onkeyas} />
            <!-- What belongs to the list view (columns, sort, search) stands in the row of the switch, above the banners and the open Compare panel. -->
            <ToolsSlot inline off={view !== 'json'}>
              <ResultColumns cluster={done?.request.cluster ?? ''} topic={name} names={headerNames} />
              {#if items.length > 1}
                <Blocks label={t('messages.sort')} name="messages-sort" choices={sorts} value={sortBy} onchange={(v) => (sortBy = v)} note={t('messages.sort.note', { n: num(items.length) })} />
              {/if}
              <PageSearch bind:text={query} found={holding.length} {at} total={items.length} onstep={step} />
            </ToolsSlot>
          </div>
          {#if rereadAs && !reread}
            <p class="banner warn reread" data-testid="messages-reread-as">{t('messages.readAs.reread')} <button type="button" class="act primary" onclick={onread} data-testid="messages-reread-as-go">{t('messages.read')}</button></p>
          {/if}
          {#if reread}
            <p class="banner warn reread" data-testid="messages-reread">{t('messages.keyAs.reread')} <button type="button" class="act primary" onclick={onread} data-testid="messages-reread-go">{t('messages.read')}</button></p>
          {/if}
        {/if}
        {#if items.length}
          <div class="selbar" data-testid="selection-bar">
            <span data-testid="selection-count">{picked.size ? tn('messages.sel.count', picked.size, { total: num(items.length) }) : t('messages.sel.none', { total: num(items.length) })}</span>
            <Blocks label={t('messages.sel.format')} name="selection-format" choices={formats} value={expFormat} onchange={(f) => (expFormat = f)} bare />
            <button type="button" class="act" aria-expanded={cmpOpen} disabled={picked.size < 1 || picked.size > 2} onclick={() => (cmpOpen = !cmpOpen)} data-testid="selection-compare">{t('msgcmp.open')}</button>
            {#if lastPair}<button type="button" class="act" onclick={compareLast} data-testid="selection-compare-last">{t('msgcmp.last')}</button>{/if}
            <button type="button" class="act primary" disabled={exporting} onclick={makeExport} data-testid="selection-export">{picked.size ? t('messages.sel.exportSel') : t('messages.sel.exportAll')}</button>
            {#if picked.size}<button type="button" class="act" onclick={() => picked.clear()} data-testid="selection-clear">{t('messages.sel.clear')}</button>{/if}
            <span class="muted small" use:tip={t('messages.sel.help')}>?</span>
            {#if exportNote}<span class="muted small" role="status" data-testid="selection-done">{exportNote}</span>{/if}
            {#if exportFail}<span class="warn small" role="alert" data-testid="selection-error">{t('common.error', { msg: exportFail })}</span>{/if}
          </div>
          {#if cmpOpen && picked.size >= 1 && picked.size <= 2}
            <Compare pair={cmpPair} structure={page?.structure} aLabel={cmpPair ? labelOf(cmpPair[0]) : undefined} bLabel={cmpPair ? labelOf(cmpPair[1]) : undefined} note={handled && filtered && lastPair ? t('msgcmp.filtered', { n: num(lastPair.blocking.offset - lastPair.low.offset) }) : keptHere && filtered ? t('msgshape.keptNote') : undefined} onclose={() => (cmpOpen = false)} oninvert={() => (flip = !flip)} />
          {/if}
        {/if}
        {#if items.length}
          <div class="vbody" data-testid={`messages-block-${view}`}>
          {#if view === 'raw'}
            <MessageRaw {items} {pivot} />
          {:else if view === 'table'}
            <MessageTable {items} columns={page.columns ?? []} cut={page.columns_cut} pivot={pivot} />
          {:else}
          <div class="head pickable" class:wide={everyPart} style:--cols={gridOf(everyPart, kept.length)} aria-hidden="true">
            <span></span>
            {#if everyPart}<span class="r">{t('messages.partition')}</span>{/if}
            <span class="r">{t('messages.offset')}</span>
            {#if columns.date}<span class="date">{t('messages.date')}</span>{/if}
            {#if columns.age}<span class="age">{t('messages.col.age')}</span>{/if}
            <span>{t('messages.key')}</span>
            {#if columns.size}<span class="r size">{t('messages.col.size')}</span>{/if}
            {#if columns.schema}<span class="schema-id">{t('messages.col.schema')}</span>{/if}
            {#if columns.origin}<span class="origin">{t('messages.col.origin')}</span>{/if}
            {#each kept as h (h)}<span class="hcol" data-testid="head-col-{h}">{h}</span>{/each}
            <span>{t('messages.value')}</span>
          </div>
          <ol>
            {#each shown as m (idOf(m))}
              <MessageRow message={m} readAt={page.read_at} {latest} cluster={done?.request.cluster ?? ''} topic={name} {rawOff} selected={picked.has(idOf(m))} onpick={(on) => (on ? picked.add(idOf(m)) : picked.delete(idOf(m)))} hit={holds.has(idOf(m))} current={holding.length > 0 && shown[holding[at]] === m} withPartition={everyPart} heads={kept} {originLink} next={m.offset === pivot ? (group && pivot === nextOf ? t('log.next', { group }) : t('messages.pivot')) : undefined} open={opened === idOf(m)} ontoggle={() => (opened = opened === idOf(m) ? null : idOf(m))} />
            {/each}
          </ol>
          {/if}
          </div>
        {/if}
        {#if items.length && (page.structure || page.stats)}
          <div class="formes" data-testid="result-formes">
            {#if page.structure}
              <Shape {items} structure={page.structure} {filtered} onpick={goTo} oncompare={compareKept} />
            {/if}
            {#if page.stats}
              <section class="stats" data-testid="read-stats">
                <div>
                  <h3>{t('messages.stats.sizes.title')} <span class="muted small">{t('messages.stats.sizes.sub', { n: num(page.stats.sizes.count) })}</span></h3>
                  <SizeHistogram sizes={page.stats.sizes} onpick={pickSize} {full} />
                </div>
                <div>
                  <h3>{t('messages.stats.schemas.title')}</h3>
                  <SchemaCounts stats={page.stats} {items} onpick={pickSchema} {full} />
                </div>
              </section>
            {/if}
          </div>
        {/if}
        {#if everyPart && items.length}
          <p class="muted small order" data-testid="messages-order">{t('messages.allOrder')}</p>
        {/if}
        {#if everyPart && page.cursor && !budget}
          <div class="foot">
            <button type="button" class="act primary" onclick={() => (goOnAll(addr, page?.cursor ?? ''), onread())} data-testid="messages-next">{t('messages.continueAll')}</button>
            <span class="muted small">{span ? t('messages.allMore', { date: dateTime(span.last, true) }) : t('messages.allMoreNone')}{failed.length ? ` · ${tn('messages.retry', failed.length, { list: retryList })}` : ''}</span>
          </div>
        {/if}
        {#if items.length}
          <div class="cold" data-testid="messages-cold">
            <button type="button" class="link" aria-expanded={exportOff ? coldNote : undefined} onclick={goCold} data-testid="messages-cold-go">{t('messages.cold.go')}</button>
            <span class="muted small">{t('messages.cold.note')}</span>
            {#if coldNote && exportOff}<p class="muted small" data-testid="messages-cold-off">{t('messages.fb.coldOff', { why: exportOff })}</p>{/if}
          </div>
        {/if}
      {:else if loading}
        <p class="muted loading">{t('common.loading')}</p>
      {:else}
        <p class="muted hint" data-testid="messages-hint">{t(screen ? 'messages.hintScreen' : 'messages.hint')}</p>
      {/if}

<style>
  .alert {    display: flex;    align-items: flex-start;    gap: var(--s2);    margin: var(--s1) 0;    padding: var(--s1) var(--s2);    border: 1px solid var(--border);    border-radius: var(--r1);    font-size: var(--t1);  }
  .alert :global(.pic) {    flex: none;    width: 1.1em;    height: 1.1em;    margin-top: var(--s1);  }
  .alert p {    margin: 0 0 0;  }
  .alert.bad {    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));    background: color-mix(in srgb, var(--bad) 8%, var(--surface));  }
  .alert.stop {    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));    background: color-mix(in srgb, var(--warn) 8%, var(--surface));  }
  .alert.stop button,  .foot button {    margin-left: auto;  }
  .foot {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s2) var(--s3);    padding: var(--s1) 0;    font-size: var(--t1);  }
  .foot button {    margin-left: 0;  }
  .order {    margin: var(--s1) 0 0;  }
  .state {    display: flex;    align-items: center;    flex-wrap: wrap;    gap: var(--s1) var(--s3);    padding: var(--s1) 0;    font-size: var(--t1);    font-variant-numeric: tabular-nums;  }
  .summary {    display: flex;    flex-wrap: wrap;    align-items: baseline;    gap: var(--s1) var(--s3);    margin: var(--s1) 0;    font-size: var(--t1);    font-weight: 500;  }
  button.link {    padding: 0;    border: 0;    background: none;    color: var(--accent);    font-family: inherit; font-size: inherit; line-height: inherit;    font-size: var(--t1);    font-weight: 400;    cursor: pointer;  }
  button.link:hover {    text-decoration: underline;  }
  .cold {    display: flex;    flex-wrap: wrap;    align-items: baseline;    gap: var(--s1) var(--s3);    margin: var(--s2) 0 var(--s1);  }
  .cold p {    flex-basis: 100%;    margin: 0;  }
  .scannedbytes {    margin: 0 0 var(--s1);  }
  .lastnote,  .cover {    margin: 0 0 var(--s1);  }
  .nojson {    margin: var(--s1) 0 0;  }
  /* The shapes and the sizes on one line (figure of the screens of Messages): one frame, no frame inside. */
  .formes {    display: flex;    flex-wrap: wrap;    align-items: flex-start;    gap: var(--s1) var(--s5);    margin: var(--s2) 0;    padding: var(--s1) var(--s2);    border: 1px solid var(--border);    border-radius: var(--r1);  }
  .formes :global(.shape) {    flex: 1 1 22rem;    margin: 0;    padding: 0;    border: 0;    background: none;  }
  .stats {    display: flex;    flex-wrap: wrap;    min-width: 0;    max-width: 100%;    gap: var(--s1) var(--s5);    margin: 0;    padding: 0;    border: 0;  }
  .stats > div {    min-width: 0;    max-width: 100%;  }
  .stats h3 {    margin: 0 0 var(--s1);    font-size: var(--t1);  }
  .forcedread {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s2);  }
  .selbar {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s1) var(--s3);    margin: var(--s1) 0 var(--s1);    font-size: var(--t1);  }
  .reread {    display: flex;    flex-wrap: wrap;    align-items: center;    gap: var(--s2);    margin: var(--s1) 0 var(--s1);  }
  .viewrow {    display: flex;    flex-wrap: wrap;    align-items: flex-end;    gap: var(--s1) var(--s5);    margin: var(--s1) 0 var(--s1);  }
  .nomatch p {    margin: var(--s1) 0;  }
  .acts {    display: flex;    flex-wrap: wrap;    gap: var(--s1) var(--s2);    margin: var(--s1) 0 var(--s1);  }
  .small {    font-size: var(--t1);  }
  .end {    color: var(--muted);  }
  .head {    display: grid;    grid-template-columns: var(--cols);    gap: var(--s2);    padding: 0 var(--s1);    border-bottom: 1px solid var(--border);    color: var(--muted);    font-size: var(--t1);    font-weight: 600;  }
  .head.pickable {    padding-left: var(--s5);  }
  .head .r {    text-align: right;  }
  @media (max-width: 640px) {    .head {      grid-template-columns: 1rem 4.5rem 6rem minmax(0, 1fr) !important;    }    .head.wide {      grid-template-columns: 1rem 3rem 4.5rem 6rem minmax(0, 1fr) !important;    }    .head .date,    .head .age,    .head .size,    .head .schema-id,    .head .origin,    .head .hcol {      display: none;    }  }
  ol {    list-style: none;    margin: 0;    padding: 0;  }
  .hint {    margin: var(--s1) 0;  }
</style>
