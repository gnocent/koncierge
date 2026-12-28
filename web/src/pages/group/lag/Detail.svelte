<script lang="ts">
  import { steady } from './table';
  // The detail of the object chosen in the Lag tab, in the right column: a partition, told here with what the retention does to it; a
  // machine, a member or a topic is told as in Activity.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import MemberFacts from '../../../components/group/MemberFacts.svelte';
  import { closedWhy } from '../../../lib/actions';
  import { api, type Crossing, type GroupDetail } from '../../../lib/api';
  import type { GroupRetention, RuledOut } from '../../../lib/api/groups';
  import { num, timeOfDay, written } from '../../../lib/format';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import type { DayStory } from '../../../lib/groupDay';
  import { hourlyGain } from '../../../lib/groupFacts';
  import { lateTone } from '../../../lib/groupHolder';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, hour, kilo, per, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { statusOf } from '../../../lib/retention';
  import Ways from '../../../components/frame/Ways.svelte';
  import { enc, href, router } from '../../../lib/router.svelte';
  import type { Way } from '../../../lib/ways';
  import { session } from '../../../lib/session.svelte';
  import { tip } from '../../../lib/tip';
  import ActivityDetail from '../activity/Detail.svelte';
  import { andBytes } from '../../../lib/volume';
  import type { TabProps } from '../tabs';
  import { ageTone, keptSaid, places, retentionLines, retentionSaid, stuckSince, type Why } from './detail';

  let { choice, model, story, group, cluster, name, base, keep, at, shut }: Pick<TabProps, 'cluster' | 'name' | 'base' | 'keep' | 'at' | 'shut'> & { choice: Chosen; model: GroupModel; story: DayStory; group: GroupDetail } = $props();

  const row = $derived(choice.kind === 'partition' ? model.rows.find((r) => partitionKey(r.topic, r.partition) === choice.key) : undefined);
  const member = $derived(row?.member ? model.members.find((m) => m.id === row.member) : undefined);
  const described = $derived((group.group.members ?? []).find((m) => m.id === member?.id));
  const stuck = $derived(!!row && [...(group.summary.blocked ?? []), ...(group.summary.stalled ?? [])].some((b) => b.topic === row.topic && b.partition === row.partition));

  const stuckSaid = (r: Parameters<typeof stuckSince>[0]) => {
    const since = stuckSince(r, group.summary);
    return since ? t(since.atLeast ? 'glag.detail.stuckAtLeast' : 'glag.detail.stuckSince', { time: when(since.at, model.now) }) : t('glag.detail.stuck');
  };

  // ── the retention, read for the chosen partition alone: the names, so that a new reading of the page does not ask again
  const topic = $derived(row?.topic);
  const partition = $derived(row?.partition);
  // The topic read alone: that of the partition, or the topic chosen.
  const readTopic = $derived(topic ?? (choice.kind === 'topic' ? choice.key : undefined));
  let retention = $state.raw<GroupRetention | null | undefined>(undefined);
  $effect(() => {
    const [c, n, d, tp, p] = [cluster, name, at, topic, partition];
    retention = undefined;
    if (tp === undefined || p === undefined) return;
    const stop = new AbortController();
    api.groupRetention(c, n, { topic: tp, partition: p, at: d }, stop.signal).then(
      (r) => (retention = r),
      () => {
        if (!stop.signal.aborted) retention = null;
      },
    );
    return () => stop.abort();
  });
  const kept = $derived(row ? retentionLines(retention, { topic: row.topic, partition: row.partition, now: model.now, lost: row.lost }) : null);
  // Without the reading of the retention, the position says it: what it keeps is the age of its oldest unread and the time left.
  const left = $derived(row ? (group.positions ?? []).find((p) => p.topic === row.topic && p.partition === row.partition) : undefined);
  const keepS = $derived(kept?.keep ?? (row?.behind != null && !row.open && left?.retention_left_ms != null && !left.retention_left_open ? row.behind + left.retention_left_ms / 1000 : null));
  const keptDays = $derived(keepS === null ? '' : keepS >= 86_400 ? t('glag.top.wholeDays', { n: Math.round(keepS / 86_400) }) : span(keepS));

  const age = $derived(row?.behind == null ? DASH : row.open ? t('glag.top.over', { d: span(row.behind) }) : span(row.behind));
  const banded = $derived(!!row && row.late && row.behind !== null && !!keepS);

  const rows = $derived.by(() => {
    const r = row;
    if (!r) return [];
    const figure = (testid: string, label: string, v: string, tone?: 'ok' | 'warn' | 'bad', why?: string) => ({ testid: `group-part-sheet-${testid}`, label, value: v, tone, title: v === DASH ? why : undefined, whole: testid === 'time' });
    const rate = (v: number | null) => (v === null ? DASH : andBytes(t('glag.top.rate', { v: per(v) }), v, r.mean));
    const unread = t('glag.detail.unread');
    return [
      r.past
        ? figure('lag', t('glag.detail.tooFar'), count(r.past), 'bad')
        : figure('lag', t('glag.detail.lag'), count(r.lag), lateTone(r), unread),
      ...(r.lost && r.lag !== null
        ? [figure('readable', t('glag.detail.readable'), count(r.lag - r.lost)), figure('erased', t('glag.detail.erased'), count(r.lost), 'bad')]
        : []),
      // With the band of the retention, the age is written on it.
      ...(banded || r.past ? [] : [figure('time', t('glag.detail.age'), age, ageTone(r.behind, r.late), t('glag.top.ageUnknown'))]),
      figure('rate', t('glag.detail.read'), rate(r.read), undefined, unread),
      figure('produced', t('glag.detail.produced'), rate(r.produced), undefined, unread),
      figure(
        'commit',
        t('glag.detail.advance'),
        stuck ? stuckSaid(r) : r.lastAdvance === null ? DASH : t('glag.detail.ago', { d: span(Math.max(0, model.now - r.lastAdvance)) }),
        stuck ? 'bad' : undefined,
        t('glag.detail.noAdvance'),
      ),
      ...(trend && !newborn ? [figure('trend', t('glag.detail.trend', { over }), trend)] : []),
      ...(trend && r.late && now ? [figure('moment', t('glag.detail.moment'), now)] : []),
      ...(model.manual && r.member !== null ? [] : [{ ...figure('holder', t('glag.detail.member'), member?.label ?? r.member ?? t('glag.nobody'), r.member === null ? 'bad' : undefined), title: member && !model.manual ? `${t('glag.detail.id')} ${member.id}` : undefined }]),
      ...(status && status !== 'unknown' ? [figure('retention', t('glag.detail.retention'), t(`glag.detail.state.${status}`), status === 'overrun' || status === 'danger' ? 'bad' : status === 'risk' ? 'warn' : undefined)] : []),
      figure('position', t('glag.detail.position'), count(r.commit), undefined, unread),
      ...(r.lost && r.commit !== null ? [figure('start', t('glag.detail.start'), count(r.commit + r.lost))] : []),
      figure('end', t('glag.detail.end'), count(r.end), undefined, unread),
      ...(r.host ? [figure('machine', t('glag.detail.machine'), r.host)] : []),
    ];
  });

  // What the topic keeps, on one line, for a partition the retention threatens or has reached.
  const conserved = $derived.by(() => {
    const k = row ? keptSaid(retention, { topic: row.topic, partition: row.partition, status, lost: row.lost }) : null;
    if (!k) return null;
    const d = (s: number) => (s >= 86_400 && s % 86_400 === 0 ? t('glag.top.wholeDays', { n: s / 86_400 }) : span(s));
    return [
      k.retention === null ? '' : t('glag.detail.conservedRetention', { d: k.retention < 0 ? t('retention.unlimited') : d(k.retention) }),
      k.segment === null ? '' : t('glag.detail.conservedSegments', { d: d(k.segment) }),
      k.history === null ? '' : t('glag.detail.conservedHistory', { d: d(k.history) }),
    ].filter(Boolean).join(', ');
  });

  // The words of `closedWhy` for a reader speak of operations: here the gesture is on the offsets.
  const why = $derived(closedWhy(shut) ?? '');

  const WHY: Record<Why, Parameters<typeof t>[0]> = {
    reading: 'glag.reading',
    failed: 'glag.detail.failed',
    compacted: 'glag.top.compacted',
    unlimited: 'glag.top.noRetention',
    shortHistory: 'glag.detail.shortHistory',
    noLoss: 'glag.detail.noLoss',
    unprojected: 'glag.detail.unprojected',
    segments: 'glag.detail.segments',
    past: 'glag.detail.pastView',
  };
  /** A moment to come: in days when far, else its hour. */
  function coming(seconds: number): string {
    if (seconds >= 86_400) return t('glag.detail.inDays', { n: Math.round(seconds / 86_400) });
    const end = model.now + seconds;
    return t(when(end, model.now) === hour(end) ? 'glag.top.untilAt' : 'glag.top.untilTomorrow', { time: hour(end) });
  }
  const threat = $derived.by(() => {
    const read = retention;
    const item = read?.items.find((i) => i.topic === topic && i.partition === partition);
    return read && item ? retentionSaid(statusOf(item, read.at), item, read.at) : null;
  });
  const sentence = $derived.by(() => {
    switch (threat?.say) {
      case 'resumed':
        return t('retention.say.resumed', { at: timeOfDay(threat.at), lost: tn('retention.lost', threat.lost) });
      case 'due':
        return t('retention.say.due');
      case 'between':
        return t('glag.detail.between', { from: timeOfDay(threat.from), to: timeOfDay(threat.to) });
      case 'latest':
        return t('glag.detail.latest', { to: timeOfDay(threat.to) });
      default:
        return '';
    }
  });

  const fate = $derived.by(() => {
    if (!row || row.past || !kept) return [];
    // A large group: a line without a figure is left out.
    const said = <T extends { value: string }>(l: T[]) => (model.crowd ? l.filter((x) => x.value !== DASH) : l);
    const line = (testid: string, label: string, v: number | Why, say: (x: number) => string) =>
      typeof v === 'number' ? { testid, label, value: say(v), why: undefined } : { testid, label, value: DASH, why: t(WHY[v]) };
    return said([
      ...(conserved ? [{ testid: 'group-part-sheet-kept', label: t('glag.detail.conserved'), value: conserved, why: undefined }] : []),
      line('group-part-sheet-purge', t('glag.detail.purge'), kept.purge, (v) => t('glag.top.rate', { v: per(v) })),
      ...(item?.read_rate === undefined ? [] : [line('group-part-sheet-reads', t('glag.detail.readHour'), item.read_rate / 3600, (v) => t('glag.top.rate', { v: per(v) }))]),
      ...(item?.write_rate === undefined ? [] : [line('group-part-sheet-writes', t('glag.detail.written'), item.write_rate / 3600, (v) => t('glag.top.rate', { v: per(v) }))]),
      ...(item?.zone === 'overrun' && item.overrun_at ? [line('group-part-sheet-since', t('glag.detail.passed'), Math.max(0, model.now - item.overrun_at / 1000), (v) => t('glag.detail.ago', { d: span(v) }))] : []),
      // A sentence that says when says it better than this line.
      ...(kept.loss === null || (threat && threat.say !== 'resumed') ? [] : [line('group-part-sheet-loss', t('glag.detail.loss'), kept.loss, coming)]),
    ]);
  });

  // ── what only the reading of one topic says: what was set aside and where to look. Live, again at each reading of the page; without it, these lines alone are missing
  let read = $state.raw<{ key: string; r: Crossing } | undefined>(undefined);
  $effect(() => {
    const [c, n, d, tp] = [cluster, name, at, readTopic];
    const period = { from: Math.round(model.win.from * 1000), to: Math.round(model.now * 1000) };
    if (d !== undefined || tp === undefined) return;
    const stop = new AbortController();
    const key = JSON.stringify([c, n, tp]);
    api.crossing(c, n, tp, undefined, stop.signal, period).then(
      (r) => (read = { key, r }),
      () => {},
    );
    return () => stop.abort();
  });
  const crossing = $derived(at === undefined && read?.key === JSON.stringify([cluster, name, readTopic]) ? read.r : undefined);
  const cause = $derived(row && crossing?.topic === row.topic && crossing.verdict?.partition === row.partition ? crossing.verdict : undefined);
  // With no partition designated, what was checked and set aside holds for every partition of the topic.
  const ruledOut = $derived(cause?.ruled_out ?? (crossing?.topic === readTopic && crossing?.verdict && crossing.verdict.partition === undefined ? crossing.verdict.ruled_out : []));
  const moving = $derived(crossing && row && crossing.topic === row.topic ? crossing.positions.find((p) => p.partition === row.partition) : undefined);
  const trend = $derived.by(() => {
    if (!moving?.trend) return '';
    const net = moving.net_rate ?? 0;
    if (moving.trend === 'stable' || (row && steady(net, row.produced))) return t('glag.detail.trend.stable');
    // A partition can fall behind while the whole topic catches up, and the reverse: the sentence says both.
    const whole = crossing?.reading?.catchup?.trend ?? group.summary.catchup?.trend;
    const against = whole === (moving.trend === 'rising' ? 'falling' : 'rising');
    const same = whole === moving.trend;
    return t(`glag.detail.trend.${moving.trend}${against ? '.against' : same ? '.same' : ''}`, { net: `${net < 0 ? '−' : '+'}${per(Math.abs(net))}` });
  });
  // The period the trend above is read over, as the head of its curve says it.
  const over = $derived.by(() => {
    if (model.cut) return t('glag.over.since', { time: when(model.since, model.now) });
    const hours = Math.round((model.win.cols * model.win.step) / 3600);
    return hours > 48 ? t('glag.over.days', { n: Math.round(hours / 24) }) : t('glag.over.hours', { n: hours });
  });
  // The trend of the moment, from the same rates and the same rule as the figure at the top.
  const now = $derived.by(() => {
    const gain = row ? hourlyGain(row.read, row.produced, at === undefined && group.summary.catchup?.state === 'keeping_pace') : null;
    if (gain === null) return '';
    if (!gain || (row && row.read !== null && row.produced !== null && steady(row.produced - row.read, row.produced))) return t('glag.detail.trend.stable');
    return gain > 0 ? t('glag.detail.moment.rising', { v: `+${kilo(gain)}/h` }) : t('glag.detail.moment.falling', { v: `−${kilo(-gain)}/h` });
  });
  // Spread over the period, a lag born an hour ago is a small rate: « stable » is not said of a late partition whose lag moves.
  const newborn = $derived(!!row?.late && !!now && now !== trend && trend === t('glag.detail.trend.stable'));
  const team = $derived(row?.late ? crossing?.team : undefined);
  const noVerdict = $derived(row?.late && crossing?.verdict?.kind === 'unknown' ? crossing.verdict.reason : undefined);
  const item = $derived(retention?.items.find((i) => i.topic === topic && i.partition === partition));
  const status = $derived(retention && item ? statusOf(item, retention.at) : null);
  // Start and end of the log and the position over time, on one scale: how close the erasing comes.
  const corridor = $derived.by(() => {
    if (!item) return null;
    const all = [...item.start, ...item.end, ...item.commit].filter((v) => v >= 0);
    const lo = Math.min(...all), hi = Math.max(...all);
    const n = item.commit.length;
    if (n < 2 || !(hi > lo)) return null;
    const line = (l: number[]) => l.map((v, i) => (v < 0 ? '' : `${((i / (l.length - 1)) * 200).toFixed(1)},${(58 - ((v - lo) / (hi - lo)) * 56).toFixed(1)}`)).filter(Boolean).join(' ');
    // Messages a second the position advanced, step by step; a step without both ends is left out.
    const pace = item.commit.map((v, i) => (i && v >= 0 && item.commit[i - 1] >= 0 ? Math.max(0, v - item.commit[i - 1]) / retention!.step : null));
    const top = Math.max(0, ...pace.map((v) => v ?? 0));
    const advance = top > 0 ? pace.map((v, i) => (v === null ? '' : `${((i / (n - 1)) * 200).toFixed(1)},${(38 - (v / top) * 36).toFixed(1)}`)).filter(Boolean).join(' ') : '';
    return { start: line(item.start), end: line(item.end), commit: line(item.commit), advance, top };
  });
  const since = $derived(cause?.since && !cause.no_commit ? cause.since : undefined);
  const subjects = $derived(cause ? (crossing?.subjects ?? []) : []);
  function ruled(r: RuledOut): string {
    const v = { n: String(r.partitions ?? 0), min: num(r.min ?? 0), max: num(r.max ?? 0), ratio: r.ratio === undefined ? '' : written(Math.round(r.ratio * 10) / 10), window: String(Math.round((r.window_ms ?? 0) / 60_000)) };
    return t(r.code === 'hot' && r.ratio !== undefined ? 'crossing.verdict.ruled.hot.ratio' : `crossing.verdict.ruled.${r.code}`, v);
  }

  const links = $derived.by((): Way[] => {
    const r = row;
    if (!r) return [];
    const messages = (more: string, extra: Record<string, number> = {}) => ({ more, href: keep(`${base}/messages`, { topic: r.topic, partition: String(r.partition), ...(Object.keys(extra).length ? { group: name } : {}), ...Object.fromEntries(Object.entries(extra).map(([k, v]) => [k, String(v)])) }) });
    return [
      ...places(r, at).map((p) => messages(t(`glag.detail.go.${p.say}`), p.extra)),
      // The messages page holds the frieze of the log, where an instant is picked.
      ...(at === undefined ? [{ ...messages(t('glag.detail.go.timeline')), testid: 'group-part-sheet-timeline' }] : []),
      { href: keep(`${base}/t/${enc(r.topic)}`, { tab: 'activity', view: 'curves', partition: String(r.partition) }), testid: 'group-part-sheet-curves' },
      { href: keep(`${base}/t/${enc(r.topic)}`, { tab: 'partitions', partition: String(r.partition) }), more: t('brep.side.partition'), testid: 'group-part-sheet-placement' },
      { href: keep(`${base}/t/${enc(r.topic)}`), name: r.topic, testid: 'group-part-sheet-topic-link' },
      ...(team ? [{ href: href(`/c/${enc(cluster)}/org`, { tab: 'groups', team: team.name }), name: t('glag.detail.team', { team: team.name }), icon: 'team' as const, under: [{ text: team.channel === 'mail' ? t('glag.detail.team.mail', { list: team.mail.join(', ') }) : t(team.channel === 'webhook' ? 'glag.detail.team.webhook' : 'glag.detail.team.none') }], testid: 'group-part-sheet-team' }] : []),
      ...(shut === 'reader' ? [{ href: keep(`${base}/g/${enc(name)}`, { view: 'access' }), more: t('glag.detail.go.who'), testid: 'group-part-sheet-who' }] : []),
      // Only for one who may write rules, and never at a past date.
      ...(at === undefined && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: name }) }] : []),
    ];
  });
  /** What may have caused it: the changes just before it stopped, and the schemas its messages use. */
  const causes = $derived<Way[]>([
    ...(since ? [{ href: href(`${base}/events`, { at: since, win: '1h' }), more: t('glag.detail.go.changed', { since: timeOfDay(since) }) }] : []),
    ...subjects.map((s) => ({ href: href(`${base}/schemas`, { subject: s }), name: t('glag.detail.go.subject', { s }) })),
  ]);
