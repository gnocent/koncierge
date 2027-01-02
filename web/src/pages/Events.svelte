<script lang="ts">
  import type { Way } from '../lib/ways';
  // What happened on a cluster: the frieze of lanes, or the table of what the captures saw, newest first, one line per capture and
  // type, since a lost machine writes tens of thousands of events at one date. A line opens on its objects. The period is the window
  // of the band, ending at the date; the filters live in the address.
  import { aboutAny, onParam, type On } from '../lib/alertsOn';
  import { eventCriteres } from '../lib/criteres';
  import { silentSources } from '../lib/collection';
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import EventNote from '../components/EventNote.svelte';
  import ExportButton from '../components/ExportButton.svelte';
    import EventSheet from '../components/exploitation/EventSheet.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import JustBefore from '../components/JustBefore.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import { screenPhoto } from '../lib/photoObjects';
  import { windowMs } from '../components/TimeBand.svelte';
  import { api, type EventGroup, type EventQuery, type StoredEvent } from '../lib/api';
  import { listAnnotations, readLanes, type Annotation, type LanesRead } from '../lib/api/chronicle';
  import { about } from '../lib/groupSay';
  import Board from './events/Board.svelte';
  import Detail from './events/Detail.svelte';
  import Around from '../components/frame/Around.svelte';
  import { targetName, targetOf, targetOfGesture, type Target } from '../lib/around';
  import { again } from '../lib/again.svelte';
  import { eventsUndo, eventsZoom, heldFilters } from '../lib/zoomOn';
  import Table from './events/Table.svelte';
  import { causeObject, causeLine, findLine, levelOf, lineKey, linesOf } from './events/rows';
  import { choose, groupQuery, readAddress, translate, type Sev } from './events/address';
  import { alertName, lanesData } from './events/data';
  import { detailOf } from './events/detail';
  import { objectPath } from '../lib/marksLinks';
  import { doubtOf, topline, pillOf } from './events/top';
  import { draftOfAddress } from '../lib/annotations';
  import { clusters } from '../lib/clusters.svelte';
  import { local } from '../lib/localDate';
  import type { ChronicleKind } from '../lib/api';
  import { objectOfEvent, eventDate, eventKinds, eventLink, eventSentence, eventText, exactReads, isExact, sentenceKinds, type Sentence } from '../lib/events';
  import { listJob, type Format } from '../lib/export';
  import { num } from '../lib/format';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import { href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';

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
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const OBJECTS = 50;
  /** What the API gives for one read of events at most. */
  const MAX_ASKED = 5000;

  const poll = new Poll();
  let lines = $state.raw<EventGroup[] | null>(null);
  let next = $state<number | undefined>(undefined);
  let start = $state(0);
  let end = $state(0);
  let busy = $state(false);
  let failure = $state('');

  // The ACLs of the cluster are not followed (no right to read them, a broker too old): said above the lines, as on the
  // security screen, since the journal has no acl_added nor acl_removed then. Asked once for a cluster; no right to
  // read the security says nothing.
  let aclTracking = $state<'denied' | 'unsupported' | null>(null);
  $effect(() => {
    const c = cluster;
    const ctrl = new AbortController();
    aclTracking = null;
    api
      .security(c, {}, ctrl.signal)
      .then((o) => {
        const s = o.acls.tracking.state;
        aclTracking = s === 'denied' || s === 'unsupported' ? s : null;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  // The connectors have their block in the journal of a cluster that declares Kafka Connect.
  // The journal is for the operators of the cluster: a reader is told who did it, with no link to a page that refuses them.
  const operates = $derived(clusters.operates(cluster));
  const hasConnect = $derived(!!clusters.byId(cluster)?.connect);
  const hasRegistry = $derived(!!clusters.byId(cluster)?.schema_registry);
    // An older address says the same in today's words.
  const former = translate(router.query);
  if (former) router.set(former);
  const address = $derived(readAddress(router.query));
  const kind = $derived(address.kinds.join(','));
  const sevKey = $derived(address.sev.join(','));
  const search = $derived(router.query.get('q') ?? '');
  // The views of the events: the drawing (`as` absent) and the table (`as=table`), where the lines are read.
  const asList = $derived(address.view === 'table');
  const views = [
    { forme: 'drawing' as const, id: 'drawing', testid: 'events-view-frieze' },
    { forme: 'table' as const, id: 'table', testid: 'events-view-list' },
  ];
  // The line « Filtrer »: the kinds, several at once. The levels are the pills at the foot of the card.
  const groupes = $derived([
    { id: 'kind', titre: t('events.filter.kind'), options: Object.keys(eventKinds).filter((k) => (k !== 'connect' || hasConnect) && (k !== 'schema' || hasRegistry)).map((v) => ({ id: v, titre: t(`events.kind.${v}` as Key) })) },
  ]);
  const actifs = $derived(address.kinds.map((k) => `kind:${k}`));
  const KIND = { testid: 'events-kind-{v}' };
  const FILTER_TESTIDS = $derived<Record<string, string>>(Object.fromEntries(groupes[0].options.map((o) => [`kind:${o.id}`, KIND.testid.replace('{v}', o.id)])));
  const pick = (next: string[]) => router.set({ kind: next.map((a) => a.slice('kind:'.length)).join(',') || null });
  const toggleSev = (s: Sev) => router.set({ sev: (address.sev.includes(s) ? address.sev.filter((x) => x !== s) : [...address.sev, s]).join(',') });
  // One object, exactly (the broker 3, not the subjects that contain a 3): the link of the comparison of the inside of a broker.
  const subject = $derived(router.query.get('subject') ?? '');
  // « Just before » (the link of a mark, an alert, a point of a curve): the object is the subject asked for (`of` says what it is), else the cluster.
  const before = $derived(Number(router.query.get('before')) || undefined);
  const OF: string[] = ['broker', 'topic', 'group', 'connector'];
  const of = $derived<ChronicleKind>(subject && OF.includes(router.query.get('of') ?? '') ? (router.query.get('of') as ChronicleKind) : 'cluster');
  // The form that an address fills (the link of plan_annotation): opened on it, nothing written before the click.
  const prepared = $derived(draftOfAddress(router.query, local));
  let noteHost = $state<HTMLElement>();
  // The annotations of the period are lines of their own above the events: what people wrote, not what the cluster did.
  let notes = $state.raw<Annotation[]>([]);
  const query = $derived<EventQuery>(groupQuery(address, (k) => eventKinds[k] ?? [], subject, search));

  // The drawing, and the figures over both views, come from one answer.
  let read = $state.raw<{ answer: LanesRead; now: number } | null>(null);
  // The object asked for; without its kind (a former link), any of that name.
  const on = $derived<On[]>(!subject ? [] : of === 'cluster' ? (['topic', 'group', 'broker', 'connector'] as const).map((kind) => ({ kind, name: subject })) : [{ kind: of, name: subject }]);
  // The server narrows the events and the gestures to it; its alerts, and the operations of a broker, are picked here.
  const lanes = $derived.by(() => {
    if (!read || !subject) return read;
    const { answer } = read;
    return {
      ...read,
      answer: {
        ...answer,
        alerts: answer.alerts.filter((a) => aboutAny({ ...a, items: a.objects }, on)),
        operations: of === 'broker' ? answer.operations.filter((o) => !o.brokers.length || o.brokers.includes(Number(subject))) : answer.operations,
      },
    };
  });
  const words = { t, tn, tk };
  const data = $derived(lanes && lanesData(lanes.answer, lanes.now, at !== undefined, words));
  const top = $derived.by(() => {
    if (!lanes) return null;
    const names: string[] = [];
    const said = topline({ ...lanes.answer, alerts: lanes.answer.alerts.map((a) => ({ ...a, alert: alertName(a, tk) })) }, words, at !== undefined, names);
    return said && { ...said, names };
  });
  // The figures are those of the object asked for: their links keep it.
  const held = $derived(heldFilters(router.query, ['subject', 'of']));
  const figures = $derived(
    (top?.items ?? []).map((i) => ({ ...i, href: i.id === 'alerts' ? keep(`${base}/alerts`, on.length ? { on: onParam(on) } : undefined) : i.id === 'warn' ? keep(`${base}/events`, { ...held, sev: 'warn' }) : i.id === 'expected' ? keep(`${base}/events`, { ...held, sev: 'expected' }) : keep(`${base}/events`, held) })),
  );
  // A hole or a reading cut short: nothing is said to be calm.
  const doubt = $derived(lanes ? doubtOf(lanes.answer, words) : undefined);
  const filtered = $derived(!!(kind || sevKey || search || subject));
  const clearFilters = () => router.set({ kind: null, sev: null, q: null, subject: null, of: null });

  // The state and what to do. A source that says nothing is a hole, not a calm (it heads the advice, with the link to the health page);
  // the ACLs that are not followed are said here (the identifiers of v33 kept); the shortcut of the comparison of two dates ends the advice.
  const sourceCells = $derived(silentSources(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells ?? []));
  // The identifiers of the banner of v33, which the advice keeps.
  const TRACKING = { denied: { testid: 'events-tracking-denied' }, unsupported: { testid: 'events-tracking-unsupported' } };
  const etat = $derived.by<Etat | undefined>(() => {
    if (!lanes) return undefined;
    const open = lanes.answer.alerts.filter((a) => !a.to);
    const severe = lanes.answer.events.severities.severe ?? 0;
    const { mute, niveau, texte } = pillOf({ silent: sourceCells.length, past: at !== undefined, open, warned: !!aclTracking, doubt }, words);
    const conseils: NonNullable<Etat['conseils']> = [];
    // At a past date the sources of today advise nothing.
    if (mute) conseils.push({ texte: t('events.advice.mute'), texteTestid: 'events-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), testid: 'events-advice-mute-link' });
    if (aclTracking) conseils.push({ texte: `${t('security.tracking.title')} ${t(`security.tracking.${aclTracking}` as Key)}`, texteTestid: TRACKING[aclTracking].testid });
    if (top?.advice) conseils.push({ texte: top.advice.texte, gras: top.names, texteTestid: severe ? 'events-advice-severe' : 'events-advice-calm', ...(top.advice.link ? { href: href('/koncierge/health', { cluster }) } : {}) });
    conseils.push({ texte: t('events.advice.compare'), texteTestid: 'events-advice-compare', href: keep(`${base}/compare`), testid: 'events-compare' });
    return { niveau, texte, conseils };
  });

  // A mark chosen outside the frame opens its moment too.
  function pickMark(id: string | null) {
    const mark = id && data ? Object.values(data.lanes).flatMap((l) => l.items).find((x) => x.id === id) : undefined;
    const outside = mark && data?.focus && (mark.at < data.focus.from || mark.at > data.focus.to);
    router.set({ ...choose(id), ...(outside ? { moment: String(mark.at) } : {}) });
  }
  // The line chosen (`ev=`): the column tells it, its events read once.
  const ev = $derived(router.query.get('ev') ?? '');
  const marked = $derived(ev && lines ? findLine(lines, ev) : undefined);
  // What the column tells: what is chosen, else the cause of the moment. A group of events has its own sheet, below.
  const said = $derived(lanes && !before && !ev ? detailOf(lanes.answer, address.chosen, lanes.now, words) : null);
  // The object of what the column tells: the one a second click narrows to, and, when it has one, its box of links.
  const about_ = $derived.by((): { kind: ChronicleKind; name: string; box?: Target } | undefined => {
    const of_ = (kind: string, name: string | undefined, gone = false) =>
      name && OF.includes(kind) ? { kind: kind as ChronicleKind, name, box: gone ? undefined : targetOf(kind, name) } : undefined;
    // A line that sums up several objects is about none of them.
    if (marked) {
      if ((marked.objects ?? marked.count) > 1) return undefined;
      const o = objectOfEvent(marked.type, marked.subject);
      // The events of a connector are written under `connect/name`: the filter takes all of it.
      return of_(o.kind, o.kind === 'connector' ? marked.subject : o.name, marked.type.endsWith('_deleted'));
    }
    if (!said || said === 'gone' || !lanes) return undefined;
    const id = address.chosen?.slice(address.chosen.indexOf(':') + 1);
    if (said.of === 'cause') {
      const m = lanes.answer.moment;
      if (said.broker !== undefined) return of_('broker', String(said.broker));
      // A machine of several brokers: its box, and nothing to narrow to, the chronicle knows no machine.
      if (m?.machine && m.brokers?.length) return { kind: 'cluster', name: '', box: { kind: 'machine', name: m.machine, ids: m.brokers } };
      const one = causeObject(m?.episodes, lanes.answer.alerts);
      return one && of_(one.kind, one.name);
    }
    if (said.of === 'alert') {
      const x = lanes.answer.alerts.find((a) => String(a.id) === id);
      return x && (x.objects?.length ?? 0) <= 1 ? of_(x.object.kind, x.object.name) : undefined;
    }
    if (said.of === 'operation') {
      const o = lanes.answer.operations.find((y) => y.id === id);
      return o?.brokers.length === 1 ? of_('broker', String(o.brokers[0])) : undefined;
    }
    if (said.of === 'gesture') {
      const g = lanes.answer.gestures?.items.find((y) => String(y.id || y.change_id) === id);
      const t_ = g && targetOfGesture(g.action, g.target, cluster);
      return t_ && ('name' in t_ ? of_(t_.kind, t_.name) : 'ids' in t_ ? of_('broker', String(t_.ids[0])) : undefined);
    }
    return undefined;
  });
  const boxed = $derived(about_?.box);
  // The box is that of the topic: what happened to one partition keeps its own way, to the history of that partition at that date.
  const ofPartition = $derived.by((): Way[] => {
    const p = marked && (marked.objects ?? marked.count) <= 1 ? eventLink(base, marked.type, marked.subject).extra?.partition : undefined;
    return p === undefined ? [] : [{ href: linkTo(marked!), more: t('tpast.part.name', { p }), testid: 'event-sheet-see' }];
  });
  const zoomed = $derived(about_ && about_.kind !== 'cluster' ? about_ : undefined);
  const chosenId = () => (router.query.get('ev') ? `event:${router.query.get('ev')}` : address.chosen);
  const press = again({
    narrow: (q) => (zoomed ? eventsZoom(q, zoomed) : null),
    widen: eventsUndo,
    chosen: chosenId,
    choose: (id) => pickMark(id),
    close: () => router.set({ ev: null, sel: null }),
  });
  const pickId = (id: string | null) => (id === null ? press.close() : press.pick(id));
  const zoom = $derived.by(() => {
    const id = chosenId();
    return id && zoomed && press.opens(id) ? { id, name: targetName(targetOf(zoomed.kind, zoomed.name) ?? { kind: 'topic', name: zoomed.name }) } : undefined;
  });
  const links = $derived.by(() => {
    if (!said || said === 'gone') return [];
    const l = (id: string, to: string, more?: Key): Way => ({ href: to, more: more && t(more), testid: `events-detail-${id}` });
    if (said.of === 'alert') return boxed ? [] : [l('alert', keep(`${base}/alerts`))];
    if (said.of === 'operation') return [l('operation', keep(`${base}/operations`))];
    if (said.of === 'gesture') return [l('journal', href(`${base}/journal`, { entry: said.entry }), 'xway.thisLine')];
    if (said.of !== 'cause') return [];
    const b = said.broker;
    return [
      ...(b === undefined || boxed ? [] : [l('broker', keep(objectPath(cluster, 'broker', String(b))))]),
      l('before', keep(`${base}/events`, { before: String(said.at), ...(b === undefined ? {} : { of: 'broker', subject: String(b) }) }), 'xway.justBefore'),
      l('compare', keep(`${base}/compare`, { at: undefined, from: String(said.from), to: String(said.to) }), 'xway.beforeAfter'),
      ...(boxed ? [] : [l('alerts', keep(`${base}/alerts`))]),
    ];
  });
  const rows = $derived(linesOf(lines ?? [], (g) => (sentenceKinds.includes(g.type) ? sentences[sentenceKey(g)] : readings[keyOf(g)])));
  const none = $derived(!!lines && !!data && filtered && (asList ? !rows.length : !top));
  const chosenLine = $derived(marked ? lineKey(marked) : ev ? undefined : causeLine(lines ?? [], lanes?.answer.moment));
  const backFromBefore = () => router.set({ before: null, ...(router.query.get('of') ? { of: null, subject: null } : {}) });
  const openMoment = (ms: number) => router.set({ moment: String(Math.round(ms)) });

  // The lines of the whole period, read by captures page after page, as the list does when it
  // is asked for older ones: the cursor is the date to read back from. A line, not each of the
  // events it sums up (those are one click away, in a line).
  const filters = $derived<Record<string, unknown>>({ ...query, win: router.query.get('win') ?? undefined });
  function exportJob(format: Format, to: number) {
    const [from, q] = [to - windowMs(router.query.get('win')), query];
    return listJob({
      cluster,
      view: 'events',
      at: to,
      filters: { from, to, ...q },
      format: format === 'json' ? 'json' : 'csv',
      first: to,
      read: async (cursor: number, s) => {
        const r = await api.eventGroups(cluster, from, cursor, q, s);
        return { items: r.items, next: r.next || undefined };
      },
    });
  }

  $effect(() => {
    const [c, d, w, q] = [cluster, at, windowMs(router.query.get('win')), query];
    const drawn = { types: q.types, subject: q.subject, q: q.q, sev: q.sev, moment: address.moment };
    untrack(() => {
      frozen = false;
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        // Live, to the minute and with no end: the server keeps its answer a minute.
        const bounds = d === undefined ? { from: Math.ceil(to / 60_000) * 60_000 - w } : { from: to - w, to };
        const [r, answer] = await Promise.all([api.eventGroups(c, to - w, to, q, signal), readLanes(c, { ...drawn, ...bounds }, signal)]);
        if (signal.aborted) return;
        read = { answer, now: to };
        lines = r.items ?? [];
        next = r.next;
        start = to - w;
        end = to;
        notes = await listAnnotations(c, to - w, to).then((a) => a.items, () => []);
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // Older pages added, the list no longer follows the live: it says so.
  let frozen = $state(false);

  async function older() {
    if (next === undefined) return;
    busy = true;
    failure = '';
    poll.stop();
    frozen = at === undefined;
    try {
      const r = await api.eventGroups(cluster, start, next, query);
      lines = [...(lines ?? []), ...(r.items ?? [])];
      next = r.next;
    } catch (e) {
      failure = (e as Error).message;
    }
    busy = false;
  }

  /** Back to the live list, its first page only. */
  function follow() {
    frozen = false;
    register(poll);
    poll.reload();
  }

  // An exact line that says more than its object (a configuration, an ISR that came back) reads its
  // event, once: a date does not change. The other lines need nothing more than the group.
  const asked = new Set<string>();
  const keyOf = (g: EventGroup) => `${cluster}|${lineKey(g)}`;
  let readings = $state.raw<Record<string, StoredEvent>>({});
  $effect(() => {
    const want = (lines ?? []).filter((g) => g.count === 1 && isExact(g) && exactReads.includes(g.type) && !asked.has(keyOf(g)));
    untrack(() => {
      for (const g of want) {
        const key = keyOf(g);
        asked.add(key);
        api
          .events(cluster, g.ts_hi - 1, g.ts_hi, { types: g.type }, 1)
          .then((got) => {
            if (got[0]) readings = { ...readings, [key]: got[0] };
            else asked.delete(key);
          })
          .catch(() => asked.delete(key));
      }
    });
  });

  // The sentences (v16, piste A) read their event too, dated by a capture or not: all of them in one call over the
  // lines shown, and indexed by subject and date. A line already asked for is not asked again, whatever the answer.
  const SENTENCES = 500;
  const told = new Set<string>();
  const sentenceKey = (e: { subject: string; ts_hi: number; type: string }) => `${cluster}|${e.type}|${e.subject}|${e.ts_hi}`;
  let sentences = $state.raw<Record<string, StoredEvent>>({});
  $effect(() => {
    const want = (lines ?? []).filter((g) => g.count === 1 && sentenceKinds.includes(g.type) && !told.has(sentenceKey(g)));
    if (!want.length) return;
    untrack(() => {
      for (const g of want) told.add(sentenceKey(g));
      const [lo, hi] = [Math.min(...want.map((g) => g.ts_hi)) - 1, Math.max(...want.map((g) => g.ts_hi))];
      api
        .events(cluster, lo, hi, { types: sentenceKinds.join(',') }, SENTENCES)
        .then((got) => (sentences = { ...sentences, ...Object.fromEntries(got.map((e) => [sentenceKey(e), e])) }))
        .catch(() => {});
    });
  });

  /** The events of a group, newest first, as far as one read of them goes. */
  async function objectsOf(g: EventGroup): Promise<StoredEvent[]> {
    // The events that carry their own date are grouped by second, from the first of them: a group of
    // several reads on to the end of that second. A line is its own kind only: an event of a capture and
    // an exact one can fall on the same date.
    const several = g.count > 1 && isExact(g);
    const to = several ? g.ts_hi - (g.ts_hi % 1000) + 999 : g.ts_hi;
    // The window also holds the events of the other kind, newer ones first: the lines already read count them, so
    // that the objects of this line are among those asked for, however many of them there are.
    const others = (lines ?? []).filter((l) => l.type === g.type && isExact(l) !== isExact(g) && l.ts_hi > g.ts_hi - 1 && l.ts_hi <= to).reduce((n, l) => n + l.count, 0);
    const got = await api.events(cluster, g.ts_hi - 1, to, { ...query, types: g.type }, Math.min(OBJECTS + others, MAX_ASKED));
    return got.filter((e) => isExact(e) === isExact(g)).slice(0, OBJECTS);
  }

  const markedKey = $derived(marked ? lineKey(marked) : '');
  let sheetObjects = $state.raw<StoredEvent[]>([]);
  $effect(() => {
    const key = markedKey;
    sheetObjects = [];
    if (!key) return;
    untrack(() => {
      const g = marked;
      if (g) objectsOf(g).then((got) => markedKey === key && (sheetObjects = got), () => {});
    });
  });
  const closeMark = () => router.set({ ev: null });
  // « Just before » reads the object only when the group is about it exactly: the filter by subject is exact, a partition would empty the page.
  const beforeMark = (o: { kind: ChronicleKind; name: string }) => {
    const own = o.kind !== 'cluster' && o.name === marked?.subject;
    router.set({ ev: null, before: marked?.ts_hi, of: own ? o.kind : null, subject: own ? o.name : null });
  };

  function linkTo(e: { type: string; subject: string; ts_lo: number; ts_hi: number; details?: Record<string, unknown> }): string {
    const l = eventLink(base, e.type, e.subject, e.details);
    // A connector is read as it is now: the date of the event does not apply to its screen. Nor does it to the security.
    if (eventKinds.connect.includes(e.type) || eventKinds.schema.includes(e.type) || l.path.endsWith('/security')) return href(l.path, l.extra);
    return keep(l.path, { ...l.extra, at: String(eventDate(e)) });
  }
</script>

{#snippet pieces(segs: Sentence['segs'])}
  {#each segs as seg, i (i)}{#if typeof seg === 'string'}{seg}{:else if 'topic' in seg}<span class="mono">{seg.topic}</span>{:else if !operates}<span data-testid="events-audit-text">{seg.label}</span>{:else}<a href={href(`${base}/journal`, { entry: seg.audit })} data-testid="events-audit">{seg.label}</a>{/if}{/each}
{/snippet}

{#snippet sentence(s: Sentence)}
  <!-- No whitespace between the two: it would end the sentence with a space. -->
  {@render pieces(s.segs)}{#if s.note}<br /><span class={['small', !s.flag && 'muted']} data-testid="events-origin">{@render pieces(s.note)}</span>{/if}
{/snippet}

{#snippet bar()}
  <ActionBar
    items={operates
      ? [
          { id: 'declare', libelle: t('operation.declare'), href: keep(`${base}/operations`, { declare: '1' }), testid: 'events-declare', icone: 'plus' },
          { id: 'elect', libelle: t('operation.launch.elect'), href: keep(`${base}/operations`, { elect: '1' }), testid: 'events-elect', icone: 'crown' },
        ]
      : []}
  />
{/snippet}

{#snippet foot()}
  <ActionBar items={[]}>
    {#if lanes?.answer.partial}<span class="muted" data-testid="events-partial">{t('evb.foot.partial')}</span>{/if}
    {#if top && lanes}<PhotoButton photo={() => screenPhoto(cluster, '/events', t('tab.events'), at ?? lanes!.now, top!.verdict, top!.items)} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="events-photo" />{/if}
    <!-- EV-3: annotate the cluster (the object when one is the subject); the form opens under the bar, in `noteHost`. -->
    <span class="note-act" data-testid="events-annotate"><ObjectActs {cluster} object={subject ? { kind: of, name: subject } : { kind: 'cluster', name: '' }} label={subject ? undefined : 'events.annotate'} host={noteHost} fixed={false} initial={prepared ?? undefined} onposted={() => poll.reload()} /></span>
    <ExportButton {cluster} view="events" title={t('export.title.events')} {at} {filters} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.events')} />
  </ActionBar>
{/snippet}

{#snippet objectSaid(e: StoredEvent)}
  {@const s = eventSentence(e)}
  {#if s}<span class:flag={s.flag} data-testid="events-sentence">{@render sentence(s)}</span>{:else}<span class="muted">{eventText(e)}</span>{/if}
{/snippet}

{#snippet side()}
  <div class="col">
  {#if said}
    <Detail {cluster} {said} {links} onchanged={() => poll.reload()} />
  {:else if marked}
    <EventSheet group={marked} objects={sheetObjects} {cluster} compare={marked.ts_lo && !isExact(marked) ? keep(`${base}/compare`, { at: undefined, from: String(marked.ts_lo), to: String(marked.ts_hi) }) : undefined} see={boxed ? undefined : linkTo({ ...marked, details: rows.find((r) => r.key === markedKey)?.own?.details })} linkOf={linkTo} onclose={closeMark} onbefore={beforeMark} onposted={() => poll.reload()} say={objectSaid} />
  {:else if ev && lines}
    <p class="muted none" data-testid="event-sheet-gone">{t('events.sheet.gone')} <button type="button" onclick={closeMark}>{t('events.sheet.close')}</button></p>
  {/if}
  {#if boxed}<Around {cluster} target={boxed} {keep} {at} extra={ofPartition} testids={{ selfTestid: marked ? (ofPartition.length ? undefined : 'event-sheet-see') : 'events-detail-broker', alertsTestid: said && said !== 'gone' && said.of === 'alert' ? 'events-detail-alert' : said ? 'events-detail-alerts' : undefined }} />{/if}
  </div>
{/snippet}

{#snippet filterBar()}
  <div class="viewbar head" role="group" aria-label={t('events.filters')} data-testid="viewbar">
    <div class="fl"><FilterLine compact {groupes} {actifs} onchange={pick} testids={FILTER_TESTIDS} libre={{ titre: t('evb.search'), valeur: search, onchange: (v) => router.set({ q: v || null }), testid: 'events-search' }} /></div>
  </div>
{/snippet}

<svelte:window onkeydown={press.escape} />

<!-- « Que faire ? » heads the column; under it what is chosen, else the cause. -->
<Screen id={screenId} criteres={eventCriteres(router.query)} {fil} {etat} aide={t('pagehelp.events')} actions={bar} voies={boxed && !none ? undefined : [{ href: keep(base), testid: 'events-map' }]} pied={foot} droite={before || none ? undefined : side} conseilsEnTete tient>
{@render banners?.()}
{#if top}<Indicators items={figures} verdict={top.verdict} testid="events-indicators" />{/if}
<ChoiceLine name="events-view" question={t('evb.question')} vues={views} vue={address.view} onvue={(v) => router.set({ as: v === 'table' ? 'table' : null })} />

<div class="note-host" bind:this={noteHost}></div>
{#if before && asList}<JustBefore {cluster} kind={of} name={subject} {before} />{/if}
{#if asList && notes.length}
  <section class="panel notes" data-testid="events-notes" aria-label={t('evnote.title')}>
    <h3>{t('evnote.title')}</h3>
    <ul class="list">{#each notes.filter((n) => !subject || n.name === subject) as n (n.id)}<EventNote {cluster} note={n} onchanged={() => poll.reload()} />{/each}</ul>
  </section>
{/if}

{#if before && !asList}
  <button type="button" class="back" onclick={backFromBefore} data-testid="events-before-back">{t('evb.before.back')}</button>
  <JustBefore {cluster} kind={of} name={subject} {before} />
{:else if poll.status === 'failed' && !lines}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !lines || !data}
  <p class="muted loading">{t('common.loading')}</p>
{:else if asList ? !rows.length : !top}
  <!-- Nothing to draw: the filters stay at hand. -->
  {@render filterBar()}
  <section class="panel zone">
    {#if filtered}
      <Empty testid="events-empty" phrase={t('evb.empty.filtered')} action={{ texte: t('evb.empty.clear'), testid: 'events-empty-clear', onclick: clearFilters }} />
    {:else}
      <Empty testid="events-empty" phrase={doubt ? `${doubt.nom} : ${doubt.texte}.` : t('evb.empty', { span: about((data.to - data.from) / 1000) })} action={data.to - data.from < 7 * 86_400_000 ? { texte: t('evb.empty.week'), testid: 'events-empty-week', onclick: () => router.set({ win: '7d' }) } : undefined} />
    {/if}
  </section>
{:else if !asList}
  <Board {data} answer={lanes!.answer} counts={lanes!.answer.events.severities} holes={lanes!.answer.events.holes} sev={address.sev} onsev={toggleSev} chosen={address.chosen} onpick={pickId} onfocus={openMoment} {zoom} onvoid={press.outside} tools={filterBar} />
{:else}
  {#snippet older_()}
    {#if failure}<p class="banner warn">{t('common.error', { msg: failure })}</p>{/if}
    {#if frozen}<p class="muted frozen" data-testid="events-frozen">{t('events.frozen')} <button onclick={follow} data-testid="events-follow">{t('events.follow')}</button></p>{/if}
    {#if next !== undefined}<p class="more"><button class="older" disabled={busy} onclick={older} data-testid="events-more">{t('evb.table.older')}</button></p>{/if}
  {/snippet}
  <Table lines={rows} counts={lanes!.answer.events.severities} holes={lanes!.answer.events.holes} sev={address.sev} onsev={toggleSev} chosen={chosenLine} onpick={(k) => press.pick(`event:${k}`)} zoom={zoom && ev && chosenLine ? { key: chosenLine, name: zoom.name } : undefined} {sentence} tools={filterBar} foot={older_} />
{/if}
</Screen>

<style>
  .col {
    font-size: var(--t2);
  }
  .note-act {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .notes {
    padding: var(--s2) var(--s2);
    margin: var(--s2) 0;
  }
  .notes h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  ul.list {
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
    columns: auto;
  }
  /* A way to another view, as on the page of a topic: not an action. */
  .viewbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s3);
  }
  .fl {
    flex: 1 1 24rem;
    min-width: 0;
  }
  /* At the head of the card of the drawing: short fields at its right. */
  .viewbar.head {
    flex: 1 1 auto;
    min-width: 0;
    justify-content: flex-end;
  }
  .viewbar.head .fl {
    flex: 0 1 22rem;
  }
  .zone {
    padding: var(--s1) var(--s2) var(--s2);
    overflow-x: auto;
  }
  .flag {
    color: var(--warn-ink);
  }
  .more {
    text-align: center;
  }
</style>
