<script lang="ts">
  // The timeline of a subject: its versions as marks one after the other, equally spaced (seven versions in twenty months would not
  // fit on a linear axis), the real gap between two written on the line between them; under them the band of the level of
  // compatibility, hatched where it is not known (before Koncierge began to follow the registry, when no topic tells it). A version
  // deleted is struck, one deleted for good is red; the beginning of the following is a dashed line. Past twelve marks the oldest
  // are folded into one that says how many and over which period, and a click opens them (the timeline then scrolls sideways).
  import SchemaMark from './SchemaMark.svelte';
  import type { SchemaHistory, SchemaHistoryChange } from '../../lib/api';
  import { dateTime, shortDate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { at, gapWord, inPeriod, isVersion, MAX_MARKS, newestFirst, type Period } from '../../lib/schemaHistory';

  let {
    history,
    period,
    now,
    link,
    selected = $bindable(),
  }: {
    history: SchemaHistory;
    period: Period;
    now: number;
    link: (version: number, withVersion?: number) => string;
    selected?: number;
  } = $props();

  const STEP = 96;
  const PAD = 56;
  let open = $state(false);

  // The marks with a date, oldest first; the versions that no source dates are not on the line, the list says them.
  const all = $derived(inPeriod(history.changes, period, now).filter((c) => isVersion(c) && at(c) !== undefined).sort((a, b) => (at(a) ?? 0) - (at(b) ?? 0)));
  const folded = $derived(!open && all.length > MAX_MARKS ? all.slice(0, all.length - (MAX_MARKS - 1)) : []);
  const marks = $derived<SchemaHistoryChange[]>(folded.length ? all.slice(folded.length) : all);
  // A group is one place on the line, at the date of its newest member.
  const slots = $derived(folded.length ? marks.length + 1 : marks.length);
  // Room for the words of the start of the follow-up, with a single mark too.
  const width = $derived(Math.max(220, PAD * 2 + Math.max(0, slots - 1) * STEP));
  const xAt = (i: number) => PAD + (folded.length ? i + 1 : i) * STEP;
  const dates = $derived([...(folded.length ? [at(folded[folded.length - 1]) ?? 0] : []), ...marks.map((m) => at(m) ?? 0)]);
  // A date → a place on the line, by the marks around it (the line is not linear); before the first, the first; after the last, the last.
  function xOf(ms: number): number {
    if (!dates.length) return PAD;
    if (ms <= dates[0]) return PAD;
    for (let i = 1; i < dates.length; i++) {
      if (ms <= dates[i]) return PAD + (i - 1) * STEP + ((ms - dates[i - 1]) / Math.max(1, dates[i] - dates[i - 1])) * STEP;
    }
    return PAD + (dates.length - 1) * STEP;
  }
  const bands = $derived(history.levels);
  const startX = $derived(history.since_ms && dates.length && history.since_ms > dates[0] ? xOf(history.since_ms) : undefined);
  const Y = 46;
  const label = (c: SchemaHistoryChange) => `v${c.version}`;
  const colour = (c: SchemaHistoryChange) => (c.kind === 'registered' ? 'var(--ok)' : c.kind === 'soft_deleted' ? 'var(--warn)' : 'var(--bad)');
  const groupText = $derived(
    folded.length ? t('sreg.tl.group', { n: folded.length, from: shortDate(at(folded[0]) ?? 0), to: shortDate(at(folded[folded.length - 1]) ?? 0) }) : '',
  );
</script>

{#if all.length}
  <div class="tl" data-testid="schema-timeline" data-marks={marks.length} data-folded={folded.length}>
    <svg viewBox={`0 0 ${width} 118`} {width} height="118" role="img" aria-label={t('sreg.tl.title')}>
      <defs>
        <pattern id="sreg-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="6" height="6" fill="var(--layer)" /><path d="M0 0v6" stroke="var(--border-strong)" stroke-width="2" />
        </pattern>
      </defs>
      <line x1={PAD} y1={Y} x2={width - PAD} y2={Y} stroke="var(--border-strong)" stroke-width="2" />
      {#if startX !== undefined}
        <line x1={startX} y1="8" x2={startX} y2="104" stroke="var(--muted)" stroke-dasharray="3 3" data-testid="schema-timeline-start" />
        <!-- Past the middle, the words stand before the mark: after it they would leave the drawing. -->
        <text x={startX > width / 2 ? startX - 4 : startX + 4} y="12" text-anchor={startX > width / 2 ? 'end' : 'start'} class="note">{t('sreg.hist.start')}</text>
      {/if}
      {#if folded.length}
        <a href="#group" onclick={(e) => { e.preventDefault(); open = true; }} data-testid="schema-timeline-group">
          <rect x={PAD - 22} y={Y - 13} width="44" height="26" rx="6" fill="var(--layer)" stroke="var(--border-strong)" />
          <text x={PAD} y={Y + 4} text-anchor="middle" class="lab">{folded.length}</text>
          <text x={PAD} y={Y - 19} text-anchor="middle" class="note">{groupText}</text>
          <title>{groupText}</title>
        </a>
      {/if}
      {#each marks as c, i (`${c.kind}-${c.version}-${c.at_ms}`)}
        {@const x = xAt(i)}
        {@const prev = i === 0 ? (folded.length ? at(folded[folded.length - 1]) : undefined) : at(marks[i - 1])}
        {#if prev !== undefined}
          <text x={x - STEP / 2} y={Y - 8} text-anchor="middle" class="gap" data-testid="schema-timeline-gap">{gapWord((at(c) ?? 0) - prev)}</text>
        {/if}
        <a href={link(c.version ?? 0)} data-testid="schema-timeline-mark" data-version={c.version} data-kind={c.kind} data-precision={c.precision} onmouseenter={() => (selected = c.version)} onmouseleave={() => (selected = undefined)} onfocus={() => (selected = c.version)} onblur={() => (selected = undefined)}>
          <circle cx={x} cy={Y} r="12" fill={colour(c)} fill-opacity={c.kind === 'soft_deleted' ? 0.18 : 0.95} stroke={colour(c)} stroke-width="2" stroke-dasharray={c.kind === 'soft_deleted' ? '3 2' : undefined} class:sel={selected === c.version} />
          {#if c.precision === 'bounded'}<path d={`M${x - 17} ${Y - 7}v14M${x + 17} ${Y - 7}v14`} stroke={colour(c)} stroke-width="2" />{/if}
          <text x={x} y={Y + 4} text-anchor="middle" class="lab" class:strike={c.kind !== 'registered'} fill={c.kind === 'soft_deleted' ? 'var(--text)' : '#fff'}>{label(c)}</text>
          <text x={x} y={Y + 28} text-anchor="middle" class="date">{dateTime(at(c)).slice(0, 10)}</text>
          <title>{label(c)} · {dateTime(at(c), true)}</title>
        </a>
      {/each}
      <!-- the level in time, on the line of the marks -->
      {#each bands as b, i (i)}
        {@const x1 = b.from_ms <= (dates[0] ?? 0) ? PAD - 20 : xOf(b.from_ms)}
        {@const x2 = b.to_ms ? Math.max(x1 + 1, xOf(b.to_ms)) : width - PAD + 20}
        <rect x={x1} y="92" width={Math.max(2, x2 - x1)} height="16" rx="3" fill={b.known ? 'color-mix(in srgb, var(--series-2) 55%, var(--surface))' : 'url(#sreg-hatch)'} stroke="var(--border-strong)" data-testid="schema-timeline-level" data-known={b.known} data-level={b.level ?? ''} />
        {#if b.known && x2 - x1 > 70}<text x={(x1 + x2) / 2} y="104" text-anchor="middle" class="lvl">{b.level}{b.own ? '' : ' ·'}</text>{/if}
      {/each}
    </svg>
    <p class="muted small" data-testid="schema-timeline-note">
      {#if history.levels.some((l) => !l.known)}<SchemaMark kind="level" precision="unknown" size={12} /> {t('sreg.tl.levelUnknown')}{/if}
      {#if open && all.length > MAX_MARKS}<button type="button" class="act sm" onclick={() => (open = false)} data-testid="schema-timeline-fold">{tn('sreg.tl.fold', all.length)}</button>{/if}
    </p>
  </div>
{/if}

<style>
  .tl {
    max-width: 100%;
    overflow-x: auto;
    margin: var(--s2) 0 var(--s1);
    padding: var(--s1) 0;
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  svg {
    display: block;
    margin: 0 auto;
  }
  a {
    cursor: pointer;
  }
  .lab {
    font-family: var(--font);
    font-size: var(--t1);
    font-weight: 600;
  }
  .lab.strike {
    text-decoration: line-through;
  }
  .gap {
    font-family: var(--font);
    font-size: var(--t1);
    fill: var(--muted);
  }
  .date {
    font-family: var(--mono);
    font-size: var(--t1);
    fill: var(--muted);
  }
  .note {
    font-family: var(--font);
    font-size: var(--t1);
    fill: var(--muted);
  }
  .lvl {
    font-family: var(--mono);
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--text);
  }
  circle.sel {
    stroke-width: 4;
  }
  .small {
    margin: var(--s1) var(--s2) 0;
    font-size: var(--t1);
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
</style>
