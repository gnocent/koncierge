<script lang="ts">
  // The rules a cluster follows (alerts.rules and alerts.events), each with what it would have done
  // over the history kept: how many times, when, and the words that qualify the replay. Read only:
  // the rules are declared in the file.
  import RuleEditor from './rules/RuleEditor.svelte';
  import ShippedRules from './rules/ShippedRules.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';
  import RuleCard from './exploitation/RuleCard.svelte';
  import { api, isShippedThreshold, type ClusterEventRule, type ClusterRule, type ClusterRulesView } from '../lib/api';
  import { snapshotJob, type Format, type Job } from '../lib/export';
  import { dateTime, duration, shortDate, timeOfDay } from '../lib/format';
  import { t, tk, tn, type Key, type PluralKey } from '../lib/i18n';
  import { LIVE_MS } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { startFromQuery } from '../lib/ruleEdit';
  import { ruleHost, ruleSentence, ruleUnitValue, signedPercent } from '../lib/rules';
  import { thrNum } from '../lib/ruleSave';
  import { dayBars, FRIEZE_DAYS, isEventRule, SENSITIVE_OVER, windowDays } from '../lib/ruleReplay';

  let {
    cluster,
    exporter = $bindable(null),
    canWrite = $bindable(false),
  }: {
    cluster: string;
    /** The file of the rules, given to the bar of the screen, which carries the export button; none while there is nothing to export. */
    exporter?: ((as: Format, when: number) => Job) | null;
    /** Whether the rules can be written: the bar of the screen shows « Nouvelle règle » then. */
    canWrite?: boolean;
  } = $props();

  type Rule = ClusterRule | ClusterEventRule;
  let view = $state.raw<ClusterRulesView | null>(null);
  const items = $derived<Rule[] | null>(view ? (view.items ?? []) : null);
  let failure = $state('');
  let open = $state<Record<string, boolean>>({});
  // The rules open as cards; the table (the v33 one, whole) is the other view.
  let asTable = $state(false);
  const views = $derived([
    { id: 'cards', titre: t('rules.view.cards'), picto: 'overview' as const, testid: 'rules-view-cards' },
    { id: 'table', titre: t('rules.view.table'), picto: 'configuration' as const, testid: 'rules-view-table' },
  ]);
  // The instant of the cards: read when the list is, so that the frieze of 7 days moves with each reading.
  const now = $derived(view ? Date.now() : 0);

  let reload = () => {};
  // The editor: `?edit=<name>` for a rule that exists, `?new=1` (and what it starts from) for a new one. Not for a cluster whose rules cannot be read.
  const editing = $derived(router.query.get('edit') ?? '');
  const creating = $derived(router.query.get('new') === '1' && !editing);
  const start = $derived(creating ? startFromQuery(router.query) : undefined);
  const startWords = $derived(
    start?.from?.kind === 'group' ? t('rules.ed.fromGroup', { name: start.from.name }) : start?.from?.kind === 'curve' ? t('rules.ed.fromCurve', { metric: start.from.metric, object: start.from.object || '—' }) : '',
  );
  const closeEditor = () => router.set({ edit: null, new: null, group: null, lag: null, metric: null, object: null, value: null, scope: null, model: null });
  const openEditor = (name: string) => router.set({ edit: name });
  // The replay is made in the background: while a rule says `pending` it is asked again every 3 s, at most 20 times.
  $effect(() => {
    const c = cluster;
    const ctrl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let tries = 0;
    view = null;
    const load = async () => {
      let next = LIVE_MS;
      try {
        const got = await api.rulesView(c, undefined, ctrl.signal);
        if (ctrl.signal.aborted) return;
        view = got;
        failure = '';
        if ((got.items ?? []).some((r) => r.replay?.state === 'pending') && ++tries < 20) next = 3000;
      } catch (e) {
        if (ctrl.signal.aborted) return;
        failure = (e as Error).message;
      }
      timer = setTimeout(load, next);
    };
    load();
    reload = () => {
      clearTimeout(timer);
      tries = 0;
      void load();
    };
    return () => {
      ctrl.abort();
      clearTimeout(timer);
    };
  });

  const scopeOf = (r: ClusterRule) => r.metric.split('.')[0] as 'broker' | 'host' | 'group' | 'topic';
  const objects = (r: ClusterRule, n: number) => tn(`rules.obj.${scopeOf(r)}` as PluralKey, n);
  const condition = (r: Rule) => {
    if (!isEventRule(r)) return ruleSentence(r);
    const types = r.types.join(', ');
    return r.match ? t('rules.eventOn', { types, match: r.match }) : t('rules.event', { types });
  };
  const stateWords = (r: ClusterRule) => {
    const s = r.state_now;
    if (!s || s.state !== 'crossed') return t('rules.state.calm');
    const what = objects(r, s.objects);
    if (!s.since) return t('rules.state.crossedNoDate', { what });
    return t(s.since_before ? 'rules.state.crossedBefore' : 'rules.state.crossed', { when: timeOfDay(s.since), what });
  };
  // The page of an object of a rule, by what the rule is about.
  const page = (r: ClusterRule, name: string) => {
    const base = `/c/${enc(cluster)}`;
    switch (scopeOf(r)) {
      case 'broker':
        return `${base}/b/${enc(name)}`;
      case 'host':
        return `${base}/m/${enc(ruleHost(name))}`;
      case 'group':
        return `${base}/g/${enc(name)}`;
      default:
        return `${base}/t/${enc(name)}`;
    }
  };
  // Which clusters a rule covers, among those the reader sees: all of them, this one alone, or this one and others.
  const scopeWords = (r: Rule) =>
    !r.clusters?.length ? t('rules.scope.all') : r.clusters.length === 1 ? t('rules.scope.this') : t('rules.scope.also', { list: r.clusters.slice(1).join(', ') });
  // How far the most touched object of an episode went: its variation for a relative rule, else its value in the unit of the metric.
  const worstWords = (r: ClusterRule, w: number | undefined) => (w === undefined ? '' : r.vs ? signedPercent(w) : ruleUnitValue(r.unit, w));
  // The rules as the API serves them, one line each, with what they would have done over the history kept.
  const ruleRows = () =>
    (items ?? []).map((r) => {
      const ev = isEventRule(r);
      return {
        name: r.name,
        kind: ev ? 'event' : 'threshold',
        metric: ev ? undefined : r.metric,
        op: ev ? undefined : r.op,
        value: ev ? undefined : r.value,
        unit: ev ? undefined : r.unit,
        types: ev ? r.types.join(' ') : undefined,
        for_ms: ev ? undefined : r.for,
        vs: ev ? undefined : r.vs,
        floor: ev ? undefined : r.floor,
        severity: r.severity,
        clusters: (r.clusters ?? []).join(' '),
        brokers: ev ? undefined : (r.brokers ?? []).join(' '),
        match: r.match,
        state_now: ev ? undefined : (r.state_now?.state ?? 'calm'),
        objects_now: ev ? undefined : (r.state_now?.objects ?? 0),
        episodes: r.replay?.state === 'ok' ? r.replay.count : undefined,
        total_ms: r.replay?.state === 'ok' ? r.replay.total_ms : undefined,
      };
    });
  const exportRules = (as: Format, when: number) => snapshotJob({ cluster, view: 'rules', at: when, filters: {}, format: as === 'csv' ? 'csv' : 'json', items: ruleRows });
  $effect(() => {
    exporter = items?.length ? exportRules : null;
    canWrite = !!view?.can_write;
    return () => ((exporter = null), (canWrite = false));
  });
  const tone = (r: Rule) => (r.severity === 'severe' ? 'bad' : r.severity === 'warn' ? 'warn' : '');
  const toggle = (name: string) => (open = { ...open, [name]: !open[name] });
  const rowClick = (e: MouseEvent, name: string) => {
    if (!(e.target as HTMLElement).closest('a,button')) openEditor(name);
  };
  const barTip = (b: ReturnType<typeof dayBars>[number], event: boolean) =>
    `${shortDate(b.at)} · ${event ? b.amount : duration(b.amount)}`;
