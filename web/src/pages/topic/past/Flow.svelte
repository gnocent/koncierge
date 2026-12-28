<script lang="ts">
  // The first band: what is written above the line, what each consumer group reads below it, stacked, on one scale.
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import type { Cells } from '../../../lib/fil';
  import { mirror, nice } from '../../../lib/frieze';
  import { hour, per } from '../../../lib/groupSay';
  import { t } from '../../../lib/i18n';
  import type { RuleLine } from '../../../lib/ruleLines';
  import { total, type PastFacts } from './facts';
  import Threshold from './Threshold.svelte';

  let { f, box, rules, was, wasRead, usual, unread = false }: { f: PastFacts; box: FriezeBox; rules: RuleLine[]; was?: Cells; wasRead?: Cells; usual?: Cells; /** The server counts no reader. */ unread?: boolean } = $props();

  const F = $derived(box.F);
  const read = $derived(f.read ?? []);
  const m = $derived(mirror(box.y + 17, box.h - 17, [...f.made, ...(was ?? []), ...(usual ?? [])], [...read, ...(wasRead ?? [])], { step: nice }));
  const speed = (v: number) => t('tpast.top.perSecond', { v: per(v) });
  // The hour of the peak is that of the figures at the head.
  const top = (v: number) => t('tpast.draw.peak', { v: speed(v), time: hour(f.most?.at ?? f.to) });
</script>

{@render F.level(m.up + m.way * m.step * m.k, speed(m.step))}
{@render F.curve(f.made, m.up, m.k, 1, { paint: 'produced', past: was, key: 'made' })}
{#each f.reads as _, i (i)}
  {@const j = f.reads.length - 1 - i}
  {@render F.curve(total(f.reads.slice(0, j + 1).map((r) => r.cells), f.made.length), m.low, -m.k, 1, { paint: 'read', past: i ? undefined : wasRead, key: `g:${f.reads[j].group}` })}
{/each}
{#if usual}{@render F.curve(usual, m.up, m.k, 1, { dash: true, key: 'usual' })}{/if}
{@render F.base(m.up)}
{#if F.at === null}{@render F.peak(f.made, m.up, m.k, 1, top, 'produced')}{/if}
{#each rules as rule (rule.name)}
  <Threshold {F} {rule} y={m.up - rule.value * m.k} top={box.y} value={speed(rule.value)} />
{/each}
{@render F.dot(m.up - (f.made[F.col] ?? 0) * m.k, 'produced')}
{#if f.read}{@render F.dot(m.low + (f.read[F.col] ?? 0) * m.k, 'read')}{/if}
{#if unread && !f.reads.length && !f.near.length}{@render F.said(F.b - 12, m.up - 12, t('tpast.draw.unread'), { end: true, muted: true })}{/if}
