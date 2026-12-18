<script lang="ts">
  // One cluster of the home screen of the fleet: the link that opens it, its environment, its state, and its problems by level.
  // The levels are the counts of the server (high, medium, low, and the risks to come apart): nothing is added up here.
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import FleetLines from './FleetLines.svelte';
  import type { FleetBlock as Body, FleetItem } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { fleetView } from '../../lib/fleetView.svelte';
  import { clusterLevel, isUnseen } from '../../lib/fleet';
  import { dateTime } from '../../lib/format';
  import { failureLabel } from '../../lib/issues';
  import { href, enc, router } from '../../lib/router.svelte';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { c, body }: { c: FleetItem; body?: Body } = $props();

  // The detail is in the column on the right: the address says which cluster it shows.
  const open = $derived(fleetView.opened === c.id);
  const toggle = () => router.set({ cluster: open ? null : c.id });
  const env = $derived(c.environment || 'none');
  // The pastilles say a count in words ("2 élevés"), and only the levels that have one; none at all says there is nothing to report.
  const levels = $derived(
    (
      [
        { level: 'severe', n: c.counts.severe },
        { level: 'warn', n: c.counts.warn },
        { level: 'info', n: c.counts.info },
        { level: 'upcoming', n: c.counts.upcoming },
      ] as const
    ).filter((l) => l.n > 0),
  );
  const quiet = $derived(c.counts.severe + c.counts.warn === 0);
  // The pass that makes the memo fails: what is shown is the state of its date, not of now, and it has no colour to mislead.
  const stale = $derived(!!c.failing_since && c.state !== 'failed');
</script>

