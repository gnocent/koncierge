<script lang="ts">
  // What the broker is catching up or receiving now (v31, lot A2): the replicas out of the ISR with the bytes they lack, and the reassignments
  // that bring replicas to it or take them away. From the last two readings of the sizes of the directories: live only, an estimate, and
  // absent when there is nothing to say.
  import { tick, untrack } from 'svelte';
  import { api, type BrokerInside, type GapState } from '../lib/api';
  import { aboutClock, aroundClock, bytes, num, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { dirsCost } from '../lib/dirsChange';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import { bytesPerSecond } from '../lib/volume';
  import CurveIcon from './CurveIcon.svelte';
  import Info from './Info.svelte';
  import CatchupFlow from './physique/CatchupFlow.svelte';
  import ViewSwitch, { type ViewItem } from './frame/ViewSwitch.svelte';
  import { catchupFlow } from '../lib/physique/catchup';

  let { cluster, id, at }: { cluster: string; id: number; at: number | undefined } = $props();

  /** Replicas and partitions drawn at most; the others are counted. */
  const SHOWN = 8;

  const poll = new Poll();
  let inside = $state.raw<BrokerInside | null>(null);

  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      if (d !== undefined) {
        poll.stop();
        inside = null;
        return;
      }
      poll.start(async (signal) => {
        const r = await api.brokerInside(c, b, { measure: 'disk' }, signal);
        if (!signal.aborted) inside = r;
      }, true);
    });
    return () => poll.stop();
  });

  const gaps = $derived(inside?.out_of_isr ?? []);
  /** The return with other log directories than before and what it still costs (under 24 h, while replicas are out of the ISR). */
  const change = $derived(inside?.dirs_change);
  /** The flow is the first view; the table of v33 is the last one (`as=table`). */
  const asTable = $derived(router.query.get('as') === 'table');
  const views = $derived<ViewItem[]>([
    { id: 'flow', titre: t('phys.cf.view.flow'), picto: 'flow', testid: 'repl-view-flow' },
    { id: 'table', titre: t('phys.cf.view.table'), picto: 'table', testid: 'repl-view-table' },
  ]);
  const flow = $derived(inside ? catchupFlow(inside.at, inside.out_of_isr ?? [], inside.moves) : undefined);
  const toGaps = async (e: MouseEvent) => {
    e.preventDefault();
    if (!asTable) {
      router.set({ as: 'table' });
      await tick();
    }
    document.querySelector('[data-testid="repl-gaps"]')?.scrollIntoView({ block: 'start' });
  };
  const cost = $derived(change ? dirsCost(change) : undefined);
  const moves = $derived(inside?.moves);
  const shownGaps = $derived(gaps.slice(0, SHOWN));
  const toCopy = $derived(gaps.reduce((n, g) => n + (g.gap ?? 0), 0));
  const moveHref = $derived(href(`/c/${enc(cluster)}/moves`, { at: router.query.get('at') }));
  const label = (topic: string, p: number) => t('inside.keyLabel', { topic, p });
  const stateText = (s: GapState) => t(`repl.state.${s}` as Key);
  const approx = (n: number | undefined) => (n === undefined ? '—' : `≈ ${bytes(n)}`);
</script>

