<script lang="ts">
  // The band at the top of the summary view: the sentence of the fleet, its counters and the strip of the levels (one line for the
  // fleet, then one per cluster). Beyond 6 clusters the lines are thinner and the names are in a bubble. No click on the strip.
  import type { Fleet, FleetItem, FleetLevelSlot, FleetSpan } from '../../lib/api';
  import { fleetCounters, fleetLine, fleetPhrase, stripLabel, type Tr } from '../../lib/fleetSummary';
  import { duration, shortTime, timeOfDay, tz } from '../../lib/format';
  import { prefs } from '../../lib/prefs.svelte';
  import { t, tk, tn, tnk } from '../../lib/i18n';

  let { fleet, span, onspan }: { fleet: Fleet; span: FleetSpan; onspan: (s: FleetSpan) => void } = $props();

  const tr: Tr = { t: (k, v) => tk(k, v), tn: (k, n, v) => tnk(k, n, v) };
  const hour = (ms: number) => (span === '24h' ? shortTime(ms) : timeOfDay(ms));
  const phrase = $derived(fleetPhrase(fleet, tr));
  // The order of the cards: the urgent first, what is to come beside them.
  const ORDER = ['severe', 'upcoming', 'warn', 'info', 'unreachable'] as const;
  const counters = $derived(ORDER.map((k) => fleetCounters(fleet).find((c) => c.key === k)!));
  // The last reading of the fleet: its date and, from the clock of the screen, how long ago (the clock ticks every 5 s).
  let nowMs = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (nowMs = Date.now()), 5000);
    return () => clearInterval(id);
  });
  const lastRead = $derived(Math.max(0, ...fleet.items.map((c) => c.last_contact ?? 0)));
  const kick = $derived.by(() => {
    if (!lastRead) return '';
    const day = new Date(lastRead).toLocaleDateString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { weekday: 'long', day: 'numeric', month: 'long', ...tz() });
    return `${day.charAt(0).toUpperCase()}${day.slice(1)}, ${shortTime(lastRead)} · ${t('home.syn.reread', { d: duration(Math.max(0, nowMs - lastRead)) })}`;
  });
  const stale = $derived(fleet.items.some((c) => c.state !== 'ok'));
  const line = $derived(fleetLine(fleet.items));
  const label = $derived(stripLabel(fleet.items, span, tr, hour));
  const peak = $derived(Math.max(1, ...counters.map((c) => c.n)));
  const rows = $derived(fleet.items.filter((c): c is FleetItem & { levels: NonNullable<FleetItem['levels']> } => !!c.levels));
  // The height of the band does not follow the number of clusters: the first four lines (the order of the page, the sickest first), the rest on demand.
  const SHOWN = 4;
  let open = $state(false);
  const shown = $derived(open ? rows : rows.slice(0, SHOWN));
  const hidden = $derived(rows.length - SHOWN);
  const dense = $derived(shown.length > 6);
  const lvName = (s: FleetLevelSlot) => t(s.no_history ? 'home.strip.lv.nohist' : (`home.strip.lv.${s.level || 'none'}` as 'home.strip.lv.none'));
  const win = $derived(fleet.items.find((c) => c.levels)?.levels);
  // The axis: « hier 18:00 » at the start of a 24 h strip that begins the day before, the hour of the last reading in the accent at the end.
  const ticks = $derived.by(() => {
    if (!win) return [];
    return [0, 1, 2, 3, 4].map((i) => {
      const at = win.from_ms + ((win.to_ms - win.from_ms) * i) / 4;
      const label = hour(at);
      const yesterday = i === 0 && span === '24h' && new Date(at).toLocaleDateString('en-CA', tz()) !== new Date(win.to_ms).toLocaleDateString('en-CA', tz());
      return yesterday ? t('home.strip.yesterday', { h: label }) : label;
    });
  });
  const LEG = ['none', 'low', 'medium', 'high', 'nohist'] as const;
  const cur = (slots: FleetLevelSlot[]) => {
    const s = slots[slots.length - 1];
    return s ? (s.no_history ? 'nohist' : s.level || 'none') : 'nohist';
  };
  /** The bubble of a cell: start and end of the slot, the level, and the cluster when its name is not written. */
  function tip(from: number, to: number, i: number, n: number, s: FleetLevelSlot, name?: string) {
    const w = (to - from) / n;
    return `${name ? `${name} · ` : ''}${hour(from + i * w)} – ${hour(from + (i + 1) * w)} · ${lvName(s)}`;
  }
</script>

