<script lang="ts">
  // The problems of the cluster, on the right when no object is chosen: the totals that stop reads and writes, then one line
  // for each problem, the lesser ones folded under the severe; the one taken lights its brokers on the map and says its figures.
  import { untrack } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import JustBeforeCounts from '../../../components/JustBeforeCounts.svelte';
  import PhotoButton from '../../../components/compose/PhotoButton.svelte';
  import RemedyBox from '../../../components/remedy/RemedyBox.svelte';
  import type { Issues } from '../../../lib/api/home';
  import { tip } from '../../../lib/tip';
  import { certFull, certLabel, certLine, certRole, connectTarget, dated, factsBeyondItems, issueFacts, issueHelp, issueTitle } from '../../../lib/issues';
  import { count, DASH } from '../../../lib/groupSay';
  import { beforeObject } from '../../../lib/justBefore';
  import { held } from '../../../lib/boldNames';
  import { sinceClock, timeOfDay } from '../../../lib/format';
  import { ruleCondition } from '../../../lib/rules';
  import { constat, type Constat } from '../../../lib/incidentCopy';
  import { issuePhoto } from '../../../lib/photo';
  import { t, tn, tnk, type Key } from '../../../lib/i18n';
  import type { PlaceProps } from '../screen';
  import { keptConstats } from './constats';
  import Operations from './Operations.svelte';
  import ProblemItems from './ProblemItems.svelte';

  import { gesturesOpen, wholeCluster } from './top';
  interface Props { issues: Issues | null; selected: string | null; keep: PlaceProps['keep']; base: string; cluster: string; past: boolean; canElect: boolean; onselect: (id: string | null) => void }
  let { issues, selected, keep, base, cluster, past, canElect, onselect }: Props = $props();

  // The problems whose « what to do » is unfolded.
  let asked = $state<Record<string, boolean>>({});
  // « Just before » is read when opened, never for each line.
  let before = $state<Record<string, boolean>>({});
  // Their title or their facts already give the time.
  const timed = ['broker_fenced', 'broker_mute', 'cert_expiring', 'cluster_changed', 'storage_failed'];
  const connect = ['connector_failed', 'connect_unreachable', 'connector_dlq', 'connect_worker_unusable', 'connect_tasks_unassigned'];
  const items = $derived(issues?.items ?? []);
  const of = (s: string) => items.filter((i) => i.severity === s).length;
  const severe = $derived(items.filter((i) => i.severity === 'severe'));
  const lesser = $derived(items.filter((i) => i.severity !== 'severe'));
  /** The text to copy of a problem; its chronicle is read at the first gesture on its button, not when the list is drawn. */
  const constats = keptConstats((now: () => (typeof items)[number], it): Constat =>
    constat(() => cluster, { kind: it.kind, subject: it.subject, items: it.items, total: it.total, since: dated(it) ? it.since : undefined }, () => ({
      severity: now().severity,
      title: issueTitle(now(), issues?.at),
      facts: issueFacts(now()).map((f) => f.text),
      at: issues?.at ?? 0,
    }), { id: () => it.id, past: () => past }));
  // The date is part of what is kept at a past one only: live, it moves at each reading.
  const constatOf = (it: (typeof items)[number]) => constats([cluster, past ? (issues?.at ?? 0) : 0], it, () => items);
  // A problem that coincides with a root (not caused by it): its root, found from what the roots say they are linked to.
  const rootOf = (it: (typeof items)[number]) => items.find((r) => r.linked?.some((l) => l.id === it.id));
  // It keeps its mark when its root goes: the list remembers the last root it saw for it.
  let seenRoot = $state<Record<string, { id: string; title: string }>>({});
  $effect(() => {
    for (const it of items) {
      const r = rootOf(it);
      if (r && untrack(() => seenRoot[it.id]?.id !== r.id)) seenRoot[it.id] = { id: r.id, title: issueTitle(r) };
    }
  });
  const linkedOf = (it: (typeof items)[number]) => (it.linked ?? []).map((l) => items.find((x) => x.id === l.id)).filter((x) => x !== undefined);
  // Before the first reading the counts say nothing.
  const counts = $derived(issues && issues.reading !== false ? issues.counts : null);
  const totals = $derived([
    { id: 'offline', label: t('panel.offline'), n: counts?.offline },
    { id: 'under-min', label: t('panel.underMin'), n: counts?.under_min_isr },
  ]);