</script>

{#if view && (editing || creating)}
  {#key `${editing}|${creating}`}
    <RuleEditor {cluster} {view} edit={editing} start={start?.form} from={startWords} onclose={closeEditor} onsaved={() => reload()} />
  {/key}
{:else}
{#if view}
  {@const shipped = [...(view.shipped ?? []), ...(view.thresholds ?? [])]}
  {@const cut = shipped.filter((r) => !r.active && !(!isShippedThreshold(r) && r.excluded)).length}
  {@const active = shipped.filter((r) => r.active).length}
  {@const ringing = [...shipped.filter((r) => r.active && r.state === 'crossed').map((r) => (isShippedThreshold(r) ? t(`rules.thr.${r.name}.title` as never, { n: thrNum(r.unit, r.value) }) : tk(`alerts.kind.${r.kind}`, {}, r.kind))), ...(items ?? []).filter((r): r is ClusterRule => !isEventRule(r) && r.state_now?.state === 'crossed').map((r) => r.name)]}
  <div class="strip" data-testid="rules-strip">
    <div class="tile" data-testid="rules-strip-shipped">
      <span class="sl">{t('rules.strip.shipped')}</span>
      <span class="sv">{shipped.length}</span>
      <span class="sd">{t('rules.strip.shipped.detail', { active, excluded: shipped.filter((r) => !isShippedThreshold(r) && r.excluded).length, cut })}</span>
      <span class="cbar" aria-hidden="true"><i style="width:{shipped.length ? (100 * active) / shipped.length : 0}%;background:var(--ok)"></i></span>
    </div>
    <div class="tile" data-testid="rules-strip-created">
      <span class="sl">{t('rules.strip.created')}</span>
      <span class="sv">{items?.length ?? 0}</span>
      <span class="sd">{t('rules.strip.created.detail', { n: items?.length ?? 0 })}</span>
    </div>
    <div class="tile" data-testid="rules-strip-ringing">
      <span class="sl">{t('rules.strip.ringing')}</span>
      <span class="sv" class:ringing={ringing.length > 0}>{ringing.length}</span>
      <span class="sd">{ringing.length ? ringing.join(' · ') : t('rules.strip.ringing.none')}</span>
    </div>
  </div>
  {#if shipped.length}<ShippedRules {view} onsaved={() => reload()} />{/if}
{/if}

<section class="panel zone" aria-label={t('rules.title')} data-testid="rules-section">
  <header>
    <h2>{t('rules.title')}</h2>
    {#if items?.length}<span class="muted small" data-testid="rules-summary">{tn('rules.summary', items.length, { cluster })}</span>{/if}
    {#if items?.length}<span class="muted small">{t('rules.createdHint')}</span>{/if}
    {#if items?.length}<span class="sw"><ViewSwitch items={views} valeur={asTable ? 'table' : 'cards'} onchange={(v) => (asTable = v === 'table')} /></span>{/if}
  </header>
  {#if failure && !items}
    <p class="banner warn">{t('common.error', { msg: failure })}</p>
  {:else if !items}
    <p class="muted none">{t('common.loading')}</p>
  {:else if !items.length}
    <div class="empty" data-testid="rules-empty">
      <p><b>{t('rules.empty')}</b></p>
      <p class="muted">{t('rules.emptyHere', { n: view?.shipped.filter((r) => r.active).length ?? 0 })}</p>
      {#if view?.can_write}<p><button type="button" class="act" onclick={() => router.set({ new: 1 })} data-testid="rules-empty-new">+ {t('rules.new')}</button> <span class="muted small">{t('rules.emptyOr')}</span></p>{/if}
      <p class="muted small" data-testid="rules-declare">{t('rules.declare')}</p>
    </div>
  {:else if !asTable}
    <div class="cards" data-testid="rules-cards">
      {#each items as r (r.name)}
        <RuleCard rule={r} {now} phrase={condition(r)} scope={scopeWords(r)} state={isEventRule(r) ? '' : stateWords(r)} href={href(`/c/${enc(cluster)}/alerts`, { view: 'rules', edit: r.name })} canWrite={!!view?.can_write} onedit={() => openEditor(r.name)} />
      {/each}
    </div>
    <p class="muted small" data-testid="rules-legend">{t('rules.card.legend')}</p>
    <p class="muted small" data-testid="rules-approx">{t('rules.approx')}</p>
    <p class="muted small" data-testid="rules-declare">{t('rules.declare')}</p>
  {:else}
    <table class="data rl" data-testid="rules">
      <thead>
        <tr>
          <th>{t('rules.col.name')}</th>
          <th>{t('rules.col.condition')}</th>
          <th>{t('rules.col.scope')}</th>
          <th>{t('rules.col.severity')}</th>
          <th>{t('alerts.state')}</th>
          <th>{t('rules.col.replay')}</th>
        </tr>
      </thead>
      <tbody>
        {#each items as r (r.name)}
          {@const ev = isEventRule(r)}
          {@const rep = r.replay}
          {@const days = windowDays(rep)}
          <tr data-testid="rule" data-name={r.name} class="rule openable" onclick={(e) => rowClick(e, r.name)}>
            <td><a class="nm" href={href(`/c/${enc(cluster)}/alerts`, { view: 'rules', edit: r.name })} title={r.name} data-testid="rule-edit" onclick={(e) => { e.preventDefault(); openEditor(r.name); }}>{r.name}</a></td>
            <td data-testid="rule-condition">{condition(r)}</td>
            <td class="sc">
              <span data-testid="rule-clusters">{scopeWords(r)}</span>
              {#if r.match}<span class="muted">{t('rules.scope.match', { match: r.match })}</span>{/if}
              {#if !isEventRule(r) && r.brokers?.length}<span class="muted">{t('rules.scope.brokers', { list: r.brokers.join(', ') })}</span>{/if}
            </td>
            <td><span class="severity {r.severity}">{t(`events.severity.${r.severity}` as Key)}</span></td>
            <td data-testid="rule-state" class:crossed={!isEventRule(r) && r.state_now?.state === 'crossed'}>{isEventRule(r) ? t('rules.state.none') : stateWords(r)}</td>
            <td class="replay" data-testid="rule-replay" data-state={rep?.state ?? 'pending'}>
              {#if rep?.state === 'unreplayable'}
                <i class="muted" title={t('rules.unreplayable.tip', { metric: isEventRule(r) ? '' : r.metric })} data-testid="rule-unreplayable">{t('rules.unreplayable')}</i>
              {:else if rep?.state === 'failed'}
                <i class="muted" data-testid="rule-failed">{t('rules.failed', { reason: rep.reason ?? '' })}</i>
              {:else if rep?.state === 'ok'}
                <span class="fr {tone(r)}" aria-hidden="true">
                  {#each dayBars(rep, ev) as b}
                    <i class:z={!b.none && !b.h} class:n={b.none} style="--h:{b.none ? -1 : b.h}" title={b.none ? '' : barTip(b, ev)}></i>
                  {/each}
                </span>
                <b data-testid="rule-count">{tn(ev ? 'rules.rangEvent' : 'rules.rang', rep.count ?? 0)}{!ev && days && days > FRIEZE_DAYS + 1 ? ` ${t('rules.over', { window: tn('rules.days', days) })}` : ''}{!ev && rep.count ? ` · ${t('rules.total', { d: duration(rep.total_ms ?? 0) })}` : ''}</b>
                {#if rep.count}<button class="eps" aria-expanded={!!open[r.name]} onclick={() => toggle(r.name)} data-testid="rule-toggle">{t(ev ? 'rules.show.events' : 'rules.show.episodes')}</button>{/if}
                <span class="mentions">
                  {#if (rep.count ?? 0) > SENSITIVE_OVER}<span class="small sev-warn" data-testid="rule-mention" data-kind="sensitive">{t('rules.sensitive', { n: SENSITIVE_OVER, window: tn('rules.days', days ?? FRIEZE_DAYS) })}</span>{/if}
                  {#if rep.coarse}<span class="small muted" title={t('rules.coarse.tip')} data-testid="rule-mention" data-kind="coarse">{t('rules.coarse')}</span>{/if}
                  {#if !ev && days && days < FRIEZE_DAYS}<span class="small sev-warn" data-testid="rule-mention" data-kind="short">{tn('rules.short', days)}</span>{/if}
                  {#if rep.capped}<span class="small muted" data-testid="rule-mention" data-kind="capped">{t('rules.capped', { n: 500 })}</span>{/if}
                  {#if ev}<span class="small muted" data-testid="rule-mention" data-kind="journal">{t('rules.journal')}</span>{/if}
                </span>
              {:else}
                <span class="muted" data-testid="rule-pending">{t('rules.pending')}</span>
              {/if}
            </td>
          </tr>
          {#if open[r.name] && rep?.state === 'ok' && rep.count}
            <tr class="epi" data-testid="rule-episodes" data-name={r.name}>
              <td colspan="6">
                {#if (rep.count ?? 0) > (rep.episodes?.length ?? 0)}<p class="small muted">{t('rules.cut', { n: rep.episodes?.length ?? 0, total: rep.count ?? 0 })}</p>{/if}
                <table class="data">
                  <thead>
                    <tr>
                      <th>{t('rules.ep.start')}</th>
                      {#if ev}
                        <th class="num">{t('rules.ep.events')}</th>
                        <th>{t('rules.ep.first')}</th>
                      {:else}
                        <th>{t('rules.ep.duration')}</th>
                        <th class="num">{t('rules.ep.objects')}</th>
                        <th>{t('rules.ep.top')}</th>
                        <th class="num">{t('rules.ep.worst')}</th>
                      {/if}
                    </tr>
                  </thead>
                  <tbody>
                    {#each rep.episodes ?? [] as e (e.start)}
                      <tr data-testid="rule-episode">
                        <td class="when">{dateTime(e.start)}</td>
                        {#if ev}
                          <td class="num">{e.events ?? 1}</td>
                          <td class="mono">{e.top}</td>
                        {:else}
                          <td>{e.end === undefined ? t('rules.ep.running', { d: duration(e.duration_ms) }) : duration(e.duration_ms)}</td>
                          <td class="num">{e.objects}</td>
                          <td class="mono">{#if !isEventRule(r) && e.top}<a href={page(r, e.top)} data-testid="rule-top">{e.top}</a>{/if}</td>
                          <td class="num" data-testid="rule-worst">{isEventRule(r) ? '' : worstWords(r, e.worst)}</td>
                        {/if}
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
    <p class="muted small" data-testid="rules-approx">{t('rules.approx')}</p>
    <p class="muted small" data-testid="rules-declare">{t('rules.declare')}</p>
  {/if}
</section>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    overflow-x: auto;
  }
  header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .sw {
    margin-left: auto;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 22rem), 1fr));
    gap: var(--s3);
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: 0 0 var(--s2);
  }
  .tile {
    display: flex;
    flex-direction: column;
    padding: var(--s1) var(--s3);
    border: 1px solid var(--tile-border, var(--border));
    border-radius: var(--r1);
    background: var(--panel);
    box-shadow: var(--shadow);
    min-width: 12rem;
    max-width: 30rem;
  }
  .tile .sl,
  .tile .sd {
    font-size: var(--t1);
    color: var(--muted);
  }
  .tile .sv {
    font-size: var(--t3);
    font-weight: 600;
  }
  .tile .sv.ringing {
    color: var(--bad-ink);
  }
  .tile .cbar {
    display: flex;
    height: 6px;
    border-radius: 0;
    overflow: hidden;
    background: var(--border-strong);
    margin-top: var(--s1);
    width: 9rem;
  }
  .tile .cbar i {
    display: block;
    height: 100%;
  }
  p.small {
    margin: var(--s1) 0 0;
  }
  .none {
    margin: 0;
    font-size: var(--t1);
  }
  .empty {
    text-align: center;
    padding: var(--s3) var(--s3);
  }
  .empty p {
    max-width: 34rem;
    margin: var(--s1) auto;
  }
  th,
  td {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
  }
  table.rl td {
    white-space: normal;
  }
  tr.openable {
    cursor: pointer;
  }
  .nm {
    display: block;
    max-width: 13rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
  }
  .sc span {
    display: block;
    white-space: nowrap;
  }
  .crossed {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .replay {
    min-width: 16rem;
  }
  .mentions {
    display: block;
  }
  .mentions .small {
    display: block;
  }
  .sev-warn {
    color: var(--warn-ink);
  }
  /* One bar a day: the time the rule rang (or its notifications); hatched where nothing is known. */
  .fr {
    display: inline-flex;
    align-items: flex-end;
    gap: var(--s1);
    height: 22px;
    margin-right: var(--s1);
    padding-bottom: 0;
    border-bottom: 1px solid var(--border-strong);
    vertical-align: middle;
  }
  .fr i {
    display: block;
    width: 6px;
    height: max(calc(var(--h) * 1%), 2px);
    background: var(--series-1);
    border-radius: 0;
  }
  .fr.warn i {
    background: var(--warn);
  }
  .fr.bad i {
    background: var(--bad);
  }
  .fr i.z,
  .fr.warn i.z,
  .fr.bad i.z {
    background: var(--border-strong);
  }
  .fr i.n,
  .fr.warn i.n,
  .fr.bad i.n {
    height: 60%;
    background: repeating-linear-gradient(135deg, var(--muted) 0 2px, transparent 2px 4px);
    opacity: 0.45;
  }
  button.eps {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  button.eps[aria-expanded='true'] {
    border-color: var(--accent);
    color: var(--accent);
  }
  tr.epi td {
    padding: var(--s1) var(--s3) var(--s2) var(--s5);
    background: var(--layer);
  }
  tr.epi table {
    width: auto;
  }
  tr.epi table td {
    padding: var(--s1) var(--s3) var(--s1) 0;
    background: none;
    border: 0;
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