</script>

{#if row}
  <div data-testid="group-part-sheet" data-topic={row.topic} data-partition={row.partition}>
    <ObjectDetail icon="messages" title={`p${row.partition}`} titleTestid="group-part-sheet-partition" {rows} {links}>
      {#snippet below()}
        <p class="acts">
          {#if row!.commit !== null && (stuck || row!.lag)}
            <button type="button" class="act" aria-disabled={shut !== null} use:tip={why} onclick={() => shut === null && router.set({ skip: choice.key })} data-testid="group-part-sheet-skip">{t('crossing.verdict.skip')}</button>
          {/if}
          {#if row!.commit !== null}
            <button type="button" class="act" aria-disabled={shut !== null} use:tip={why} onclick={() => shut === null && router.set({ reset: choice.key })} data-testid="group-part-sheet-reset">{t('glag.detail.reset')}</button>
          {/if}
        </p>
        {#if banded}
          <div class="band">
            <p><span>{t('glag.detail.kept', { d: keptDays })}</span><span class={lateTone(row!)} data-testid="group-part-sheet-time">{t('glag.detail.unreadFor', { d: age })}</span></p>
            <div class="track"><i style:width="{Math.min(100, Math.max(2, (100 * row!.behind!) / keepS!))}%"></i></div>
            <p><span>{t('glag.detail.erasedHere')}</span><span>{at === undefined ? t('glag.detail.now') : when(model.now, model.now)}</span></p>
          </div>
        {/if}
        {#if fate.length}
          <dl>
            {#each fate as l (l.testid)}
              <dt>{l.label}</dt>
              <dd data-testid={l.testid} title={l.why}>{l.value}</dd>
            {/each}
          </dl>
        {/if}
        {#if noVerdict}<p class="say" data-testid="group-part-sheet-noverdict">{t(`glag.detail.noVerdict.${noVerdict}`)}</p>{/if}
        {#if sentence}<p class="say" data-testid="group-part-sheet-state">{sentence}</p>{/if}
        {#if corridor || described}
          <details data-testid="group-part-sheet-more">
            <summary>{t('glag.detail.more')}</summary>
            {#if corridor}
              <figure data-testid="group-part-sheet-corridor">
                <svg viewBox="0 0 200 60" preserveAspectRatio="none" role="img" aria-label={t('glag.detail.corridor')}>
                  <polyline class="end" points={corridor.end} />
                  <polyline class="start" points={corridor.start} />
                  <polyline class="pos" points={corridor.commit} />
                </svg>
                <figcaption><span class="end">{t('glag.detail.end')}</span><span class="pos">{t('glag.detail.position')}</span><span class="start">{t('glag.detail.start')}</span></figcaption>
              </figure>
              {#if corridor.advance}
                <figure data-testid="group-part-sheet-advance">
                  <svg class="low" viewBox="0 0 200 40" preserveAspectRatio="none" role="img" aria-label={t('glag.detail.advanceCurve', { v: per(corridor.top) })}>
                    <polyline class="pos" points={corridor.advance} />
                  </svg>
                  <figcaption><span>{t('glag.detail.advanceCurve', { v: per(corridor.top) })}</span></figcaption>
                </figure>
              {/if}
            {/if}
            {#if described}<p class="facts"><MemberFacts member={described} leader={member!.leads} timeouts={group.timeouts?.[described.id]} /></p>{/if}
          </details>
        {/if}
        {#if cause?.others || ruledOut.length || since || subjects.length}
          <div class="say" data-testid="group-part-sheet-cause">
            {#if cause?.others}<p data-testid="group-part-sheet-others">{t('crossing.verdict.others', { n: String(cause.others.partitions), min: num(cause.others.min), max: num(cause.others.max) })}</p>{/if}
            {#each ruledOut as r (r.code)}<p data-code={r.code}>{ruled(r)}</p>{/each}
            {#if causes.length}<Ways ways={causes} />{/if}
          </div>
        {/if}
      {/snippet}
    </ObjectDetail>
  </div>
{:else if choice.kind !== 'partition'}
  <ActivityDetail {choice} {model} {story} {group} {cluster} {name} {base} {keep} {at} {shut} inLag />
  {#if choice.kind === 'topic' && ruledOut.length}
    <div class="say" data-testid="group-part-sheet-cause">
      {#each ruledOut as r (r.code)}<p data-code={r.code}>{ruled(r)}</p>{/each}
    </div>
  {/if}
{/if}

<style>
  .acts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin: var(--s2) 0;
  }
  .acts [aria-disabled='true'] {
    opacity: 0.5;
    cursor: default;
  }
  .band {
    margin: var(--s3) 0;
  }
  .band p {
    display: flex;
    justify-content: space-between;
    gap: var(--s2);
    margin: var(--s1) 0;
    color: var(--muted);
  }
  .band .bad {
    color: var(--bad-ink);
  }
  .band .warn {
    color: var(--warn-ink);
  }
  .say {
    margin: var(--s2) 0;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .say p {
    margin: var(--s1) 0;
  }
  svg.low {
    height: 40px;
  }
  summary {
    cursor: pointer;
    color: var(--accent);
    font-weight: 600;
  }
  figure {
    margin: var(--s2) 0;
  }
  svg {
    width: 100%;
    height: 60px;
  }
  polyline {
    fill: none;
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
  }
  polyline.end {
    stroke: var(--series-1);
  }
  polyline.start {
    stroke: var(--bad);
  }
  polyline.pos {
    stroke: var(--text);
  }
  figcaption {
    display: flex;
    justify-content: space-between;
    font-size: var(--t1);
    color: var(--muted);
  }
  figcaption .end {
    color: var(--series-1);
  }
  figcaption .start {
    color: var(--bad-ink);
  }
  figcaption .pos {
    color: var(--text);
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s2) 0;
  }
  .track {
    display: flex;
    justify-content: flex-end;
    height: 16px;
    overflow: hidden;
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-1) 18%, var(--surface)), color-mix(in srgb, var(--series-1) 45%, var(--surface)));
  }
  .track i {
    border-left: 1.5px solid var(--bad);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 14%, var(--surface)), color-mix(in srgb, var(--bad) 45%, var(--surface)));
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0;
  }
  dt {
    color: var(--muted);
    white-space: nowrap;
  }
  dd {
    margin: 0;
    text-align: right;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
</style>
