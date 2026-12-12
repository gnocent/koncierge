<script lang="ts">
  // The state an application keeps (a barrel by store, sized from its changelog) and the time an instance would need to come back
  // without its local disk: a span, from the rate of the restorations retained. When it cannot be said, the reason takes its place.
  import type { StreamApp } from '../lib/api';
  import { bytes, dateTime, duration } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { whyText } from '../lib/streamsWhy';
  import { barrelFill, barrelPath, LIMITS, limited } from '../lib/streams';
  import type { Key } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';

  let { app }: { app: StreamApp; base: string; keep: (path: string, extra?: Record<string, string | undefined>) => string } = $props();

  const W = 220;
  const kept = $derived(app.kept_state);
  const stores = $derived(kept?.stores ?? []);
  const max = $derived(Math.max(0, ...stores.map((s) => s.bytes ?? 0)));
  // Null: the restorations were not read; an empty list: none was seen.
  const notRead = $derived(app.estimates == null);
  const ests = $derived(app.estimates ?? []);
  const slowest = $derived(Math.max(1, ...ests.map((e) => e.max_ms ?? 0)));
  const first = $derived(ests.find((e) => e.known));
  const rate = $derived(first?.rate);
  // The rates of the other retained restorations (5 at most, served by the server), drawn on click next to the last one (figure 3a).
  const others = $derived((first?.others ?? []).slice(0, 5));
  const rates = $derived(rate ? [rate, ...others] : []);
  const topRate = $derived(Math.max(1, ...rates));
  let showOthers = $state(false);
  const sure = $derived(kept && kept.complete && !kept.all_approx);
  const excluded = $derived(ests.length ? Object.values(ests[0].excluded ?? {}).reduce((a, b) => a + b, 0) : 0);
  const reason = $derived(notRead ? 'not_read' : (ests.find((e) => !e.known)?.reason ?? 'no_restore'));
  const why = $derived(whyText(kept?.why));
  // At most 4 stores by step are drawn (figure 2c); the others are counted.
  const steps = $derived([...new Set(stores.map((s) => s.subtopology))]);
  const cut = $derived(steps.map((n) => limited(stores.filter((s) => s.subtopology === n), LIMITS.stores)));
  // The counted blocks open on click (figure 2c).
  let allStores = $state(false);
  let allSkipped = $state(false);
  const drawnStores = $derived(allStores ? steps.flatMap((n) => stores.filter((s) => s.subtopology === n)) : cut.flatMap((c) => c.shown));
  const hiddenStores = $derived(cut.reduce((n, c) => n + c.hidden, 0));
  // No store at all: nothing to restore (figure 3b); the state is not told as 0, nor an estimate given.
  const stateless = $derived(!app.computing && (app.stores ?? []).length === 0 && !!app.instances && stores.length === 0 && !kept?.total);
  const restores = $derived(app.restores ?? []);
  const lastKept = $derived(Math.max(0, ...restores.filter((r) => r.verdict === 'kept').map((r) => r.from)));
  const skippedAll = $derived(restores.filter((r) => r.verdict !== 'kept' && r.verdict !== 'open').sort((a, b) => b.from - a.from));
  const skipped = $derived(allSkipped ? { shown: skippedAll, hidden: 0 } : limited(skippedAll, LIMITS.topics));
  const share = (id: string, host: string) => kept?.by_instance?.find((b) => b.id === id && b.host === host);
  const items = $derived(app.instances?.items ?? []);
  // The name of an instance is the one of the machines banner: its own id when it has no suffix, else "instance n" by its rank.
  const labelAt = (k: number) => (items[k].no_suffix ? items[k].id : t('streams.mach.name', { n: k + 1 }));
  const label = (id: string, host: string) => {
    const k = items.findIndex((i) => i.id === id && i.host === host);
    return k < 0 ? id || app.name : labelAt(k);
  };
  // The server names the receiver of a restoration `ID@Host`.
  const receiver = (r: string) => {
    const k = items.findIndex((i) => `${i.id}@${i.host}` === r);
    return k < 0 ? r : labelAt(k);
  };
  const running = $derived(restores.filter((r) => r.verdict === 'open').sort((a, b) => b.from - a.from)[0]);
  const runningFor = $derived(running && app.now_ms ? Math.max(0, app.now_ms - running.from) : 0);
  const x = (ms: number) => Math.max(2, (ms / slowest) * W);
