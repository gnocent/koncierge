<script lang="ts">
  import { room as measured } from '../../../lib/room';
  // Broker › History: what touched this broker? What was done to it stands on the first line and falls through what it moved: what is
  // written and read, the leaders and the ISR, what it copies, its disk. This file reads what the tab needs and puts the bands together.
  import { untrack, type Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import ExportButton from '../../../components/ExportButton.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Frieze from '../../../components/group/draw/Frieze.svelte';
  import type { FriezeBand } from '../../../components/group/draw/frieze.types';
  import { api, type ChronicleAnswer, type ChronicleItem } from '../../../lib/api';
  import type { Grid } from '../../../lib/api/flow';
  import { healthApi, type BrokerChanges, type Neighbours } from '../../../lib/api/health';
  import type { BrokerDetail, BrokerLot, Issue } from '../../../lib/api/home';
  import type { ReadLine } from '../../../lib/readout';
  import { snapshotJob, type Format } from '../../../lib/export';
  import { clusters } from '../../../lib/clusters.svelte';
  import { bytes, timeOfDay } from '../../../lib/format';
  import { readPeriod } from '../../../lib/groupRead';
  import { count, DASH, hour } from '../../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../../lib/i18n';
  import { brokerDisk } from '../../../lib/limits';
  import { markTitle } from '../../../lib/markTitle';
  import { Poll } from '../../../lib/poll.svelte';
  import { keep } from '../../../lib/links';
  import { enc, href, router } from '../../../lib/router.svelte';
  import type { Way } from '../../../lib/ways';
  import { TINTS } from '../../../lib/groupDraw';
  import { luParam, readAddress, showParam, toggled, translate, TYPES, type Type } from './address';
  import Lanes from './Lanes.svelte';
  import { nearLanes } from './near';
  import Side from './Side.svelte';
  import { adviceOf, exportRows } from './side';
  import { ends, holesOf, marksOfChronicle, series, type Reads } from './lanes';
  import { BAND_OF, percent, pillsOf, TYPE_OF } from './pills';
  import { keepRead, lostOf, oldestFirst, staleOf, topline, type ReadTimes } from './top';

  let { broker, id, cluster, at, win, hrefOf, onside, onadvice, onfoot, onways }: {
    broker: BrokerDetail;
    id: number;
    cluster: string;
    at: number | undefined;
    win: string | null;
    hrefOf: (pane: string) => string;
    /** The column on the right, « Que faire ? » and the foot of the column, held by the page. */
    onside: (s: Snippet | undefined) => void;
    onadvice: (s: Snippet | undefined) => void;
    onfoot: (s: Snippet | undefined) => void;
    /** The ways of the box at the bottom of the column. */
    onways: (ways: Way[]) => void;
  } = $props();

  const old = translate(router.query);
  if (old) router.set(old, false);

  interface Read extends Reads {
    key: string;
    from: number;
    to: number;
    /** The columns of the period. */
    cols: number;
    changes: BrokerChanges | null;
    chronicle: ChronicleAnswer | null;
    lot: BrokerLot | null;
    issues: Issue[] | null;
    /** When what is kept from before was read, after a reading that failed; null: all is of the last one. */
    stale: number | null;
    times: ReadTimes;
    readAt: number;
    unread: string[];
  }
  const poll = new Poll();
  let last = $state.raw<Read | null>(null);
  const key = $derived(`${cluster}|${id}|${at}|${win}`);
  const read = $derived(last?.key === key ? last : null);
  const stale = $derived(read ? staleOf(read.stale, poll.status === 'failed', read.readAt) : null);
  $effect(() => {
    const [c, b, d, w, k] = [cluster, id, at, win, key];
    untrack(() => {
      poll.reset();
      poll.start(async (signal) => {
        const { from, to, cols } = readPeriod(w, d ?? Date.now());
        const grid = (kind: Parameters<typeof api.grid>[1], row: string) => api.grid(c, kind, { keys: [row] }, from, to, cols, d, signal);
        const [changes, neighbours, chronicle, replicas, leaders, isr, used, copy, lot, issues] = await Promise.allSettled([
          healthApi.changes(c, b, { at: d, from, to }, signal),
          healthApi.neighbours(c, b, { at: d, from, to, cols }, signal),
          api.chronicle(c, { kind: 'broker', name: String(b), from, to, near: 'near' }, signal),
          grid('broker_replicas', String(b)),
          grid('broker_leaders', String(b)),
          grid('broker_out_of_isr', String(b)),
          grid('broker_disk_ratio', String(b)),
          grid('broker_est', `${b}|bytes_replicated`),
          api.brokerLot(c, 'broker', d, signal),
          api.issues(c, d, signal).then((r) => r.items),
        ] as const);
        if (signal.aborted) return;
        const kept = last?.key === k ? last : null;
        if (!kept && changes.status === 'rejected' && neighbours.status === 'rejected' && replicas.status === 'rejected') throw changes.reason;
        const { values, times, stale, unread } = keepRead({ changes, neighbours, replicas, leaders, isr, used, copy, lot, issues, chronicle }, kept, kept?.times ?? {}, Date.now());
        last = { ...values, stale, unread, times, readAt: Date.now(), key: k, from, to, cols };
      }, d === undefined, 60_000);
    });
    return () => poll.stop();
  });

  const words = { t, tn };
  // Past the date, the chronicle still takes its neighbours from today: the alerts and notes of others are theirs.
  const nearToday = $derived(read?.chronicle?.near_today ? t('bpast.nearToday', { at: timeOfDay(read.chronicle.near_at ?? read.to, true) }) : undefined);
  const limits = $derived(brokerDisk(clusters.diskTarget()));
  const changes = $derived(oldestFirst(read?.changes?.changes ?? []));
  const s = $derived(read ? series(read, id, read.cols) : null);
  // The fullest directory: the one whose series the disk band draws.
  const dirs = $derived((broker.log_dirs ?? []).filter((d) => d.total > 0).map((d) => ({ name: d.dir.split('/').filter(Boolean).at(-1) ?? d.dir, v: 1 - d.usable / d.total, total: d.total })).sort((a, b) => b.v - a.v));
  const lost = $derived(lostOf(broker, changes));
  // The series are kept in slices of five minutes: what the broker holds now is told by the broker, as on its other tabs. One that is
  // lost holds nothing more, and is told by what it held.
  const held = $derived(!s ? null : {
    leaders: lost ? ends(s.leaders) : { ...ends(s.leaders), now: broker.leaders },
    replicas: lost ? ends(s.replicas) : { ...ends(s.replicas), now: broker.leaders + broker.followers },
    isr: lost ? ends(s.isr) : { ...ends(s.isr), now: broker.out_of_isr },
  });

  const top = $derived.by(() => {
    if (!read || !s || !held) return null;
    const used = ends(s.used);
    return topline({
      changes: read.changes, from: read.from, to: read.to, began: clusters.byId(cluster)?.history_from, lost,
      written: ends(s.written).now, read: ends(s.read).now, estimated: !!read.neighbours?.estimated,
      ...held,
      disk: { ...used, now: used.now ?? dirs[0]?.v ?? null },
      size: dirs[0]?.total ?? null, dir: dirs.length > 1 ? dirs[0].name : null,
      limits, words, stale, unread: read.unread.length > 0,
    });
  });

  // The change chosen: the one of the address, else the last.
  const asked = $derived(readAddress(router.query));
  const chosen = $derived(changes.find((c) => c.id === asked.lu) ?? changes.at(-1) ?? null);
  const pills = $derived(read ? pillsOf(changes, asked.show, read.to, words) : []);
  const acts = {
    title: (i: ChronicleItem) => markTitle(i.source === 'gesture' ? 'gesture' : i.source === 'job' ? 'job' : 'operation', i.type, i.details),
    hour: (ms: number) => timeOfDay(ms),
  };
  const marks = $derived(marksOfChronicle(read?.chronicle ?? null, asked.show.includes('note'), (i) => markTitle('alert', i.type ?? '', i.details), words, { ...acts, gestures: asked.show.includes('gesture'), operations: asked.show.includes('operation') }));
  const ownItems = $derived((read?.chronicle?.items ?? []).filter((i) => !i.relation || i.relation === 'self'));
  const counted = (v: Type) =>
    v === 'note' ? (read?.chronicle?.items ?? []).filter((i) => i.source === 'annotation').length
    : v === 'gesture' ? ownItems.filter((i) => i.source === 'gesture').length
    : v === 'operation' ? ownItems.filter((i) => i.source === 'operation' || i.source === 'job').length
    : changes.filter((c) => TYPE_OF[c.kind] === v).length;
  // The legend of the types filters the first line; the last type shown cannot be hidden, an empty list means all of them.
  const filtres = $derived(
    // Gestures and operations have a pill only when the period holds some.
    TYPES.filter((v) => (v !== 'gesture' && v !== 'operation') || counted(v) > 0).map((v) => ({
      id: v,
      texte: t(`bpast.type.${v}`),
      compte: count(counted(v)),
      on: asked.show.includes(v),
      testid: `broker-past-type-${v}`,
    })),
  );
  const toggle = (id: string) => router.set({ show: showParam(toggled(asked.show, id as Type, filtres.map((f) => f.id))) }, false);
  const said = $derived(read ? holesOf(read.chronicle, s, lost?.since ?? null, read.from, read.to, words) : []);
  const near = $derived(read?.changes && read.lot?.brokers ? nearLanes({ id, brokers: read.lot.brokers, changes: read.changes, open: asked.near, words }) : []);
  const around = $derived(near.length ? Math.max(112, near.length * (asked.near ? 17 : 20)) : 0);
  let height = $state(0);
  let wide = $state(0);
  // Narrow, the sentences of two holes would stand on each other: only the last one is written.
  const holes = $derived(wide >= 640 ? said : said.map((h, i) => (said.slice(i + 1).some((next) => next.words) ? { ...h, words: undefined } : h)));
  // Wide, the drawing takes the room left; narrow, the names stand over the bands and the page scrolls.
  // The neighbours have a height of their own: what they need beyond their share is added to the drawing, which then scrolls.
  const tall = $derived(Math.max(wide < 640 ? 760 : 360, height) + Math.max(0, around - 112));
  const before = $derived(Number(router.query.get('before')) || undefined);

  let col = $state<number | null>(null);

  const points = $derived((read?.issues ?? []).filter((i) => (i.severity === 'warn' || i.severity === 'severe') && i.focus?.brokers?.includes(id)).length);
  const advice = $derived.by(() => {
    // A past date is read, never acted on.
    if (!read || !held || at !== undefined) return '';
    if (stale !== null) return t('bpast.todo.stale');
    const c = read.changes;
    return adviceOf({
      words, lost: !!lost, unread: !c, partial: read.unread.length > 0 || !!c && (!!c.partial || c.pending_from !== undefined || (c.reach_from ?? 0) > read.from),
      isr: held.isr.now, leaders: held.leaders.now, replicas: held.replicas.now,
      last: changes.at(-1),
    });
  });
  // The points to look at are a way out of the page: in the box at the bottom of the column.
  $effect(() => {
    const ways: Way[] = [
      ...(points ? [{ href: href(`/c/${enc(cluster)}/alerts`, {}), name: tn('bpast.side.points', points), testid: 'broker-past-points' }] : []),
    ];
    untrack(() => onways(ways));
    return () => onways([]);
  });
  const exportChanges = (format: Format, when: number) =>
    snapshotJob({
      cluster, view: `broker-${id}-changes`, at: at ?? when, filters: { broker: String(id) }, format: format === 'json' ? 'json' : 'csv',
      items: () => exportRows(changes),
    });
  $effect(() => {
    onside(side);
    onfoot(exporting);
    return () => [onside(undefined), onfoot(undefined), onadvice(undefined)];
  });
  // A body in braces: an effect takes what it returns for its teardown, and `onadvice` returns the snippet.
  $effect(() => {
    onadvice(advice ? todo : undefined);
  });

  const bands = $derived.by((): FriezeBand[] => {
    if (!s || !held) return [];
    const shown = (l: (number | null)[], now = ends(l).now) => (col === null ? now : l[col]);
    const est = read?.neighbours?.estimated ? '≈ ' : '';
    const speed = (v: number | null, mark = est) => (v === null ? DASH : `${mark}${bytes(v)}/s`);
    const num = (v: number | null) => (v === null ? DASH : count(v));
    const behind = shown(s.isr, held.isr.now);
    const used = shown(s.used);
    const level = used === null ? undefined : used >= limits.bad ? 'bad' : used >= limits.warn ? 'warn' : undefined;
    const line = (key: string, colour: string, name: string, cells: (number | null)[], say: (v: number) => string) => (i: number): ReadLine => ({ key, colour, name, value: cells[i] === null ? null : say(cells[i]!) });
    const reads = (...lines: ((i: number) => ReadLine)[]) => (i: number) => lines.map((l) => l(i));
    const flowing = (mark: string) => (v: number) => `${mark}${bytes(v)}/s`;
    const measures: FriezeBand[] = [
      { id: 'kafka', icon: 'messages', name: t('bpast.band.kafka'), sub: t('bpast.band.kafkaSub'), part: 30, read: reads(line('written', TINTS.produced, t('bpast.row.written'), s.written, flowing(est)), line('read', TINTS.read, t('bpast.row.read'), s.read, flowing(est))), rows: [{ name: t('bpast.row.written'), values: [speed(shown(s.written))] }, { name: t('bpast.row.read'), values: [speed(shown(s.read))] }] },
      {
        id: 'leaders', icon: 'crown', name: t('bpast.band.leaders'), sub: t('bpast.band.leadersSub'), part: 25, read: reads(line('replicas', TINTS.kept, t('bpast.row.replicas'), s.replicas, count), line('leaders', TINTS.kept, t('bpast.row.leaders'), s.leaders, count), line('out', 'var(--warn)', t('bpast.row.out'), s.isr, count)),
        rows: [{ name: t('bpast.row.replicas'), values: [num(shown(s.replicas, held.replicas.now))] }, { name: t('bpast.row.leaders'), values: [num(shown(s.leaders, held.leaders.now))] }, { name: t('bpast.row.out'), values: [num(behind)], level: behind ? 'warn' : undefined }],
      },
      { id: 'copy', icon: 'flow', name: t('bpast.band.copy'), sub: t('bpast.band.copySub'), part: 19, read: reads(line('copy', TINTS.rackn, t('bpast.row.receives'), s.copy, flowing('≈ '))), rows: [{ name: t('bpast.row.receives'), values: [speed(shown(s.copy), '≈ ')] }] },
      {
        id: 'disk', icon: 'disk', name: dirs.length > 1 ? dirs[0].name : t('bpast.band.disk'), sub: dirs.length > 1 ? t('bpast.band.diskFullest') : dirs[0] ? bytes(dirs[0].total) : undefined, part: 26, read: reads(line('used', TINTS.kept, t('bpast.row.used'), s.used, percent)),
        rows: [{ name: t('bpast.row.used'), values: [used === null ? DASH : percent(used)], level }, { name: t('bpast.row.free'), values: [used === null || !dirs[0] ? DASH : bytes((1 - used) * dirs[0].total)] }],
      },
    ];
    if (!near.length) return measures;
    // What the frieze leaves to its bands: its height less its first line, its axis, the gaps, and the names over the bands when narrow.
    const room = tall - 34 - 22 - 30 - 4 * 13 - (wide < 640 ? 5 * 36 : 0);
    return [
      ...measures,
      {
        id: 'near', icon: 'host', name: t('bpast.band.near'), part: (100 * around) / Math.max(1, room - around), rows: [],
        lanes: near.map((l) => ({ id: l.id, name: l.name, values: [l.right] })),
        action: { words: t(asked.near ? 'bpast.near.fold' : 'bpast.near.unfold'), pressed: asked.near, testid: 'broker-past-near', onpick: () => router.set({ near: asked.near ? null : '1' }, false) },
      },
    ];
  });

  const legend = [
    { signe: written, texte: t('bpast.row.written') },
    { signe: readSign, texte: t('bpast.row.read') },
    { signe: replicas, texte: t('bpast.row.replicas') },
    { signe: leadersSign, texte: t('bpast.row.leaders') },
    { signe: behindSign, texte: t('bpast.row.out') },
  ];
</script>

{#snippet swatch(colour: string, share = 25)}<svg width="18" height="12" viewBox="0 0 18 12" aria-hidden="true"><rect x="0.5" y="0.5" width="17" height="11" rx="3" fill="color-mix(in srgb, {colour} {share}%, transparent)" stroke={colour} /></svg>{/snippet}
{#snippet written()}{@render swatch('var(--series-1)')}{/snippet}
{#snippet readSign()}{@render swatch('var(--series-2)')}{/snippet}
{#snippet replicas()}{@render swatch('var(--kept)')}{/snippet}
{#snippet leadersSign()}{@render swatch('var(--kept)', 60)}{/snippet}
{#snippet behindSign()}{@render swatch('var(--warn)')}{/snippet}

{#snippet todo()}{advice}{/snippet}
{#snippet side()}
  <Side {chosen} {cluster} {id} {at} now={read?.to ?? 0} long={!!read && read.to - read.from > 129_600_000} {before} {hrefOf} onchanged={() => poll.reload()} />
{/snippet}
{#snippet exporting()}
  <ExportButton {cluster} view="broker-{id}-changes" title={t('bpast.export')} {at} filters={{ broker: String(id) }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportChanges} off={changes.length ? undefined : t('bpast.pillsNone')} />
{/snippet}

<section aria-label={t('phys.broker.pane.activity')} data-testid="broker-activity">
  {#if top}<div class="figures"><Indicators testid="broker-past-top" verdict={{ ...top.verdict, bulle: [top.verdict.bulle, nearToday].filter(Boolean).join(' · ') || undefined }} items={top.items} /></div>{/if}
  {#if read && (stale !== null || read.unread.length)}
    <p class="stale" role="status">
      {#if stale !== null}{t('bpast.stale', { time: hour(stale / 1000) })}{/if}
      {#if read.unread.length}{t('bpast.unreadList', { what: read.unread.map((name) => tk(`bpast.read.${name}` as Key)).join(', ') })}{/if}
      <button type="button" data-testid="broker-past-reread" onclick={() => poll.reload()}>{t('bpast.retry')}</button>
    </p>
  {/if}
  <Card testid="broker-past" plein legende={read ? legend : []} filtres={read ? filtres : []} onfiltre={toggle}>
    {#if !read || !s}
      {#if poll.status === 'failed'}
        <Empty testid="broker-past-failed" picto="events" phrase={poll.message || t('bpast.failed')} action={{ texte: t('bpast.retry'), testid: 'broker-past-retry', onclick: () => poll.reload() }} />
      {:else}
        <Empty testid="broker-past-reading" phrase={t('bpast.reading')} />
      {/if}
    {:else}
      <DrawDefs />
      <div class="drawing" style:min-height={wide && wide < 640 ? `${tall}px` : null} {@attach measured((w, h) => { wide = w; height = h; })}>
        <div class="held">
          <Frieze
            label={t('bpast.label')}
            from={read.from}
            end={read.to}
            now={at === undefined ? read.to : Date.now()}
            n={read.cols}
            bind:at={col}
            {bands}
            {pills}
            pillsName={t('bpast.pills')}
            pillsEmpty={t('bpast.pillsNone')}
            rightNote={read.changes?.partial || read.changes?.pending_from !== undefined ? t('bpast.incomplete') : undefined}
            {marks}
            {holes}
            chosen={chosen?.id ?? ''}
            chosenBand={chosen ? BAND_OF[chosen.kind] : ''}
            onpill={(ids) => router.set({ lu: luParam(ids[ids.length - 1]), before: null }, false)}
            h={tall}
          >
            {#snippet band(part, box)}
              <Lanes id={part} {box} s={s!} {limits} {near} end={read!.to} />
            {/snippet}
          </Frieze>
        </div>
      </div>
    {/if}
  </Card>
</section>

<style>
  section {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
  }
  section > :global(.carte) {
    flex: 1;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .stale {
    margin: 0;
    color: var(--muted);
  }
  .drawing {
    position: relative;
    flex: 1;
    height: 100%;
    min-height: 360px;
    min-width: 0;
  }
  @media (max-width: 1100px), (max-height: 699px) {
    .drawing {
      min-height: 500px;
    }
  }
  .held {
    position: absolute;
    inset: 0;
    overflow: auto;
  }
</style>
