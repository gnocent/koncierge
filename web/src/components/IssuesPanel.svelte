<script lang="ts">
  // What is wrong, grouped by cause, the most severe first. A click lights
  // the problem on the map and unfolds it; a second click, or Esc, returns.
  // When all is well the panel says so, and what has been checked: that is
  // the normal case and it must reassure, not look broken.
  import { flip } from 'svelte/animate';
  import { untrack } from 'svelte';
  import { fade } from 'svelte/transition';
  import type { Issue, Issues } from '../lib/api';
  import OpEnd from './fleet/OpEnd.svelte';
  import { windowHelp } from '../lib/flow';
  import { bytes, duration, num, pct, rate, sinceClock, timeOfDay } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { certFull, certLabel, certLeft, certLine, certRole, connectTarget, factsWrap, futureLine, issueFacts, issueHelp, issueTitle, itemPath, itemUnit, itemValue, lagLine, onlyGroup, partialLabel, rebalanceLine, retentionLine, stuckLine, unbalancedLine, dated } from '../lib/issues';
  import { relativeReading, ruleCondition, ruleReading, ruleScope } from '../lib/rules';
  import { declaredLine, kindLabel } from '../lib/operations';
  import { motion } from '../lib/prefs.svelte';
  import { enc, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import { issuePhoto } from '../lib/photo';
  import PhotoButton from './compose/PhotoButton.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import RemedyBox from './remedy/RemedyBox.svelte';
  import JustBeforeCounts from './JustBeforeCounts.svelte';
  import { beforeObject } from '../lib/justBefore';
  import { constat, type Constat } from '../lib/incidentCopy';
  import { kindKey } from '../lib/groupFacts';

  let {
    issues,
    selected,
    base,
    link,
    keep,
    onselect,
    ongroup,
    onstopped,
    waiting = false,
    canElect = false,
    past = false,
    scoped,
  }: {
    issues: Issues;
    /** Id of the issue lit on the map. */
    selected: string | null;
    base: string;
    link: (path: string) => string;
    /** A link that keeps the date and the window only: it leaves the map. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    onselect: (id: string | null) => void;
    /** A problem of one group has no place on the map: it leads to its flow. */
    ongroup: (name: string) => void;
    /** A stopped group leads to where it stopped, in its messages. */
    onstopped: (name: string) => void;
    /** Before the first reading: no figures of the fleet, only the problems that need none. */
    waiting?: boolean;
    /** The person operates the cluster and it is open to actions: the election of the preferred leaders is offered. */
    canElect?: boolean;
    /** The view is at a date in the past: "what to do" has its text alone. */
    past?: boolean;
    /** The column of one rack or one machine: only its own problems, the rest of the cluster one link away. */
    scoped?: { own: Set<string>; others: number; href: string; title: string };
  } = $props();

  const cluster = $derived(decodeURIComponent(base.split('/')[2] ?? ''));
  /** The problems whose "what to do" is open: folded by default. */
  let asked = $state<Record<string, boolean>>({});
  /** The problems whose "just before" is open: read when opened, never per line. */
  let justBefore = $state<Record<string, boolean>>({});
  /** The text to copy of a problem; its chronicle is read at the first gesture on its button, not when the list is drawn. */
  const constats = new Map<string, Constat>();
  function constatOf(it: Issue): Constat {
    let c = constats.get(it.id);
    if (!c) {
      c = constat(() => cluster, { kind: it.kind, subject: it.subject, items: it.items, total: it.total, since: dated(it) ? it.since : undefined }, () => ({
        severity: it.severity,
        title: issueTitle(it, issues.at),
        facts: issueFacts(it).map((f) => f.text),
        at: issues.at,
      }), { id: () => it.id, past: () => past });
      constats.set(it.id, c);
    }
    return c;
  }


  const items = $derived(issues.items ?? []);
  // A problem that coincides with a root (not caused by it): its root, found from what the roots say they are linked to.
  const rootOf = (it: Issue) => items.find((r) => r.linked?.some((l) => l.id === it.id));
  // A problem keeps its mark when its root goes: the panel remembers the last root it saw for it.
  let seenRoot = $state<Record<string, { id: string; title: string }>>({});
  $effect(() => {
    for (const it of items) {
      const r = rootOf(it);
      if (r && untrack(() => seenRoot[it.id]?.id !== r.id)) seenRoot[it.id] = { id: r.id, title: issueTitle(r) };
    }
  });
  const linkedOf = (it: Issue) => (it.linked ?? []).map((l) => items.find((x) => x.id === l.id)).filter((x): x is Issue => !!x);
  // What is shown: the whole list, or the own problems when scoped (the lookups above keep the whole list).
  const shown = $derived(scoped ? items.filter((i) => scoped.own.has(i.id)) : items);
  const severe = $derived(shown.filter((i) => i.severity === 'severe').length);
  const others = $derived(shown.length - severe);
  const tone = $derived(severe ? 'severe' : shown.length ? 'calm' : 'good');
  const c = $derived(issues.counts);
  // No severe problem, but orange points: the verdict warns. A list of information alone keeps the green tick.
  const watch = $derived(!severe && shown.some((i) => i.severity === 'warn'));
  const fleet = $derived(waiting || scoped ? '' : t('panel.fleet', { brokers: num(c.brokers), topics: num(c.topics), partitions: num(c.partitions) }));
  const title = $derived(scoped ? scoped.title : severe ? t('panel.title.major') : t('panel.title.risk'));

  const icons: Record<Issue['severity'], string> = { severe: 'cross', warn: 'losses', info: 'info' };

  function pick(it: Issue) {
    const group = onlyGroup(it);
    // The one group caught by the retention leads to its corridor, not to its flow.
    // The one group of the eager rebalances leads to its rebalances, where the note on its assignor is.
    if (group && (it.kind === 'retention_risk' || it.kind === 'eager_rebalances')) router.go(itemLink(it, group));
    else if (group) (it.kind === 'stopped_with_lag' ? onstopped : ongroup)(group);
    else onselect(selected === it.id ? null : it.id);
  }

  function openItem(e: MouseEvent, it: Issue, name: string) {
    if (it.kind !== 'stopped_with_lag' || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    onstopped(name);
  }

  function itemLink(it: Issue, name: string): string {
    const to = itemPath(it, base, name);
    return to.query ? keep(to.path, to.query) : link(to.path);
  }

  function scale(i: Issue): number {
    return Math.max(1, ...(i.items ?? []).map((x) => x.value ?? 0));
  }
</script>

<section class="panel issues" aria-label={title} data-testid="issues-panel">
  <div class="verdict {tone}" data-testid="verdict" data-tone={tone}>
    <span class="mark" class:watch><Icon name={severe ? 'cross' : watch ? 'losses' : 'check'} size={26} /></span>
    <div class="words">
      <strong>{severe ? tn('panel.severe', severe) : watch ? tn('panel.toWatch', shown.length) : shown.length ? t('panel.calm') : t('panel.allGood')}</strong>
      <span>
        {#if severe ? others : !watch && shown.length}
          {tn('panel.toWatch', severe ? others : shown.length)}
        {:else}
          {fleet}
        {/if}
      </span>
    </div>
  </div>

  {#if !waiting && !scoped}
    <div class="figures">
      <div class="figure" class:bad={c.offline > 0}><b>{num(c.offline)}</b><span>{t('panel.offline')}</span></div>
      <div class="figure" class:warn={c.under_replicated > 0}><b>{num(c.under_replicated)}</b><span>{t('panel.underReplicated')}</span></div>
      <div class="figure" class:bad={c.under_min_isr > 0}><b>{num(c.under_min_isr)}</b><span>{t('panel.underMin')}</span></div>
      <Info text={t('panel.figuresHelp')} />
    </div>
  {/if}

  {#if !scoped && (issues.operations ?? []).length}
    <!-- What is under way is not a problem: it has its own lines, under the pad, and counts for nothing in the verdict. -->
    <ul class="ops" data-testid="issue-operations">
      {#each issues.operations ?? [] as o (o.kind + (o.rate ?? ''))}
        {#if o.kind === 'declared'}
          <li data-testid="issue-op-declared">{t('operation.declared.line', { kind: kindLabel(o.op ?? ''), line: declaredLine(o) })} <a href={keep(`${base}/operations`)} data-testid="issue-op-link">↗</a></li>
        {:else if o.kind === 'reassignment'}
          <li data-testid="issue-op-reassignment">{tn('fleet.opReassignment', o.partitions ?? 0)}{o.percent !== undefined ? ` · ${o.percent} %` : ''}<OpEnd {o} /> <a href={keep(`${base}/moves`)} data-testid="issue-op-link">{t('fleet.opLink')} ↗</a></li>
        {:else if o.kind === 'throttle'}
          <li data-testid="issue-op-throttle">{t('fleet.opThrottle', { rate: bytes(o.rate), brokers: (o.brokers ?? []).join(', ') })} <a href={keep(`${base}/moves`)} data-testid="issue-op-link">{t('fleet.opLink')} ↗</a></li>
        {/if}
      {/each}
    </ul>
  {/if}

  {#if shown.length}
    <!-- In a column the verdict already counts these points: the title only names the panel. -->
    {#if !scoped}<h2>{title}</h2>{/if}
    <ul>
      {#each shown as it (it.id)}
        <li animate:flip={{ duration: motion(320) }} in:fade={{ duration: motion(320) }}>
          <div class="line">
          <button
            class="issue {it.severity}"
            class:selected={selected === it.id}
            aria-expanded={selected === it.id}
            data-testid={`issue-${it.kind}`}
            data-issue={it.id}
            onclick={() => pick(it)}
            use:tip={selected === it.id ? t('panel.back') : undefined}
          >
            <span class="sev"><Icon name={icons[it.severity]} size={16} /></span>
            <span class="text">
              <span class="title">{#if it.kind === 'controller_lost'}<CurveIcon name="controller" size={16} testid="issue-controller-icon" /> {:else if it.kind === 'broker_fenced'}<CurveIcon name="fence" size={16} testid="issue-fenced-icon" /> {/if}{issueTitle(it)}</span>
              <span class="facts" class:wrap={factsWrap(it)}>
                {#each issueFacts(it) as f, i (i)}
                  <span class={f.tone} use:tip={f.title}>{f.text}</span>
                {/each}
                {#if it.since && it.kind !== 'broker_mute' && it.kind !== 'cert_expiring' && it.kind !== 'cluster_changed' && it.kind !== 'storage_failed'}<span class="since">{t('issue.since', { at: sinceClock(it.since, issues.at) })}</span>{/if}
              </span>
            </span>
            <span class="chev" class:open={selected === it.id}><Icon name="chevron" size={14} /></span>
          </button>
          {#if !waiting}
            <span class="side">
              <button class="ask" aria-expanded={!!asked[it.id]} data-testid="issue-ask" data-issue={it.id} onclick={() => (asked[it.id] = !asked[it.id])}>
                <CurveIcon name="note" size={14} testid="issue-ask-icon" />{t('remedy.open')}
              </button>
              {#if dated(it)}
                <button class="ask" aria-expanded={!!justBefore[it.id]} data-testid="issue-before" data-issue={it.id} onclick={() => (justBefore[it.id] = !justBefore[it.id])}>
                  <CurveIcon name="hourglass" size={14} testid="issue-before-icon" />{t('before.title')}
                </button>
              {/if}
            <span class="warm" role="presentation" onpointerenter={() => constatOf(it).warm()} onfocusin={() => constatOf(it).warm()}>
              <PhotoButton photo={() => issuePhoto(it, cluster, issues.at)} title={issueTitle(it, issues.at)} copy={() => constatOf(it).copy()} testid="issue-photo" />
            </span>
            </span>
          {/if}
          </div>
          {#if rootOf(it)}
            {@const root = rootOf(it) as Issue}
            <p class="linkedline" data-testid="issue-linked-mark" data-root={root.id}>{t('issue.linked.mark', { root: issueTitle(root) })} <a href={keep(base, { focus: root.id })} title={t('al.link.root')} aria-label={t('al.link.root')} data-testid="issue-linked-root">↗</a></p>
          {:else if seenRoot[it.id]}
            <p class="linkedline" data-testid="issue-linked-was" data-root={seenRoot[it.id].id}>{t('issue.linked.was', { root: seenRoot[it.id].title })}</p>
          {:else if linkedOf(it).length}
            <p class="linkedline" data-testid="issue-linked-list">{tn('issue.linked.root', linkedOf(it).length)}{t('al.colon')}{linkedOf(it).map((x) => issueTitle(x)).join(', ')}</p>
          {/if}
          {#if justBefore[it.id] && !waiting && dated(it)}
            {@const about = beforeObject(it.kind, it.subject, it.items, it.total)}
            <JustBeforeCounts {cluster} kind={about.kind} name={about.name} before={it.since as number} />
          {/if}
          {#if asked[it.id] && !waiting}<div class="remedy"><RemedyBox issue={it} {cluster} {base} {past} /></div>{/if}
          {#if selected === it.id}
            <div class="detail">
              {#if it.kind === 'broker_fenced' && it.since}<p class="fenced-line" data-testid="issue-fenced-line">{t('issue.broker_fenced.line', { id: it.subject ?? '', at: timeOfDay(it.since) })}</p>{/if}
              <p class="help">{issueHelp(it)}</p>
              {#if it.kind === 'rule_crossed'}<p class="rule mono" data-testid="issue-rule">{it.subject} · {ruleCondition(it)}</p>{/if}
              {#if it.items?.length}
                <ol class="objects">
                  {#each it.items as o (o.source ? `${o.source}/${o.for ?? ''}/${o.name}` : o.name)}
                    {#if it.kind === 'cert_expiring'}
                      <li class="cert" data-testid="issue-cert" data-source={o.source} data-expired={o.expired ? 'true' : undefined}>
                        <CurveIcon name="certificate" size={15} testid="issue-cert-icon" />
                        <span class="what">
                          <span class="obj" use:tip={certFull(o)} data-testid="issue-cert-label">{certLabel(o)}</span>
                          {#if certRole(o)}<span class="role" data-testid="issue-cert-role">{certRole(o)}</span>{/if}
                        </span>
                        <span class="meta">
                          <span class="val" data-testid="issue-cert-line">{certLine(o, issues.at)}</span>
                          {#if o.severe}<span class="sevtag" data-testid="issue-cert-severe">{t('issue.cert_expiring.severe')}</span>{/if}
                          <span class="bar" class:bad={o.severe} style:--w={certLeft(o, it.within_ms ?? 0, issues.at)} aria-hidden="true"><i></i></span>
                        </span>
                      </li>
                    {:else}
                    <li class:wide={it.kind === 'group_stuck' || it.kind === 'members_unbalanced' || it.kind === 'producer_silent' || it.kind === 'future_timestamp' || (it.kind === 'retention_risk' && !!retentionLine(o)) || ((it.kind === 'growing_lag' || it.kind === 'group_late' || it.kind === 'stopped_with_lag' || it.kind === 'retention_risk') && !!o.trend) || (it.kind === 'rule_crossed' && !!it.rule?.vs)}>
                      {#if it.kind === 'controller_lost'}
                        <!-- a controller has no screen: its name, and since when it is silent -->
                        <span class="obj" data-testid="issue-controller">{o.name}</span>
                      {:else if it.kind === 'collection_partial'}
                        <!-- an error, not an object: what could not be read, the text of the broker in the bubble -->
                        <span class="obj" use:tip={o.name} data-testid="issue-partial-line">{partialLabel(o.name)}</span>
                      {:else}
                      <a class="obj" href={itemLink(it, o.name)} use:tip={o.name} onclick={(e) => openItem(e, it, o.name)}>{it.kind.startsWith('disk') || it.kind === 'agent_silent' || it.kind === 'request_threads_saturated' || it.kind === 'network_threads_saturated' || it.kind === 'broker_mute' || (it.kind === 'rule_crossed' && ruleScope(it) === 'broker') ? t('broker.title', { id: o.name }) : o.name}</a>
                      {/if}
                      {#if it.kind === 'controller_lost'}
                        {#if o.since}<span class="val" data-testid="issue-controller-since">{t('issue.controller_lost.line', { at: timeOfDay(o.since) })}</span>{/if}
                      {:else if it.kind === 'rule_crossed'}
                        {@const rel = relativeReading(it, o)}
                        {#if rel}
                          <span class="val" data-testid="issue-reading" data-relative><b>{rel.value}</b>{#if rel.slice}{' '}<span data-testid="issue-reading-window" title={windowHelp('slice')}>{rel.slice}</span>{/if} {rel.against}</span>
                          <span class="meter" aria-hidden="true" style:--w={rel.share}></span>
                        {:else if o.reading !== undefined}<span class="val" data-testid="issue-reading">{ruleReading(it, o.reading)}</span>
                        {:else if it.rule?.vs}<span class="val muted" data-testid="issue-awaiting">{t('rule.rel.awaiting')}</span>{/if}
                      {:else if it.kind === 'producer_silent'}
                        <span class="val" data-testid="issue-silent-line">{t('issue.producer_silent.line', { d: duration(o.value ?? 0), silence: duration(o.silence_ms ?? 0), rate: rate(o.reading ?? 0) })}</span>
                      {:else if it.kind === 'future_timestamp'}
                        <span class="val" data-testid="issue-future-line">{futureLine(o)}</span>
                      {:else if it.kind === 'group_rebalancing'}
                        <span class="val" data-testid="issue-rebalance-line">{rebalanceLine(o)}</span>
                        <span class="meter" aria-hidden="true" style:--w={(o.value ?? 0) / scale(it)}></span>
                      {:else if it.kind === 'retention_risk' && retentionLine(o)}
                        <span class="val" data-testid="issue-retention-line">{retentionLine(o)}</span>
                      {:else if it.kind === 'group_stuck'}
                        <span class="val" data-testid="issue-stuck-line">{stuckLine(o, issues.at)}</span>
                        <span class="meter" aria-hidden="true" style:--w={(o.value ?? 0) / scale(it)}></span>
                      {:else if it.kind === 'members_unbalanced'}
                        <span class="val" data-testid="issue-unbalanced-line">{unbalancedLine(o)}</span>
                      {:else if it.kind === 'stopped_with_lag' && o.verdict}
                        <span class="val"><span class="vtag" data-testid="issue-verdict" data-verdict={o.verdict}>{tk(kindKey(o.verdict), {}, o.verdict)}</span>{o.value !== undefined ? ` · ${itemValue(it, o.value)}` : ''}</span>
                        <span class="meter" aria-hidden="true" style:--w={(o.value ?? 0) / scale(it)}></span>
                      {:else if o.value !== undefined}
                        <span class="val">{itemValue(it, o.value)}</span>
                        {#if itemUnit(it) !== 'hours'}<span class="meter" aria-hidden="true" style:--w={o.value / scale(it)}></span>{/if}
                      {/if}
                      {#if (it.kind === 'growing_lag' || it.kind === 'group_late' || it.kind === 'stopped_with_lag' || it.kind === 'retention_risk') && lagLine(o, issues.at)}
                        <span class="val lagline" data-testid="issue-lag-line" data-trend={o.trend}>{lagLine(o, issues.at)}</span>
                      {/if}
                    </li>
                    {/if}
                  {/each}
                </ol>
                {#if it.total > it.items.length}<p class="more">{tn('issue.others', it.total - it.items.length)}</p>{/if}
              {/if}
              {#if it.kind === 'move_paused'}<a href={keep(`${base}/moves`)} data-testid="issue-move-link">{t('issue.move_paused.link')}</a>{/if}
              {#if it.kind === 'replay_paused'}<a href={keep(`${base}/replays`)} data-testid="issue-replay-link">{t('issue.replay_paused.link')}</a>{/if}
              {#if it.detail}<p class="trace mono" data-testid="issue-detail">{it.detail}</p>{/if}
              {#if it.kind === 'leaders_not_preferred' && canElect}<a href={keep(base, { act: 'leaders' })} data-testid="issue-leaders-link">{t('issue.leaders_not_preferred.link')}</a>{/if}
              {#if it.kind === 'broker_lost' && it.departure?.how === 'clean' && canElect && it.subject}<a href={keep(`${base}/operations`, { declare: '1', kind: 'rolling_restart', unit: 'broker', brokers: it.subject })} data-testid="issue-declare-link"><Icon name="move" size={14} /> {t('issue.broker_lost.declare')} ↗</a>{/if}
              {#if it.kind === 'registry_unreachable'}<a href={keep(`${base}/schemas`)} data-testid="issue-registry-link">{t('issue.registry_unreachable.link')}</a>{/if}
              {#if it.kind === 'connector_failed' || it.kind === 'connect_unreachable' || it.kind === 'connector_dlq' || it.kind === 'connect_worker_unusable' || it.kind === 'connect_tasks_unassigned'}<a href={keep(`${base}/connect`, connectTarget(it))} data-testid="issue-connect-link">{t(`issue.${it.kind}.link`)}</a>{/if}
              {#if it.kind === 'connector_failed' && canElect}<a href={keep(`${base}/connect`, { ...connectTarget(it), gesture: 'restart_failed' })} data-testid="issue-connect-restart">{t('issue.connector_failed.restart')} ↗</a>{/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if scoped}
    <p class="muted" data-testid="issues-own-none">{t('issue.scoped.none')}</p>
  {:else}
    <ul class="checked" data-testid="all-good">
      <li><Icon name="check" size={15} />{tn('empty.brokers', c.brokers)}</li>
      <li><Icon name="check" size={15} />{tn('empty.partitions', c.partitions)}</li>
      <li><Icon name="check" size={15} />{t('empty.exposure')}</li>
      <li><Icon name="check" size={15} />{t('empty.groups')}</li>
      <li><Icon name="check" size={15} />{t('empty.disks')}</li>
    </ul>
  {/if}
  {#if scoped && scoped.others > 0}
    <p class="muted"><a href={scoped.href} data-testid="issues-others">{tn('issue.scoped.others', scoped.others)} ↗</a></p>
  {/if}
</section>

<style>
  .issues {
    display: flex;
    flex-direction: column;
    width: 100%;
    max-height: var(--panel-max, none);
    overflow: hidden;
  }
  .verdict {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border-bottom: 1px solid var(--border);
    transition: background-color 320ms var(--ease);
  }
  .mark {
    display: inline-flex;
    flex: none;
  }
  .words {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .words strong {
    font-size: var(--t3);
    font-weight: 600;
    line-height: 1.25;
  }
  .words span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .verdict.good .mark,
  .verdict.calm .mark {
    color: var(--ok);
  }
  .verdict.calm .mark.watch {
    color: var(--warn);
  }
  .verdict.severe {
    background: var(--bad);
    color: var(--on-bad);
  }
  .verdict.severe .words span {
    color: inherit;
    opacity: 0.88;
  }
  .figures {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr)) auto;
    gap: var(--s2);
    align-items: start;
    padding: var(--s2) var(--s3);
    border-bottom: 1px solid var(--border);
  }
  .figure.bad b {
    color: var(--bad-ink);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  h2 {
    margin: 0;
    padding: var(--s2) var(--s3) var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
    letter-spacing: 0.02em;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0 var(--s1) var(--s1);
    overflow-y: auto;
    min-height: 0;
  }
  .line {
    display: flex;
    flex-wrap: wrap;
  }
  .line .issue {
    flex: 1 0 100%;
    min-width: 0;
  }
  /* Under the text, on one line: beside it, the narrow column folds a title on six lines. */
  .side {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-left: var(--s5);
    padding-left: var(--s2);
  }
  .ask {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .warm {
    display: contents;
  }
  .remedy {
    padding: 0 var(--s2) var(--s1);
    /* The column is 320 px (v34): a long label or a link of the team breaks inside the box instead of widening it. */
    min-width: 0;
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .remedy :global(.remed) {
    min-width: 0;
    max-width: 100%;
  }
  .issue {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: var(--s2);
    align-items: start;
    width: 100%;
    text-align: left;
    padding: var(--s1) var(--s2);
    margin-top: var(--s1);
    border: 1px solid transparent;
    border-radius: var(--r1);
    background: none;
    box-shadow: none;
    transition:
      background-color var(--fast) var(--ease),
      border-color var(--fast) var(--ease);
  }
  .issue:hover {
    background: var(--layer);
    border-color: transparent;
  }
  .issue:active {
    transform: none;
  }
  .linkedline {
    margin: var(--s1) 0 var(--s1) var(--s5);
    font-size: var(--t1);
    color: var(--muted);
  }
  .issue.selected {
    background: var(--layer);
    border-color: var(--border-strong);
  }
  .sev {
    display: inline-flex;
    margin-top: var(--s1);
  }
  .severe .sev {
    color: var(--bad);
  }
  .warn .sev {
    color: var(--warn);
  }
  .info .sev {
    color: var(--muted);
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .title {
    font-weight: 500;
    line-height: 1.3;
  }
  .severe .title {
    font-weight: 600;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    font-size: var(--t1);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .facts span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 100%;
  }
  /* A sentence of two dates, which the maquette gives whole. */
  .facts.wrap span {
    white-space: normal;
  }
  .facts .severe {
    color: var(--bad-ink);
    font-weight: 500;
  }
  .facts .warn {
    color: var(--warn-ink);
  }
  .chev {
    display: inline-flex;
    margin-top: var(--s1);
    color: var(--muted);
    transition: transform var(--slow) var(--ease);
  }
  .chev.open {
    transform: rotate(90deg);
  }
  .detail {
    padding: var(--s1) var(--s2) var(--s2) var(--s5);
    font-size: var(--t1);
  }
  .fenced-line {
    margin: 0 0 var(--s1);
    line-height: 1.35;
  }
  .help {
    margin: 0 0 var(--s1);
    color: var(--muted);
    line-height: 1.35;
  }
  .trace,
  .rule {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    line-height: 1.35;
    overflow-wrap: anywhere;
  }
  .objects {
    list-style: none;
    margin: 0;
    padding: 0;
    isolation: isolate;
  }
  .objects li {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    column-gap: var(--s2);
    align-items: baseline;
    padding: 0 var(--s1);
  }
  /* A stuck group: its line (since when, partitions frozen, lag) goes under its name, which it would crowd out. */
  .objects li.wide {
    grid-template-columns: minmax(0, 1fr);
  }
  .objects li.wide .val {
    white-space: normal;
  }
  .obj {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .val {
    color: var(--muted);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .val b,
  .vtag {
    color: var(--text);
  }
  /* The share of each object, behind its line. */
  .meter {
    position: absolute;
    inset: 0;
    z-index: -1;
    border-radius: var(--r1);
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--layer);
  }
  /* A certificate: its drawing, its name (and the certificate of the chain that ends first), then its date and its bar. */
  .objects li.cert {
    grid-template-columns: auto minmax(0, 1fr);
    align-items: start;
    column-gap: var(--s1);
    row-gap: 0;
    padding: var(--s1) var(--s1);
  }
  .what {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .role {
    color: var(--muted);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .meta {
    grid-column: 2;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .sevtag {
    font-size: var(--t1);
    font-weight: 600;
    color: var(--bad-ink);
  }
  /* The days left over the warning period: full at its start, empty at the end. */
  .bar {
    display: inline-block;
    width: 5.5rem;
    height: 6px;
    border-radius: 0;
    background: var(--layer);
    border: 1px solid var(--border);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    width: calc(var(--w) * 100%);
    background: var(--warn);
  }
  .bar.bad i {
    background: var(--bad);
  }
  .more {
    margin: var(--s1) 0 0;
    color: var(--muted);
  }
  .checked {
    padding: var(--s2) var(--s3) var(--s3);
    display: grid;
    gap: var(--s1);
  }
  .checked li {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .checked :global(svg) {
    color: var(--ok);
  }
  .ops {
    list-style: none;
    margin: var(--s1) 0 var(--s1);
    padding: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