<section class="band" data-testid="fleet-syn-band">
  <div class="left">
    <p class="kick"><i class="dot" class:late={stale}></i>{kick}</p>
    <p class="phrase" data-testid="fleet-summary-sentence">
      <b class="first">{phrase.clusters}</b>
      {#if phrase.now}<span class="h">{phrase.now}</span>{:else if phrase.calm}<span class="o">{phrase.calm}</span>{/if}
    </p>
    {#if phrase.upcoming || phrase.watch || phrase.info}
      <p class="sub" data-testid="fleet-summary-sub">{#if phrase.upcoming}<span class="u">{phrase.upcoming}</span>{/if}{#if phrase.watch}<span>{phrase.watch}</span>{/if}{#if phrase.info}<span>{phrase.info}</span>{/if}</p>
    {/if}
    <!-- The state of the collection is said only when it is NOT up to date. -->
    {#if stale}<p class="sub late" data-testid="fleet-summary-late">{phrase.fresh}</p>{/if}
    <div class="cnts">
      {#each counters as c (c.key)}
        <div class="cnt {c.key}" class:zero={c.n === 0} data-testid={`fleet-sum-${c.key}`}>
          <b class="valeur">{c.n}</b><span class="libelle">{tnk(`home.syn.cnt.${c.key}`, c.n)}</span>
          <i><em style:width={`${(c.n / peak) * 100}%`}></em></i>
        </div>
      {/each}
    </div>
  </div>
  <div class="right">
    <div class="head">
      <h2>{t(`home.strip.span.${span}`)}</h2>
      <span class="seg" role="group" aria-label={t(`home.strip.span.${span}`)}>
        {#each ['24h', '7d'] as const as s (s)}
          <button type="button" aria-pressed={span === s} data-testid={`fleet-strip-span-${s}`} onclick={() => onspan(s)}>{t(`home.strip.btn.${s}`)}</button>
        {/each}
      </span>
      <span class="leg">
        {#each LEG as k (k)}
          <span><i class="c-{k}"></i>{t(`home.strip.lv.${k}` as 'home.strip.lv.none')}</span>
        {/each}
      </span>
      <p class="scope" data-testid="fleet-strip-scope">{t('home.strip.scope')}</p>
    </div>
    <div class="strip" class:dense role="img" aria-label={label} data-testid="fleet-strip" title={t('home.strip.help', { step: t(`home.strip.step.${span}`) })}>
      {#if line.length}
        <span class="nm all">{t('home.strip.fleet')}</span>
        <span class="cells all" style:grid-template-columns={`repeat(${line.length}, 1fr)`} data-testid="fleet-strip-row">
          {#each line as s, i (i)}<i class={s.no_history ? 'c-nohist' : `c-${s.level || 'none'}`} class:now={i === line.length - 1} title={win ? tip(win.from_ms, win.to_ms, i, line.length, s) : undefined}></i>{/each}
        </span>
        <span class="rule"></span>
        {#each shown as c (c.id)}
          <span class="nm" class:hid={dense} title={dense ? c.name : undefined}><i class="pt c-{cur(c.levels.slots)}"></i>{c.name}</span>
          <span class="cells" style:grid-template-columns={`repeat(${c.levels.slots.length}, 1fr)`} data-testid="fleet-strip-row">
            {#each c.levels.slots as s, i (i)}<i class={s.no_history ? 'c-nohist' : `c-${s.level || 'none'}`} class:now={i === c.levels.slots.length - 1} title={tip(c.levels.from_ms, c.levels.to_ms, i, c.levels.slots.length, s, dense ? c.name : undefined)}></i>{/each}
          </span>
        {/each}
        {#if hidden > 0}
          <button type="button" class="more" data-testid="fleet-strip-more" aria-expanded={open} onclick={() => (open = !open)}>{open ? t('home.strip.less') : t('home.strip.more', { n: hidden })}</button>
        {/if}
        <span class="axis">{#each ticks as x, i (i)}<span class:last={i === ticks.length - 1}>{x}</span>{/each}</span>
      {/if}
    </div>
  </div>
</section>

<style>
  .band { display: grid; grid-template-columns: minmax(380px, 0.85fr) minmax(0, 1.5fr); background: linear-gradient(180deg, var(--glass-hi), var(--glass)); backdrop-filter: blur(14px) saturate(1.3); border: 1px solid var(--border); border-radius: var(--r2); box-shadow: inset 0 1px 0 var(--hairline), 0 1px 2px color-mix(in srgb, var(--text) 6%, transparent), 0 2px 8px color-mix(in srgb, var(--text) 5%, transparent); overflow: hidden; --up: var(--up-ink); --low: color-mix(in srgb, var(--accent) 40%, var(--muted)); }
  .left { padding: var(--s4) var(--s5) var(--s3); display: flex; flex-direction: column; gap: var(--s2); border-right: 1px solid var(--border); min-width: 0; }
  .kick { margin: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; display: flex; align-items: center; gap: var(--s2); font-size: var(--t1); color: var(--muted); }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ok); flex: none; box-shadow: 0 0 0 3px color-mix(in srgb, var(--ok) 20%, transparent); }
  .dot.late { background: var(--warn); box-shadow: 0 0 0 3px color-mix(in srgb, var(--warn) 20%, transparent); }
  .phrase { margin: 0; font-size: var(--t4); line-height: 1.25; font-weight: 500; letter-spacing: -0.01em; display: flex; flex-wrap: wrap; column-gap: var(--s2); }
  /* The dot follows the count, so a sentence that wraps never starts its second line with it. */
  .phrase .first:not(:last-child)::after { content: '·'; margin-left: var(--s2); color: var(--muted); font-weight: 500; }
  .sub span + span::before { content: '·'; margin-right: var(--s2); color: var(--muted); }
  .phrase .first { font-weight: 600; }
  .phrase .h { color: var(--bad-ink); }
  .sub .u { color: var(--up); }
  .phrase .o { color: var(--ok-ink); }
  .sub { margin: 0; font-size: var(--t2); color: var(--muted); display: flex; flex-wrap: wrap; column-gap: var(--s2); }
  .sub.late { color: var(--warn-ink, var(--muted)); }
  .cnts { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: var(--s1); margin-top: var(--s1); }
  .cnt { display: flex; flex-direction: column; gap: var(--s1); padding: var(--s2); border-radius: var(--r2); background: var(--glass-hi); border: 1px solid var(--border); --c: var(--muted); min-width: 0; }
  .cnt b { font-size: var(--t4); line-height: 1; font-weight: 600; font-variant-numeric: tabular-nums; }
  .cnt span { font-size: var(--t1); color: var(--muted); line-height: 1.15; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cnt i { display: block; height: 3px; border-radius: var(--r1); background: var(--layer); overflow: hidden; }
  .cnt em { display: block; height: 100%; background: var(--c); }
  .cnt.severe { --c: var(--bad); }
  .cnt.warn { --c: var(--warn); }
  .cnt.info { --c: var(--low); }
  .cnt.upcoming { --c: var(--up); }
  .cnt.zero b { color: var(--muted); font-weight: 500; }
  .right { padding: var(--s3) var(--s4) var(--s3); display: flex; flex-direction: column; gap: var(--s2); min-width: 0; }
  .head { display: flex; align-items: center; gap: var(--s2); flex-wrap: wrap; }
  .head h2 { margin: 0; font-size: var(--t3); }
  .seg { display: inline-flex; padding: var(--s1); border-radius: var(--r1); background: var(--layer); border: 1px solid var(--border); }
  .seg button { border: 0; background: none; box-shadow: none; padding: var(--s1) var(--s2); border-radius: var(--r1); font-size: var(--t1); color: var(--muted); cursor: pointer; }
  .seg button[aria-pressed='true'] { background: var(--glass-hi); color: var(--text); font-weight: 600; box-shadow: 0 1px 2px color-mix(in srgb, var(--text) 10%, transparent); }
  .leg { display: flex; gap: var(--s3); margin-left: auto; flex-wrap: wrap; font-size: var(--t1); color: var(--muted); }
  .scope { flex-basis: 100%; margin: 0; font-size: var(--t1); color: var(--muted); }
  .leg span { display: inline-flex; align-items: center; gap: var(--s1); }
  .leg i { width: 10px; height: 10px; border-radius: var(--r1); display: inline-block; }
  .strip { display: grid; grid-template-columns: max-content minmax(0, 1fr); column-gap: var(--s3); row-gap: var(--s1); align-items: center; --rh: 15px; }
  .strip.dense { --rh: 8px; row-gap: var(--s1); }
  .nm { font-family: var(--mono); font-size: var(--t1); max-width: 12.5rem; overflow-wrap: anywhere; line-height: 1.2; display: flex; align-items: center; gap: var(--s2); }
  .nm.all { font-family: inherit; font-weight: 600; }
  .nm .pt { width: 7px; height: 7px; border-radius: 50%; flex: none; }
  .nm.hid { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
  .strip.dense .nm.hid + .cells { grid-column: 1 / -1; }
  /* Cells side by side with a 1 px hairline instead of a gap, square corners and only the ends of the strip rounded: the colour of a cell stays readable when the strip is narrow. */
  .cells { display: grid; gap: 0; height: var(--rh); border-radius: var(--r1); overflow: hidden; }
  .cells.all { --rh: 20px; }
  .cells i { border-radius: 0; box-shadow: inset -1px 0 0 var(--glass-hi); }
  .cells i.now { box-shadow: inset 0 0 0 1.5px var(--accent); position: relative; }
  .rule { grid-column: 1 / -1; height: 1px; background: var(--border); margin: var(--s1) 0; }
  .c-high { background: var(--bad); }
  .c-medium { background: var(--warn); }
  .c-low { background: color-mix(in srgb, var(--accent) 22%, var(--glass-hi)); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 18%, transparent); }
  .c-none { background: color-mix(in srgb, var(--ok) 38%, var(--glass-hi)); }
  .c-unreachable { background: var(--muted); }
  .c-nohist { background: repeating-linear-gradient(135deg, var(--border-strong) 0 2px, transparent 2px 4px); box-shadow: inset 0 0 0 1px var(--border-strong); }
  .more { grid-column: 2; justify-self: start; border: 0; background: none; box-shadow: none; padding: 0; font-size: var(--t1); color: var(--muted); cursor: pointer; text-decoration: underline dotted; }
  .more:hover { color: var(--text); }
  .axis { grid-column: 2; display: flex; justify-content: space-between; font-size: var(--t1); color: var(--muted); font-variant-numeric: tabular-nums; margin-top: var(--s1); }
  .axis .last { color: var(--accent); font-weight: 600; }
  @media (max-width: 900px) { .band { grid-template-columns: 1fr; } .left { border-right: 0; border-bottom: 1px solid var(--border); } }
</style>
