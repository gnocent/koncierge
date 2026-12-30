<script lang="ts">
  // The column on the right of the tab Restarts of a broker: the restart chosen, else what the answer is about, with the ways to it.
  import type { BrokerRuns } from '../../../lib/api/home';
  import type { RestartReady } from '../../../lib/api/operations';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { leftOf, pendingDeparture, startedShown } from '../../../lib/brokerRuns';
  import { bytes, duration, num, shortDate, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import type { Scope } from './address';
  import { underMin, type Case } from './detail';
  import { isHabit, took, type Run, type Spans } from './past';
  import type { Placed } from './safe';

  let {
    cluster,
    id,
    at,
    by,
    kind,
    ready,
    runs,
    pick,
    expected,
    placed,
    silentSince,
    limit,
    impact,
    elect = false,
  }: {
    cluster: string;
    id: number;
    at: number | undefined;
    by: Scope;
    kind: Case | null;
    ready?: RestartReady;
    runs?: BrokerRuns;
    /** The restart chosen in the drawing. */
    pick?: Run;
    /** What the clean stops before let expect, from the departure. */
    expected?: Spans & { runs: number };
    placed: Placed[];
    silentSince?: number;
    /** The threshold of the shipped rule « restarts in a loop »; absent when the rules are not read. */
    limit?: number;
    impact?: import('../../../lib/api/home').BrokerImpact;
    /** The one who reads may elect the preferred leaders now. */
    elect?: boolean;
  } = $props();
  const habit = $derived(isHabit(expected));

  type Props = Omit<import('svelte').ComponentProps<typeof ObjectDetail>, 'children'>;
  type Line = Props['rows'][number];
  type Way = Props['links'][number];

  const base = $derived(`/c/${enc(cluster)}`);
  const tab = (broker: number, name: string) => keep(`${base}/b/${broker}`, { tab: name });
  const said = (ms: number) => took(ms, duration);
  const machine = (broker: number): Line[] => {
    const name = placed.find((b) => b.id === broker)?.machine;
    return name ? [{ label: t('brst.side.machine'), value: name }] : [];
  };
  const groups = $derived<Way[]>(
    ready?.groups ? [{ name: tn('brst.side.groups', ready.groups, { n: num(ready.groups) }), icon: 'people', href: keep(`${base}/b/${id}`, { tab: 'restarts', as: 'table' }) }] : [],
  );
  // Hidden while a departure without return contradicts it.
  const started = $derived.by((): Line[] => {
    const since = runs?.started_at;
    if (!since || !startedShown(since, pendingDeparture(runs!.items, kind === 'away'))) return [];
    return [{ label: t('brst.side.started'), value: t('brst.side.startedValue', { at: timeOfDay(since), d: duration(Math.max(0, (runs!.at ?? since) - since)) }) }];
  });
  const counted = $derived.by((): Line[] => {
    const n = runs?.state === 'live' ? runs.restarts_24h : undefined;
    if (n === undefined) return [];
    const rows: Line[] = [{ label: t('brst.side.count'), value: `${runs!.at_least ? '≥ ' : ''}${num(n)}`, tone: limit !== undefined && n > limit ? 'bad' : undefined }];
    if (limit !== undefined) rows.push({ label: t('brst.side.limit'), value: num(limit) });
    return rows;
  });

  const ofRun = (r: Run): Props => {
    const l = r.line;
    const left = leftOf(l);
    const rows: Line[] = [{ label: t('brst.side.stop'), value: t(l.how === 'abrupt' ? 'brst.past.abrupt' : l.how === 'clean' ? 'brst.past.clean' : 'brst.past.unknownHow'), tone: l.how === 'abrupt' ? 'bad' : undefined }];
    const when = (label: string, ms: number | undefined) => ms !== undefined && rows.push({ label, value: timeOfDay(ms) });
    when(t('brst.side.leftAt'), left);
    when(t('brst.side.backAt'), l.back_at);
    when(t('brst.side.syncedAt'), l.synced_at);
    when(t('brst.side.ledAt'), l.led_at);
    if (l.release) rows.push({ label: t('brst.side.release'), value: `${l.release.from} → ${l.release.to}` });
    const links: Way[] = [];
    if (left !== undefined) links.push({ more: t('brst.side.health', { time: timeOfDay(left) }), href: href(`${base}/b/${id}`, { tab: 'health', at: String(left) }), testid: 'broker-restarts-health' });
    const around = l.back_at ?? left;
    if (around !== undefined) links.push({ more: t('brst.side.events'), href: href(`${base}/events`, { subject: id, of: 'broker', win: '1h', at: String(around + 30 * 60_000) }), testid: 'broker-restarts-events' });
    const day = left ?? l.back_at;
    return { icon: 'stopwatch', title: day === undefined ? t('brst.past.noDeparture') : shortDate(day), rows: [...rows, ...counted], links };
  };

  const object = $derived.by((): Props | null => {
    if (pick) return ofRun(pick);
    const now = runs?.now;
    const self = t('brst.scope.broker', { id });
    if (kind === 'away') {
      const since = now?.left_at ?? silentSince;
      const rows: Line[] = [];
      if (since !== undefined) rows.push({ label: t('brst.side.stoppedSince'), value: timeOfDay(since) });
      const line = runs?.items.find((l) => l.left_at === since);
      if (line?.how === 'clean' || line?.how === 'abrupt') rows.push({ label: t('brst.side.stop'), value: t(`brst.past.${line.how}`), tone: line.how === 'abrupt' ? 'bad' : undefined });
      if (since !== undefined && habit && expected?.down !== undefined) rows.push({ label: t('brst.side.expected'), value: t('brst.past.around', { time: timeOfDay(since + expected.down) }) });
      return { icon: 'broker', title: self, rows: [...rows, ...started, ...counted], links: [{ href: tab(id, 'replicas') }] };
    }
    if (kind === 'catching' && now) {
      const rows: Line[] = [];
      if (now.left_at !== undefined && now.back_at !== undefined) rows.push({ label: t('brst.side.wasAway'), value: said(now.back_at - now.left_at) });
      rows.push({ label: t('brst.side.inSync'), value: t('brst.side.of', { n: num(now.in_sync), total: num(now.partitions) }) });
      if (now.missing_bytes !== undefined) rows.push({ label: t('brst.side.toCopy'), value: bytes(now.missing_bytes) });
      if (now.left_at !== undefined && habit && expected?.sync !== undefined) rows.push({ label: t('brst.side.syncAbout'), value: t('brst.past.around', { time: timeOfDay(now.left_at + expected.sync) }) });
      return { icon: 'broker', title: self, rows: [...rows, ...started, ...counted], links: [{ more: t('brst.side.behind'), href: tab(id, 'replicas') }] };
    }
    if (!ready) return null;
    const stopped = ready.stopped?.[0];
    if (kind === 'stopped' && stopped) {
      const rows: Line[] = stopped.since === undefined ? [] : [{ label: t('brst.side.stoppedSince'), value: timeOfDay(stopped.since), tone: 'bad' }];
      return {
        icon: 'broker',
        title: t('brst.scope.broker', { id: stopped.broker }),
        rows: [...rows, ...machine(stopped.broker)],
        links: [
          { href: keep(`${base}/b/${stopped.broker}`, {}) },
          { more: t('brst.side.cause'), href: tab(stopped.broker, 'replicas') },
        ],
      };
    }
    const late = ready.late?.[0];
    if (kind === 'late' && late) {
      const rows: Line[] = late.since === undefined ? [] : [{ label: t('brst.side.lateSince'), value: timeOfDay(late.since), tone: 'bad' }];
      rows.push({ label: t('brst.side.lateCopies'), value: num(late.partitions), tone: 'bad' });
      return {
        icon: 'broker',
        title: t('brst.scope.broker', { id: late.broker }),
        rows: [...rows, ...machine(late.broker)],
        links: [
          { href: keep(`${base}/b/${late.broker}`, {}) },
          { more: t('brst.side.behind'), href: tab(late.broker, 'replicas') },
        ],
      };
    }
    if (kind === 'mover') {
      const q = ready.quorum;
      const rows: Line[] = [{ label: t('brst.side.today'), value: self }];
      if (q && q.kept !== undefined) rows.push({ label: t('brst.side.voters'), value: t('brst.side.of', { n: num(q.left.length), total: num(q.voters.length) }) });
      return { icon: 'controller', title: t('brst.check.controller'), rows: [...rows, ...started, ...counted], links: [{ more: t('brst.side.order'), href: keep(`${base}/versions`, { b: String(id) }) }, ...groups] };
    }
    const rows: Line[] = [];
    const leaders = ready.ready.counts.leaders;
    const stuck = ready.ready.counts.leaders_stuck ?? 0;
    if (leaders !== undefined) rows.push({ label: t('brst.side.elect'), value: num(leaders - stuck) });
    if (stuck) rows.push({ label: t('brst.side.noTaker'), value: num(stuck) });
    const takes = (ready.others ?? []).flatMap((o) => (o.takes ? [o.takes] : []));
    if (takes.length) rows.push({ label: t('brst.side.takenBy'), value: tn('brst.side.brokers', takes.length, { n: num(takes.length) }) }, { label: t('brst.side.most'), value: `+${num(Math.max(...takes))}` });
    return { icon: 'crown', title: t(by === 'broker' ? 'brst.side.leaders' : 'brst.side.theirLeaders'), rows: [...rows, ...started, ...counted], links: [...groups, { more: t('brst.side.spread'), href: keep(`${base}/spread`, { b: String(id) }), testid: 'broker-restarts-spread' }] };
  });

  // The ways every state keeps, a past date too: the thread of the broker and the rule that watches its restarts.
  const kept = $derived.by((): Props => {
    const o: Props = object ?? { icon: 'broker', title: t('brst.scope.broker', { id }), rows: [...started, ...counted], links: [] };
    const frise: Way = { more: t('brst.side.day'), href: href(`${base}/events`, { subject: id, of: 'broker', win: '24h', at: router.query.get('at') }), testid: 'runs-frise' };
    // Reading the rule is open to all.
    const rule: Way = { more: t('brst.side.loop'), href: href(`${base}/alerts`, { view: 'rules' }), testid: 'runs-rule' };
    return { ...o, links: [...o.links, frise, rule] };
  });

  // What the absence did, said under whatever object is shown.
  const shown = $derived.by((): Props => {
    const object = kept;
    if (pick || impact?.mode !== 'real') return object;
    const rows: Line[] = impact.before_missing
      ? [{ label: t('impact.mode.real'), value: '—' }]
      : [
          { label: t('impact.real.offline'), value: num(impact.offline), tone: impact.offline ? 'bad' : undefined },
          { label: t('impact.underMin'), ...underMin(impact, num, tn), tone: impact.under_min_isr ? 'bad' : undefined },
          { label: t('impact.real.elected'), value: num(impact.leaders_moved) },
          { label: t('impact.real.coordinated'), value: num(impact.coordinated?.length ?? 0) },
        ];
    const back: Props['actions'] = elect && impact.returned && impact.returned.preferred > 0 ? [{ text: t('impact.elect'), onclick: () => router.go(keep(base, { act: 'leaders' })), testid: 'impact-elect' }] : [];
    return { ...object, rows: [...object.rows, ...rows], actions: back };
  });
</script>

<div data-testid="broker-restarts-detail">
  <ObjectDetail {...shown} />
</div>
