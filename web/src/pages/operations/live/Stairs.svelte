<script lang="ts">
  // The stairs of In progress, drawn: one line per unit on the clock that `stairs()` laid out.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { dateTime } from '../../../lib/format';
  import { hour, span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { Stairs, Row } from './stairs';

  let { s, top, low, w, family, now, planned, chosen, onpick }: {
    s: Stairs;
    /** The top of the first line, and the foot of what is drawn on the same clock. */
    top: number;
    low: number;
    w: number;
    family: string;
    now: number;
    /** The operation has not started: the deadline is the end of its window. */
    planned: boolean;
    /** The unit or broker the column describes, and the click that chooses one. */
    chosen: string | undefined;
    onpick: (row: Row) => void;
  } = $props();

  /** When a bar starts and how long it lasts, which its width does not tell for a short one. */
  const lasting = (g: { from: number; to: number }) => `${dateTime(g.from)} · ${span((g.to - g.from) / 1000)}`;
  const ICON = { broker: 'broker', machine: 'host', rack: 'rack' } as const;
  // The name gives way to the word said at the end of the column.
  const fit = (text: string, room: number) => {
    if (textWidth(text, `600 13px ${family}`) <= room) return text;
    let out = text;
    while (out && textWidth(`${out}…`, `600 13px ${family}`) > room) out = out.slice(0, -1);
    return `${out}…`;
  };
  const nameRoom = (row: Row) => s.x0 - 70 - textWidth(row.word, `13px ${family}`);
  const h = $derived(s.barH);
  const at = (ms: number) => hour(ms / 1000);
  // A tick too close to the words of the deadline is left out.
  const ticks = $derived(s.deadline ? s.ticks.filter((v) => v.x < s.x1 - 130) : s.ticks);
  // The end is flagged at the head when now leaves it the room.
  const flag = $derived(s.done && s.nowX !== undefined && s.done.x - s.nowX > 130 ? s.done : undefined);
  const step = (v: NonNullable<Row['step']>, y: number) => {
    const r = Math.min(6, Math.max(0, (v.x1 - v.x0) / 2));
    return `M${v.x0} ${top + v.y0}H${v.x1 - r}q${r} 0 ${r} ${r}V${y - h / 2}`;
  };
</script>

<defs>
  <linearGradient id="op-warn" x1="0" x2="0" y1="0" y2="1"><stop offset="0" style:stop-color="var(--warn)" stop-opacity="0.14" /><stop offset="1" style:stop-color="var(--warn)" stop-opacity="0.44" /></linearGradient>
</defs>
<rect class="body" x="14" y={top - 36} width={w - 28} height={s.height + 40} rx="12" />

{#each s.rows as row (row.key)}
  {@const y = top + row.y}
  <g
    class="pick"
    data-testid="operations-live-unit"
    data-unit={row.key}
    role="button"
    tabindex="0"
    aria-pressed={!!chosen && row.units.includes(chosen)}
    onclick={() => onpick(row)}
    onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(row))}
  >
    <rect class="hit" x="22" y={y - s.rowH / 2} width={w - 40} height={s.rowH} />
    <line class="rule" x1="24" x2={w - 16} y1={y - s.rowH / 2} y2={y - s.rowH / 2} />
    {#if row.tone !== 'mute' || (chosen && row.units.includes(chosen))}
      <rect class="on {row.tone}" class:chosen={!!chosen && row.units.includes(chosen)} x="22" y={y - s.rowH / 2 + 1.5} width={w - 40} height={s.rowH - 3} rx="7" />
    {/if}
    <DrawPicto name={ICON[row.kind]} x={26} y={y - 8} />
    <text class={row.tone === 'mute' ? 'm' : row.tone === 'bad' ? 'b bad' : 'b'} x="50" y={y + 4.5}><title>{row.name}</title>{fit(row.name, nameRoom(row))}</text>
    <text class={row.tone === 'bad' ? 'b bad' : row.tone === 'run' ? 'b' : 'm'} x={s.x0 - 8} y={y + 4.5} text-anchor="end">{row.word}</text>
    {#if row.step}<path class="step" class:ahead={row.step.ahead} d={step(row.step, y)} />{/if}
    {#each row.segs as g, i (i)}
      {#if g.kind === 'down'}
        <rect class="seg down" x={g.x} y={y - h / 2} width={g.w} height={h} fill="url(#gd-stuck)"><title>{lasting(g)}</title></rect>
      {:else if g.kind === 'catching'}
        <rect class="seg catching" x={g.x} y={y - h / 2} width={g.w} height={h} fill="url(#op-warn)"><title>{lasting(g)}</title></rect>
      {:else if g.kind === 'checked'}
        <rect class="seg checked" x={g.x} y={y - h / 2} width={g.w} height={h} rx="5" fill="url(#gd-ok)" />
        <path class="tick" d="M{g.x + g.w / 2 - 6} {y}l4 4 7-8" />
      {:else if g.kind === 'review'}
        <rect class="seg review" x={g.x} y={y - h / 2} width={g.w} height={h} rx="5" fill="url(#op-warn)" />
        <path class="tick" d="M{g.x + g.w / 2} {y - 5}v6m0 3.5v.5" />
      {:else if g.kind === 'expected'}
        <rect class="seg expected" x={g.x} y={y - h / 2} width={g.w} height={h} />
      {:else}
        <rect class="seg gap" x={g.x} y={y - h / 2} width={g.w} height={h} fill="url(#gd-missing)" />
      {/if}
    {/each}
    {#if row.note}
      <text class={row.tone === 'bad' ? 'b bad' : row.tone === 'run' ? 'b' : 'm'} x={row.note.x} y={y + 4.5} text-anchor={row.note.end ? 'end' : 'start'}>{row.note.text}</text>
    {/if}
  </g>
{/each}

{#each ticks as v (v.at)}
  <line class="mark" x1={v.x} x2={v.x} y1={low + 4} y2={low + 9} />
  <text class="m" x={v.x} y={low + 22} font-size="12" text-anchor="middle">{at(v.at)}</text>
{/each}
{#if s.deadline}
  <line class="deadline" data-testid="operations-live-deadline" x1={s.deadline.x} x2={s.deadline.x} y1={top - 4} y2={low} />
  <text class="b" x={s.x1} y={low + 22} font-size="12" text-anchor="end">{t(planned ? 'opb.stairs.window' : 'opb.stairs.deadline', { time: at(s.deadline.at) })}</text>
{/if}
{#if s.nowX !== undefined}
  {@const px = Math.max(s.x0, Math.min(w - 16 - 132, s.nowX - 66))}
  <line class="now" x1={s.nowX} x2={s.nowX} y1={top - 34} y2={low + 6} />
  <rect class="pill" x={px} y={top - 58} width="132" height="24" rx="12" />
  <text class="b" x={px + 66} y={top - 41.5} text-anchor="middle">{t('opb.stairs.now', { time: at(now) })}</text>
{/if}
<!-- Over the line of now, on its own paper: the line must not cross the words. -->
{#if s.partial}
  <rect class="paper" x="45" y={top + s.height - 20} width={textWidth(s.partial, `13px ${family}`) + 10} height="18" rx="4" />
  <text class="m" data-testid="operations-live-partial" x="50" y={top + s.height - 7}>{s.partial}</text>
{/if}
{#if flag}
  <line class="flag" x1={flag.x} x2={flag.x} y1={top - 34} y2={top} />
  <text class="b done" x={Math.min(s.x1 - 100, flag.x + 6)} y={top - 41.5}>{t('opb.stairs.done', { time: at(flag.at) })}</text>
{/if}

<style>
  .body {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.2;
  }
  .paper {
    fill: var(--surface);
  }
  .rule {
    stroke: var(--border);
  }
  .on {
    stroke-width: 1.5;
  }
  .on.run {
    fill: color-mix(in srgb, var(--accent) 10%, var(--surface));
    stroke: var(--accent);
  }
  .on.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
  }
  .pick {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .on.mute.chosen {
    fill: color-mix(in srgb, var(--accent) 6%, var(--surface));
    stroke: var(--accent);
  }
  .on.chosen {
    stroke-width: 2.5;
  }
  .down {
    opacity: 0.75;
  }
  .catching {
    stroke: var(--warn);
    stroke-width: 1.2;
  }
  .checked {
    stroke: var(--ok);
  }
  .review {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .expected {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-width: 1.2;
    stroke-dasharray: 3 3;
  }
  .step {
    fill: none;
    stroke: var(--mute);
    stroke-width: 1.6;
  }
  .step.ahead {
    stroke-dasharray: 3 3;
  }
  .mark {
    stroke: var(--border-strong);
  }
  .deadline {
    stroke: var(--text);
    stroke-width: 1.2;
    stroke-dasharray: 2 4;
  }
  .now {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .pill {
    fill: color-mix(in srgb, var(--accent) 10%, var(--surface));
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .flag {
    stroke: var(--ok);
    stroke-width: 1.4;
    stroke-dasharray: 3 3;
  }
  text.b.done {
    fill: var(--ok-ink);
  }
  .tick {
    fill: none;
    stroke: var(--text);
    stroke-width: 2.2;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
