<script lang="ts">
  // The open lane of the events: a row for each kind of object, counted by columns, its gravest told on it, and under a cause what it
  // did: its box on the brokers, the partitions that miss a copy, the consumer groups that moved at the same time.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Cause from '../../components/lanes/Cause.svelte';
  import LaneRow from '../../components/lanes/LaneRow.svelte';
  import Link from '../../components/lanes/Link.svelte';
  import { KINDS, columns } from '../../components/lanes/columns';
  import type { TallCtx } from '../../components/lanes/types';
  import type { LanesRead } from '../../lib/api/chronicle';
  import { fitLines, fitMiddle, textWidth } from '../../lib/fitText';
  import { num, shortTime } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { beside, kindRows, places, readable, steps, type Told } from './tall';

  let { ctx, answer }: { ctx: TallCtx; answer: LanesRead } = $props();

  const rows = $derived(kindRows(answer));
  const cause = $derived(ctx.focus?.kind === 'cause');
  const m = $derived(answer.moment);
  const at = $derived(places(rows.map((r) => r.key), ctx.y, ctx.h, cause));
  const xc = $derived(cause ? ctx.x(ctx.focus!.at) : 0);
  const edge = $derived(ctx.lens ? ctx.b : ctx.x1);
  // Where the box of the cause stands: none here when it is on the lane of the alerts.
  const box = $derived.by(() => {
    const i = rows.findIndex((r) => r.key === (ctx.focus?.row ?? 'brokers'));
    return i < 0 ? undefined : { y: at[i].y + at[i].h / 2, h: Math.max(36, Math.min(44, at[i].h - 8)) };
  });
  const from = $derived(box && { x: xc, y: box.y, h: box.h });
  // The text of a cause keeps to the frame.
  const spot = (head: string, under: string) =>
    beside(Math.max(textWidth(head, '600 13px sans-serif'), textWidth(under, '12px sans-serif')), xc, ctx.lens ? ctx.a : ctx.x0, edge);

  const curve = $derived.by(() => {
    const i = rows.findIndex((r) => r.key === 'partitions');
    if (!cause || !m?.isr?.length || i < 0) return undefined;
    const top = Math.max(...m.isr.map(([, n]) => n));
    if (!top) return undefined;
    const base = at[i].y + at[i].h - 6;
    const high = Math.max(8, Math.min(50, at[i].h - 16));
    const line = steps(m.isr, ctx.focus!.at, Math.min(ctx.focus!.to, ctx.now)).map(([ms, n]) => `${ctx.x(ms)} ${base - (n * high) / top}`);
    const last = line[line.length - 1].split(' ')[0];
    return { line: `M${line.join('L')}`, area: `M${line.join('L')}L${last} ${base}Z`, mid: base - high / 2 };
  });
  const partitions = $derived.by(() => {
    const i = rows.findIndex((r) => r.key === 'partitions');
    if (!cause || i < 0 || m?.partitions === undefined || !m.partitions) return undefined;
    const least = (n: number, words: string) => (m.at_least ? t('evb.tall.atLeast', { what: words }) : words);
    const under = m.offline ? least(m.offline, t('evb.top.offline', { n: num(m.offline) })) : m.leaders ? least(m.leaders, tn('evb.tall.leaders', m.leaders)) : '';
    // Where its first bar stands in the frame: the words end before it.
    const bars = [...rows[i].cells, ...rows[i].inner].filter((c) => c.n > 0 && ctx.inside(c.at)).map((c) => ctx.x(c.at));
    const first = bars.length ? Math.min(...bars) : undefined;
    return { first, n: m.partitions, y: curve?.mid ?? at[i].y + at[i].h / 2, foot: at[i].y + at[i].h - 6, head: least(m.partitions, tn('evb.tall.partitions', m.partitions)), short: least(m.partitions, tn('evb.tall.partitions.short', m.partitions)), under, bad: !!m.offline };
  });
  const groups = $derived.by(() => {
    const i = rows.findIndex((r) => r.key === 'groups');
    if (!cause || i < 0 || !m?.groups?.length) return undefined;
    const n = m.groups_total ?? m.groups.length;
    return { n, y: at[i].y + at[i].h / 2, head: tn('evb.tall.groups', n), names: m.groups.join(', ') + (n > m.groups.length ? ` ${tn('evb.tall.others', n - m.groups.length)}` : '') };
  });

  const toldText = (e: Told) => (e.count > 1 ? `${e.subject} × ${num(e.count)}` : `${e.subject} · ${tk(`event.${e.type}`, {}, e.type)}`);
  // The gravest of a row, outside the frame, each where no other stands.
  function labels(told: Told[]) {
    const taken: [number, number][] = [];
    return told.flatMap((e) => {
      if (ctx.lens && ctx.inside(e.ts)) return [];
      const x = ctx.x(e.ts);
      const before = ctx.lens && e.ts < ctx.focus!.from;
      const hi = before ? ctx.a - 4 : ctx.x1;
      const whole = toldText(e);
      // Past the frame the room may be a few letters: the words are then written before the date, over the end of the frame.
      const after = !before && ctx.lens;
      const lo = !after ? ctx.x0 : hi - ctx.b - 28 >= textWidth(whole, '12px sans-serif') ? ctx.b + 4 : Math.max(ctx.a + 4, hi - 244);
      const words = fitMiddle(whole, Math.min(220, hi - lo - 24), '12px sans-serif');
      const w = textWidth(words, '12px sans-serif') + 24;
      const left = Math.max(lo, Math.min(x - 11, hi - w));
      if (hi - lo < 60 || !readable(words, whole) || taken.some(([p, q]) => left < q && left + w > p)) return [];
      taken.push([left, left + w + 4]);
      return [{ e, x: left, w, words, whole: `${whole}, ${shortTime(e.ts)}` }];
    });
  }
