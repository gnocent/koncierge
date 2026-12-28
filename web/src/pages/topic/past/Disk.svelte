<script lang="ts">
  // The size on the disks, replicas included, and what a lower retention freed.
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import type { CurvePoint } from '../../../lib/api/flow';
  import { bytes } from '../../../lib/format';
  import { niceBytes } from '../../../lib/frieze';
  import { area } from '../../../lib/groupDraw';
  import { span } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { RuleLine } from '../../../lib/ruleLines';
  import { effectOf } from './effect';
  import type { PastFacts } from './facts';
  import Threshold from './Threshold.svelte';

  let { f, box, points, rules, was }: { f: PastFacts; box: FriezeBox; points: CurvePoint[]; rules: RuleLine[]; was?: (number | null)[] } = $props();

  const F = $derived(box.F);
  const hi = $derived(Math.max(1, ...[...f.size, ...(was ?? [])].map((v) => v ?? 0)) * 1.05);
  const k = $derived((box.h - 4) / hi);
  const base = $derived(box.y + box.h);
  const step = $derived(niceBytes(hi * 0.97));
  const freed = $derived.by(() => {
    for (const c of [...f.changes].reverse()) {
      const e = effectOf(c, points, f.changes);
      if (!e) continue;
      const at = c.at + e.after;
      const size = f.size[Math.min(f.size.length - 1, Math.max(0, Math.floor((at - f.from) / f.step)))] ?? 0;
      return { x: F.x(at * 1000) + 12, y: base - size * k - 9, words: t('tpast.draw.freed', { v: bytes(e.bytes), d: span(e.after) }) };
    }
    return null;
  });
</script>

{@render F.level(base - step * k, bytes(step))}
<linearGradient id="tpast-size" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="var(--accent)" stop-opacity="0.14" /><stop offset="1" stop-color="var(--accent)" stop-opacity="0.46" /></linearGradient>
{#each area(f.size, { x0: F.a, x1: F.b, base, k }) as s, i (i)}
  <path d={s.fill} fill="url(#tpast-size)" />
  <path class="size" data-curve="size" d={s.line} />
{/each}
{#if was}
  {#each area(was, { x0: F.a, x1: F.b, base, k }) as s, i (i)}<path class="past" data-curve="was" d={s.line} />{/each}
{/if}
{@render F.base(base)}
{#each rules as rule (rule.name)}
  <Threshold {F} {rule} y={base - rule.value * k} top={box.y} value={bytes(rule.value)} />
{/each}
{#if F.at !== null}<circle class="size dot" cx={F.mid(F.col)} cy={base - (f.size[F.col] ?? 0) * k} r="4" />{/if}
{#if freed && F.at === null}{@render F.said(Math.min(freed.x, F.b - freed.words.length * 7.6), freed.y, freed.words)}{/if}

<style>
  .size {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.75;
  }
  .size.dot {
    fill: var(--surface);
    stroke-width: 2;
  }
  .past {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.25;
  }
</style>
