<script lang="ts">
  // One rule a line: its name, what is calm before the threshold, the threshold, what rings past it, and the last 7 days.
  import Card from '../../../components/frame/Card.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { t, tn } from '../../../lib/i18n';
  import type { Snippet } from 'svelte';
  import Sign from '../../group/settings/Sign.svelte';
  import type { Chosen } from './address';
  import { folded, type Row, type Tone } from './lanes';
  import Mark from './Mark.svelte';
  import Toggle from './Toggle.svelte';

  let {
    mine,
    shipped,
    chosen,
    onpick,
    marks = [],
    below,
    switches,
    env,
    oncreate,
    crowd = false,
    hidden = false,
  }: {
    /** The switch of each line, by its id. */
    switches: Map<string, { on: boolean; locked?: string; flip: () => void }>;
    env: string;
    /** Offered where there is no rule of one's own, to who may write. */
    oncreate?: () => void;
    /** `mine` holds only those of a crowd that ring. */
    crowd?: boolean;
    /** The filter hides all those that ring. */
    hidden?: boolean;
    mine: Row[];
    shipped: Row[];
    chosen: Chosen | null;
    onpick: (lu: Chosen) => void;
    /** The families under the lines: which of their other squares to explain, and their drawing. */
    marks?: string[];
    below?: Snippet;
  } = $props();

  const LEGEND = [['off', 'off'], ['hot', 'hot'], ['unmeasured', 'unmeasured'], ['unknown', 'unknown'], ['idle', 'idle'], ['covered', 'explained']] as const;

  const uid = $props.id();
  // In a crowd the lines that ring are pressed together: two lines of text still hold in each.
  let windowWidth = $state(1440);
  // In a low window they are closer too.
  let windowHeight = $state(900);
  const short = $derived(windowWidth > 1100 && windowHeight < 900);
  const ROW = $derived(crowd ? 42 : short ? 48 : 56);
  const BOX = $derived(crowd ? 36 : short ? 42 : 46);
  const HEAD = 34;
  const TITLE = 26;
  const open = $state({ mine: false, shipped: false });
  const own = $derived(folded(mine, open.mine, chosen));
  const theirs = $derived(folded(shipped, open.shipped, chosen));
  // A group that folds has a line under it to open it.
  // On a phone the drawing is wider than the window: the sentence of an empty list is written above it, where it wraps.
  const apart = $derived(!mine.length && !crowd && windowWidth <= 600);
  const mineEnd = $derived(HEAD + (apart ? 0 : Math.max(1, own.rows.length) * ROW) + (own.more ? TITLE : 0));
  const height = $derived(mineEnd + (shipped.length ? TITLE + theirs.rows.length * ROW + (theirs.more ? TITLE : 0) : 0) + 4);

  // The columns: the name, the calm objects, the threshold, what rings, the 7 days.
  function columns(w: number) {
    const [name, calm, pill, days] = w >= 1040 ? [300, 140, 172, 130] : w >= 860 ? [250, 100, 156, 92] : [274, 60, 146, 70];
    const a1 = name;
    const l0 = a1 + 8;
    const p0 = l0 + calm;
    const p1 = p0 + pill;
    const s1 = w - 48;
    const s0 = s1 - days;
    return { a0: 10, a1, l0, p0, p1, mid: (p0 + p1) / 2, r1: s0 - 14, s0, s1 };
  }

  let family = $state('sans-serif');
  $effect(() => {
    family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  });
  const fit = (text: string, w: number, size = 13, bold = false) => fitMiddle(text, w, `${bold ? 600 : 400} ${size}px ${family}`);

  const RINGS: Partial<Record<Tone, 'bad' | 'warn' | 'info'>> = { bad: 'bad', warn: 'warn', past: 'warn', info: 'info' };
  const hollow = (tone: Tone) => tone === 'unmeasured' || tone === 'unknown';
  const isChosen = (r: Row) => chosen?.kind === r.lu.kind && chosen.name === r.lu.name;
  const rowsAt = (top: number, list: Row[]) => list.map((r, i) => ({ r, y: top + i * ROW }));
  const shippedTop = $derived(mineEnd + TITLE);
  const drawn = $derived([...rowsAt(HEAD, own.rows), ...rowsAt(shippedTop, theirs.rows)]);
  const folds = $derived(
    [
      { id: 'mine' as const, more: own.more, y: HEAD + own.rows.length * ROW },
      { id: 'shipped' as const, more: theirs.more, y: shippedTop + theirs.rows.length * ROW },
    ].filter((f) => f.more),
  );

  const SIGNS = $derived({ off: offSign, hot: hotSign, unmeasured: unmeasuredSign, unknown: unknownSign, idle: idleSign, covered: coveredSign });
  const legend = $derived([
    { signe: calmSign, texte: t('rboard.lane.sign.calm') },
    { signe: watchSign, texte: t('rboard.lane.sign.watch') },
    { signe: actSign, texte: t('rboard.lane.sign.act') },
    ...LEGEND.filter(([tone]) => marks.includes(tone)).map(([tone, word]) => ({ signe: SIGNS[tone], texte: t(`rboard.sq.${word}`) })),
  ]);

  function key(e: KeyboardEvent, lu: Chosen) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onpick(lu);
    }
  }
