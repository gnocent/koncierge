<script lang="ts">
  // What depends on a broker (v31, lot A2): what its loss would do (potential), or what its absence did (real), for a broker that is
  // lost, silent, isolated, or back for less than a day. The server chooses the real mode when the broker is not there.
  // Read from the last capture and from the one before the departure: nothing is asked of the cluster.
  import { untrack } from 'svelte';
  import { api, type BrokerImpact, type ImpactMode } from '../lib/api';
  import { dateTime, num, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import Blocks, { type Choice } from './Blocks.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Info from './Info.svelte';
  import ViewSwitch, { type ViewItem } from './frame/ViewSwitch.svelte';
  import ImpactFlow from './physique/ImpactFlow.svelte';
  import { impactFlow } from '../lib/physique/impact';

  let { cluster, id, at }: { cluster: string; id: number; at: number | undefined } = $props();

  /** Groups drawn at most; the others are counted. */
  const GROUPS = 8;

  let asked = $state<ImpactMode | undefined>(undefined);
  const poll = new Poll();
  let impact = $state.raw<BrokerImpact | null>(null);

  $effect(() => {
    const [c, b, d, m] = [cluster, id, at, asked];
    untrack(() => {
      poll.start(async (signal) => {
        const r = await api.brokerImpact(c, b, m, d, signal);
        if (!signal.aborted) impact = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  // Another broker: the answer of the last one does not stay under its name.
  $effect(() => {
    void id;
    untrack(() => {
      impact = null;
      asked = undefined;
      seen = undefined;
    });
  });
  // Another date, or another state of the broker: the mode asked for is no longer the one that fits, the server chooses again.
  let seen: string | undefined;
  $effect(() => {
    void at;
    untrack(() => (asked = undefined));
  });
  $effect(() => {
    const s = impact?.state;
    untrack(() => {
      if (s === undefined) return;
      if (seen !== undefined && s !== seen) asked = undefined;
      seen = s;
    });
  });

  /** The flow is the first view; the list of v33 is the last one (`as=table`). */
  const asTable = $derived(router.query.get('as') === 'table');
  const views = $derived<ViewItem[]>([
    { id: 'flow', titre: t('phys.if.view.flow'), picto: 'flow', testid: 'impact-view-flow' },
    { id: 'table', titre: t('phys.if.view.table'), picto: 'queue', testid: 'impact-view-table' },
  ]);
  const flow = $derived(impact ? impactFlow(impact) : undefined);
  const mode = $derived(impact?.mode);
  const choices = $derived<Choice<ImpactMode>[]>((impact?.modes ?? ['potential']).map((m) => ({ value: m, text: t(`impact.mode.${m}` as Key) })));
  const groups = $derived(impact?.groups ?? []);
  const shown = $derived(groups.slice(0, GROUPS));
  const coordinates = $derived(groups.filter((g) => g.coordinator).length);
  const lagKnown = $derived(groups.every((g) => g.lag_known));
  const lagTotal = $derived(groups.reduce((n, g) => n + (g.lag_known ? g.lag : 0), 0));
  const lagMax = $derived(Math.max(1, ...groups.map((g) => (g.lag_known ? g.lag : 0))));
  const topicsOf = (pick: 'offline' | 'under_min_isr') => (impact?.topics ?? []).filter((x) => x[pick] > 0).length;
  const coordinated = $derived(impact?.coordinated ?? []);
  const taken = $derived(coordinated.filter((g) => g.moved));
  const takers = $derived([...new Set(taken.map((g) => g.now).filter((n) => n >= 0))].sort((a, b) => a - b));
  // The detail sentence of each figure: in the bubble of its tile, and kept in the page for a reader who does not hover.
  const notes = $derived.by(() => {
    if (!impact) return { leaders: '', under: '', offline: '', groups: '', coordinated: '' };
    const o = impact;
    return {
      leaders: t('impact.leaders.note'),
      under: o.under_min_isr ? t('impact.underMin.note', { n: num(topicsOf('under_min_isr')) }) : t('impact.underMin.none'),
      offline: o.offline ? t('impact.offline.note') : t('impact.offline.none'),
      groups: t('impact.groups.note', { n: num(coordinates), lag: `${lagKnown ? '' : t('impact.atLeast')}${num(lagTotal)}` }),
      coordinated: !coordinated.length
        ? t('impact.real.coordinated.none')
        : taken.length === coordinated.length
          ? t('impact.real.coordinated.all', { to: takers.join(', ') })
          : t('impact.real.coordinated.some', { n: num(coordinated.length - taken.length) }),
    };
  });
  const groupHref = (name: string) => href(`/c/${enc(cluster)}/g/${enc(name)}`, { at: router.query.get('at'), win: router.query.get('win') });
  const movesHref = $derived(href(`/c/${enc(cluster)}/moves`));
  const where = $derived(
    !impact
      ? ''
      : impact.mode === 'potential'
        ? t('impact.where.potential', { time: timeOfDay(impact.at, true) })
        : impact.before_missing || !impact.before
          ? t('impact.where.noBefore', { time: timeOfDay(impact.at, true) })
          : t('impact.where.real', { time: timeOfDay(impact.at, true), before: timeOfDay(impact.before, true) }),
  );
</script>

<section class="panel zone" data-anchor="impact" data-testid="broker-impact" data-mode={mode ?? ''} data-state={impact?.state ?? ''}>
  <header>
    <h2>{t('impact.title')}</h2>
    {#if impact && impact.modes.length > 1}
      <Blocks label={t('impact.title')} {choices} value={mode ?? null} onchange={(m) => (asked = m)} name="impact-mode" bare />
    {/if}
    {#if where}<span class="muted small" data-testid="impact-where">{where}</span>{/if}
    <Info text={t('impact.help')} />
  </header>
  {#if poll.status === 'failed' && !impact}
    <p class="failed" data-testid="impact-failed">
      {t('inside.failed', { msg: poll.message })}
      <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
    </p>
  {:else if !impact}
    <p class="muted loading">{t('common.loading')}</p>
  {:else}
    {#if impact.auto && (impact.state === 'lost' || impact.state === 'mute' || impact.state === 'isolated')}
      <p class="small" data-testid="impact-auto">{t(`impact.auto.${impact.state}` as Key, { since: impact.since ? dateTime(impact.since) : '—' })}</p>
    {/if}
    {#if impact.state === 'returned' && impact.returned}
      <p class="returned" data-testid="impact-returned">
        {t('impact.returned', { left: timeOfDay(impact.returned.left_at), joined: timeOfDay(impact.returned.joined_at), out: num(impact.returned.out_of_isr), lost: num(impact.returned.leaders_lost) })}
        {#if impact.returned.preferred > 0}<a href={movesHref} data-testid="impact-elect">{t('impact.elect')} ↗</a>{/if}
      </p>
    {/if}
    {#if impact.mode === 'real' && impact.before_missing}
      <p class="muted small" data-testid="impact-before-missing">{t('impact.beforeMissing')}</p>
    {/if}
    {#if impact.mode === 'potential'}
      <dl data-testid="impact-figures">
        <div class="tile" use:tip={notes.leaders}><dt>{t('impact.leaders')}</dt><dd><b data-testid="impact-leaders">{num(impact.leaders_moved)}</b> <span class="sr">{notes.leaders}</span></dd></div>
        <div class="tile" use:tip={notes.under}><dt>{t('impact.underMin')}</dt><dd><b data-testid="impact-under">{num(impact.under_min_isr)}</b> <span class="sr">{notes.under}</span></dd></div>
        <div class="tile" use:tip={notes.offline}><dt>{t('impact.offline')}</dt><dd><b data-testid="impact-offline">{num(impact.offline)}</b> <span class="sr">{notes.offline}</span></dd></div>
        {#if impact.live}
          <div class="tile" use:tip={notes.groups}><dt>{t('impact.groups')}</dt><dd data-testid="impact-groups-total"><b>{num(groups.length)}</b> <span class="sr">{notes.groups}</span></dd></div>
        {/if}
      </dl>
      <div class="views"><ViewSwitch items={views} valeur={asTable ? 'table' : 'flow'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} /></div>
      {#if !asTable}
        {#if flow}<ImpactFlow {flow} broker={id} {cluster} />{/if}
      {:else if impact.live && groups.length}
        <div class="rank" role="list" data-testid="impact-groups">
          {#each shown as g (g.group)}
            <div class="line" role="listitem" data-testid={`impact-group-${g.group}`}>
              <span class="name">
                <span class="cut" use:tip={g.group}>{g.group}</span>
                {#if g.coordinator}<span class="badge" use:tip={t('impact.coordinator.tip')}>{t('impact.coordinator')}</span>{/if}
              </span>
              <span class="muted small">{g.partitions ? tn('impact.reads', g.partitions) : t('impact.readsNothing')}</span>
              <span class="share">
                {#if g.lag_known}
                  <span class="bar" aria-hidden="true"><i style:--w={g.lag / lagMax}></i></span>
                  <span class="mono">{num(g.lag)}</span>
                {:else}
                  <span class="muted">{t('impact.lagUnknown')}</span>
                {/if}
              </span>
              <a href={groupHref(g.group)} use:tip={t('impact.openGroup', { group: g.group })} aria-label={t('impact.openGroup', { group: g.group })}><CurveIcon name="people" size={14} testid="impact-group-picto" /><span aria-hidden="true">↗</span></a>
            </div>
          {/each}
        </div>
        {#if groups.length > shown.length}<p class="muted small" data-testid="impact-groups-more">{tn('impact.groups.others', groups.length - shown.length)}</p>{/if}
        <p class="muted small">{t('impact.coordinator.help')}</p>
      {/if}
      {#if !impact.live}
        <p class="muted small" data-testid="impact-groups-past">{t('impact.groups.past')}</p>
      {/if}
    {:else}
      <dl data-testid="impact-figures">
        <div class="tile" use:tip={impact.offline ? t('impact.real.offline.note', { n: num(topicsOf('offline')) }) : t('impact.real.offline.none')}>
          <dt>{t('impact.real.offline')}</dt>
          <dd><b data-testid="impact-offline">{num(impact.offline)}</b> <span class="sr">{impact.offline ? t('impact.real.offline.note', { n: num(topicsOf('offline')) }) : t('impact.real.offline.none')}</span></dd>
        </div>
        <div class="tile" use:tip={impact.under_min_isr ? t('impact.real.underMin.note', { n: num(topicsOf('under_min_isr')) }) : t('impact.underMin.none')}>
          <dt>{t('impact.underMin')}</dt>
          <dd><b data-testid="impact-under">{num(impact.under_min_isr)}</b> <span class="sr">{impact.under_min_isr ? t('impact.real.underMin.note', { n: num(topicsOf('under_min_isr')) }) : t('impact.underMin.none')}</span></dd>
        </div>
        <div class="tile" use:tip={t('impact.real.elected.note')}><dt>{t('impact.real.elected')}</dt><dd><b data-testid="impact-leaders">{num(impact.leaders_moved)}</b> <span class="sr">{t('impact.real.elected.note')}</span></dd></div>
        <div class="tile" use:tip={notes.coordinated}><dt>{t('impact.real.coordinated')}</dt><dd data-testid="impact-coordinated"><b>{num(coordinated.length)}</b> <span class="sr">{notes.coordinated}</span></dd></div>
      </dl>
      <div class="views"><ViewSwitch items={views} valeur={asTable ? 'table' : 'flow'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} /></div>
      {#if !asTable}
        {#if flow}<ImpactFlow {flow} broker={id} {cluster} />{/if}
      {:else if coordinated.length}
        <ul class="coord" data-testid="impact-coordinated-list">
          {#each coordinated.slice(0, GROUPS) as g (g.group)}
            <li>
              <a href={groupHref(g.group)}>{g.group}</a>
              <span class="muted">{g.now >= 0 ? t('impact.real.now', { b: g.now }) : t('impact.real.gone')}</span>
            </li>
          {/each}
        </ul>
        {#if coordinated.length > GROUPS}<p class="muted small">{tn('impact.groups.others', coordinated.length - GROUPS)}</p>{/if}
      {/if}
    {/if}
  {/if}
</section>

<style>
  .zone {
    margin-top: var(--s2);
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .failed,
  .returned {
    color: var(--warn-ink);
  }
  dl {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr));
    gap: var(--s2);
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .tile {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
    padding: var(--s1) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
  }
  dt {
    order: 2;
    color: var(--muted);
  }
  dd {
    order: 1;
    margin: 0;
  }
  dd b {
    font-size: var(--t4);
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .views {
    margin: var(--s1) 0;
  }
  .rank {
    margin-top: var(--s1);
  }
  .line {
    display: grid;
    grid-template-columns: minmax(10rem, 1.4fr) minmax(7rem, 0.8fr) minmax(10rem, 1.2fr) auto;
    align-items: center;
    gap: var(--s1) var(--s3);
    padding: var(--s1) 0;
    font-size: var(--t1);
    border-bottom: 1px solid color-mix(in srgb, var(--border) 50%, transparent);
  }
  .name {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .share {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .bar {
    position: relative;
    flex: 1 1 4rem;
    max-width: 10rem;
    height: 8px;
    border-radius: 999px;
    background: var(--border);
    overflow: hidden;
  }
  .bar i {
    position: absolute;
    inset: 0;
    transform-origin: 0 50%;
    transform: scaleX(var(--w));
    background: var(--role-moving);
  }
  .line a,
  .coord a {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    text-decoration: none;
  }
  .coord {
    margin: var(--s1) 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  @media (max-width: 800px) {
    .line {
      grid-template-columns: minmax(0, 1fr) auto;
    }
  }
</style>
