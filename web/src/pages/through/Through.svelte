<script lang="ts">
  import { room as measured } from '../../lib/room';
  import Ways from '../../components/frame/Ways.svelte';
  import type { Way } from '../../lib/ways';
  // The Activity tab of a broker, a machine or a rack: what goes through it, and whether it is as usual. The answer and its figures at
  // the head, then one scale of time: the flow, the lines that make it, its requests, its disk.
  import { untrack, type Snippet } from 'svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import FlowLine from '../../components/group/draw/FlowLine.svelte';
  import Frieze from '../../components/group/draw/Frieze.svelte';
  import type { FriezeBand, FriezeBox } from '../../components/group/draw/frieze.types';
  import type { Scope } from '../../lib/api/through';
  import { snapshotJob, type Format } from '../../lib/export';
  import type { Thresholds } from '../../lib/limits';
  import { session } from '../../lib/session.svelte';
  import { bytes, shortDate, timeOfDay, num } from '../../lib/format';
  import { clusters } from '../../lib/clusters.svelte';
  import { hour } from '../../lib/groupSay';
  import { lineScale } from '../../lib/friezeLayout';
  import { readPeriod } from '../../lib/groupRead';
  import { t, tn, tnk } from '../../lib/i18n';
  import { keep } from '../../lib/links';
  import { again } from '../../lib/again.svelte';
  import { activityUndo, activityZoom } from '../../lib/zoomOn';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { topologyHref } from '../../lib/topology';
  import { asked, luParam, parseLu, readAddress, settle } from './address';
  import { drawing, signed, tight, type Line, type SignKey } from './bands';
  import { readThrough, type Read } from './read';
  import Share from './Share.svelte';
  import Side from './Side.svelte';
  import { brokerSide, diskSide, groupSide, machineSide, muteSide, shareSide, soon, topicSide, type Detail, type SideWays } from './side';
  import { firstTopic, topline } from './top';

  let { cluster, scope, name, at, win, broker, place, placeWays, healthHref, hrefOf, rack, limits, onside, onfoot, onways }: {
    cluster: string;
    scope: Scope;
    /** The id of the broker, the name of the machine or of the rack. */
    name: string;
    at: number | undefined;
    win: string | null;
    /** Of a broker alone, from its page. */
    broker?: { id: number; total: number | null; lost: boolean; fenced?: boolean; mute?: number; times?: number; leaders: number; outOfIsr?: number; valuesAt?: number };
    /** Of a machine or a rack: its brokers. */
    place?: { id: number; total: number | null; lost: boolean; leaders: number }[];
    /** Of a machine or a rack: the leaders of the cluster and the pages its column leads to. */
    placeWays?: { leaders: number; broker: (id: number) => string; machine: (name: string) => string; exchanges: string; groups: string };
    healthHref?: string;
    /** Another pane of the page of the broker, with what it frames. */
    hrefOf?: (pane: 'replicas' | 'activity', extra?: Record<string, string>) => string;
    /** The rack of the broker and the brokers it holds, itself among them. */
    rack?: { name: string; brokers: number[] };
    limits?: Thresholds;
    onside?: (s: Snippet | undefined) => void;
    onfoot?: (s: Snippet | undefined) => void;
    /** The ways out that hold whatever the choice, for the box at the bottom of the column; drawn under the detail without it. */
    onways?: (ways: Way[]) => void;
  } = $props();

  const address = $derived(readAddress(router.query));
  const poll = new Poll();
  let last = $state.raw<{ key: string; family: string | null; q: string; read: Read } | null>(null);
  const key = $derived(`${cluster}|${scope}|${name}|${at}|${win}`);
  const began = $derived(clusters.byId(cluster)?.history_from);
  const read = $derived.by((): Read | null => {
    if (last?.key !== key) return null;
    const { answer, whole } = last.read;
    return { ...last.read, answer: { ...answer, began }, whole: whole && { ...whole, began } };
  });
  // Read again for it, keeping the drawing until the answer is there.
  const asking = $derived(asked(address));
  const lostNow = $derived(!!broker?.lost);
  // The map is read again and again: only a change of the brokers or of their state asks for a new reading.
  const placed = $derived(place?.map((b) => `${b.id}:${b.total}:${b.lost}`).join());
  $effect(() => {
    const [c, s, n, d, w, k] = [cluster, scope, name, at, win, key];
    void [broker?.id, broker?.total, lostNow, placed, asking];
    untrack(() => {
      const { family, q } = address;
      poll.start(async (signal) => {
        const query = { scope: s, name: n, ...readPeriod(w, d ?? Date.now()), at: d, family: family ?? undefined, q: q || undefined };
        const was = last?.key === k ? last.read : null;
        const next = await readThrough({ cluster: c, query, broker, place }, was, signal);
        if (!signal.aborted) last = { key: k, family, q, read: next };
      }, d === undefined);
    });
    return () => poll.stop();
  });

  let hover = $state<number | null>(null);
  const words = { t, tn };
  // A place is lost when all its brokers are, since the last of them left.
  const lost = $derived.by(() => {
    if (broker) return broker.lost ? { since: read?.lostSince ?? null, fenced: broker.fenced } : undefined;
    if (!place?.length || !place.every((b) => b.lost)) return undefined;
    const since = [...(read?.gone?.values() ?? [])].filter((v) => v !== null);
    return { since: since.length ? Math.max(...since) : null };
  });
  const disks = $derived(read?.disks ?? (read?.disk ? [read.disk] : undefined));
  const view = $derived.by(() => {
    if (!read) return null;
    const { answer } = read;
    // Lost before the window: it asked for nothing in it.
    const gone = !!lost && (lost.since === null || lost.since < answer.from);
    return drawing({ scope, name, answer, at: hover, words, family: last!.family, q: last!.q, mute: broker?.mute, lost, gone: read.gone, requests: gone ? undefined : read.requests, isr: read.isr, disks, runs: read.runs });
  });
  const top = $derived(read ? topline({ scope, name, answer: read.whole ?? read.answer, words, mute: broker?.mute, lost, times: broker?.times, disks, gone: read.gone }) : null);
  const lu = $derived(read ? settle(scope, address.lu, read.answer) : null);
  // A first click chooses a line, a second one on a family opens it; the way back is at the title. Escape is the page's.
  const open = (family: string | null) => router.set({ family, lu: null, q: null }, false);
  const gestures = again({ narrow: activityZoom, widen: activityUndo, choose: (lu) => router.set({ lu }, false) });
  let typing: ReturnType<typeof setTimeout>;
  function search(value: string) {
    clearTimeout(typing);
    typing = setTimeout(() => router.set({ q: value, lu: null }), 250);
  }
  $effect(() => () => clearTimeout(typing));
  const crowd = $derived(!!(address.family || address.q || read?.answer.topics?.families));
  const items = $derived.by(() => {
    if (!top) return [];
    // The head is that of the whole scope: its way to a line leaves the family and the search.
    const to = (id: string, more: Record<string, undefined> = {}) => href(router.path, { ...Object.fromEntries(router.query), ...more, lu: id });
    const answer = read?.whole ?? read?.answer;
    const first = answer && firstTopic(answer);
    // One that is not among the lines drawn has its own page, or its family is opened.
    const drawn = first && answer.topics?.rows.some((r) => r.kind === first.kind && r.key === first.key);
    const lead = !first ? undefined : drawn ? to(luParam(parseLu(`${first.kind}:${first.key}`))!, { family: undefined, q: undefined }) : first.kind === 'family' ? sideWays.family(first.key) : sideWays.topic(first.key);
    const links: Record<string, string | undefined> = { topic: lead, disk: broker && view?.lines.disk ? to('disk') : undefined };
    return top.items.map((it) => ({ ...it, href: links[it.id] }));
  });

  // ── the column on the right
  const mute = $derived(broker?.mute !== undefined && !address.lu ? broker.mute : undefined);
  const operator = $derived(!!session.info?.super && at === undefined);
  const rules = (extra: Record<string, string | number> = {}) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  const sideWays = $derived<SideWays>({
    partitions: hrefOf && ((topic) => hrefOf('replicas', { topic, lu: `topic:${topic}` })),
    topic: (topic) => keep(`/c/${enc(cluster)}/t/${enc(topic)}`),
    family: (family) => href(router.path, { ...Object.fromEntries(router.query), family, lu: undefined }),
    group: (group) => keep(`/c/${enc(cluster)}/g/${enc(group)}`),
    growth: hrefOf?.('replicas', { by: 'growth' }) ?? '',
    history: hrefOf?.('activity') ?? '',
    silent: operator ? rules() : undefined,
    alert: operator ? (metric, scope, object) => rules({ new: 1, metric, scope, object }) : undefined,
  });
  const detail = $derived.by((): Detail | null => {
    if (!read) return null;
    const { answer } = read;
    const input = { answer, ways: sideWays, words, lost: broker ? broker.lost : !!lost, gone: read.gone };
    if (!broker) {
      if (!placeWays || !lu) return null;
      if (lu.kind === 'share') return shareSide(input, name, place?.reduce((s, b) => s + b.leaders, 0) ?? 0, placeWays);
      if (lu.kind === 'machine') return machineSide(input, lu.name, placeWays);
      if (lu.kind === 'topic' || lu.kind === 'family') {
        const row = answer.topics?.rows.find((r) => r.kind === lu.kind && r.key === lu.name);
        return row ? topicSide(input, row) : null;
      }
      const one = lu.kind === 'broker' ? answer.brokers?.find((b) => b.id === lu.id) : undefined;
      if (!one) return null;
      return brokerSide(input, one, { scope: scope === 'rack' ? 'rack' : 'machine', times: read.times?.get(one.id), gone: !!read.gone?.has(one.id), health: healthHref, ways: placeWays });
    }
    if (mute !== undefined) return muteSide(input, { since: broker.valuesAt ?? mute, leaders: broker.leaders, outOfIsr: broker.outOfIsr, requests: !!read.requests?.written.some((v) => v !== null) });
    if (!lu) return null;
    if (lu.kind === 'topic' || lu.kind === 'family') {
      const row = answer.topics?.rows.find((r) => r.kind === lu.kind && r.key === lu.name);
      return row ? topicSide(input, row) : null;
    }
    if (lu.kind === 'group') {
      const group = answer.groups?.rows?.find((g) => g.name === lu.name);
      return group ? groupSide(input, group) : null;
    }
    return lu.kind === 'disk' && read.disk ? diskSide(input, read.disk, broker.id) : null;
  });
  const deck = $derived.by(() => {
    if (lu?.kind !== 'disk' || mute !== undefined || at !== undefined || !read?.disk || !broker || !limits) return undefined;
    const full = soon(read.disk, read.answer.to);
    // The history drawn is that of the whole broker: it does not lead to the date of one directory.
    return full && !read.disk.fullDir ? { broker: broker.id, fullAt: full, limits } : undefined;
  });

  // What holds whatever the choice: the consumer groups, the health, the other brokers of the rack.
  const around = $derived.by(() => {
    const out: Way[] = [];
    const groups = read?.answer.groups;
    const to = broker ? topologyHref(keep, `/c/${enc(cluster)}`, { side: 'brokers', pick: String(broker.id) }) : placeWays?.groups;
    if (groups && to) out.push({ href: to, name: tnk('pb.place.groups', groups.total, { n: num(groups.total) }), under: groups.late ? [{ text: t('pb.place.late', { n: num(groups.late) }), tone: 'bad' }] : undefined, testid: broker ? 'broker-to-topology' : undefined });
    if (healthHref && broker) out.push({ href: healthHref, testid: 'through-health' });
    // The other brokers of its rack are reached from the page of the rack.
    if (broker && rack && rack.brokers.length > 1) out.push({ href: keep(`/c/${enc(cluster)}/rack/${enc(rack.name)}`) });
    return out;
  });
  $effect(() => {
    if (!onways) return;
    onways(around);
    return () => onways([]);
  });
  // One line by column and by series.
  const exported = (format: Format, when: number) =>
    snapshotJob({
      cluster,
      view: `${scope}-activity-${name}`,
      at: at ?? when,
      filters: { [scope]: name },
      format: format === 'json' ? 'json' : 'csv',
      items: () => {
        if (!read) return [];
        const { from, to, cols, flow, topics, groups } = read.answer;
        const rows: { date: string; series: string; of: string; value: number | null; unit: string }[] = [];
        const add = (series: string, of: string, unit: string, cells: (number | null)[] | undefined) =>
          cells?.forEach((value, i) => rows.push({ date: new Date(from + ((i + 0.5) * (to - from)) / cols).toISOString(), series, of, value, unit }));
        add('written', name, 'bytes/s', flow.written);
        add('read', name, 'bytes/s', flow.read);
        add('copied', name, 'bytes/s', flow.copied);
        for (const r of topics?.rows ?? []) {
          add('written', r.key, r.unit === 'msgs' ? 'msg/s' : 'bytes/s', r.written);
          add('read', r.key, r.unit === 'msgs' ? 'msg/s' : 'bytes/s', r.read);
        }
        for (const g of groups?.rows ?? []) add('group_read', g.name, 'bytes/s', g.read);
        add('produce_requests', name, 'batches/s', read.requests?.written);
        add('fetch_requests', name, 'partitions_read/s', read.requests?.read);
        for (const d of disks ?? []) add('disk', String(d.id), 'bytes', d.cells);
        return rows;
      },
    });
  $effect(() => {
    if (!onside || !read) return;
    onside(side);
    onfoot?.(foot);
    return () => [onside(undefined), onfoot?.(undefined)];
  });

  // ── the legend
  const CHIPS: Record<Exclude<SignKey, 'usual' | 'expected' | 'crossing'>, [string, string]> = {
    written: ['url(#gt-produced-chip)', 'var(--series-1)'],
    read: ['url(#gt-read-chip)', 'var(--series-2)'],
    copied: ['url(#gt-plain-chip)', 'var(--disk)'],
    unread: ['url(#gd-unread)', 'var(--bad)'],
    stopped: ['url(#gd-stuck)', 'var(--bad)'],
    disk: ['url(#gt-kept-chip)', 'var(--kept)'],
  };

  const signs: Record<SignKey, Snippet> = { written, read: readSign, usual, copied, crossing, unread, stopped, disk, expected };
  const legend = $derived(view?.signs.map((key) => ({ signe: signs[key], texte: t(`through.legend.${key}`) })));

  // The chosen family that a second click opens has its magnifying glass.
  const openable = (bands: FriezeBand[]) => bands.map((b) => (b.lanes ? { ...b, lanes: b.lanes.map((l) => (l.id.startsWith('family:') && gestures.opens(l.id) ? { ...l, zoom: l.id.slice(7) } : l)) } : b));

  let room = $state(0);
  // Read again when the window changes width.
  let screen = $state(0);

  // ── the drawing of one line
  const keys = { up: 'up', low: 'low', wanted: 'wanted', usualUp: 'usualUp', usualLow: 'usualLow' };
  const nothing = (v: number | null) => v === null;
  const cutAt = (cells: Line['up'], x: (col: number) => number, from: number) => cells?.map((v, i) => (x(i) < from ? v : null));
  const perSecond = (v: number) => t('through.perSecond', { v: bytes(v) });
  /** When the column of a window was: the hour, and the day past two days. */
  const when = (col: number) => {
    const { from, to, cols } = read!.answer;
    const ms = from + ((col + 0.5) * (to - from)) / cols;
    return to - from > 172_800_000 ? shortDate(ms) : hour(ms / 1000);
  };
  const stepOf = (v: number) => 2 ** Math.floor(Math.log2(Math.max(1, v)));
  const top1 = (cells: Line['up']) => Math.max(0, ...(cells ?? []).map((v) => v ?? 0));