</script>

{#snippet lines(list: typeof items)}
  {#each list as i (i.id)}
    <button type="button" class={i.severity} aria-pressed={selected === i.id} aria-expanded={selected === i.id} data-testid={`issue-${i.kind}`} data-issue={i.id} onclick={() => onselect(selected === i.id ? null : i.id)} use:tip={issueHelp(i)}>{held(issueTitle(i))}</button>
    {@const root = rootOf(i)}
    {#if root}
      <p data-testid="issue-linked-mark" data-root={root.id}>{t('issue.linked.mark', { root: issueTitle(root) })} <a href={keep(base, { focus: root.id })} title={t('al.link.root')} aria-label={t('al.link.root')} data-testid="issue-linked-root">↗</a></p>
    {:else if seenRoot[i.id]}
      <p data-testid="issue-linked-was" data-root={seenRoot[i.id].id}>{t('issue.linked.was', { root: seenRoot[i.id].title })}</p>
    {:else if linkedOf(i).length}
      <p data-testid="issue-linked-list">{tn('issue.linked.root', linkedOf(i).length)}{t('al.colon')}{linkedOf(i).map((x) => issueTitle(x)).join(', ')}</p>
    {/if}
    {#if selected === i.id}
      {#if i.kind === 'broker_fenced' && i.since}<p data-testid="issue-fenced-line" use:tip={issueHelp(i)}>{t('issue.broker_fenced.line', { id: i.subject ?? '', at: timeOfDay(i.since) })}</p>{/if}
      {#each factsBeyondItems(i) as f (f.text)}<p use:tip={f.title}>{f.text}</p>{/each}
      {#if i.since && issues && !timed.includes(i.kind)}<p data-testid="issue-since">{t('issue.since', { at: sinceClock(i.since, issues.at) })}</p>{/if}
      {#if i.kind === 'rule_crossed'}<p class="mono" data-testid="issue-rule">{i.subject} · {ruleCondition(i)}</p>{/if}
      {#if i.kind === 'cert_expiring' && issues}
        <!-- One line for each certificate, or group of targets that end together: what it is, its end, whether it is to be dealt with. -->
        <ul>
          {#each i.items ?? [] as o (`${o.source}/${o.for ?? ''}/${o.name}`)}
            <li data-testid="issue-cert" data-source={o.source} data-expired={o.expired ? 'true' : undefined}>
              <CurveIcon name="certificate" size={15} testid="issue-cert-icon" />
              <b use:tip={certFull(o)} data-testid="issue-cert-label">{certLabel(o)}</b>
              {#if certRole(o)}<span data-testid="issue-cert-role">{certRole(o)}</span>{/if}
              <span data-testid="issue-cert-line">{certLine(o, issues.at)}</span>
              {#if o.severe}<strong data-testid="issue-cert-severe">{t('issue.cert_expiring.severe')}</strong>{/if}
            </li>
          {/each}
        </ul>
      {:else if i.items?.length && issues}<ProblemItems issue={i} at={issues.at} {base} {keep} />{/if}
      {#if i.detail}<p class="mono" data-testid="issue-detail">{i.detail}</p>{/if}
      <!-- Where the problem is dealt with. -->
      <div class="links">
        {#if i.kind === 'move_paused'}<a href={keep(`${base}/moves`)} data-testid="issue-move-link">{t('issue.move_paused.link')}</a>{/if}
        {#if i.kind === 'replay_paused'}<a href={keep(`${base}/replays`)} data-testid="issue-replay-link">{t('issue.replay_paused.link')}</a>{/if}
        {#if i.kind === 'leaders_not_preferred' && gesturesOpen(canElect, wholeCluster(issues?.items ?? []).quorum)}<a href={keep(base, { act: 'leaders' })} data-testid="issue-leaders-link">{t('issue.leaders_not_preferred.link')}</a>{/if}
        {#if i.kind === 'broker_lost' && i.departure?.how === 'clean' && canElect && i.subject}<a href={keep(`${base}/operations`, { declare: '1', kind: 'rolling_restart', unit: 'broker', brokers: i.subject })} data-testid="issue-declare-link">{t('issue.broker_lost.declare')} ↗</a>{/if}
        {#if i.kind === 'registry_unreachable'}<a href={keep(`${base}/schemas`)} data-testid="issue-registry-link">{t('issue.registry_unreachable.link')}</a>{/if}
        {#if connect.includes(i.kind)}<a href={keep(`${base}/connect`, connectTarget(i))} data-testid="issue-connect-link">{t(`issue.${i.kind}.link` as Key)}</a>{/if}
        {#if i.kind === 'connector_failed' && canElect}<a href={keep(`${base}/connect`, { ...connectTarget(i), gesture: 'restart_failed' })} data-testid="issue-connect-restart">{t('issue.connector_failed.restart')} ↗</a>{/if}
      </div>
      <div class="gestures">
        <button type="button" class="ask" aria-expanded={!!asked[i.id]} data-testid="issue-ask" data-issue={i.id} onclick={() => (asked[i.id] = !asked[i.id])}>{t('remedy.open')}</button>
        {#if dated(i)}<button type="button" class="ask" aria-expanded={!!before[i.id]} data-testid="issue-before" data-issue={i.id} onclick={() => (before[i.id] = !before[i.id])}>{t('before.title')}</button>{/if}
        {#if issues}
          <span role="presentation" onpointerenter={() => constatOf(i).warm()} onfocusin={() => constatOf(i).warm()}>
            <PhotoButton photo={() => issuePhoto(i, cluster, issues.at)} title={issueTitle(i, issues.at)} copy={() => constatOf(i).copy()} testid="issue-photo" />
          </span>
        {/if}
      </div>
      {#if before[i.id] && dated(i)}
        {@const about = beforeObject(i.kind, i.subject, i.items, i.total)}
        <JustBeforeCounts {cluster} kind={about.kind} name={about.name} before={i.since as number} />
      {/if}
      {#if asked[i.id]}<div class="remedy"><RemedyBox issue={i} {cluster} {base} {past} /></div>{/if}
    {/if}
  {/each}
{/snippet}

<div class="problems" data-testid="issues-panel">
  <h4>{t('pb.problems', { bad: of('severe'), warn: of('warn') })}</h4>
  <dl>
    {#each totals as x (x.id)}
      <div data-testid={`issues-total-${x.id}`} class:bad={!!x.n}><dt>{x.label}</dt><dd>{x.n === undefined ? DASH : count(x.n)}</dd></div>
    {/each}
  </dl>
  {@render lines(severe)}
  {#if severe.length && lesser.length}
    <details open={lesser.some((i) => i.id === selected)}>
      <summary data-testid="issues-lesser">{tnk('pb.lesser', lesser.length, { n: lesser.length })}</summary>
      {@render lines(lesser)}
    </details>
  {:else}
    {@render lines(lesser)}
  {/if}
  <Operations operations={issues?.operations ?? []} {base} {keep} />
</div>

<style>
  h4 {
    margin: 0 0 var(--s2);
  }
  .gestures {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }
  dl {
    display: flex;
    gap: var(--s4);
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  dl div {
    display: flex;
    flex-direction: column-reverse;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-weight: 700;
  }
  .bad dd {
    color: var(--bad-ink);
  }
  summary {
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
  }
  button {
    display: block;
    width: 100%;
    padding: var(--s1) var(--s2);
    border: 0;
    border-left: 3px solid var(--border-strong);
    background: none;
    text-align: left;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--text);
    cursor: pointer;
  }
  button.severe {
    border-left-color: var(--bad);
  }
  button.warn {
    border-left-color: var(--warn);
  }
  button[aria-pressed='true'] {
    font-weight: 600;
  }
  ul {
    margin: var(--s1) 0 var(--s1) var(--s3);
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    margin-bottom: var(--s1);
    overflow-wrap: anywhere;
  }
  li span {
    display: block;
    color: var(--muted);
  }
  li strong {
    color: var(--bad-ink);
  }
  .links {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin: 0 0 var(--s1) var(--s3);
    font-size: var(--t2);
  }
  p.mono {
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  .ask[data-testid='issue-before'] {
    width: auto;
  }
  button.ask {
    border: 0;
    color: var(--accent);
  }
  .remedy {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  p {
    margin: var(--s1) 0 var(--s1) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
