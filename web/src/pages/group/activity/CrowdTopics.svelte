<script lang="ts">
  // The topics of a large group by family, or the partitions of the only topic: the ones that wait the most named, with what comes at
  // their rate, the others a line each. Up to date, each line is as tall as what is produced for it.
  import { zoomable } from '../zoom.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { fitMiddle } from '../../../lib/fitText';
  import { partitionKey } from '../../../lib/groupChoice';
  import type { CrowdLine } from '../../../lib/groupCrowd';
  import { t, tn } from '../../../lib/i18n';
  import { reading } from '../../../lib/readout';
  import { heatPaths, topicPlaces } from './crowd';
  import type { Chosen, DayFrame } from './frame';
  import { backlogLine, band, lagLine, when } from './read';
  import Ring from './Ring.svelte';
  import { count, DASH, per } from './say';
  import { zones } from './zones';

  const zoomAt = zoomable();
  let { f, chosen, onpick }: { f: DayFrame; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  const lines = $derived(f.crowd!.lines);
  const by = $derived(lines.by);
  const late = $derived(f.model.total.late > 0);
  const top = $derived(f.y.partitions.y);
  const places = $derived(topicPlaces(lines.rows, f.crowd!.bands, top, late));
  const one = $derived(f.model.topics.length === 1);

  const nameOf = (l: CrowdLine) => {
    const own = by === 'partition' ? `p${l.name}` : l.name;
    return l.last === undefined ? own : `${own} … ${by === 'partition' ? `p${l.last}` : l.last}`;
  };
  const choiceOf = (l: CrowdLine): Chosen | null => {
    if (l.count > 1) return null;
    return by === 'partition' ? { kind: 'partition', key: partitionKey(f.model.topics[0].name, Number(l.key)) } : { kind: by, key: l.key };
  };
  const unread = (v: number | null) => t('gactivity.crowd.unread', { v: v === null ? DASH : count(v) });
  // The column under the pointer, then what the line is and what it carries now.
  const read = (l: CrowdLine) => (i: number) => ({
    when: when(f.model.win, i),
    lines: [backlogLine(l.cells[i], l.behindCells[i]), lagLine(l.behindCells[i])],
    more: [nameOf(l), ...(by === 'family' ? [tn('gactivity.crowd.topics', l.topics)] : []), tn('gfilter.partitions', l.partitions), t('gfilter.rate', { v: per(l.produced) })].join(', '),
  });

  const head = $derived.by(() => {
    const all = one ? (f.model.total.partitions) : f.model.topics.length;
    const waiting = one ? f.model.total.late : f.crowd!.story.topicsLate;
    const family = by === 'family' ? `, ${t('gactivity.crowd.byFamily')}${lines.stem ? ` ${lines.stem}*` : ''}` : '';
    if (!late && f.model.total.undated) return `${tn('gactivity.undated', f.model.total.undated)}${family}`;
    if (!late) return `${tn('gactivity.crowd.ontime', all)}${family}${f.w >= 1100 ? `, ${t('gactivity.crowd.height')}` : ''}`;
    return `${waiting === null ? tn('gactivity.crowd.topics', all) : t('gactivity.crowd.late', { late: count(waiting), n: count(all) })}${family}`;
  });

  // The age line of each named area: what is left to read, at the colour of its age, and where it goes at its rate.
  const k = $derived((f.crowd!.bands.row - 6) / Math.max(1, ...places.named.flatMap((p) => [end(p.line) ?? 0, ...p.line.cells.map((v) => v ?? 0)])));
  function end(l: CrowdLine) {
    // No projection where a rate is not known.
    return l.read === null || l.produced === null ? null : Math.max(0, (l.lag ?? 0) + (l.produced - l.read) * f.ahead);
  }

  const heat = $derived(heatPaths(places.rest.map((p) => ({ cells: p.line.behindCells, y: p.y, h: Math.max(0.5, p.h - (late ? p.h * 0.26 : p.h >= 13 ? 2.5 : p.h > 3 ? 1.2 : 0.4)) })), f.x.x0, f.x.xe, f.model.win.cols));
  const restZones = $derived(places.rest.map((p) => {
    const c = choiceOf(p.line);
    return { y0: p.y, y1: p.y + p.h, read: read(p.line), pick: c ? () => onpick(c) : undefined };
  }));
  const from = $derived(places.rest[0]?.y ?? 0);
  const to = $derived((places.rest.at(-1)?.y ?? 0) + (places.rest.at(-1)?.h ?? 0));
  // Up to date, the lines tall enough have their name; the rest is said in one.
  const named = $derived(late || places.rest.some((p) => p.line.count > 1) ? [] : places.rest.filter((p, i) => p.h >= 13 || (!i && p.h >= 6)));
  const others = $derived.by(() => {
    const list = places.rest.slice(named.length).map((p) => p.line);
    const n = list.reduce((a, l) => a + l.count, 0);
    if (!n) return null;
    const who = tn(`gactivity.crowd.others.${by}`, n);
    const start = named.length ? named.at(-1)!.y + named.at(-1)!.h : from;
    if (late) {
      const waits = list.reduce((a, l) => a + (l.lag ?? 0), 0);
      const still = list.some((l) => l.late);
      // A line without its partitions at hand is judged with the whole.
      const undated = list.some((l) => (l.rows.length ? l.rows.some((r) => r.undated) : f.model.total.undated > 0));
      return { y: start, first: still || undated ? who : tn('gactivity.crowd.othersOk', n), ok: !still && !undated, second: still ? unread(waits) : undated ? tn('gactivity.undated', f.model.total.undated) : '' };
    }
    const rates = list.filter((l) => l.count === 1).map((l) => l.produced).filter((v): v is number => v !== null);
    const hi = rates.length ? Math.max(...rates) : null;
    return { y: start, first: who, ok: false, second: hi === null ? '' : t('gactivity.crowd.rate', { lo: per(Math.min(...rates), hi), hi: per(hi) }) };
  });
  const NAME = '600 13px sans-serif';
</script>

<g data-testid={one ? 'activity-partitions' : 'activity-topics'} data-anchor="partitions">
  <text class="b" x="14" y={top + 11}>{t(one ? 'gactivity.partitions' : 'gactivity.topics')}</text>
  <text class="m" x={f.x.x0 + 5} y={top + 11}>{head}</text>
  {#each places.named as p, i (i)}
    {@const c = choiceOf(p.line)!}
    {@const on = chosen?.kind === c.kind && chosen.key === c.key}
    {@const base = p.y + p.h - 2}
    <DrawPick data-testid="activity-pick" data-kind={c.kind} data-key={c.key} label={nameOf(p.line)} pressed={on} zoom={zoomAt(c, f.x.x0 - 1, p.y + p.h / 2)} onpick={() => onpick(c)}>
      <Ring y={p.y - 1} h={p.h + 2} w={f.w} {on} />
      <rect class="hold" x={f.x.x0} y={p.y} width={Math.max(0, f.x.v1 - f.x.x0)} height={p.h} />
      <g use:reading={band(f, p.line.cells.length, read(p.line))}>
        <rect class="hold" x={f.x.x0} y={p.y} width={Math.max(0, f.x.xe - f.x.x0)} height={p.h} />
        <AgedArea curve="lag" cells={p.line.cells} ages={p.line.behindCells} x0={f.x.x0} x1={f.x.xe} {base} {k} />
      </g>
      <line class="base" x1={f.x.x0} x2={f.x.xe} y1={base} y2={base} />
      {#if f.ahead && p.line.lag !== null && end(p.line) !== null}<line class="ahead" x1={f.x.xn} x2={f.x.x1} y1={base - p.line.lag * k} y2={base - end(p.line)! * k} />{/if}
      <text class="b" x={f.x.l - 10} y={p.y + p.h / 2 + 4.5} text-anchor="end">{fitMiddle(nameOf(p.line), f.x.l - 24, NAME)}</text>
      <text class="b {lateTone(p.line) ?? ''}" x={f.x.v0} y={p.y + p.h / 2 + 4.5}>{unread(p.line.lag)}</text>
    </DrawPick>
  {/each}
  {#each heat as p (p.paint)}<path d={p.d} fill={p.paint} />{/each}
  {#if places.rest.length}
    <rect class="zone" x={f.x.x0} y={from} width={Math.max(0, f.x.xe - f.x.x0)} height={Math.max(0, to - from)} use:zones={{ f, n: f.model.win.cols, list: restZones }} data-testid="activity-thin" />
  {/if}
  {#each named as p, i (i)}
    <text class="b" x={f.x.l - 10} y={p.y + p.h / 2 + 3.5} text-anchor="end">{fitMiddle(nameOf(p.line), f.x.l - 24, NAME)}</text>
    <text class="b" x={f.x.v0} y={p.y + p.h / 2 + 3.5}>{per(p.line.produced)} msg/s</text>
  {/each}
  {#if others}
    {@const mid = (others.y + to) / 2}
    {@const tall = to - others.y >= 32 && !!others.second}
    <text class="b" class:ok={others.ok} x={f.x.v0} y={tall ? mid - 3 : mid + 4.5}>{others.first}</text>
    {#if tall}<text class={late && !others.ok && places.rest.some((p) => p.line.late) ? `b ${lateTone(f.model.total) ?? 'bad'}` : 'm'} x={f.x.v0} y={mid + 14}>{others.second}</text>{/if}
  {/if}
</g>

<style>
  .zone,
  .hold {
    fill: transparent;
    cursor: pointer;
  }
  .base {
    stroke: var(--border-strong);
    pointer-events: none;
  }
  .ahead {
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 4 4;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  text.warn {
    fill: var(--warn-ink);
  }
</style>
