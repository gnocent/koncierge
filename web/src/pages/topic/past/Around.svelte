<script lang="ts">
  // What happened next to the topic, on two lines: its consumer groups, then the brokers and the topic itself; a third, only when
  // there are some, for the gestures (a point, with its author) and the operations (a span).
  import type { FriezeBox } from '../../../components/group/draw/frieze.types';
  import { span } from '../../../lib/groupSay';
  import { t, type Key } from '../../../lib/i18n';
  import { markTitle } from '../../../lib/markTitle';
  import { timeOfDay } from '../../../lib/format';
  import { aroundBand, aroundTone, aroundWords, type AroundSpan } from './frame';
  import type { PastFacts } from './facts';

  let { f, box }: { f: PastFacts; box: FriezeBox } = $props();

  const F = $derived(box.F);
  const lines = $derived(aroundBand(f, { x: F.x, a: F.a, b: F.b, y: box.y, h: box.h }));

  function labelled(line: AroundSpan[]) {
    const words = line.map(say);
    const at = aroundWords(line, words.map((w) => w.length * 7.1 + 16), F.b, F.a);
    return line.map((s, i) => ({ s, words: words[i], ...at[i] }));
  }

  // The bubble adds the hour of what is told.
  const hours = (s: AroundSpan) => ((s.deed === 'operation' || s.deed === 'job') && s.to !== null && s.to > s.from ? t('bpast.mark.fromTo', { from: timeOfDay(s.from * 1000), to: timeOfDay(s.to * 1000) }) : timeOfDay(s.from * 1000));
  const bubble = (s: AroundSpan, words: string) => (s.deed === 'gesture' || s.deed === 'operation' || s.deed === 'job' || !s.alert ? `${words}, ${hours(s)}` : words);

  function say(s: AroundSpan): string {
    if (s.deed) {
      const what = markTitle(s.deed, s.type, s.details);
      return s.by ? t('tpast.around.by', { what, by: s.by }) : what;
    }
    if (s.kind === 'group' && !s.alert) return t('tpast.around.alert', { name: s.name, alert: markTitle('change', s.type) });
    if (s.alert) {
      // A threshold of the operators is said by the name they gave it.
      const alert = s.type.startsWith('rule_crossed:') ? s.type.slice('rule_crossed:'.length) : t(`alerts.kind.${s.type.split(':')[0]}` as Key);
      return s.kind === 'group' ? t('tpast.around.alert', { name: s.name, alert }) : alert;
    }
    if (s.type === 'broker_left') return s.to === null ? t('tpast.change.brokerLeft', { id: s.name }) : t('tpast.around.absent', { id: s.name, d: span(s.to - s.from) });
    if (s.type === 'broker_joined') return t('tpast.around.back', { id: s.name });
    if (s.type === 'broker_restarted') return t('tpast.around.restarted', { id: s.name });
    return t('tpast.around.broker', { id: s.name });
  }
</script>

{#each lines as line, i (i)}
  {@const c = box.y + (box.h * (2 * i + 1)) / (2 * lines.length)}
  {@const hh = Math.min(20, box.h / lines.length - 2)}
  <line class="rail" x1={F.a} x2={F.b} y1={c} y2={c} />
  {#each labelled(line) as { s, words, x, end, inside, free }, j (j)}
    <g data-testid="topic-past-near">
      {#if aroundTone(s) === 'gesture'}
        <circle class="point" cx={s.x + s.w / 2} cy={c} r="5" />
      {:else}
        <rect class="near" class:deed={aroundTone(s) === 'span'} class:calm={aroundTone(s) === 'calm'} x={s.x} y={c - hh / 2} width={s.w} height={hh} rx={Math.min(6, s.w / 3)} />
      {/if}
      <title>{bubble(s, words)}</title>
      {#if free}<text class="halo" class:m={!inside} {x} y={c + 4.5} font-size="13" text-anchor={end ? 'end' : 'start'}>{words}</text>{/if}
    </g>
  {/each}
  {#if !line.length}<text class="m halo" x={(F.a + F.b) / 2} y={c + 4.5} text-anchor="middle">{t('tpast.around.none')}</text>{/if}
{/each}

<style>
  .rail {
    stroke: var(--border);
  }
  .near {
    fill: color-mix(in srgb, var(--bad) 18%, var(--surface));
    stroke: var(--bad);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
  .near.deed {
    fill: color-mix(in srgb, var(--mark-gesture, #4655d4) 18%, var(--surface));
    stroke: var(--mark-gesture, #4655d4);
  }
  .near.calm {
    fill: color-mix(in srgb, var(--muted) 16%, var(--surface));
    stroke: var(--muted);
  }
  .point {
    fill: color-mix(in srgb, var(--accent-2) 55%, var(--surface));
    stroke: var(--accent-2);
    stroke-width: 1.5;
  }
  rect.near ~ text:not(.m) {
    stroke: color-mix(in srgb, var(--bad) 18%, var(--surface));
  }
</style>
