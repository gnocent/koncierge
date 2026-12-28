<script lang="ts">
  // The settings of the topic, a box each (what it is, what it does, whether it does it), then the others on a line.
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitLines, fitMiddle, textWidth } from '../../../lib/fitText';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { boxCount, sketchOf, type BoxesFrame } from './boxes';
  import type { Setting, SettingsFacts } from './facts';
  import { fromSay, originSay, settingSay, valueSay } from './say';
  import Sketch from './Sketch.svelte';

  let { f, facts, w, chosen, onpick }: { f: BoxesFrame; facts: SettingsFacts; w: number; chosen: string; onpick: (key: string) => void } = $props();

  const words = { t, tn };
  const FONT = '13px sans-serif';
  const BIG = '600 18px sans-serif';
  const line = (text: string, room: number) => fitLines(text, room, FONT, 1);
  const told = (s: Setting) => [`${s.key} = ${valueSay(s, s.key, words)}`, fromSay(s, words), settingSay(s, facts, words).says].filter(Boolean).join(', ');
  const mark = (s: Setting) => (s.ok === null ? null : s.ok ? ('ok' as const) : (s.level ?? 'warn'));
  const head = $derived.by(() => {
    if (!facts.mine.length) return t('tset.box.nothing');
    const lined = f.chips.length && f.boxes.length === boxCount(w);
    return lined ? t('tset.box.headMore', { n: f.boxes.length }) : t('tset.box.head');
  });
</script>

{#if facts.refused}
  <rect class="refused" x="14" y="22" width={w - 28} height="134" rx="10" fill="url(#gd-missing)" />
  <rect class="paper" x={w / 2 - 260} y="58" width="520" height="62" rx="9" />
  <text class="b" x={w / 2} y="84" text-anchor="middle">{t('tset.box.refused')}</text>
  <text class="m" x={w / 2} y="106" text-anchor="middle">{t('tset.box.refusedWhy')}</text>
{:else}
  <text class="m" x="14" y="13">{head}</text>
  {#each f.boxes as b (b.s.key)}
    {@const s = b.s}
    {@const said = settingSay(s, facts, words)}
    {@const value = fitLines(valueSay(s, s.key, words), b.w - 24, BIG, 1)}
    {@const from = fromSay(s, words)}
    {@const sketch = sketchOf(s, facts)}
    {@const state = mark(s)}
    <DrawPick label={told(s)} pressed={chosen === s.key} onpick={() => onpick(s.key)} data-testid="config-box-{s.key}">
      <g use:tip={said.hint ?? told(s)}>
        <rect class="box" class:on={chosen === s.key} class:warn={s.level === 'warn'} class:bad={s.level === 'bad'} x={b.x} y={b.y} width={b.w} height={b.h} rx="10" />
        <text class="b" x={b.x + 12} y={b.y + 21}>{fitMiddle(s.key, b.w - 48, `600 ${FONT}`)}</text>
        {#if state}<DrawMark x={b.x + b.w - 18} y={b.y + 16} r={7} {state} label={said.says || s.key} />{/if}
        <text class="big" x={b.x + 12} y={b.y + 46}>{value}</text>
        {#if textWidth(value, BIG) + textWidth(from, FONT) + 34 < b.w}<text class="m" x={b.x + b.w - 12} y={b.y + 45} text-anchor="end">{from}</text>{/if}
        {#if sketch}<Sketch {sketch} level={s.level} x={b.x + 12} y={b.y + 62} w={b.w - 24} />{/if}
        <text class={s.level ? `b ${s.level}-ink` : ''} x={b.x + 12} y={b.y + b.h - 29}>{line(said.says, b.w - 24)}</text>
        <text class="m" x={b.x + 12} y={b.y + b.h - 11}>{line(said.why, b.w - 24)}</text>
      </g>
    </DrawPick>
  {/each}
  {#each f.chips as c (c.s.key)}
    {@const state = mark(c.s)}
    <DrawPick label={told(c.s)} pressed={chosen === c.s.key} onpick={() => onpick(c.s.key)} data-testid="config-chip-{c.s.key}">
      <g use:tip={[told(c.s), originSay(c.s, words)].join(' · ')}>
        <rect class="box" class:on={chosen === c.s.key} class:other={!c.s.mine} x={c.x} y={c.y} width={c.w} height="23" rx="7" />
        {#if state}<DrawMark x={c.x + 14} y={c.y + 11.5} r={5.5} {state} label={told(c.s)} />{/if}
        <text x={c.x + 27} y={c.y + 16}>{c.s.key} <tspan class="b">{fitLines(c.value, c.w - 40 - textWidth(c.s.key, FONT), `600 ${FONT}`, 1)}</tspan></text>
      </g>
    </DrawPick>
  {/each}
{/if}

<style>
  text {
    fill: var(--text);
    font-size: var(--t2);
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
  .big {
    font-size: var(--t4);
    font-weight: 600;
  }
  .warn-ink {
    fill: var(--warn-ink);
  }
  .bad-ink {
    fill: var(--bad-ink);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .box.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .other {
    stroke-dasharray: 4 3;
  }
  .refused {
    opacity: 0.6;
    stroke: var(--muted);
    stroke-dasharray: 6 5;
  }
  .paper {
    fill: var(--surface);
  }
</style>
