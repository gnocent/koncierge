<script lang="ts">
  // One line of a panel of points of attention (by horizon, by cluster): the pictogram of the cause, the full sentence, the short
  // error and the time of a cluster that cannot be seen, the shortcut to the tab of arrival and « Que faire ? » on the same point.
  import type { FleetAction } from '../../lib/api';
  import { actionHref, actionTitle, arrival, lineTarget } from '../../lib/fleet';
  import { causePicto } from '../../lib/fleetHorizon';
  import { dateTime } from '../../lib/format';
  import { failureLabel, issueFacts } from '../../lib/issues';
  import { t, type Key } from '../../lib/i18n';
  import type { Issue } from '../../lib/api';
  import CurveIcon from '../CurveIcon.svelte';
  import GoMark from './GoMark.svelte';

  let { action: a, error, prefix = 'fleet-horizon', showCluster = true, card = false }: { action: FleetAction; error?: string; /** Start of the test ids: `<prefix>-line`, `-picto`, `-todo`. */ prefix?: string; /** The chip of the cluster, useless under the heading of its group. */ showCluster?: boolean; /** Drawn as a card: a bar of its level on the left, the level in small capitals, the title in bold, a short detail. */ card?: boolean } = $props();
  const unseen = $derived(a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed' || a.kind === 'cluster_never');
  /** The name of the shortcut, which holds only a pictogram: the text of its bubble. */
  const jumpLabel = $derived(t('fleet.goto', { tab: t(arrival(lineTarget(a.cluster, a).path).tab), cluster: a.cluster_name }));
  const detail = $derived(unseen ? '' : issueFacts(a as unknown as Issue).slice(0, 1).map((f) => f.text).join(' · '));
</script>

{#if card}
  <li class="card" data-testid={`${prefix}-line`} data-cluster={a.cluster} data-level={a.level} data-kind={a.kind}>
    <span class="ic"><CurveIcon name={causePicto(a.kind)} size={22} testid={`${prefix}-picto`} /></span>
    <div class="tx">
      <span class="lv">{t(`fleet.level.${a.level}` as Key)}</span>
      <p class="ph">{actionTitle(a)}</p>
    </div>
    <div class="ft">
      <span class="dt muted">
        {#if error}{failureLabel(error)}{:else if a.last_contact && unseen}{t('fleet.horizon.since', { at: dateTime(a.last_contact) })}{:else}{detail}{/if}
      </span>
      <a class="jump" href={actionHref(a)} aria-label={jumpLabel}><GoMark cluster={a.cluster} path={lineTarget(a.cluster, a).path} /></a>
      <a class="todo btn-ask" href={actionHref(a)} data-testid={`${prefix}-todo`}><CurveIcon name="brain" size={14} testid={`${prefix}-todo-picto`} />{t('fleet.horizon.todo')}</a>
    </div>
  </li>
{:else}
<li data-testid={`${prefix}-line`} data-cluster={a.cluster} data-level={a.level} data-kind={a.kind}>
  <CurveIcon name={causePicto(a.kind)} size={26} testid={`${prefix}-picto`} />
  <div class="body">
    <p class="ph">{actionTitle(a)}</p>
    {#if error}<p class="dt muted">{failureLabel(error)}</p>{/if}
    {#if a.last_contact && (a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed')}<p class="dt muted">{t('fleet.horizon.since', { at: dateTime(a.last_contact) })}</p>{/if}
    <div class="meta">
      {#if showCluster}<span class="chip"><span class="dot" aria-hidden="true"></span>{a.cluster_name}</span>{/if}
      <a class="jump" href={actionHref(a)} aria-label={jumpLabel}><GoMark cluster={a.cluster} path={lineTarget(a.cluster, a).path} /></a>
      <a class="todo" href={actionHref(a)} data-testid={`${prefix}-todo`}><CurveIcon name="brain" size={14} testid={`${prefix}-todo-picto`} />{t('fleet.horizon.todo')}</a>
    </div>
  </div>
</li>
{/if}

<style>
  li {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
  }
  .body {
    min-width: 0;
    flex: 1;
  }
  p {
    margin: 0;
  }
  .ph {
    overflow-wrap: anywhere;
  }
  .dt {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s1);
    border-radius: 999px;
    box-shadow: inset 0 0 0 1px var(--border-strong);
    overflow-wrap: anywhere;
  }
  .dot {
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
    background: var(--accent);
  }
  .todo {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  /* The card of the panel by cluster: the bar on the left says the level (solid for a high one, dotted for one to come). */
  .card {
    --c: color-mix(in srgb, var(--accent) 40%, var(--muted));
    display: grid;
    grid-template-columns: 34px minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    padding: var(--s2) var(--s3) var(--s2) var(--s2);
    border-radius: var(--r2);
    background: var(--glass-hi);
    border: 1px solid var(--border);
    border-left: 3px solid var(--c);
    box-shadow: inset 0 1px 0 var(--hairline);
  }
  .card[data-level='severe'] {
    --c: var(--bad);
  }
  .card[data-level='warn'] {
    --c: var(--warn);
  }
  .card[data-level='upcoming'] {
    --c: var(--series-7);
    border-left-style: dotted;
  }
  .ic {
    width: 34px;
    height: 34px;
    border-radius: var(--r2);
    display: grid;
    place-items: center;
    background: color-mix(in srgb, var(--c) 10%, var(--surface));
    border: 1px solid color-mix(in srgb, var(--c) 22%, var(--border));
  }
  .tx {
    align-self: center;
    min-width: 0;
  }
  .lv {
    display: block;
    font-size: var(--t1);
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--c);
  }
  .card[data-level='severe'] .lv {
    color: var(--bad-ink);
  }
  .card[data-level='warn'] .lv {
    color: var(--warn-ink);
  }
  .card .ph {
    font-weight: 600;
    line-height: 1.3;
  }
  .ft {
    grid-column: 2;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .ft .dt {
    flex: 1 1 100%;
    min-width: 0;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .ft .jump {
    margin-left: auto;
  }
  .btn-ask {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--accent-soft);
    color: var(--accent);
    font-size: var(--t1);
    font-weight: 500;
    white-space: nowrap;
    flex: none;
  }
</style>
