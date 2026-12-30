<script lang="ts">
  // The rule chosen on the right, yours or shipped: what it measures, its threshold, whom it tells, and its last 7 days.
  import { unmeasuredKey, worstSaid } from './unmeasured';
  import { offByDefault } from './switching';
  import DayBars from './DayBars.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { isShippedThreshold, type ClusterEventRule, type ClusterRule, type ClusterRulesView, type ShippedRule, type ShippedThreshold } from '../../../lib/api';
  import ShippedPanel from '../../../components/rules/ShippedPanel.svelte';
  import { clusters } from '../../../lib/clusters.svelte';
  import { channelLabel } from '../../../lib/alerts';
  import { measureSaid } from '../../../lib/alertMeasure';
  import { dateTime, num, shortDate } from '../../../lib/format';
  import { ratio } from '../../../lib/metrics';
  import { t, tk, tn } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { ruleHost, ruleSentence, signedPercent } from '../../../lib/rules';
  import { FRIEZE_DAYS, SENSITIVE_OVER, windowDays } from '../../../lib/ruleReplay';
  import { pillOf, WEEK, type LaneWords } from './lanes';
  import { pillKey } from './words';

  let {
    cluster,
    view,
    chosen,
    onDrawing,
    now,
    words,
    onactivate,
    onsaved,
  }: {
    cluster: string;
    view: ClusterRulesView;
    chosen: { kind: 'rule' | 'shipped'; name: string };
    /** Whether the lane of the chosen rule is drawn. */
    onDrawing: boolean;
    now: number;
    words: LaneWords;
    onactivate: () => void;
    onsaved: () => void;
  } = $props();

  const ENVIRONMENTS = ['production', 'backup', 'preproduction', 'qualification', 'integration', 'development', 'undeclared'];
  const ICON: Record<string, Picto> = { brokers: 'broker', replication: 'copies', disk: 'disk', consumers: 'people', topics: 'messages', operations: 'operations', ecosystem: 'plug', koncierge: 'cible', group: 'people', topic: 'messages', broker: 'broker', host: 'disk' };
  const TONE = { severe: 'bad', warn: 'warn', info: undefined } as const;
  /** The episodes listed; the column says when there are more. */
  const LISTED = 5;

  interface Said {
    name: string;
    icon: Picto;
    text: string;
    own: boolean;
    rows: { label: string; value: string; tone?: 'ok' | 'warn' | 'bad'; mark?: 'ok' | 'unknown'; whole?: boolean }[];
    objects: { name: string; value: string }[];
    more: number;
    /** `top`: the most touched object, with its page; `events`: the batch of a rule on events. */
    episodes: { start: number; end?: number; worst?: string; top?: string; href?: string; events?: number }[];
    off: string[];
    /** The alerts opened each of the last 15 days of a shipped rule, oldest first. */
    days?: number[];
    notes: string[];
    covered?: string;
    ringing: boolean;
    /** The one object that rings, for a silence that reaches nothing else. */
    only?: string;
    excluded: boolean;
    family?: string;
    /** A shipped rule, for its settings. */
    tune?: ShippedRule | ShippedThreshold;
    off_: boolean;
  }

  type Row = Said['rows'][number];
  const row = (label: string, value: string, more: Partial<Row> = {}): Row => ({ label, value, ...more });

  const told = (tells: string[] | undefined): Row[] => (tells ? [row(t('rboard.d.tells'), [...new Set(tells.map(channelLabel))].join(', ') || t('rboard.d.nobody'), { tone: tells.length ? undefined : 'bad', whole: true })] : []);

  // The last 7 days in one line: a history that was not read is never said to be quiet.
  function week(episodes: Said['episodes'], known: boolean, pending: boolean, replayed = true, cut = false, event = false): Row {
    const from = now - WEEK;
    const inside = episodes.filter((e) => (e.end ?? now) > from);
    const total = inside.reduce((n, e) => n + (e.end ?? now) - Math.max(e.start, from), 0);
    // A list cut inside the week gives at least that many.
    const partial = cut && Math.min(...episodes.map((e) => e.start)) > from ? '≥ ' : '';
    const value = inside.length ? partial + (event ? tn('rboard.d.rangEvent', inside.length) : tn('rboard.d.times', inside.length, { d: words.duration(total) })) : pending ? t('rboard.lane.pending') : replayed ? (known ? t('rboard.d.never') : t('rboard.lane.unknown')) : t('rboard.d.notReplayable');
    return row(t('rboard.lane.week'), value);
  }

  function whole(p: NonNullable<ClusterRule['replay']>, event: boolean, days: number | undefined): string {
    const count = p.count ?? 0;
    if (event) return tn('rboard.d.rangEvent', count);
    const rang = `${tn('rules.rang', count)}${days ? ` ${t('rboard.d.over', { window: tn('rules.days', days) })}` : ''}`;
    return count ? t('rules.rp.verdict', { rang, total: words.duration(p.total_ms ?? 0) }) : rang;
  }

  const soleObject = (s: ClusterRule['state_now']) => (s && s.objects === 1 && !s.waiting ? s.over?.[0]?.name : undefined);

  function mine(r: ClusterRule | ClusterEventRule): Said {
    const event = r.kind === 'event';
    const s = event ? undefined : r.state_now;
    const p = r.replay;
    const value = (v: number) => (event ? '' : words.value(r.unit, v));
    // The page of an object, by what the measure is about.
    const page = (name: string) => {
      const of = event ? '' : r.metric.split('.')[0];
      return `/c/${enc(cluster)}/${of === 'broker' ? 'b' : of === 'host' ? 'm' : of === 'group' ? 'g' : 't'}/${enc(of === 'host' ? ruleHost(name) : name)}`;
    };
    const episodes = (p?.episodes ?? []).map((e) => ({ start: e.start, end: e.end, worst: e.worst === undefined || event ? undefined : r.vs ? signedPercent(e.worst) : value(e.worst), top: e.top, href: event || !e.top ? undefined : page(e.top), events: event ? (e.events ?? 1) : undefined }));
    const many = r.clusters?.length ?? 0;
    const scope = [
      !many ? t('rules.scope.all') : many === 1 ? t('rules.scope.this') : t('rules.scope.also', { list: r.clusters!.slice(1).join(', ') }),
      r.match ? t('rules.scope.match', { match: r.match }) : '',
      r.except ? t('rboard.d.except', { x: r.except }) : '',
      !event && r.brokers?.length ? t('rules.scope.brokers', { list: r.brokers.join(', ') }) : '',
    ].filter(Boolean);
    const scoped = row(t('rboard.d.scope'), scope.join(' · '), { whole: true });
    const severity = row(t('rboard.d.severity'), t(`events.severity.${r.severity}`), { tone: TONE[r.severity] });
    const rows: Row[] = event
      ? [row(t('rboard.d.events'), r.types.join(', '), { whole: true }), row(t('rboard.d.for'), t('rboard.lane.everyTime'))]
      : [
          row(t('rboard.d.measure'), tk(`rules.metric.${r.metric}`, {}, r.metric), { whole: true }),
          row(t('rboard.d.threshold'), pillOf(r, words)),
          row(t('rboard.d.for'), r.for > 0 ? words.duration(r.for) : t('rboard.lane.atOnce')),
          ...(r.vs && r.floor !== undefined ? [row(t('rboard.d.floor'), value(r.floor))] : []),
        ];
    const over = s?.over ?? [];
    // What is measured and what is not: a state that was not read says why, never a count of zero.
    const now_: Row[] = [];
    if (r.active === false) now_.push(row(t('rboard.d.state'), t('rboard.lane.off')));
    else if (s) {
      const why = s.why ? ` · ${t(`rboard.lane.why.${s.why}`)}` : '';
      if (s.state === 'unmeasured') now_.push(row(t('rboard.d.state'), `${s.measured_at === undefined ? t('rboard.lane.never') : t('rboard.lane.lost', { h: words.day(s.measured_at) })}${why}`, { mark: 'unknown', whole: true }));
      else if (s.state === 'unknown') now_.push(row(t('rboard.d.state'), `${t('rboard.sq.unknown')}${why}`, { mark: 'unknown', whole: true }));
      else now_.push(row(t('rboard.d.state'), t(`rboard.sq.${s.state === 'crossed' ? 'ringing' : s.state}`), { mark: s.state === 'calm' ? 'ok' : undefined }), row(t('rboard.d.measured'), num(s.measured)));
    }
    const quiet = r.active !== false && !!s && s.state !== 'unmeasured' && s.state !== 'unknown';
    const days = windowDays(p);
    return {
      name: r.name,
      icon: event ? 'events' : (ICON[r.metric.split('.')[0]] ?? 'broker'),
      // The added conditions and what a relative rule compares with have no row of their own.
      text: !event && (r.and?.length || r.vs) ? ruleSentence(r) : '',
      own: true,
      rows: [...(quiet ? [] : now_), ...rows, severity, scoped, ...told(r.tells), ...(r.active === false ? [] : [week(episodes, p?.state === 'ok' && (p.from ?? now) <= now - WEEK, p?.state === 'pending', p?.state !== 'unreplayable', (p?.count ?? 0) > episodes.length, event)]), ...(quiet ? now_ : [])],
      objects: over.map((o) => ({ name: o.name, value: o.unread ? t('rboard.lane.notReread') : o.unmeasured ? `${value(o.value)} · ${o.measured_at ? t('al.m.silent', { at: shortDate(o.measured_at) }) : t('al.m.silent.nodate')}` : value(o.value) })),
      only: soleObject(s),
      more: Math.max(0, (s?.state === 'past' ? s.waiting : (s?.objects ?? 0)) - over.length),
      episodes,
      off: r.off_in ?? [],
      notes: [
        // The whole history that was replayed, which the line of the week does not say.
        p?.state === 'ok' ? whole(p, event, days) : '',
        p?.state === 'unreplayable' ? t('rules.unreplayable.tip', { metric: event ? '' : (p.metric ?? r.metric) }) : '',
        p?.state === 'failed' ? t('rules.failed', { reason: p.reason ?? '' }) : '',
        (p?.count ?? 0) > SENSITIVE_OVER ? t('rules.sensitive', { n: SENSITIVE_OVER, window: tn('rules.days', days ?? FRIEZE_DAYS) }) : '',
        p?.fine_from ? t('rules.fine', { date: dateTime(p.fine_from) }) : '',
        p?.coarse ? t('rules.coarse') : '',
        p?.state === 'ok' ? t('rules.approx') : '',
        p?.capped ? t('rules.capped', { n: 500 }) : '',
        !event && days && days < FRIEZE_DAYS ? tn('rules.short', days) : '',
        event && r.active !== false ? t('rules.journal') : '',
      ].filter(Boolean),
      ringing: s?.state === 'crossed',
      excluded: false,
      off_: r.active === false,
    };
  }

  function shipped(r: ShippedRule | ShippedThreshold): Said {
    const thr = isShippedThreshold(r) ? r : null;
    const kind = isShippedThreshold(r) ? r.name : r.kind;
    const problem = isShippedThreshold(r) ? null : r;
    const limit = problem?.limit;
    const n = thr ? words.value(thr.unit, thr.value) : limit ? words.value(limit.unit, limit.value) : '';
    const held = thr ? thr.for : view.min_duration_ms;
    const state = !r.active ? (r.state === 'crossed' ? t('rboard.sq.hot') : t('rboard.sq.off')) : r.state === 'calm' ? t('rboard.sq.calm') : r.state === 'past' ? t('rboard.sq.past') : r.state === 'crossed' ? t('rboard.sq.ringing') : r.state === 'idle' ? t('rboard.sq.idle') : r.state === 'covered' ? t('rboard.sq.explained') : r.state === 'unmeasured' ? t('rboard.sq.unmeasured') : problem?.why === 'cut' ? t('rboard.lane.off') : t('rboard.sq.unknown');
    const mark = !r.active ? undefined : r.state === 'calm' ? ('ok' as const) : r.state === 'unmeasured' || r.state === 'unknown' ? ('unknown' as const) : undefined;
    const severity = thr ? thr.severity : problem?.severity;
    const items = problem?.items ?? [];
    const objects = items.map((i) => ({ name: /^\d+$/.test(i.name) ? t('rboard.lane.broker', { id: i.name }) : i.name, value: i.measure ? measureSaid({ kind, total: 1, measures: [{ ...i.measure, name: i.name } as never] }, '', now, { t, tn }).text : '' }));
    const episodes = problem?.episodes ?? [];
    // No episode given is no alert; only a reading cut short leaves it unknown.
    const known = !problem?.episodes_truncated;
    const worst = r.worst;
    const partial: Row[] = thr && thr.active && thr.measured < thr.brokers ? [row(t('rboard.d.brokers'), t('rboard.d.of', { n: thr.measured, m: thr.brokers }), { tone: 'warn' })] : [];
    // Not measured on every broker: why, and what to do about it. A reading that failed says nothing of the agents.
    const why = partial.length && r.state !== 'unknown' ? t(unmeasuredKey(kind, thr!.measured), { n: thr!.measured, m: thr!.brokers, source: tk(`rules.thr.${kind}.source`, {}, kind) }) : '';
    return {
      name: words.name(kind),
      icon: ICON[r.family] ?? 'broker',
      text: thr ? tk(`rules.thr.${kind}.help`, {}, '') : tk(`issue.${kind}.help`, {}, ''),
      own: false,
      rows: [
        row(t('rboard.d.state'), state, { mark }),
        ...partial,
        row(t('rboard.d.threshold'), t(pillKey(kind, !!thr || !!limit) as 'rboard.pill.unknown', { n, d: limit?.unit === 's' ? words.duration(limit.value * 1000) : n }), { whole: true }),
        ...(held ? [row(t('rboard.d.for'), words.duration(held))] : []),
        ...(severity ? [row(t('rboard.d.severity'), t(`events.severity.${severity}`), { tone: TONE[severity] })] : []),
        ...(worstSaid(worst, r.state) && worst && !objects.length ? [row(t('rboard.d.worst'), `${/disk_full$/.test(kind) ? ratio(worst.value) : words.value(thr?.unit ?? 'count', worst.value)} · ${worst.name}`, { whole: true })] : []),
        ...told(r.tells),
        ...(problem && r.active ? [week(episodes, known, false), row(t('rboard.d.days'), tn('rboard.d.alerts', problem.days.reduce((a, b) => a + b, 0)))] : []),
      ],
      objects,
      more: Math.max(0, (r.objects ?? 0) - objects.length),
      episodes,
      off: r.off_in,
      days: problem && r.active ? problem.days : undefined,
      notes: [why, problem?.excluded || !r.cuttable || r.active || !offByDefault(r, ENVIRONMENTS) ? '' : t('rules.shipped.offDefault')].filter(Boolean),
      covered: problem?.state === 'covered' ? problem.covered_by : undefined,
      ringing: r.active && r.state === 'crossed',
      only: thr ? soleObject(thr.state_now) : r.objects === 1 && items.length === 1 ? items[0].name : undefined,
      excluded: problem?.excluded ?? false,
      family: r.family,
      tune: r,
      off_: !r.active,
    };
  }

  const said = $derived.by((): Said | null => {
    if (chosen.kind === 'rule') {
      const r = view.items?.find((x) => x.name === chosen.name);
      return r ? mine(r) : null;
    }
    const r = view.shipped.find((x) => x.kind === chosen.name) ?? view.thresholds.find((x) => x.name === chosen.name);
    return r ? shipped(r) : null;
  });

  const alerts = $derived(`/c/${enc(cluster)}/alerts`);
  const links = $derived(
    !said
      ? []
      : [
          ...(said.covered ? [{ name: t('rboard.d.covered', { name: words.name(said.covered) }), href: href(alerts, { view: 'rules', lu: `shipped:${said.covered}` }), testid: 'rules-covered' }] : []),
          ...(said.ringing ? [{ href: href(alerts) }] : []),
          ...(said.excluded ? [{ href: href('/settings', { section: 'alerts' }), more: t('xway.ofAlerts') }] : []),
        ],
  );
  // « Régler » opens the settings of a shipped rule under its detail; another rule chosen shuts them.
  let tuning = $state('');
  const open = $derived(tuning === chosen.name);
  const actions = $derived([
    ...(said?.ringing ? [{ text: t(said.only ? 'rboard.d.silence' : 'rboard.d.silenceAll'), shut: clusters.operates(cluster) ? undefined : t('xway.silenceShut'), onclick: () => router.go(href(alerts, { silence: 'cluster', object: said!.only ?? null })) }] : []),
    ...(said?.family ? [{ text: t('rboard.d.family'), onclick: () => router.set({ lu: `family:${said!.family}` }), testid: 'rules-family-link' }] : []),
    ...(said?.off_ && view.can_write ? [{ text: t('rboard.d.activate'), onclick: onactivate, primary: true, testid: 'rules-detail-activate' }] : []),
    ...(said?.own && view.can_write ? [{ text: t('rboard.d.edit'), onclick: () => router.set({ edit: chosen.name }), primary: !said.off_, testid: 'rules-detail-edit' }] : []),
    ...(said?.tune ? [{ text: t('rboard.d.tune'), onclick: () => (tuning = open ? '' : chosen.name), primary: !said.off_, testid: 'rules-detail-tune' }] : []),
  ]);
  // The lane of a rule that rings, when it is drawn on the left, already says its state, its threshold and how long.
  const onLane = $derived([t('rboard.d.state'), t('rboard.d.threshold'), t('rboard.d.for')]);
  const rows = $derived(said?.ringing && onDrawing ? said.rows.filter((r) => !onLane.includes(r.label)) : (said?.rows ?? []));
  const environment = (e: string) => tk(`home.environment.${e === 'undeclared' ? 'none' : e}`, {}, e);
  const length = (e: { start: number; end?: number }) => words.duration((e.end ?? now) - e.start);