{#if gaps.length || moves || change}
  <section class="panel zone" data-anchor="replication" data-testid="broker-replication">
    <header>
      <h2>{t('repl.title')}</h2>
      <span class="muted small">{t('repl.live')}</span>
      <Info text={t('repl.help')} />
    </header>
    {#if change && inside}
      <div class="banner warn" data-testid="repl-dirs" data-added={change.added} data-removed={change.removed}>
        <span>
          {#if change.removed > 0}<b>{tn('repl.dirs.removed', change.now, { at: timeOfDay(change.at), before: num(change.before) })}</b> {change.offline ? t('repl.dirs.removedOffline') : t('repl.dirs.removedWhy')}{/if}
          {#if change.added > 0}<b>{tn('repl.dirs.added', change.added, { at: timeOfDay(change.at), now: num(change.now) })}</b>{/if}
          <b>{tn('repl.dirs.copy', change.replicas)}{#if cost && cost.kind !== 'all'}, {t('repl.dirs.size', { size: bytes(cost.size) })}{#if cost.without > 0}, {tn('repl.dirs.without', cost.without)}{/if}{/if}</b>
          {#if change.eta_seconds !== undefined}{t('repl.dirs.eta', { clock: aboutClock(inside.at, change.eta_seconds * 1000) })}{/if}
          {#if cost?.kind === 'all'}<span data-testid="repl-dirs-unknown">{t('repl.dirs.sizeUnknown')}</span>{/if}
          {#if gaps.length}<a href="#repl-gaps" onclick={toGaps}>{t('repl.dirs.gaps')} ↓</a>{/if}
        </span>
      </div>
    {/if}
    <div class="views"><ViewSwitch items={views} valeur={asTable ? 'table' : 'flow'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} /></div>
    {#if !asTable}
      {#if flow}<CatchupFlow {flow} broker={id} jobHref={moves?.job ? moveHref : undefined} />{/if}
    {:else}
    {#if gaps.length}
      <h3>{tn('repl.outOfIsr', gaps.length)}</h3>
      <div class="rank" role="list" data-testid="repl-gaps">
        <div class="rh" aria-hidden="true">
          <span>{t('repl.col.replica')}</span><span>{t('repl.col.gap')}</span><span>{t('repl.col.before')}</span><span>{t('repl.col.rate')}</span><span>{t('repl.col.eta')}</span>
        </div>
        {#each shownGaps as g (`${g.topic}/${g.partition}`)}
          <div class="line" role="listitem" data-testid={`repl-gap-${g.topic}/${g.partition}`} data-state={g.state}>
            <span class="cut" use:tip={`${g.topic}\n${t('repl.leader', { b: g.leader })}`}>{label(g.topic, g.partition)}</span>
            <span class="mono">{g.state === 'unknown' ? '—' : approx(g.gap)}</span>
            <span class="mono muted">{g.gap_before === undefined ? '—' : approx(g.gap_before)}</span>
            <span>
              {#if g.state === 'catching' && g.rate}{bytesPerSecond(g.rate)}{:else}<span class="muted">{stateText(g.state)}</span>{/if}
            </span>
            <span>
              {#if g.state === 'catching' && g.eta_seconds !== undefined && inside}
                <span class="est" use:tip={t('repl.estimate.tip')}>{t('repl.estimate')}</span> {aboutClock(inside.at, g.eta_seconds * 1000)}
              {:else}<span class="muted">{t('repl.eta.unknown')}</span>{/if}
            </span>
          </div>
        {/each}
      </div>
      {#if gaps.length > shownGaps.length}<p class="muted small">{tn('repl.others', gaps.length - shownGaps.length)}</p>{/if}
      <p class="muted small" data-testid="repl-total">{t('repl.total', { n: approx(toCopy) })} {t('repl.gapHelp')}</p>
    {/if}
    {#if moves}
      <div class="moves" data-testid="repl-moves">
        <h3>{tn('repl.in', moves.in)}</h3>
        {#if moves.in > 0}
          <p data-testid="repl-in">
            {t('repl.copied', { done: approx(moves.copied), of: approx(moves.to_copy) })}
            {#if moves.rate !== undefined}
              · {t('repl.rate', { v: bytesPerSecond(moves.rate) })}{#if moves.throttle}, {t('repl.throttle', { v: bytesPerSecond(moves.throttle) })}{/if}
            {/if}
          </p>
        {/if}
        <h3>{tn('repl.out', moves.out)}</h3>
        {#if moves.out > 0}<p data-testid="repl-out">{t('repl.free', { v: approx(moves.free) })}</p>{/if}
        {#if moves.items?.length}
          <ul class="items">
            {#each moves.items.slice(0, SHOWN) as m (`${m.topic}/${m.partition}/${m.direction}`)}
              <li>{label(m.topic, m.partition)} <span class="muted">{m.direction === 'in' ? t('repl.dir.in') : t('repl.dir.out')}{m.direction === 'in' && m.copied >= 0 && m.to_copy >= 0 ? ` · ${bytes(m.copied)} / ${bytes(m.to_copy)}` : ''}</span></li>
            {/each}
          </ul>
        {/if}
        <p class="small" data-testid="repl-job">
          {#if moves.job}
            <a href={moveHref}>{t('repl.job', { id: moves.job.id })} ↗</a>
            {#if moves.job.end_ms}<span class="muted">{t('repl.jobEnd', { clock: aroundClock(moves.job.end_ms) })}</span>{/if}
          {:else if moves.outside}
            <span class="muted">{t('repl.outside')}</span>
          {/if}
        </p>
        <p class="muted small">{t('repl.notProduced')}</p>
      </div>
    {/if}
    {/if}
  </section>
{:else}
  <!-- Nothing to catch up: the block stays and says the fact with its measure, once the sizes are read. -->
  <section class="panel zone" data-anchor="replication" data-testid="broker-replication">
    <header>
      <h2>{t('repl.title')}</h2>
      <span class="muted small">{t('repl.live')}</span>
      <Info text={t('repl.help')} />
    </header>
    {#if inside}<p class="muted" data-testid="broker-repl-none">{tn('phys.cf.none', inside.replicas)}</p>{/if}
  </section>
{/if}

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
  h3 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
  }
  .views {
    display: flex;
    justify-content: flex-end;
    margin-bottom: var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
  .rh,
  .line {
    display: grid;
    grid-template-columns: minmax(10rem, 1.4fr) minmax(6rem, 0.8fr) minmax(6rem, 0.8fr) minmax(7rem, 0.9fr) minmax(9rem, 1fr);
    gap: var(--s1) var(--s3);
    align-items: center;
    padding: var(--s1) 0;
    font-size: var(--t1);
  }
  .rh {
    font-size: var(--t1);
    color: var(--muted);
    border-bottom: 1px solid var(--border);
  }
  .line {
    border-bottom: 1px solid color-mix(in srgb, var(--border) 50%, transparent);
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .est {
    font-size: var(--t1);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: 0 var(--s1);
    color: var(--muted);
  }
  .items {
    margin: var(--s1) 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  @media (max-width: 800px) {
    .rh {
      display: none;
    }
    .line {
      grid-template-columns: minmax(0, 1fr) auto;
    }
  }
</style>
