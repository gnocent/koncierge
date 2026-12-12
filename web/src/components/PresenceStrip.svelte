<script lang="ts">
  // The presence of the instances of a Streams application over 7 days: a bar by instance (present, absent, not recorded yet), the
  // rebalances as strokes, and the rebalances of each day above. What comes before the first record is dotted and nothing is said of it.
  import type { StreamPresence } from '../lib/api';
  import { dateTime, duration, shortDate } from '../lib/format';
  import { t } from '../lib/i18n';

  /** `presence` is null when the history cannot say: `why` says it. */
  let { presence, why = '' }: { presence: StreamPresence | null | undefined; why?: string } = $props();

  const DAY = 86400000;
  const W = 1000;
  const L = 230;
  const R = 12;
  const LW = W - L - R;
  const ROW = 26;
  const GAP = 8;
  const TOP = 44;

  const p = $derived(presence ?? null);
  const span = $derived(p ? p.to - p.from : 1);
  // The part of the window with no record: from the start to the first record (only when the history is too short).
  const known = $derived(p ? Math.min(Math.max(p.since, p.from), p.to) : 0);
  const x = (ms: number) => L + (LW * (ms - (p?.from ?? 0))) / span;
  const insts = $derived(p?.instances ?? []);
  const rebs = $derived(p?.rebalances ?? []);
  const days = $derived(p ? Array.from({ length: 7 }, (_, i) => p.from + i * DAY) : []);
  const perDay = $derived(days.map((d) => ({ d, n: rebs.filter((r) => r.at >= d && r.at < d + DAY).length, unknown: d + DAY <= known })));
  const rows = $derived(Math.max(insts.length, 1));
  const H = $derived(TOP + 50 + rows * (ROW + GAP) + 24);
  const y1 = TOP + 28;
  const bottom = $derived(y1 + rows * (ROW + GAP));

  // Expected: the instances present at the end of the window, else the most there were.
  const expected = $derived.by(() => {
    if (!p) return 0;
    const now = insts.filter((i) => i.spans.some((s) => s.to >= p.to - 1)).length;
    return now || insts.length;
  });
  const total = (i: (typeof insts)[number]) => i.spans.reduce((a, s) => a + (s.to - s.from), 0);
  const seen = $derived(Math.max(p ? p.to - known : 0, 1));
  const pct = $derived(expected ? Math.round((1000 * insts.slice().sort((a, b) => total(b) - total(a)).slice(0, expected).reduce((a, i) => a + total(i), 0)) / (expected * seen)) / 10 : 0);
  const longest = $derived.by(() => {
    let m = 0;
    for (const i of insts) {
      let cur = known;
      for (const s of i.spans) {
        m = Math.max(m, s.from - cur);
        cur = s.to;
      }
    }
    return m;
  });
  const calm = $derived(!!p && !p.too_short && insts.length > 0 && rebs.length === 0 && insts.every((i) => i.spans.length === 1 && i.spans[0].from <= p.from && i.spans[0].to >= p.to - 1));
  const cut = (id: string) => (id.length > 34 ? '…' + id.slice(-33) : id);
  const rebTip = (r: { at: number; kind: string }) => t(`streams.presence.tip.${r.kind === 'arrival' || r.kind === 'departure' ? r.kind : 'rebalance'}`, { at: dateTime(r.at) });
  const dayTip = (d: { d: number; n: number; unknown: boolean }) =>
    d.unknown ? t('streams.presence.tip.dayUnknown', { day: shortDate(d.d) }) : d.n ? t('streams.presence.tip.day', { day: shortDate(d.d), n: d.n }) : t('streams.presence.tip.dayNone', { day: shortDate(d.d) });
</script>