</script>

<svelte:window bind:innerWidth={screen} />

{#snippet chip(paint: string, edge: string)}<svg width="18" height="12" aria-hidden="true"><rect x=".5" y=".5" width="17" height="11" rx="3" fill={paint} stroke={edge} /></svg>{/snippet}
{#snippet written()}{@render chip(CHIPS.written[0], CHIPS.written[1])}{/snippet}
{#snippet readSign()}{@render chip(CHIPS.read[0], CHIPS.read[1])}{/snippet}
{#snippet usual()}<svg width="18" height="12" aria-hidden="true"><path d="M0 6H18" stroke="var(--text)" stroke-width="1.25" /></svg>{/snippet}
{#snippet copied()}{@render chip(CHIPS.copied[0], CHIPS.copied[1])}{/snippet}
{#snippet crossing()}<svg width="18" height="12" aria-hidden="true"><path d="M0 6H18" stroke="var(--disk)" stroke-width="1.75" /></svg>{/snippet}
{#snippet unread()}{@render chip(CHIPS.unread[0], CHIPS.unread[1])}{/snippet}
{#snippet stopped()}{@render chip(CHIPS.stopped[0], CHIPS.stopped[1])}{/snippet}
{#snippet expected()}<svg width="18" height="12" aria-hidden="true"><path d="M0 6H18" stroke="var(--text)" stroke-width="1.5" stroke-dasharray="2 3" /></svg>{/snippet}
{#snippet disk()}{@render chip(CHIPS.disk[0], CHIPS.disk[1])}{/snippet}

{#snippet band(id: string, { y, h, F, lanes, k }: FriezeBox)}
  {#if view}
    {@const from = view.lostFrom === undefined ? undefined : Math.max(F.a, F.x(view.lostFrom))}
    {#each lanes.length ? lanes : [{ id, y, h }] as l (l.id)}
      {@const line = view.lines[l.id]}
      {@const gone = line?.lostAt === undefined ? from : Math.max(F.a, F.x(line.lostAt))}
      {#if line?.quiet}
        {@render F.said(F.a, l.y + l.h / 2 + 4.5, line.quiet, { muted: true })}
      {:else if line?.share}
        <Share {F} y={l.y} h={l.h} line={line.share} />
      {:else if line?.most !== undefined}
        {@const room = line.tint ? 16 : 0}
        {@const cells = from === undefined ? line.up! : cutAt(line.up, F.mid, from)!}
        {@render F.curve(cells, l.y + l.h - 1, l.h - 3 - room, line.most, { width: 1.4, key: 'up', paint: line.tint })}
        {#if line.tint && F.at === null}{@render F.peak(cells, l.y + l.h - 1, l.h - 3 - room, line.most, (v, col) => t('through.isr.peak', { n: v, time: when(col) }), line.tint)}{/if}
        {@render F.base(l.y + l.h - 1)}
      {:else if line?.gained}
        {@render gain(line.gained, l.y, l.h, F, l.id === 'disk', line.total ?? read?.disk?.total, line.reach)}
      {:else if line}
        {@const cut = (c: Line['up']) => (gone === undefined ? c : cutAt(c, F.mid, gone))}
        {#if l.id === 'requests' && [line.up, line.low].every((c) => (c ?? []).every(nothing))}
          {@render F.hole(F.x(0), Number.MAX_SAFE_INTEGER, l.y, l.h)}
          <!-- Said here only when the flow, which says it otherwise, is known. -->
          {#if !view.holes.length}{@render F.said((F.a + F.b) / 2 - 40, l.y + l.h / 2 + 4.5, t('through.unmeasured'))}{/if}
        {:else}
          {@const q = { up: cut(line.up), low: cut(line.low), over: cut(line.over), usualUp: cut(line.usualUp), usualLow: cut(line.usualLow), wanted: cut(line.wanted), k: lanes.length ? k : undefined }}
          {#if l.id === 'flow'}
            {@const s = lineScale(l.y, l.h, q)}
            {@const up = stepOf(top1(q.up))}
            {@const low = stepOf(top1(q.low))}
            {#if top1(q.up)}{@render scaleMark(F, s.base - up * s.k, perSecond(up))}{/if}
            {#if top1(q.low) && s.base + low * s.k <= l.y + l.h}{@render scaleMark(F, s.base + low * s.k, perSecond(low))}{/if}
            <FlowLine {F} y={l.y} h={l.h} {...q} {keys} />
            <!-- Narrow, the level stands inside and leaves it no room. -->
            {#if F.at === null && F.a > 40 && top1(q.up)}{@render summit(q.up ?? [], s.base, s.k, F)}{/if}
          {:else}
            <FlowLine {F} y={l.y} h={l.h} {...q} {keys} stoppedAt={line.stoppedAt} late={line.late} layers={line.layers} />
          {/if}
        {/if}
      {/if}
      {#if gone !== undefined && !line?.gained && !line?.quiet}
        <rect x={gone} y={l.y} width={Math.max(0, F.b - gone)} height={l.h} rx="4" fill="url(#gd-stuck)" />
      {/if}
    {/each}
  {/if}
{/snippet}

<!-- A level of the scale: in the column of the names, never under a curve; only a narrow screen has it inside. -->
{#snippet scaleMark(F: FriezeBox['F'], y: number, words: string)}
  {#if F.a > 40}
    <line class="sep" x1={F.a} x2={F.b} y1={y} y2={y} />
    <text class="m" x={F.a - 8} y={y + 4} font-size="12" text-anchor="end">{words}</text>
  {:else}
    {@render F.level(y, words)}
  {/if}
{/snippet}

<!-- The highest value and its time, inside the area: under the curve, where what is copied on top does not reach. -->
{#snippet summit(cells: (number | null)[], base: number, k: number, F: FriezeBox['F'])}
  {@const most = top1(cells)}
  {@const col = cells.indexOf(most)}
  {@const y = base - most * k}
  <circle class="summit" cx={F.mid(col)} cy={y} r="3.5" />
  <text class="b halo" x={Math.min(F.b - 80, Math.max(F.a + 80, F.mid(col)))} y={y + 24} text-anchor="middle">{t('through.peak', { v: perSecond(most), time: when(col) })}</text>
{/snippet}

<!-- Around the line of where the disk was; its scale never goes under a thousandth of it, so that a few megabytes look like a few. -->
{#snippet gain(cells: (number | null)[], y: number, h: number, F: FriezeBox['F'], alone: boolean, total: number | null | undefined, reach: Line['reach'])}
  {@const floor = (total ?? 0) / 2000}
  {@const hi = reach?.hi ?? Math.max(0, ...cells.map((v) => v ?? 0))}
  {@const lo = reach?.lo ?? Math.min(0, ...cells.map((v) => v ?? 0))}
  {@const high = Math.max(hi, floor, 1)}
  {@const low = Math.min(lo, -floor)}
  {@const scale = (h - 6) / (high - low)}
  {@const base = y + 3 + high * scale}
  {@render F.curve(cells, base, scale, 1, { paint: 'kept', key: 'up' })}
  <line class="was" x1={F.a} x2={F.b} y1={base} y2={base} />
  {#if alone}
    {@render scaleMark(F, base - stepOf(high) * scale, signed(stepOf(high)))}
    <!-- The deepest loss, written above the line: under the curve it would run into the dates. -->
    {#if F.at === null && lo < -0.15 * (high - low)}
      {@const col = cells.indexOf(lo)}
      <circle class="summit deep" cx={F.mid(col)} cy={base - lo * scale} r="3.5" />
      <text class="b halo" x={Math.min(F.b - 80, Math.max(F.a + 80, F.mid(col)))} y={base - 6} text-anchor="middle">{t('through.peak', { v: signed(lo), time: when(col) })}</text>
    {/if}
  {/if}
{/snippet}

{#snippet find()}
  <div class="find">
    {#if address.family}<button type="button" class="act" data-testid="through-families" onclick={() => open(null)}>← {t('through.allFamilies')}</button>{/if}
    <input type="search" data-testid="through-search" value={address.q} placeholder={t(address.family ? 'through.searchTopic' : 'through.searchFamily')} aria-label={t(address.family ? 'through.searchTopic' : 'through.searchFamily')} oninput={(e) => search(e.currentTarget.value)} />
  </div>
{/snippet}
{#snippet tools(id: string)}{#if id === 'topics' && crowd}{@render find()}{/if}{/snippet}
{#if top}<Indicators testid="through-top" verdict={top.verdict} {items} />{/if}
{#if read && poll.status === 'failed'}
  <p class="failed" role="alert" data-testid="through-stale">{t('through.failed', { time: timeOfDay(read.readAt, true) })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
{/if}
{#if read?.failed && poll.status !== 'failed'}
  <p class="failed" role="alert" data-testid="through-part-failed">{t('common.error', { msg: read.failed })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
{/if}
{#snippet ways()}
  {#if around.length && !onways}<Ways ways={around} />{/if}
{/snippet}
{#snippet side()}<Side {detail} {cluster} {deck} {ways} />{/snippet}
{#snippet foot()}<ExportButton {cluster} view="{scope}-activity" title={t('through.side.export')} {at} filters={{ [scope]: name }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exported} />{/snippet}
<Card testid="through" plein legende={legend}>
  {#if view && read}
    <DrawDefs />
    {#if crowd && screen < 700}{@render find()}{/if}
    <div class="bands" {@attach measured((w, h) => { room = h; })}>
      <Frieze
        {tools}
        label={t('through.label')}
        from={read.answer.from}
        end={read.answer.to}
        now={at === undefined ? read.answer.to : Date.now()}
        n={read.answer.cols}
        bind:at={hover}
        bands={openable(tight(view.bands, t))}
        {band}
        h={Math.min(1000, Math.max(360, room))}
        sides={{ names: screen < 1360 ? 270 : 286, values: Math.max(232, 80 * (view.bands.find((b) => b.id === 'crossing')?.section?.cols.length ?? 0)) }}
        chosenBand={mute === undefined ? (luParam(lu) ?? '') : ''}
        onpick={gestures.pick}
        marks={view.marks}
        before={view.before}
        holes={view.holes}
      />
    </div>
  {:else if poll.status === 'failed' || poll.status === 'notfound' || poll.status === 'nodata'}
    <p class="failed" role="alert">{t('common.error', { msg: poll.message })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</Card>

<style>
  .bands {
    height: 100%;
    min-height: 360px;
    overflow: auto;
  }
  .find {
    display: flex;
    align-items: center;
    gap: var(--s3);
    white-space: nowrap;
    font-size: var(--t2);
  }
  .find input {
    width: 180px;
    height: 24px;
    padding: 0 var(--s2);
  }
  .summit {
    fill: var(--surface);
    stroke: var(--series-1);
    stroke-width: 2;
  }
  .summit.deep {
    stroke: var(--kept);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
  .was {
    stroke: var(--text);
    stroke-width: 1.25;
  }
  .failed {
    margin: 0 0 var(--s2);
    color: var(--bad-ink);
  }
  .loading {
    padding: var(--s3);
  }
</style>