<!-- A click in the block, outside its link and its buttons, opens its detail as the head does. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<article class="fleet-block" class:open class:unseen={isUnseen(c)} class:never={c.state === 'never'} data-testid={`fleet-block-${c.id}`} data-state={c.state} data-level={clusterLevel(c).niveau} data-env={env} onclick={(e) => !(e.target as HTMLElement).closest('a, button') && toggle()}>
  <div class="head">
    <button type="button" class="card cluster rise" aria-expanded={open} onclick={toggle} data-testid={`fleet-detail-toggle-${c.id}`}>
      <span class="ico"><Icon name="cluster" size={22} /></span>
      <span class="text">
        <span class="name" use:tip={c.name}>{c.name}</span>
        <span class="idl">
          <span class="id mono muted" use:tip={c.id}>{c.id}</span>
          {#if body?.summary.version}<span class="muted ver" data-testid={`fleet-version-${c.id}`}>{t('fleet.version', { v: body.summary.version })}</span>{/if}
        </span>
      </span>
      <!-- The badges sit one under the other and small, so that the name keeps the width. -->
      {#if c.sim || c.state === 'failed' || !clusters.byId(c.id)?.actions}
        <span class="badges">
          {#if c.sim}<span class="badge">{t('home.sim')}</span>{/if}
          {#if c.state === 'failed'}<span class="badge" data-testid={`cluster-failed-${c.id}`}>{t('home.failed')}</span>{/if}
          {#if !clusters.byId(c.id)?.actions}<span class="badge" data-testid={`cluster-readonly-${c.id}`}>{t('cluster.readonly')}</span>{/if}
        </span>
      {/if}
    </button>
    {#if c.state !== 'unreachable' && c.state !== 'never'}
      <a class="btn enter" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-enter-${c.id}`}>{t('fleet.enter')}</a>
    {/if}
  </div>
  <div class="meta">
    <span class="env" data-testid={`fleet-env-${c.id}`}>{t(`home.environment.${env}` as Key)}</span>
    {#if stale}<span class="badge memo-stale" data-testid={`fleet-memo-stale-${c.id}`}><CurveIcon name="hourglass" size={12} testid="fleet-memo-stale-picto" /> {t('fleet.memoStale', { at: dateTime(c.memo_at) })}</span>{/if}
    {#if c.state === 'ok'}
      <span class="pills" class:stale data-testid={`fleet-pills-${c.id}`}>
        {#each levels as l (l.level)}
          <span class="pill" data-level={l.level} data-n={l.n} data-testid={`fleet-pill-${c.id}-${l.level}`}><i style:width={`${Math.min(28, 6 + l.n * 5)}px`}></i>{tn(`fleet.pill.${l.level}` as PluralKey, l.n)}</span>
        {/each}
        {#if quiet}<span class="pill quiet" data-testid={`fleet-pill-none-${c.id}`}>{t('fleet.pill.none')}</span>{/if}
      </span>
      {#if c.partial}<span class="badge" data-testid={`fleet-partial-${c.id}`}>{t('fleet.partial')}</span>{/if}
    {:else}
      <span class="state" data-testid={`fleet-state-${c.id}`}>{t(`fleet.state.${c.state}` as Key)}</span>
    {/if}
  </div>
  {#if c.state === 'unreachable' || c.state === 'never'}
    <!-- Not read: no pastille of risk, since nothing is known. The cause in words, the last contact when there was one, and the cluster opens all the same. -->
    <div class="cause" data-testid={`fleet-cause-${c.id}`}>
      <p><CurveIcon name="caution" size={14} testid="fleet-cause-picto" /> {t(`fleet.cause.${c.state}` as Key)} {c.error ? failureLabel(c.error) : ''}</p>
      <p class="muted when">
        {#if c.state === 'unreachable' && c.last_contact}<span data-testid={`fleet-last-contact-${c.id}`}>{t('fleet.lastContact', { at: dateTime(c.last_contact) })}</span>{/if}
        {#if c.attempt_at}<span data-testid={`fleet-last-attempt-${c.id}`}>{t('fleet.lastAttempt', { at: dateTime(c.attempt_at) })}</span>{/if}
      </p>
      <a href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-open-${c.id}`}>{t('fleet.openAnyway')}</a>
    </div>
  {:else if c.state === 'failed'}
    <div class="cause" data-testid={`fleet-cause-${c.id}`}><p>{t('fleet.cause.failed')}</p></div>
  {/if}
  {#if body}<FleetLines {c} {body} />{/if}
</article>

<style>
  .fleet-block {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .unseen .cluster {
    border-style: dashed;
    background-image: repeating-linear-gradient(135deg, transparent 0 7px, color-mix(in srgb, var(--muted) 10%, transparent) 7px 8px);
  }
  .head {
    display: flex;
    align-items: stretch;
    gap: var(--s1);
  }
  .enter {
    flex: none;
    align-self: center;
    white-space: nowrap;
  }
  .cluster {
    flex: 1;
    min-width: 0;
    text-align: left;
    cursor: pointer;
    display: flex;
    align-items: center;
    gap: var(--s3);
    color: var(--text);
    transition:
      transform var(--fast) var(--ease),
      border-color var(--fast) var(--ease);
  }
  .cluster:hover {
    text-decoration: none;
    transform: translateY(-2px);
    border-color: var(--accent);
  }
  .cluster .ico {
    width: 40px;
    height: 40px;
    flex: none;
    justify-content: center;
    border-radius: var(--r2);
    background: var(--accent-soft);
    box-shadow: inset 0 0 0 1px var(--accent-ring);
    margin: 0;
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1;
  }
  .name {
    font-weight: 600;
    font-size: var(--t3);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
    overflow-wrap: anywhere;
  }
  .id {
    max-width: 100%;
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .badges {
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: var(--s1);
    flex: none;
  }
  .badges .badge {
    font-size: var(--t1);
    padding: 0 var(--s1);
    white-space: nowrap;
  }
  .meta {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    padding: 0 var(--s1);
  }
  .env {
    font-size: var(--t1);
    color: var(--muted);
  }
  [data-env='production'] .env {
    color: var(--text);
    font-weight: 600;
  }
  .pills {
    display: inline-flex;
    gap: var(--s1);
    margin-left: auto;
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    text-align: center;
    font-size: var(--t1);
    font-weight: 600;
    background: var(--accent-soft);
    color: var(--text);
  }
  .pill[data-level='severe'] {
    background: color-mix(in srgb, var(--bad) 22%, transparent);
    color: var(--bad-ink);
  }
  .pill[data-level='warn'] {
    background: color-mix(in srgb, var(--warn) 24%, transparent);
    color: var(--warn-ink);
  }
  .pill[data-level='upcoming'] {
    background: transparent;
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }
  .pill.quiet {
    background: transparent;
    color: var(--ok-ink);
    font-weight: 500;
  }
  /* A memo that cannot be made again: no red, no orange, since what they say is not known to be true now. */
  .pills.stale {
    opacity: 0.6;
  }
  .pills.stale .pill {
    background: transparent;
    color: var(--muted);
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }
  .meta .badge {
    font-size: var(--t1);
    padding: 0 var(--s1);
    white-space: nowrap;
  }
  .memo-stale {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    color: var(--muted);
  }
  .idl {
    display: flex;
    gap: var(--s2);
    min-width: 0;
    flex-wrap: wrap; /* the version goes under the identifier when the column is narrow, so the identifier never shrinks to nothing */
    align-items: baseline;
  }
  .ver {
    flex: none;
    font-size: var(--t1);
  }
  .pill {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .pill i {
    display: block;
    height: 4px;
    border-radius: var(--r1);
    background: currentColor;
  }
  .state {
    margin-left: auto;
    font-size: var(--t1);
    color: var(--muted);
  }
  .cause {
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .cause p {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s1);
  }
</style>