</script>

{#if said}
  <div data-testid="rules-detail">
    <ObjectDetail icon={said.icon} title={said.name} sub={undefined} {rows} {links} {actions}>
      {#snippet below()}<DayBars days={said.days} {now} />{/snippet}
      {#snippet children()}
        {#if said.text}<p class="text" data-testid="rules-text">{said.text}</p>{/if}
      {/snippet}
      {#snippet after()}
        {#if said.excluded}<p class="note">{t('rboard.d.excluded')}</p>{/if}
        {#if said.objects.length}
          <ul>
            {#each said.objects as o (o.name)}<li><span>{o.name}</span><b>{o.value}</b></li>{/each}
          </ul>
          {#if said.more}<p class="note">{tn('rboard.lane.more', said.more)}</p>{/if}
        {/if}
        {#if said.episodes.length}
          <ul data-testid="rules-episodes">
            <!-- No key: two alerts of one rule may open at the same date, on two objects. -->
            {#each said.episodes.slice(0, LISTED) as e}
              <li data-testid="rules-episode">
                <span>{dateTime(e.start)}{#if e.top}{' · '}{#if e.href}<a class="val" href={href(e.href)} data-testid="rules-episode-top">{e.top}</a>{:else}<span data-testid="rules-episode-top">{e.top}</span>{/if}{/if}</span>
                <b title={e.worst ? `${t('rboard.d.worst')} : ${e.worst}` : undefined}>{#if e.events}{tn('rboard.d.batch', e.events)}{:else}{e.end === undefined ? `${t('al.band.open')} · ` : ''}{length(e)}{/if}{e.worst ? ` · ${t('apast.worst')} ${e.worst}` : ''}</b>
              </li>
            {/each}
          </ul>
          {#if said.episodes.length > LISTED}<p class="note" data-testid="rules-episodes-latest">{tn('rboard.d.latest', LISTED)}</p>{/if}
        {/if}
        {#each said.notes as note (note)}<p class="note" data-testid="rules-note">{note}</p>{/each}
        {#if !said.excluded}
          <p class="note">{t('rboard.d.envs')}</p>
          <p class="envs">
            {#each ENVIRONMENTS as e (e)}
              {@const here = e === (view.environment || 'undeclared')}
              <span class:on={!said.off.includes(e)} class:here data-env={e} data-on={!said.off.includes(e)} title={here ? t('rules.shipped.envHere', { env: environment(e) }) : undefined}>{environment(e)}</span>
            {/each}
          </p>
        {/if}
      {/snippet}
    </ObjectDetail>
    {#if open && said.tune}
      <div class="tune">
        <ShippedPanel rule={said.tune} environments={ENVIRONMENTS} canWrite={view.can_write} onclose={() => (tuning = '')} {onsaved} />
      </div>
    {/if}
  </div>
{/if}

<style>
  .val::after {
    content: ' ↗';
    color: var(--muted);
  }
  /* The column is narrow: a label over its field. */
  .tune :global(.fld) {
    grid-template-columns: minmax(0, 1fr);
  }
  .text,
  .note {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  ul {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--s2);
    overflow-wrap: anywhere;
  }
  li span {
    min-width: 0;
  }
  .envs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin: 0 0 var(--s2);
  }
  .envs span {
    padding: 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    color: var(--muted);
    font-size: var(--t1);
    text-decoration: line-through;
  }
  .envs .on {
    border-color: var(--accent);
    color: var(--accent);
    background: var(--accent-soft);
    text-decoration: none;
  }
  .envs .here {
    outline: 2px solid var(--text);
    outline-offset: 1px;
  }
</style>
