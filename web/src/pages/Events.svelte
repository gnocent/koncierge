<script lang="ts">
  // What happened on a cluster, newest first, as the captures saw it: one line
  // per capture and type, since a lost machine writes tens of thousands of events
  // at one date. A line opens on its objects. The period is the window of the
  // band, ending at the date; the filters live in the address.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import EventNote from '../components/EventNote.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import EventsFrieze from '../components/exploitation/EventsFrieze.svelte';
  import EventSheet from '../components/exploitation/EventSheet.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import JustBefore from '../components/JustBefore.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { api, type EventGroup, type EventQuery, type StoredEvent } from '../lib/api';
  import { listAnnotations, type Annotation } from '../lib/api/chronicle';
  import { draftOfAddress } from '../lib/annotations';
  import { clusters } from '../lib/clusters.svelte';
  import { local } from '../lib/localDate';
  import type { ChronicleKind } from '../lib/api';
  import { groupKey } from '../lib/eventsFrieze';
  import { eventFigures } from '../lib/eventsFigures';
  import { eventDate, eventKinds, eventLabel, eventLink, eventSentence, eventSubject, eventText, exactReads, exactRecorded, exactTime, gapSpan, isExact, isrFlap, sentenceKinds, type Sentence } from '../lib/events';
  import { listJob, type Format } from '../lib/export';
  import { channelsText } from '../lib/notified';
  import { dateTime, num, timeOfDay } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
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
  let opened = $state<string | null>(null);
  let objects = $state.raw<StoredEvent[]>([]);

  // The ACLs of the cluster are not followed (no right to read them, a broker too old): said above the lines, as on the
  // security screen, since the journal has no acl_added nor acl_removed then. Asked once for a cluster; no right to
  // read the security says nothing.
  let aclTracking = $state<'denied' | 'unsupported' | null>(null);
  $effect(() => {
    const c = cluster;
    const ctrl = new AbortController();
    aclTracking = null;
    api
      .security(c, ctrl.signal)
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
  // The column of the rules that notified is there only when a line shown has notified: a cluster without rules reads as before.
  const hasNotified = $derived((lines ?? []).some((g) => g.notified?.length));
  const cols = $derived(hasNotified ? 6 : 5);
  const kind = $derived(router.query.get('kind') ?? '');
  const level = $derived(router.query.get('level') ?? '');
  const search = $derived(router.query.get('q') ?? '');
  // The views of the events: the frieze (`as` absent) and the list (`as=list`), the table the lines are read in.
  const asList = $derived(router.query.get('as') === 'list');
  const views = $derived([
    { id: 'frieze', titre: t('events.view.frieze'), picto: 'events' as const, testid: 'events-view-frieze' },
    { id: 'list', titre: t('events.view.list'), picto: 'configuration' as const, testid: 'events-view-list' },
  ]);
  // The object filter is a choice of the page, not of the address: the kind of object a line is about, told by its type.
  type ObjectClass = 'broker' | 'topic' | 'group' | 'local';
  const OBJECT_CLASSES: ObjectClass[] = ['broker', 'topic', 'group', 'local'];
  const classOf = (type: string): ObjectClass =>
    eventKinds.brokers.includes(type) ? 'broker' : eventKinds.topics.includes(type) || eventKinds.partitions.includes(type) ? 'topic' : eventKinds.groups.includes(type) ? 'group' : 'local';
  let objs = $state<ObjectClass[]>([]);
  const shown = $derived(objs.length ? (lines ?? []).filter((g) => objs.includes(classOf(g.type))) : (lines ?? []));
  // The line « Filtrer »: level and kind are one choice each (the address keeps `level` and `kind`), the objects can be several.
  const groupes = $derived([
    { id: 'level', titre: t('events.filter.level'), options: ['warn', 'severe'].map((v) => ({ id: v, titre: t(`events.level.${v}` as Key) })) },
    { id: 'kind', titre: t('events.filter.kind'), options: Object.keys(eventKinds).filter((k) => (k !== 'connect' || hasConnect) && (k !== 'schema' || hasRegistry)).map((v) => ({ id: v, titre: t(`events.kind.${v}` as Key) })) },
    { id: 'obj', titre: t('events.filter.object'), options: OBJECT_CLASSES.map((v) => ({ id: v, titre: t(`events.obj.${v}` as Key) })) },
  ]);
  const actifs = $derived([...(level ? [`level:${level}`] : []), ...(kind ? [`kind:${kind}`] : []), ...objs.map((o) => `obj:${o}`)]);
  // The identifier of each option: the fixed prefix of its group and `{v}` for the option (the check of the identifiers reads these).
  const TESTIDS = [
    { g: 'level', testid: 'events-level-{v}' },
    { g: 'kind', testid: 'events-kind-{v}' },
    { g: 'obj', testid: 'events-obj-{v}' },
  ];
  const FILTER_TESTIDS = $derived<Record<string, string>>(Object.fromEntries(groupes.flatMap((gr) => gr.options.map((o) => [`${gr.id}:${o.id}`, (TESTIDS.find((x) => x.g === gr.id)?.testid ?? '').replace('{v}', o.id)]))));
  // A group of one choice keeps the option that was just added; the others are as they were.
  function pick(next: string[]) {
    const added = next.filter((a) => !actifs.includes(a));
    const one = (g: string) => {
      const mine = next.filter((a) => a.startsWith(`${g}:`));
      return (added.find((a) => a.startsWith(`${g}:`)) ?? mine[0])?.slice(g.length + 1) ?? '';
    };
    objs = next.filter((a) => a.startsWith('obj:')).map((a) => a.slice(4) as ObjectClass);
    router.set({ level: one('level'), kind: one('kind') });
  }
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
  const query = $derived<EventQuery>({
    subject: subject || undefined,
    types: eventKinds[kind]?.join(','),
    severities: level === 'warn' ? 'warn,severe' : level || undefined,
    q: search || undefined,
  });

  // The band: the figures of the groups read, after the filters, each indicator leading to what it counts.
  const fig = $derived(eventFigures(shown, start, end));
  const seriesOf = (cells: number[]) => ({ cells, from: start / 1000, step: (end - start) / 1000 / (cells.length || 1) });
  const band = $derived<Indicateur[]>([
    { id: 'events', valeur: num(fig.events), libelle: t('events.fig.events'), bulle: t('events.fig.events.tip'), serie: seriesOf(fig.series.events), href: keep(`${base}/events`), testid: 'events-figure-events' },
    { id: 'severe', valeur: num(fig.severe), libelle: t('events.fig.severe'), niveau: fig.severe ? 'bad' : undefined, bulle: t('events.fig.severe.tip'), serie: seriesOf(fig.series.severe), href: keep(`${base}/events`, { level: 'severe' }), testid: 'events-figure-severe' },
    { id: 'warn', valeur: num(fig.warn), libelle: t('events.fig.warn'), niveau: fig.warn ? 'warn' : undefined, bulle: t('events.fig.warn.tip'), serie: seriesOf(fig.series.warn), href: keep(`${base}/events`, { level: 'warn' }), testid: 'events-figure-warn' },
    { id: 'objects', valeur: num(fig.objects), libelle: t('events.fig.objects'), bulle: t('events.fig.objects.tip'), href: keep(`${base}/events`), testid: 'events-figure-objects' },
    { id: 'notified', valeur: num(fig.notified), libelle: t('events.fig.notified'), bulle: t('events.fig.notified.tip'), href: keep(`${base}/events`), testid: 'events-figure-notified' },
    { id: 'gaps', valeur: num(fig.gaps), libelle: t('events.fig.gaps'), niveau: fig.gaps ? 'mute' : undefined, bulle: t('events.fig.gaps.tip'), href: keep(`${base}/events`), testid: 'events-figure-gaps' },
  ]);

  // The state and what to do. A source that says nothing is a hole, not a calm (it heads the advice, with the link to the health page);
  // the ACLs that are not followed are said here (EV-5, the identifiers of v33 kept); the shortcut of the comparison of two dates ends the advice.
  const sourceCells = $derived(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets') && (x.level === 'warn' || x.level === 'bad')) ?? []);
  // The identifiers of the banner of v33, which the advice keeps.
  const TRACKING = { denied: { testid: 'events-tracking-denied' }, unsupported: { testid: 'events-tracking-unsupported' } };
  const etat = $derived.by<Etat | undefined>(() => {
    if (!lines) return undefined;
    const mute = sourceCells.length > 0;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute) conseils.push({ texte: t('events.advice.mute'), texteTestid: 'events-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), lien: t('al.advice.muteLink'), testid: 'events-advice-mute-link' });
    if (aclTracking) conseils.push({ texte: `${t('security.tracking.title')} ${t(`security.tracking.${aclTracking}` as Key)}`, texteTestid: TRACKING[aclTracking].testid });
    if (fig.severe) conseils.push({ texte: t('events.advice.severe', { n: num(fig.severe) }), texteTestid: 'events-advice-severe' });
    if (!conseils.length) conseils.push({ texte: t('events.advice.calm'), texteTestid: 'events-advice-calm' });
    conseils.push({ texte: t('events.advice.compare'), texteTestid: 'events-advice-compare', href: keep(`${base}/compare`), lien: `${t('events.compare')} ↗`, testid: 'events-compare' });
    const niveau = mute ? 'mute' : fig.severe ? 'bad' : fig.warn || aclTracking ? 'warn' : 'ok';
    const texte = mute ? t('events.state.mute') : fig.severe ? t('events.state.severe', { n: num(fig.events), severe: num(fig.severe) }) : fig.warn ? t('events.state.warn', { n: num(fig.events), warn: num(fig.warn) }) : t('events.state.ok');
    return { niveau, texte, conseils };
  });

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
    untrack(() => {
      frozen = false;
      register(poll);
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const r = await api.eventGroups(c, to - w, to, q, signal);
        if (signal.aborted) return;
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

  // An exact group and a group of a capture can fall on the same date and type: the mark tells them apart.
  const id = (g: EventGroup) => `${g.ts_hi}:${g.type}${isExact(g) ? ':exact' : ''}`;

  // An exact line that says more than its object (a configuration, an ISR that came back) reads its
  // event, once: a date does not change. The other lines need nothing more than the group.
  const asked = new Set<string>();
  const keyOf = (g: EventGroup) => `${cluster}|${id(g)}`;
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

  async function open(g: EventGroup) {
    if (opened === id(g)) {
      opened = null;
      return;
    }
    const mine = id(g);
    opened = mine;
    objects = [];
    failure = '';
    try {
      const got = await objectsOf(g);
      // Another line opened meanwhile: this answer is not its own.
      if (opened === mine) objects = got;
    } catch (e) {
      if (opened === mine) failure = (e as Error).message;
    }
  }

  // The sheet of a mark of the frieze (`ev=`, the key of its group): in the column on the right, it reads the events of the group once.
  const ev = $derived(router.query.get('ev') ?? '');
  const marked = $derived(!asList && ev ? (lines ?? []).find((g) => groupKey(g) === ev) : undefined);
  const markedKey = $derived(marked ? groupKey(marked) : '');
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
  const openMark = (key: string) => router.set({ ev: ev === key ? null : key });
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
  <ActionBar items={[]}>
    <!-- EV-3: annotate the cluster (the object when one is the subject); the form opens under the bar, in `noteHost`. -->
    <span class="note-act" data-testid="events-annotate"><ObjectActs {cluster} object={subject ? { kind: of, name: subject } : { kind: 'cluster', name: '' }} label={subject ? undefined : 'events.annotate'} host={noteHost} fixed={false} initial={prepared ?? undefined} onposted={() => poll.reload()} /></span>
    <ExportButton {cluster} view="events" title={t('export.title.events')} {at} {filters} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.events')} />
  </ActionBar>
{/snippet}

{#snippet side()}
  {#if marked}
    <EventSheet group={marked} objects={sheetObjects} {cluster} compare={marked.ts_lo && !isExact(marked) ? keep(`${base}/compare`, { at: undefined, from: String(marked.ts_lo), to: String(marked.ts_hi) }) : undefined} see={linkTo(marked)} linkOf={linkTo} onclose={closeMark} onbefore={beforeMark} onposted={() => poll.reload()} />
  {:else}
    <p class="muted none" data-testid="event-sheet-gone">{t('events.sheet.gone')} <button type="button" onclick={closeMark}>{t('events.sheet.close')}</button></p>
  {/if}
{/snippet}

<!-- The column holds a detail only for a mark (open, or gone from the period): else « Que faire ? » is the one open. -->
<Screen id={screenId} {fil} {etat} aide={t('pagehelp.events')} actions={bar} droite={marked || (ev && lines && !asList) ? side : undefined}>
{@render banners?.()}
{#if lines}<Indicators items={band} testid="events-indicators" />{/if}
<div class="viewbar" role="group" aria-label={t('events.filters')} data-testid="viewbar">
  <div class="fl"><FilterLine {groupes} {actifs} onchange={pick} testids={FILTER_TESTIDS} /></div>
  {#if subject}<button type="button" class="go" onclick={() => router.set({ subject: '' })} use:tip={`${t('events.subject', { s: subject })} — ${t('events.subjectClear')}`} data-testid="events-subject"><span class="subj">{t('events.subject', { s: subject })}</span> ✕</button>{/if}
  <input type="search" placeholder={t('events.search')} value={search} onchange={(e) => router.set({ q: e.currentTarget.value })} data-testid="events-search" />
  <ViewSwitch items={views} valeur={asList ? 'list' : 'frieze'} onchange={(v) => router.set({ as: v === 'list' ? 'list' : null })} />
</div>

<div bind:this={noteHost}></div>
{#if before}<JustBefore {cluster} kind={of} name={subject} {before} />{/if}
{#if notes.length}
  <section class="panel notes" data-testid="events-notes" aria-label={t('evnote.title')}>
    <h3>{t('evnote.title')}</h3>
    <ul class="list">{#each notes.filter((n) => !subject || n.name === subject) as n (n.id)}<EventNote {cluster} note={n} />{/each}</ul>
  </section>
{/if}

{#if poll.status === 'failed' && !lines}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !lines}
  <p class="muted loading">{t('common.loading')}</p>
{:else if !shown.length}
  <section class="panel zone"><p class="muted none" data-testid="events-empty">{t('events.none')}</p></section>
{:else}
  <section class="panel zone">
    {#if !asList}
      <EventsFrieze groups={shown} from={start} to={end} notes={notes.filter((n) => !subject || n.name === subject)} selected={ev} onopen={openMark} />
    {:else}
    <table class="data" data-testid="events">
      <thead>
        <tr>
          <th>{t('journal.when')}</th>
          <th>{t('events.severity')}</th>
          <th>{t('journal.what')}</th>
          <th class="num">{t('events.count')}</th>
          <th>{t('journal.target')}</th>
          {#if hasNotified}<th data-testid="events-notified-head">{t('events.notified')}</th>{/if}
        </tr>
      </thead>
      <tbody>
        {#each shown as g (id(g))}
          {#if g.type === 'metadata_log_gap' && g.count === 1}
            <tr class="gap" data-testid="events-gap">
              <td colspan={cols}>{t('events.gap', { from: timeOfDay(g.ts_lo, true), to: timeOfDay(g.ts_hi, true), span: gapSpan(g.ts_hi - g.ts_lo) })}</td>
            </tr>
          {:else}
            {@const exact = isExact(g)}
            {@const own = sentenceKinds.includes(g.type) ? sentences[sentenceKey(g)] : readings[keyOf(g)]}
            {@const flap = own && isrFlap(own)}
            {@const said = own && sentenceKinds.includes(g.type) ? eventSentence(own) : undefined}
            <tr data-testid="events-line" data-type={g.type} data-count={g.count}>
              <td class="when" title={g.ts_lo && !exact ? t('events.between', { from: dateTime(g.ts_lo, true), to: dateTime(g.ts_hi, true) }) : undefined}>
                {exact ? exactTime(g.ts_hi) : dateTime(g.ts_hi, true)}
                {#if exact}<span class="badge ok" title={t('events.exactTitle')} data-testid="events-exact">{t('events.exact')}</span>{/if}
              </td>
              <td><span class="severity {g.severity}">{t(`events.severity.${g.severity}` as Key)}</span></td>
              <td class="what" class:flag={said?.flag} data-testid={said ? 'events-sentence' : undefined}>
                {#if said}{@render sentence(said)}{:else}{flap ? t('events.isrFlap', { id: flap.broker }) : eventLabel(g.type)}{/if}
              </td>
              <td class="num">{num(g.count)}</td>
              <td>
                {#if g.count === 1}
                  <a class="mono" href={linkTo(own ? { ...g, details: own.details } : g)}>{eventSubject(g.type, g.subject)}</a>
                  {#if flap}
                    <span class="muted small">{flap.length}</span>
                  {:else if exact && own && g.type !== 'isr_shrunk' && !sentenceKinds.includes(g.type)}
                    <span class="muted small">{eventText(own)}</span>
                  {:else if exact && exactRecorded.includes(g.type)}
                    <span class="muted small">{t('events.byController')}</span>
                  {/if}
                  <button class="open" aria-expanded={opened === id(g)} onclick={() => open(g)} data-testid="events-open">{t('events.details')}</button>
                {:else}
                  <button class="open" aria-expanded={opened === id(g)} onclick={() => open(g)} data-testid="events-open">{t('events.objects', { n: num(g.count) })}</button>
                {/if}
                {#if g.ts_lo && !exact}<a class="before" href={keep(`${base}/compare`, { at: undefined, from: String(g.ts_lo), to: String(g.ts_hi) })} data-testid="events-diff">{t('events.beforeAfter')}</a>{/if}
              </td>
              {#if hasNotified}
                <td class="notified" data-testid="events-notified">
                  {#each g.notified ?? [] as n (n.rule)}
                    <div class="nt" data-testid="events-notified-rule">
                      <CurveIcon name="bell" size={16} testid="events-bell" />
                      <b class="mono">{n.rule}</b>
                      <span class="muted small">{channelsText(n)}{#if n.events && n.events < g.count} · {t('events.notifiedPart', { n: num(n.events), total: num(g.count) })}{/if}</span>
                    </div>
                  {:else}
                    <span class="muted">—</span>
                  {/each}
                </td>
              {/if}
            </tr>
          {/if}
          {#if opened === id(g)}
            <tr class="opened">
              <td colspan={cols}>
                <ul data-testid="events-objects">
                  {#each objects as e (e.id)}
                    {@const said = eventSentence(e)}
                    <li>
                      <a class="mono" href={linkTo(e)}>{eventSubject(e.type, e.subject)}</a>
                      {#if said}<span class:flag={said.flag} data-testid="events-sentence">{@render sentence(said)}</span>{:else}<span class="muted">{eventText(e)}</span>{/if}
                    </li>
                  {/each}
                </ul>
                {#if g.count > objects.length && objects.length}<p class="muted more">{t('events.others', { n: num(g.count - objects.length) })}</p>{/if}
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
    {/if}
    {#if failure}<p class="banner warn">{t('common.error', { msg: failure })}</p>{/if}
    {#if frozen}<p class="muted frozen" data-testid="events-frozen">{t('events.frozen')} <button onclick={follow} data-testid="events-follow">{t('events.follow')}</button></p>{/if}
    {#if next !== undefined}<button class="older" disabled={busy} onclick={older} data-testid="events-more">{t('journal.more')}</button>{/if}
  </section>
{/if}
</Screen>

<style>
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
  .go {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--text);
    background: var(--panel);
  }
  /* Under 1300 px the chip of the subject is cut in the middle of its name (the whole name is in its tip): it must not push the bar to a second line. */
  .subj {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  @media (max-width: 1300px) {
    .subj {
      max-width: 6rem;
    }
    .viewbar input[type='search'] {
      width: 10rem;
    }
  }
  .go:hover {
    text-decoration: none;
    border-color: var(--accent);
  }
  .zone {
    padding: var(--s1) var(--s2) var(--s2);
    overflow-x: auto;
  }
  th,
  td {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .what {
    font-weight: 500;
  }
  /* A reset made outside Koncierge, a position past the end: what the eye should land on. */
  .flag {
    color: var(--warn-ink);
  }
  .what.flag {
    font-weight: 600;
  }
  /* A gap of the log of the metadata: a note across the table, not an event. */
  tr.gap td {
    background: var(--note);
    color: var(--note-ink);
    font-size: var(--t1);
    white-space: normal;
  }
  .nt {
    display: flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
  .badge.ok {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .open {
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .before {
    margin-left: var(--s1);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .opened td {
    background: var(--layer);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    columns: 2 22rem;
    column-gap: var(--s5);
  }
  li {
    font-size: var(--t1);
    overflow-wrap: anywhere;
    break-inside: avoid;
  }
  .more {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .frozen {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
  }
  .older {
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .none {
    margin: 0;
  }
</style>
