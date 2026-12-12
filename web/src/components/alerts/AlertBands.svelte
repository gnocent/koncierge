<script lang="ts">
  // The history as bands: a row for each object, a band for each episode between its opening and its end (an arrow when it goes
  // on, hatched when it cleared by itself), the eye where it was seen and the figure where someone took it. A click opens the alert.
  import { cutMiddle, groupByObject } from '../../lib/alerts';
  import type { AlertEpisode } from '../../lib/api';
  import { dateTime, duration, timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { episodes, from, to, visit, onopen }: { episodes: AlertEpisode[]; from: number; to: number; visit?: number; onopen: (e: AlertEpisode) => void } = $props();

  const groups = $derived(groupByObject(episodes));
  const span = $derived(Math.max(1, to - from));
  const pos = (ms: number) => `${Math.min(100, Math.max(0, ((ms - from) / span) * 100))}%`;
  // About six marks on the axis.
  const ticks = $derived(Array.from({ length: 7 }, (_, i) => from + (span * i) / 6));
  const label = (ms: number) => (span > 36 * 3_600_000 ? dateTime(ms) : timeOfDay(ms));

  function bubble(e: AlertEpisode): string {
    const what = `${tk(`alerts.kind.${e.kind}`, {}, e.kind)}${e.subject ? ` · ${e.subject}` : ''}`;
    const lines = [
      t('al.band.tip', { what, from: dateTime(e.opened), to: e.closed ? dateTime(e.closed) : t('al.band.open'), dur: e.closed ? ` (${duration(e.closed - e.opened)})` : '' }),
      e.seen.length ? t('al.band.seen', { who: e.seen.map((s) => s.user).join(', ') }) : t('al.band.never'),
    ];
    if (e.taken) lines.push(`${t('al.band.taken', { who: e.taken.by })}${e.taken.note ? ` « ${e.taken.note} »` : ''}`);
    else if (e.closed_by === 'rule_cut') lines.push(t('al.out.cut'));
    else if (e.closed) lines.push(t('al.band.alone'));
    return lines.join('\n');
  }
</script>

<div class="gr" data-testid="alert-bands" data-from={from} data-to={to}>
  <div class="ax">
    <div class="plot">
      {#each ticks as tk2}<span class="tick" style:left={pos(tk2)}>{label(tk2)}</span>{/each}
    </div>
  </div>
  {#each groups as g (g.key)}
    <div class="row" data-testid="alert-band-row" data-key={g.key}>
      <div class="lbl" title={g.label}><span class="cut">{cutMiddle(g.label, 34)}</span><span class="n muted">{g.episodes.length}</span></div>
      <div class="plot">
        {#each g.episodes as e (e.id)}
          {@const start = Math.max(e.opened, from)}
          {@const end = e.closed ? Math.min(e.closed, to) : to}
          <button
            type="button"
            class="band {e.severity}"
            class:alone={e.closed > 0 && !e.taken && e.closed_by !== 'rule_cut'}
            class:going={e.closed === 0}
            style:left={pos(start)}
            style:width={`max(5px, ${((Math.max(end, start) - start) / span) * 100}%)`}
            use:tip={bubble(e)}
            aria-label={bubble(e)}
            onclick={() => onopen(e)}
            data-testid="alert-band"
            data-id={e.id}
            data-status={e.status}
          ></button>
          {#each e.seen as s (s.user)}
            {#if s.at >= from && s.at <= to}<span class="mk eye" style:left={pos(s.at)} title={t('al.band.seen', { who: s.user })} data-testid="alert-mark-seen">
                <svg viewBox="0 0 14 10" width="14" height="10" aria-hidden="true"><path d="M1 5C3 1.5 11 1.5 13 5C11 8.5 3 8.5 1 5Z" fill="var(--surface)" stroke="var(--text)" stroke-width="1.1" /><circle cx="7" cy="5" r="1.7" fill="var(--accent)" /></svg>
              </span>{/if}
          {/each}
          {#if e.taken && e.taken.at >= from && e.taken.at <= to}
            <span class="mk who" style:left={pos(e.taken.at)} title={t('al.band.taken', { who: e.taken.by })} data-testid="alert-mark-taken">
              <svg viewBox="0 0 12 14" width="12" height="14" aria-hidden="true"><circle cx="6" cy="4" r="2.6" fill="var(--accent)" /><path d="M1 13C1 8.5 11 8.5 11 13Z" fill="var(--accent-2, var(--accent))" /></svg>
            </span>
          {/if}
        {/each}
      </div>
    </div>
  {/each}
  {#if visit && visit > from && visit < to}
    <div class="ov"><i class="vis" style:left={pos(visit)}><b>{t('al.hist.visit')}</b></i></div>
  {/if}
</div>
<ul class="legend muted">
  <li><i class="sw severe"></i>{t('events.severity.severe')}</li>
  <li><i class="sw warn"></i>{t('events.severity.warn')}</li>
  <li><i class="sw info"></i>{t('events.severity.info')}</li>
  <li><i class="sw alone"></i>{t('al.leg.alone')}</li>
  <li><i class="sw going"></i>{t('al.leg.open')}</li>
</ul>

<style>
  .gr {
    --lw: 15rem;
    position: relative;
    overflow-x: auto;
  }
  .ax,
  .row {
    display: grid;
    grid-template-columns: var(--lw) minmax(20rem, 1fr);
  }
  .ax .plot {
    position: relative;
    height: 1.35rem;
    border-bottom: 1px solid var(--border-strong);
    grid-column: 2;
  }
  .tick {
    position: absolute;
    top: 0.15rem;
    transform: translateX(-50%);
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .tick:first-child {
    transform: none;
  }
  .tick:last-child {
    transform: translateX(-100%);
  }
  .row {
    border-bottom: 1px solid color-mix(in srgb, var(--border) 70%, transparent);
  }
  .lbl {
    display: flex;
    align-items: center;
    gap: var(--s1);
    padding: 0 var(--s2);
    min-width: 0;
    font-size: var(--t1);
  }
  .cut {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .n {
    margin-left: auto;
    font-size: var(--t1);
  }
  .row .plot {
    position: relative;
    height: 30px;
  }
  .band {
    --c: var(--series-4, #6b7fd7);
    position: absolute;
    top: 8px;
    height: 14px;
    padding: 0;
    min-width: 5px;
    border-radius: var(--r1);
    background: var(--c);
    border: 1px solid color-mix(in srgb, var(--c) 70%, #000);
    cursor: pointer;
  }
  .band.severe {
    --c: var(--bad);
  }
  .band.warn {
    --c: var(--warn);
  }
  .band.alone {
    background: repeating-linear-gradient(135deg, var(--c) 0 3px, color-mix(in srgb, var(--c) 28%, var(--surface)) 3px 6px);
  }
  .band.going {
    border-right: none;
    border-radius: var(--r1) 0 0 var(--r1);
    -webkit-mask-image: linear-gradient(90deg, #000 80%, transparent);
    mask-image: linear-gradient(90deg, #000 80%, transparent);
  }
  .band:hover,
  .band:focus-visible {
    outline: 2px solid var(--accent-ring, var(--accent));
    z-index: 3;
  }
  .mk {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    z-index: 2;
    line-height: 0;
    pointer-events: auto;
  }
  .mk.who {
    top: 16px;
  }
  .ov {
    position: absolute;
    left: var(--lw);
    right: 0;
    top: 1.35rem;
    bottom: 0;
    pointer-events: none;
  }
  .ov i {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 2px dashed var(--accent);
  }
  .ov i b {
    position: absolute;
    top: 0;
    left: 0.25rem;
    font-size: var(--t1);
    color: var(--accent);
    white-space: nowrap;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  .legend li {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .sw {
    width: 16px;
    height: 9px;
    border-radius: 0;
    background: var(--series-4, #6b7fd7);
  }
  .sw.severe {
    background: var(--bad);
  }
  .sw.warn {
    background: var(--warn);
  }
  .sw.alone {
    background: repeating-linear-gradient(135deg, var(--bad) 0 3px, color-mix(in srgb, var(--bad) 28%, var(--surface)) 3px 6px);
  }
  .sw.going {
    background: linear-gradient(90deg, var(--bad) 70%, transparent);
  }
</style>