</script>

{#each rows as r, i (r.key)}
  {@const p = at[i]}
  {@const told = labels(r.told)}
  {@const paths = columns(ctx, [...r.cells, ...(cause && ctx.lens ? [] : r.inner)], p.y + p.h - 5, Math.max(4, Math.min(46, p.h - (told.length ? 30 : 12))))}
  <LaneRow {ctx} y={p.y} h={p.h} icon={r.icon} name={t(`evb.kind.${r.key}` as Key)} total={r.total} />
  {#each KINDS as kind (kind)}
    {#if paths[kind]}<path class={kind} d={paths[kind]} />{/if}
  {/each}
  {#if r.total === null && answer.partitions_from !== undefined}
    <text class="m" x={ctx.x0 + 8} y={p.y + p.h / 2 + 4.5}>{t('evb.top.notKept')}</text>
  {/if}
  <!-- No key: one object may have the same event twice at one date, as two rebalances read at once. -->
  {#each told as l}
    {@const id = `event:${l.e.ts}:${l.e.type}`}
    <DrawPick label={l.whole} pressed={ctx.chosen === id} onpick={() => ctx.pick(id)} zoom={ctx.zoom?.id === id ? { x: l.x + l.w, y: p.y + 4, name: ctx.zoom.name } : undefined} data-testid="events-told">
    <g class="told {l.e.level}">
      <title>{l.whole}</title>
      <rect x={l.x} y={p.y + 4} width={l.w} height="19" rx="6" />
      <circle cx={l.x + 10} cy={p.y + 13.5} r="4" />
      <text x={l.x + 18} y={p.y + 18} font-size="12">{l.words}</text>
    </g>
    </DrawPick>
  {/each}
{/each}

{#if cause}
  {#if curve}
    <path class="area" d={curve.area} />
    <path class="curve" d={curve.line} />
  {/if}
  {#if from && partitions}<Link {from} to={{ x: xc + 40, y: partitions.y }} tie="established" n={partitions.n} />{/if}
  {#if from && groups}<Link {from} to={{ x: xc + 40, y: groups.y }} tie="time" n={groups.n} />{/if}
  {#if partitions}
    {@const free = spot(partitions.head, partitions.under)}
    {@const x = free.anchor === 'end' && partitions.first !== undefined ? Math.min(free.x, partitions.first - 6) : free.x}
    {@const kept = free.room - (free.x - x)}
    <!-- Cut by its frame, the sentence goes on to the edge of the drawing. -->
    <!-- Where the sentence does not fit in its frame, the same facts in fewer words. -->
    {@const head = textWidth(partitions.head, '600 13px sans-serif') > kept ? partitions.short : partitions.head}
    {@const s = { ...free, x, room: x < free.x && textWidth(head, '600 13px sans-serif') > kept ? x - ctx.x0 - 8 : kept }}
    <!-- In a low row both lines stand above the foot of the curve. -->
    {@const y = partitions.under ? Math.min(partitions.y, partitions.foot - 20) : partitions.y}
    <g data-testid="events-curve">
      <title>{partitions.head}{partitions.under ? `, ${partitions.under}` : ''}</title>
      <text class="b said" text-anchor={s.anchor} x={s.x} y={y - (partitions.under ? 2 : -4)}>{fitLines(head, s.room, '600 13px sans-serif', 1)}</text>
      {#if partitions.under}<text class="said {partitions.bad ? 'b bad' : 'm'}" text-anchor={s.anchor} x={s.x} y={y + 14} font-size="12">{fitLines(partitions.under, s.room, '12px sans-serif', 1)}</text>{/if}
    </g>
  {/if}
  {#if groups}
    {@const s = spot(groups.head, '')}
    <g data-testid="events-moved">
      <title>{groups.head} : {groups.names}</title>
      <text class="b said" text-anchor={s.anchor} x={s.x} y={groups.y - 2}>{fitMiddle(groups.head, s.room, '600 13px sans-serif')}</text>
      <text class="m said" text-anchor={s.anchor} x={s.x} y={groups.y + 14} font-size="12">{fitMiddle(groups.names, s.room, '12px sans-serif')}</text>
    </g>
  {/if}
  {#if box}<Cause {ctx} y={box.y} h={box.h} />{/if}
{/if}

<style>
  .normal {
    fill: color-mix(in srgb, var(--muted) 36%, var(--surface));
  }
  .expected {
    fill: color-mix(in srgb, var(--warn) 40%, var(--surface));
  }
  .off {
    fill: color-mix(in srgb, var(--warn) 65%, var(--surface));
  }
  path.warn {
    fill: var(--warn);
  }
  path.bad {
    fill: var(--bad);
  }
  .told rect {
    fill: var(--surface);
    stroke: var(--warn);
  }
  .told circle {
    fill: var(--warn);
  }
  .told.severe rect {
    stroke: var(--bad);
  }
  .told.severe circle {
    fill: var(--bad);
  }
  .area {
    fill: color-mix(in srgb, var(--warn) 22%, transparent);
  }
  .curve {
    fill: none;
    stroke: var(--warn);
    stroke-width: 1.6;
    stroke-linejoin: round;
  }
  .said {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3;
  }
</style>