</script>

{#snippet calmSign()}<Mark tone="calm" />{/snippet}
{#snippet watchSign()}<svg width="24" height="12" aria-hidden="true"><rect class="said warn" x="1" y="1" width="22" height="10" rx="3" /></svg>{/snippet}
{#snippet actSign()}<svg width="24" height="12" aria-hidden="true"><rect class="said bad" x="1" y="1" width="22" height="10" rx="3" /></svg>{/snippet}
{#snippet offSign()}<Mark tone="off" />{/snippet}
{#snippet hotSign()}<Mark tone="hot" />{/snippet}
{#snippet unmeasuredSign()}<Mark tone="unmeasured" />{/snippet}
{#snippet unknownSign()}<Mark tone="unknown" />{/snippet}
{#snippet idleSign()}<Mark tone="idle" />{/snippet}
{#snippet coveredSign()}<Mark tone="covered" />{/snippet}

<svelte:window bind:innerWidth={windowWidth} bind:innerHeight={windowHeight} />

<div class="lanes">
<Card testid="rules-card" plein legende={legend}>
  <DrawDefs />
  {#if apart}
    <div class="apart">
      <p data-testid="rules-empty">{t('rboard.lane.empty')}</p>
      {#if oncreate}<button type="button" data-testid="rules-empty-new" onclick={oncreate}>+ {t('rules.new')}</button>{/if}
    </div>
  {/if}
  <DrawBox label={t('rboard.lane.draw')} h={height} minW={760}>
    {#snippet children(w)}
      {@const X = columns(w)}
      <defs>
        {#each ['ok', 'bad', 'warn'] as tone (tone)}
          <linearGradient id="rl-{tone}-{uid}" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stop-color="var(--{tone})" stop-opacity="0.08" />
            <stop offset="1" stop-color="var(--{tone})" stop-opacity="0.3" />
          </linearGradient>
        {/each}
      </defs>

      {#if drawn.length}
        <rect x={X.l0} y={HEAD - 4} width={X.mid - X.l0} height={height - HEAD} rx="10" fill="url(#rl-ok-{uid})" opacity="0.3" />
        <rect x={X.mid} y={HEAD - 4} width={X.r1 - X.mid} height={height - HEAD} rx="10" fill="url(#rl-bad-{uid})" opacity="0.25" />
        <line class="limit" x1={X.mid} x2={X.mid} y1={HEAD - 4} y2={height - 4} />
        <text class="m" x={X.l0 + 8} y="19">{t('rboard.lane.calmHead')}</text>
        <text class="m" x={X.mid} y="19" text-anchor="middle">{t('rboard.lane.threshold')}</text>
        <text class="m" x={X.r1 - 8} y="19" text-anchor="end">{t('rboard.lane.rings')}</text>
        <text class="m" x={X.s0} y="19">{t('rboard.lane.week')}</text>
        <text class="m" x={w - 10} y="19" text-anchor="end"><title>{env}</title>{fit(env, X.s1 - X.s0 - 14)}</text>
      {/if}
      {#if mine.length}
        <text class="b" x={X.a0} y="19">{crowd ? t('rboard.swarm.mineRinging') : tn('rboard.lane.mine', mine.length)}</text>
      {:else if crowd}
        <text class="b" x={X.a0} y="19">{t('rboard.swarm.mineRinging')}</text>
        <text class="m" x={X.a0} y={HEAD + 29}>{t(hidden ? 'rboard.swarm.noMatch' : 'rboard.swarm.noneRinging')}</text>
      {:else if !apart}
        <rect class="none" x={X.a0} y={HEAD} width={w - 2 * X.a0} height={ROW - 8} rx="10" />
        <text x={X.a0 + 16} y={HEAD + 29} data-testid="rules-empty"><title>{t('rboard.lane.empty')}</title>{fit(t('rboard.lane.empty'), w - 2 * X.a0 - (oncreate ? 212 : 32))}</text>
        {#if oncreate}
          <g class="create" role="button" tabindex="0" data-testid="rules-empty-new" onclick={oncreate} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), oncreate())}>
            <rect x={w - X.a0 - 184} y={HEAD + 9} width="172" height="30" rx="8" />
            <text class="b" x={w - X.a0 - 98} y={HEAD + 29} text-anchor="middle">+ {t('rules.new')}</text>
          </g>
        {/if}
      {/if}
      {#if shipped.length}
        <text class="b" x={X.a0} y={shippedTop - 8}>{t('rboard.lane.shipped')}</text>
      {/if}

      {#each folds as f (f.id)}
        <g class="name" role="button" tabindex="0" data-testid="rules-more-{f.id}" onclick={() => (open[f.id] = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), (open[f.id] = true))}>
          <text class="b" x={X.a0 + 12} y={f.y + 16}>{tn('rboard.lane.more', f.more)}</text>
        </g>
      {/each}

      {#each drawn as { r, y } (r.id)}
        {@const c = y + ROW / 2 - (crowd ? 2 : 4)}
        {@const ring = RINGS[r.tone]}
        {@const room = X.a1 - X.a0 - 48}
        <g data-testid="rules-lane" data-id={r.id} data-tone={r.tone}>
          <g class="name" role="button" tabindex="0" aria-pressed={isChosen(r)} aria-label="{r.title}, {r.sub}" onclick={() => onpick(r.lu)} onkeydown={(e) => key(e, r.lu)}>
            <title>{r.title} · {r.sub}</title>
            <rect class="box" class:on={isChosen(r)} class:hollow={hollow(r.tone)} x={X.a0} y={y + 1} width={X.a1 - X.a0} height={BOX} rx="9" />
            {#if r.sign === 'bell'}
              <DrawPicto name={r.icon} x={X.a0 + 10} y={c - 11} size={22} />
            {:else}
              <g transform="translate({X.a0 + 11} {c - 10})"><Sign kind={r.sign} size={20} /></g>
            {/if}
            <text class="b" x={X.a0 + 40} y={c - 3}>{fit(r.title, room, 13, true)}</text>
            <text class={ring ?? 'm'} x={X.a0 + 40} y={c + 14}>{fit(r.sub, room)}</text>
          </g>

          {#if r.calm}
            {#if 'hatched' in r.calm}
              <rect x={X.l0 + 8} y={c - 8} width={X.p0 - X.l0 - 16} height="16" rx="4" fill="url(#gd-missing)" />
            {:else if 'marks' in r.calm}
              <rect class="rail" x={X.l0 + 8} y={c - 3} width={X.p0 - X.l0 - 8} height="6" rx="3" />
              {#each r.calm.marks as at (at)}<rect class="object" x={X.l0 + 8 + at * (X.p0 - X.l0 - 16) - 2.5} y={c - 8} width="5" height="16" rx="2" />{/each}
            {:else}
              <text class="m" x={X.p0 - 8} y={c + 4.5} text-anchor="end">{r.calm.text}</text>
            {/if}
          {/if}

          <rect class="pill" class:hollow={hollow(r.tone) || r.tone === 'off'} x={X.p0} y={crowd ? c - 17 : c - 20} width={X.p1 - X.p0} height={crowd ? BOX : 40} rx="10" />
          <text class="b" x={X.mid} y={c - 3} text-anchor="middle"><title>{r.pill}</title>{fit(r.pill, X.p1 - X.p0 - 12, 13, true)}</text>
          <text class="m" x={X.mid} y={c + 13} text-anchor="middle" font-size="12"><title>{r.held}</title>{fit(r.held, X.p1 - X.p0 - 12, 12)}</text>

          {#if r.over}
            {@const rx = X.p1 + 10}
            {@const rw = X.r1 - rx - 4}
            {@const two = r.over.more > 0}
            {@const rh = crowd ? 18 : 22}
            {@const by = two ? c - (crowd ? 17 : 19) : c - rh / 2}
            {@const base = by + (crowd ? 13.5 : 15.5)}
            {@const vw = fit(r.over.value, rw * 0.5, 13, true)}
            <rect class="said {ring ?? 'info'}" x={rx} y={by} width={rw} height={rh} rx="6" />
            <text x={rx + 8} y={base}><title>{r.over.name}</title>{fit(r.over.name, rw - 24 - vw.length * 7.6)}</text>
            <text class="b {ring}" x={rx + rw - 8} y={base} text-anchor="end">{vw}</text>
            {#if two}<text class="m" x={rx + 8} y={crowd ? c + 15 : by + 37}>{tn('rboard.lane.more', r.over.more)}</text>{/if}
          {:else if r.note}
            <text class="m" x={X.p1 + 10} y={c + 4.5}><title>{r.note}</title>{fit(r.note, X.r1 - X.p1 - 14)}</text>
          {/if}

          {#if r.week}
            {@const W = X.s1 - X.s0}
            {#if 'text' in r.week}
              <text class="m" x={X.s0} y={c + 4.5}><title>{r.week.text}</title>{fit(r.week.text, W)}</text>
            {:else}
              <rect class="rail" x={X.s0} y={c - 7} width={W} height="14" rx="3" data-testid="rules-week" />
              {#each r.week.missing as [a, b], i (i)}<rect x={X.s0 + a * W} y={c - 7} width={(b - a) * W} height="14" rx="3" fill="url(#gd-missing)" data-testid="rules-week-missing" />{/each}
              {#each r.week.segments as [a, b], i (i)}
                <rect class="said {ring ?? 'warn'}" x={X.s0 + Math.min(a * W, W - 3)} y={c - 7} width={Math.max(3, (b - a) * W)} height="14" rx="2" data-testid="rules-week-episode" />
              {/each}
            {/if}
          {/if}
          {#if switches.get(r.id)}
            {@const s = switches.get(r.id)!}
            <Toggle on={s.on} locked={s.locked} name={r.title} x={w - 40} y={c} onflip={s.flip} />
          {/if}
        </g>
      {/each}
    {/snippet}
  </DrawBox>
  {@render below?.()}
</Card>
</div>

<style>
  .lanes {
    display: contents;
  }
  /* Eight signs do not hold on one line at 1280: they wrap, none is cut. */
  .lanes :global(.legende) {
    flex-wrap: wrap;
    row-gap: var(--s1);
  }
  .apart {
    margin: var(--s2) var(--s3) 0;
    padding: var(--s2) var(--s3);
    border: 1px dashed var(--muted);
    border-radius: var(--r2);
  }
  .apart p {
    margin: 0 0 var(--s2);
  }
  .limit {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .box,
  .pill {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .pill {
    stroke: var(--text);
    stroke-width: 1.4;
  }
  .box.hollow,
  .pill.hollow,
  .none {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .none {
    fill: var(--surface);
  }
  .name,
  .create {
    cursor: pointer;
  }
  .create rect {
    fill: var(--accent-soft);
    stroke: var(--accent);
  }
  .name:hover .box,
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .rail {
    fill: var(--border);
  }
  .object {
    fill: color-mix(in srgb, var(--ok) 45%, var(--surface));
    stroke: var(--ok);
  }
  .said {
    stroke-width: 1.3;
  }
  .said.bad {
    fill: color-mix(in srgb, var(--bad) 18%, var(--surface));
    stroke: var(--bad);
  }
  .said.warn {
    fill: color-mix(in srgb, var(--warn) 18%, var(--surface));
    stroke: var(--warn);
  }
  .said.info {
    fill: color-mix(in srgb, var(--mute) 18%, var(--surface));
    stroke: var(--mute);
  }
</style>