<section class="presence" data-testid="streams-presence">
  <h3>{t('streams.presence.title')}</h3>
  {#if !p}
    <p class="muted" data-testid="streams-presence-unavailable">{t('streams.presence.unavailable', { why: why || '?' })}</p>
  {:else if insts.length === 0}
    <div class="empty" data-testid="streams-presence-empty">
      <b>{t('streams.presence.none.title')}</b>
      <span class="muted">{t('streams.presence.none.text')}</span>
    </div>
  {:else}
    {#if p.too_short}
      <p class="note" data-testid="streams-presence-short">{t('streams.presence.short', { d: duration(Math.max(p.to - known, 0)) })}</p>
    {/if}
    <div class="figures">
      <div><span class="v">{pct.toString().replace('.', ',')} %</span><span class="l">{t('streams.presence.fig.pct', { m: expected })}</span></div>
      <div><span class="v">{rebs.length}</span><span class="l">{t('streams.presence.fig.rebalances')}</span></div>
      <div><span class="v">{longest > 0 ? duration(longest) : '0'}</span><span class="l">{t('streams.presence.fig.longest')}</span></div>
      <div><span class="v">{insts.length}</span><span class="l">{t('streams.presence.fig.members')}</span></div>
    </div>
    <div class="legend">
      <span><i class="k-present"></i>{t('streams.presence.legend.present')}</span>
      <span><i class="k-absent"></i>{t('streams.presence.legend.absent')}</span>
      <span><i class="k-unknown"></i>{t('streams.presence.legend.unknown')}</span>
      <span><i class="k-reb"></i>{t('streams.presence.legend.rebalance')}</span>
    </div>
    <svg viewBox="0 0 {W} {H}" role="img" aria-label={t('streams.presence.aria')}>
      <text x="0" y="14" class="m" font-size="12">{t('streams.presence.perDay')}</text>
      {#each perDay as d, i (d.d)}
        {@const hh = d.n ? 8 + d.n * 5 : 3}
        <rect class="hist" class:none={!d.n} x={x(d.d) + 6} y={TOP - hh} width={LW / 7 - 12} height={hh} rx="3"><title>{dayTip(d)}</title></rect>
        {#if d.n}<text x={x(d.d) + LW / 14} y={TOP - hh - 4} text-anchor="middle" font-size="12">{d.n}</text>{/if}
        <line class="day" x1={x(d.d)} x2={x(d.d)} y1={TOP + 6} y2={bottom + 8} />
        <text x={x(d.d) + 6} y={TOP + 20} class="m" font-size="12">{shortDate(days[i])}</text>
      {/each}
      <line class="day" x1={x(p.to)} x2={x(p.to)} y1={TOP + 6} y2={bottom + 8} />
      {#each insts as inst, i (inst.id)}
        {@const y = y1 + i * (ROW + GAP)}
        <text x="0" y={y + 17} class="m" font-size="12"><title>{inst.id}</title>{cut(inst.id)}</text>
        {#if known > p.from}<rect class="unk" x={L} {y} width={x(known) - L} height={ROW} rx="6"><title>{t('streams.presence.unknownBefore')}</title></rect>{/if}
        <rect class="abs" x={x(known)} {y} width={x(p.to) - x(known)} height={ROW} rx="6"><title>{t('streams.presence.tip.absent', { id: inst.id })}</title></rect>
        {#each inst.spans as s (s.from)}
          <rect class="pre" x={x(s.from)} {y} width={Math.max(2, x(s.to) - x(s.from))} height={ROW} rx="4"><title>{t('streams.presence.tip.present', { d: duration(s.to - s.from), id: inst.id })}</title></rect>
        {/each}
      {/each}
      {#each rebs as r (r.at)}
        <line class={r.kind === 'rebalance' ? 'reb' : 'reb part'} x1={x(r.at)} x2={x(r.at)} y1={y1 - 4} y2={bottom - GAP + 4}><title>{rebTip(r)}</title></line>
      {/each}
      <text x={L} y={H - 4} class="m" font-size="12">{shortDate(p.from)}</text>
      <text x={W - R} y={H - 4} text-anchor="end" class="m" font-size="12">{t('streams.presence.now')} · {dateTime(p.to)}</text>
    </svg>
    {#if calm}<p class="note" data-testid="streams-presence-calm">{t('streams.presence.calm', { n: insts.length })}</p>{/if}
  {/if}
</section>

<style>
  .presence { display: flex; flex-direction: column; gap: var(--s3); min-width: 0; }
  h3 { font-size: var(--t3); }
  .muted { color: var(--muted); }
  .figures { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: var(--s3); }
  .figures > div { border: 1px solid var(--border); border-radius: var(--r2); padding: var(--s3); background: var(--surface); display: flex; flex-direction: column; gap: var(--s1); min-width: 0; }
  .v { font-size: var(--t5); font-weight: 600; }
  .l { font-size: var(--t1); color: var(--muted); }
  .legend { display: flex; flex-wrap: wrap; gap: var(--s2) var(--s4); font-size: var(--t1); color: var(--muted); }
  .legend span { display: inline-flex; align-items: center; gap: var(--s1); }
  .legend i { display: inline-block; width: 18px; height: 10px; border-radius: var(--r1); }
  .k-present { background: var(--ok); }
  .k-absent { background: var(--surface-2); border: 1px solid var(--border-strong); }
  .k-unknown { background: var(--surface-2); border: 1px dashed var(--border-strong); }
  .k-reb { width: 3px !important; height: 14px !important; background: var(--bad); border-radius: 0 !important; }
  svg { width: 100%; height: auto; display: block; overflow: visible; }
  text { font-family: var(--font); fill: var(--text); }
  text.m { fill: var(--muted); }
  .day { stroke: var(--border-strong); stroke-width: 1; }
  .pre { fill: var(--ok); }
  .abs { fill: var(--surface-2); stroke: var(--border-strong); stroke-width: 1; }
  .unk { fill: var(--surface-2); stroke: var(--border-strong); stroke-dasharray: 3 3; }
  .reb { stroke: var(--bad); stroke-width: 2; }
  .reb.part { stroke: var(--warn); }
  .hist { fill: var(--accent); opacity: 0.75; }
  .hist.none { fill: var(--muted); opacity: 0.3; }
  .pre:hover, .abs:hover, .reb:hover { stroke: var(--accent); stroke-width: 2; }
  .note { border: 1px solid var(--border-strong); border-radius: var(--r1); background: var(--surface-2); padding: var(--s3); font-size: var(--t2); }
  .empty { display: flex; flex-direction: column; align-items: center; gap: var(--s2); padding: var(--s5); text-align: center; }
  @media (max-width: 760px) { .figures { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
