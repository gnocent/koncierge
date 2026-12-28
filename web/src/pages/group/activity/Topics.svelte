<script lang="ts">
  // One strip per topic, its colour the worst age column by column, its name written inside.
  import { zoomable } from '../zoom.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import { fitMiddle } from '../../../lib/fitText';
  import { bytes } from '../../../lib/format';
  import { agePaint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { reading } from '../../../lib/readout';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';
  import type { Chosen, DayFrame } from './frame';
  import { band, lagLine, when } from './read';
  import Ring from './Ring.svelte';

  const zoomAt = zoomable();
  let { f, size = null, chosen, onpick }: {
    f: DayFrame;
    /** Mean size of a message, when the group reads one topic only and the server says enough to know it. */
    size?: number | null;
    chosen: Chosen | null;
    onpick: (c: Chosen) => void;
  } = $props();

  const several = $derived(f.model.topics.length > 1);
  // Past the marks of a lag that began and ended at the left, over what was not collected.
  const nameX = $derived.by(() => {
    const spell = f.story.spell;
    if (!spell?.since || f.axis.x(spell.since) >= f.x.x0 + 250) return f.x.x0 + 5;
    return f.axis.x(spell.until ?? spell.since) + 10;
  });
  const rows = $derived(
    f.model.topics.slice(0, f.layout.topics).map((topic, i) => {
      const off = topic.rows.length > 0 && topic.rows.every((r) => r.past);
      const y = f.y.topics.y + i * (f.layout.topic + 4);
      const name = fitMiddle(topic.name, Math.max(60, f.x.xn - nameX - 30), '600 13px sans-serif');
      // The rows of a large group have no column: its only topic is the whole.
      const ages = f.crowd && f.model.topics.length === 1 ? f.model.total.behindCells : topic.behindCells;
      return { topic, off, y, name, ages };
    }),
  );
  let measure: CanvasRenderingContext2D | null = null;
  const wide = (s: string) => {
    measure ??= document.createElement('canvas').getContext('2d');
    if (!measure) return s.length * 7.5;
    measure.font = `600 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
    return measure.measureText(s).width;
  };
</script>

<!-- No group without a strip: the band of the lines of a large group takes the same name. -->
{#if rows.length}
<g data-testid="activity-topics">
  <text class="b" x="14" y={f.y.topics.y + 14.5}>{t(several ? 'gactivity.topics' : 'gactivity.topic')}</text>
{#each rows as { topic, off, y, name, ages } (topic.name)}
  <DrawPick data-testid="activity-pick" data-kind="topic" data-key={topic.name} label={t('gactivity.pick.topic', { name: topic.name })} pressed={chosen?.kind === 'topic' && chosen.key === topic.name} zoom={zoomAt({ kind: 'topic', key: topic.name }, f.x.v1 - 10, y + f.layout.topic / 2)} onpick={() => onpick({ kind: 'topic', key: topic.name })}>
    <Ring y={y - 3} h={f.layout.topic + 5.5} w={f.w} on={chosen?.kind === 'topic' && chosen.key === topic.name} />
    <g use:reading={band(f, ages.length, (i) => ({ when: when(f.model.win, i), lines: [lagLine(ages[i], topic.name)] }))}>
      <Strip paints={off ? ages.map(() => 'url(#gd-missing)') : ages.map((a) => agePaint(a))} x0={f.x.x0} x1={f.x.xe} {y} h={f.layout.topic} r={5} />
      <rect class="plate" x={nameX} y={y + 2} width={wide(name) + 16} height="16" rx="4" />
      <text class="b" x={nameX + 8} y={y + 14.5}>{name}</text>
    </g>
    <!-- Which one is at fault when there are several; alone, the figures have said it. -->
    {#if several}
      <text class="b {off ? 'bad' : (lateTone(topic) ?? (topic.undated ? 'm' : 'ok'))}" x={f.x.v0} y={y + 14.5}
        >{off ? t('gactivity.topic.past') : topic.late ? t('gactivity.topic.late', { late: topic.late, n: topic.partitions }) : topic.undated ? tn('gactivity.undated', topic.undated) : t('gactivity.ontime')}</text>
    {:else if size !== null}
      <text class="m" x={f.x.v0} y={y + 14.5}>{t('gactivity.topic.size', { size: bytes(size) })}</text>
    {/if}
  </DrawPick>
{/each}
</g>
{/if}

<style>
  .plate {
    fill: var(--surface);
    fill-opacity: 0.88;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  text.warn {
    fill: var(--warn-ink);
  }
</style>