</script>

{#if stateless}
  <section class="panel rest" data-slot="restore" data-app={app.name} data-testid="stream-restore-none"><p class="muted">{t('streams.rest.none')}</p></section>
{:else if kept && (stores.length || kept.total != null)}
  <section class="panel rest" data-slot="restore" data-app={app.name} data-testid="stream-restore">
    <div class="state">
      <b data-testid="stream-state-total">{kept.complete && kept.total != null ? t('streams.rest.total', { n: bytes(kept.total) }) : t('streams.rest.unreadable', { why })}</b>
      {#if kept.complete && kept.total != null && kept.copies_max}
        <span class="muted small" data-testid="stream-state-disks">{kept.copies_min === kept.copies_max ? tn('streams.rest.disks', kept.copies_max, { b: bytes(kept.total * kept.copies_max) }) : t('streams.rest.disksRange', { lo: bytes(kept.total * (kept.copies_min ?? 1)), hi: bytes(kept.total * kept.copies_max), a: kept.copies_min ?? 1, n: kept.copies_max })}</span>
      {/if}
      {#if kept.complete && kept.all_approx && kept.total != null}<span class="muted small" data-testid="stream-state-allapprox">{t('streams.rest.allApprox', { n: bytes(kept.total) })}</span>{/if}
      <div class="stores">
        {#each drawnStores as s (s.changelog)}
          {@const f = barrelFill(s.bytes, max)}
          <div class="st" data-testid="stream-state-store" data-store={s.name} data-approx={s.approx}>
            <svg width="28" height="34" viewBox="0 0 28 34" aria-hidden="true">
              <path class="barrel" class:unknown={f === null} d={barrelPath(2, 2, 24, 30)} />
              {#if f}<path class="fill" d={barrelPath(2, 2 + 30 * (1 - Math.max(f, 0.2)), 24, 30 * Math.max(f, 0.2))} />{/if}
            </svg>
            <b>{s.name}{s.approx ? ' ≈' : ''}</b><span title={s.bytes === null ? whyText(s.why) : undefined}>{s.bytes === null ? '?' : bytes(s.bytes)}</span><small class="muted">{t('streams.rest.step', { n: s.subtopology })}</small>
          </div>
        {/each}
      </div>
      {#if hiddenStores > 0 && !allStores}<button class="go small" onclick={() => (allStores = true)} data-testid="stream-state-more">{tn('streams.rest.moreStores', hiddenStores)} ▾</button>{:else if allStores && hiddenStores > 0}<button class="go small" onclick={() => (allStores = false)}>{t('streams.life.fold')} ▴</button>{/if}
    </div>
    <div class="time" data-testid="stream-estimates">
      <b>{t('streams.rest.title')}</b>
      {#if app.instances?.past}
        <p class="muted" data-testid="stream-rest-past">{t('streams.rest.past')}</p>
      {:else if sure && ests.some((e) => e.known)}
        <div class="tl">
        {#each ests as e (e.id + e.host)}
          {#if e.known}
            {@const sh = share(e.id, e.host)}
            <div class="est" data-testid="stream-estimate" data-known="true" data-id={e.id}>
              <span><CurveIcon name="machine" size={18} /> {label(e.id, e.host)}</span>
              <svg width={W} height="12" aria-hidden="true"><rect class="lo" x="0" y="0" width={x(e.min_ms ?? 0)} height="12" /><rect class="hi" x={x(e.min_ms ?? 0)} y="0" width={e.range ? x(e.max_ms ?? 0) - x(e.min_ms ?? 0) : 0} height="12" /></svg>
              {#if sh}<small class="muted" data-testid="stream-estimate-share">{sh.floor === sh.ceil ? bytes(sh.floor) : t('streams.rest.share', { a: bytes(sh.floor), b: bytes(sh.ceil) })}</small>{:else}<small></small>{/if}
              <b>{e.range ? t('streams.rest.range', { a: duration(e.min_ms ?? 0), b: duration(e.max_ms ?? 0) }) : duration(e.max_ms ?? 0)}</b>
            </div>
          {/if}
        {/each}
        <span></span><span class="axx muted small" data-testid="stream-estimate-axis" style:width="{W}px"><span>0</span><span>{duration(slowest / 2)}</span><span>{duration(slowest)}</span></span>
        </div>
        {#if rate}<p class="muted small" data-testid="stream-rate">{t('streams.rest.rate', { rate: bytes(rate) })}</p>{/if}
        {#if rate && others.length}
          <button class="go small" aria-expanded={showOthers} onclick={() => (showOthers = !showOthers)} data-testid="stream-others-toggle">{t('streams.rest.others', { n: rates.length, a: bytes(Math.min(...rates)), b: bytes(Math.max(...rates)) })} {showOthers ? '▴' : '▾'}</button>
          {#if showOthers}
            <svg class="others" width={W + 90} height={rates.length * 16} role="img" aria-label={t('streams.rest.othersAria')} data-testid="stream-others">
              {#each rates as r, i (i)}
                <rect class={i === 0 ? 'lo' : 'hi'} x="0" y={i * 16 + 2} width={Math.max(2, (r / topRate) * W)} height="12" data-testid="stream-other-bar" data-rate={r} data-last={i === 0} />
                <text x={Math.max(2, (r / topRate) * W) + 6} y={i * 16 + 12} class="small">{bytes(r)}/s</text>
              {/each}
            </svg>
          {/if}
        {/if}
      {:else}
        <p class="muted" data-testid="stream-estimate" data-known="false" data-reason={reason}>{t(`streams.rest.no.${reason}` as never, { n: kept.total != null ? bytes(kept.total) : '', why })}</p>
      {/if}
      {#if lastKept > 0}<p class="muted small" data-testid="stream-lastkept">{t('streams.rest.lastKept', { d: dateTime(lastKept) })}</p>{/if}
      {#if running}<p class="small" data-testid="stream-running">{runningFor > 0 ? t('streams.rest.runningFor', { d: dateTime(running.from), n: duration(runningFor) }) : t('streams.rest.running', { d: dateTime(running.from) })}</p>{/if}
      {#if skipped.shown.length}
        <div class="skipped" data-testid="stream-skipped">
          <b class="small">{t('streams.rest.skipped')}</b>
          {#each skipped.shown as r (r.receiver + r.from)}
            <span class="muted small" data-testid="stream-skipped-one" data-verdict={r.verdict}>{dateTime(r.from)} · {receiver(r.receiver)} : {t(`streams.rest.verdict.${r.verdict}` as Key)}</span>
          {/each}
          {#if skipped.hidden > 0}<button class="go small" onclick={() => (allSkipped = true)} data-testid="stream-skipped-more">{tn('streams.rest.moreRestores', skipped.hidden)} ▾</button>{/if}
        </div>
      {/if}
      {#if excluded > 0}<p class="muted small" data-testid="stream-excluded">{tn('streams.rest.excluded', excluded)}</p>{/if}
    </div>
  </section>
{:else}
  <span hidden data-slot="restore" data-app={app.name}></span>
{/if}

<style>
  .rest {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(22rem, 1fr));
    gap: var(--s4);
  }
  .stores {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .st,
  .est {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .tl {
    display: grid;
    grid-template-columns: auto auto auto auto;
    justify-content: start;
    gap: var(--s1) var(--s2);
    align-items: center;
  }
  .est {
    display: contents;
  }
  .axx {
    display: flex;
    justify-content: space-between;
    grid-column: 2;
  }
  .skipped {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .barrel {
    fill: var(--layer);
    stroke: var(--accent);
  }
  .barrel.unknown {
    stroke-dasharray: 3 3;
    stroke: var(--border-strong);
  }
  .fill {
    fill: var(--accent);
    fill-opacity: 0.55;
  }
  .lo {
    fill: var(--accent);
  }
  .hi {
    fill: var(--accent);
    fill-opacity: 0.35;
  }
</style>
