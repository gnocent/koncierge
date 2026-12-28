<script lang="ts">
  // The partitions: the late ones tall, with what comes at their rate, the others thin; folded, one line for those of a member or a machine.
  import { zoomable } from '../zoom.svelte';
  import { lateTone } from '../../../lib/groupHolder';
  import AgedArea from '../../../components/group/draw/AgedArea.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';
  import type { Cells } from '../../../lib/fil';
  import { fitMiddle } from '../../../lib/fitText';
  import { partitionKey } from '../../../lib/groupChoice';
  import { agePaint, area } from '../../../lib/groupDraw';
  import type { Owner } from '../../../lib/groupDay';
  import type { Row } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { reading } from '../../../lib/readout';
  import { partsSaid } from './facts';
  import type { Chosen, DayFrame } from './frame';
  import Holes from './Holes.svelte';
  import { backlogLine, band, lagLine, when } from './read';
  import Ring from './Ring.svelte';
  import { count, DASH, per, span } from './say';

  const zoomAt = zoomable();
  let { f, chosen, onpick }: { f: DayFrame; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  const L = $derived(f.layout);
  const fold = $derived(L.folded);
  const late = $derived(fold ? [] : f.story.late.slice(0, L.nLate));
  const owners = $derived(fold ? f.story.owners.slice(0, L.nLate) : []);
  const several = $derived(f.model.topics.length > 1);
  const partition = (r: Row) => partitionKey(r.topic, r.partition);
  const is = (kind: Chosen['kind'], key: string) => chosen?.kind === kind && chosen.key === key;

  /** Where a lag of `lag` messages rising at `pace` msg/s stands after what is to come. */
  const ahead = (lag: number, pace: number) => Math.max(0, lag + pace * f.ahead);
  const paceOf = (r: Row) => (r.read === null || r.produced === null ? null : r.produced - r.read);
  const top = (cells: Cells) => Math.max(0, ...cells.map((v) => v ?? 0));
  // One scale for every late line.
  const k = $derived(
    (L.late - 5) / Math.max(1, ...late.flatMap((r) => [top(r.lagCells), r.lag ?? 0, ahead(r.lag ?? 0, paceOf(r) ?? 0)])),
  );
  const kf = $derived((L.late - 6) / Math.max(1, ...owners.flatMap((o) => [top(o.lagCells), ahead(o.lag ?? 0, o.pace ?? 0)])));

  const start = $derived(f.y.partitions.y + (fold ? 18 : 0));
  const lateEnd = $derived(start + L.nLate * L.late);

  // Up to date: those past the end of the log first; many of them, each as tall as what it carries, the strongest first.
  const calm = $derived.by(() => {
    const all = f.story.calm.slice(0, L.nCalm);
    const gone = all.filter((r) => r.past > 0);
    let rest = all.filter((r) => !r.past);
    const heavy = rest.length > 24;
    const load = rest.reduce((a, r) => a + (r.produced ?? 0), 0);
    if (heavy) rest = [...rest].sort((a, b) => (b.produced ?? 0) - (a.produced ?? 0));
    const c0 = lateEnd + (L.nLate && all.length ? 5 : 0);
    let y = c0;
    let from = c0;
    let alone = 0;
    const lines = [...gone, ...rest].map((r) => {
      const own = heavy && !r.past;
      const h = own && load ? Math.max(1, (rest.length * L.calm * (r.produced ?? 0)) / load) : L.calm;
      const big = h >= 13;
      const thin = own ? h - (big ? 3 : 0.4) : Math.max(1.8, L.calm >= 15.5 ? 10 : L.calm * 0.74);
      const line = { r, y, h, big, own, thin };
      if (big && own) alone++;
      y += h;
      if (r.past || (big && own)) from = y;
      return line;
    });
    return { lines, gone, rest, alone, c0, from, end: y };
  });

  const titleY = $derived((late.length ? start + L.late / 2 : calm.c0 + (L.calm >= 15.5 ? L.calm / 2 : 9)) + 5);
  const gonY = $derived(calm.c0 + (calm.gone.length * L.calm) / 2 + 4.5);
  const fewY = $derived((calm.from + calm.end) / 2 + 4.5);
  const few = $derived(calm.rest.slice(calm.alone));
  const mean = $derived.by(() => {
    const known = few.filter((r) => r.produced !== null);
    return known.length ? known.reduce((a, r) => a + r.produced!, 0) / known.length : null;
  });

  const undated = $derived(few.filter((r) => r.undated).length);

  const foldSaid = $derived.by(() => {
    if (!fold) return '';
    const ages = f.story.late.map((r) => r.behind).filter((v): v is number => v !== null);
    const lo = ages.length ? span(Math.min(...ages)) : DASH;
    const hi = ages.length ? span(Math.max(...ages)) : DASH;
    const age = lo === hi ? lo : t('gactivity.range', { lo, hi });
    const by = t(f.model.members.length > 6 ? 'gactivity.by.host' : 'gactivity.by.member');
    return f.story.calm.length
      ? t('gactivity.p.fold.some', { n: f.story.late.length, total: f.model.rows.length, age, by })
      : t('gactivity.p.fold.all', { age, by });
  });
  const worstOf = (o: Owner): Cells =>
    o.lagCells.map((_, i) => {
      const v = o.rows.map((r) => r.behindCells[i]).filter((x): x is number => x !== null && x !== undefined);
      return v.length ? Math.max(...v) : null;
    });

  const at = (r: { lagCells: Cells; lostCells?: Cells }, ages: Cells, name: string) =>
    band(f, r.lagCells.length, (i) => {
      const lost = r.lostCells?.[i] ?? 0;
      return {
        when: when(f.model.win, i),
        lines: [backlogLine(r.lagCells[i], ages[i]), lagLine(ages[i]), ...(lost > 0 ? [{ colour: 'var(--muted)', name: t('gactivity.line.deleted'), value: count(lost) }] : [])],
        more: name,
      };
    });
  const calmAt = (r: Row) => band(f, r.behindCells.length, (i) => ({ when: when(f.model.win, i), lines: [lagLine(r.behindCells[i], `p${r.partition}`)], more: r.topic }));
  const ages = (r: Row) => (r.past ? r.behindCells.map(() => 'url(#gd-missing)') : r.behindCells.map((a) => agePaint(a)));
</script>

<g data-testid="activity-partitions" data-anchor="partitions">
{#if L.nLate || calm.lines.length}
  <text class="b" x="14" y={fold ? start - 7 : titleY}>{t('gactivity.partitions')}</text>
{/if}

{#each late as r, i (r.key)}
  {@const y = start + i * L.late}
  {@const base = y + L.late - 2}
  {@const pace = paceOf(r)}
  {@const key = partition(r)}
  <DrawPick data-testid="activity-pick" data-kind="partition" data-key={key} label={t('gactivity.pick.partition', { p: r.partition, topic: r.topic })} pressed={is('partition', key)} onpick={() => onpick({ kind: 'partition', key })}>
    <Ring y={y - 1} h={L.late + 2} w={f.w} on={is('partition', key)} />
    <g use:reading={at(r, r.behindCells, `${r.topic} p${r.partition}`)}>
      <rect class="hit" x={f.x.x0} {y} width={Math.max(0, f.x.xe - f.x.x0)} height={L.late - 2} />
      <AgedArea curve="lag" cells={r.lagCells} ages={r.behindCells} x0={f.x.x0} x1={f.x.xe} {base} {k} />
      {#each r.lost ? area(r.lostCells, { x0: f.x.x0, x1: f.x.xe, base, k }) : [] as s (s.line)}
        <path d={s.fill} fill="url(#gd-stuck)" />
      {/each}
      <Holes cells={r.lagCells} x0={f.x.x0} x1={f.x.xe} {y} h={L.late - 2} />
    </g>
    <line class="base" x1={f.x.x0} x2={f.x.xe} y1={base} y2={base} />
    {#if f.ahead && r.lag !== null && pace !== null}
      <line class="ahead" x1={f.x.xn} x2={f.x.x1} y1={base - r.lag * k} y2={base - ahead(r.lag, pace) * k} />
    {/if}
    <text class="b" x={f.x.l - 10} y={y + L.late / 2 + 5} text-anchor="end">p{r.partition}</text>
    <text class="b {lateTone(r) ?? 'bad'}" x={f.x.v0} y={y + L.late / 2 + 5}
      >{r.lag === null ? DASH : r.lost ? t('gactivity.p.readable', { n: count(r.lag - r.lost) }) : tn('gactivity.p.unread', r.lag)}</text>
  </DrawPick>
{/each}

{#if fold}
  <text class="m" x={f.x.x0} y={start - 7}>{foldSaid}</text>
  {#each owners as o, i (o.kind + o.key)}
    {@const y = start + i * L.late}
    {@const base = y + L.late - 2}
    {@const mid = y + L.late / 2}
    {@const name = o.kind === 'none' ? t('gactivity.p.nobody') : o.label}
    {@const worst = worstOf(o)}
    {@const kind = o.kind === 'host' ? 'host' : 'member'}
    <DrawPick data-testid="activity-pick" data-kind={kind} data-key={o.key} label={t('gactivity.pick.owner', { name })} pressed={is(kind, o.key)} zoom={o.kind === 'none' ? undefined : zoomAt({ kind, key: o.key }, f.x.l - 10, y + 10)} onpick={() => onpick(o.kind === 'none' ? { kind: 'partition', key: partition(o.rows[0]) } : { kind, key: o.key })}>
      <Ring y={y - 1} h={L.late + 2} w={f.w} on={is(kind, o.key)} />
      <g use:reading={at(o, worst, name)}>
        <rect class="hit" x={f.x.x0} {y} width={Math.max(0, f.x.xe - f.x.x0)} height={L.late - 2} />
        <AgedArea curve="lag" cells={o.lagCells} ages={worst} x0={f.x.x0} x1={f.x.xe} {base} k={kf} />
        <Holes cells={o.lagCells} x0={f.x.x0} x1={f.x.xe} {y} h={L.late - 2} />
      </g>
      <line class="base" x1={f.x.x0} x2={f.x.xe} y1={base} y2={base} />
      {#if f.ahead && o.lag !== null && o.pace !== null}
        <line class="ahead" x1={f.x.xn} x2={f.x.x1} y1={base - o.lag * kf} y2={base - ahead(o.lag, o.pace) * kf} />
      {/if}
      <text class="b" x="14" y={mid - 1}>{fitMiddle(name, f.x.l - 22, '600 13px sans-serif')}</text>
      {@const topics = [...new Set(o.rows.map((r) => r.topic))]}
      <!-- Too many to name: how many, and of which topics when the group reads several. -->
      {@const under = o.rows.length > 5 ? [tn('gactivity.p.count', o.rows.length), ...(several ? [topics.join(', ')] : [])].join(' · ') : partsSaid(o.rows, several)}
      <text class="m" x="14" y={mid + 14} font-size="12">{fitMiddle(under, f.x.l - 22, '12px sans-serif')}<title>{under}</title></text>
      <text class="b {lateTone({ late: true, behind: Math.max(0, ...o.rows.map((r) => r.behind ?? 0)) }) ?? 'bad'}" x={f.x.v0} y={mid + 5}>{o.lag === null ? DASH : tn('gactivity.p.unread', o.lag)}</text>
    </DrawPick>
  {/each}
{/if}

{#each calm.lines as l (l.r.key)}
  {@const key = partition(l.r)}
  <DrawPick data-testid="activity-pick" data-kind="partition" data-key={key} label={t('gactivity.pick.partition', { p: l.r.partition, topic: l.r.topic })} pressed={is('partition', key)} onpick={() => onpick({ kind: 'partition', key })}>
    <Ring y={l.y} h={l.h} w={f.w} on={is('partition', key)} />
    <g use:reading={calmAt(l.r)}>
      <rect class="hit" x={f.x.x0} y={l.y} width={Math.max(0, f.x.xe - f.x.x0)} height={l.h} />
      <Strip paints={ages(l.r)} x0={f.x.x0} x1={f.x.xe} y={l.y + (l.h - l.thin) / 2} h={l.thin} r={Math.min(4, l.thin / 3)} />
    </g>
    {#if l.big}
      <text class="b" x={f.x.l - 10} y={l.y + l.h / 2 + 4.5} text-anchor="end">p{l.r.partition}</text>
      {#if l.own}<text class="b" x={f.x.v0} y={l.y + l.h / 2 + 4.5}>{t('gactivity.rate', { v: per(l.r.produced) })}</text>{/if}
    {/if}
  </DrawPick>
{/each}

{#if calm.gone.length}
  <text class="b" x={f.x.v0} y={gonY - 8}>{tn('gactivity.p.count', calm.gone.length)}</text>
  <text class="m" x={f.x.v0} y={gonY + 9}
    >{fitMiddle(t('gactivity.p.of', { topics: [...new Set(calm.gone.map((r) => r.topic))].join(', ') }), f.x.v1 - f.x.v0, '13px sans-serif')}</text>
{/if}
<!-- Up to date is news beside those that are not; when all are, here is what each carries. -->
{#if few.length}
  {@const who = L.nLate || calm.gone.length || calm.alone ? tn('gactivity.p.others', few.length) : tn('gactivity.p.count', few.length)}
  {#if undated}
    <text class="m" x={f.x.v0} y={fewY - 8}>{who}</text>
    <text class="m" x={f.x.v0} y={fewY + 9}>{tn('gactivity.undated', undated)}</text>
  {:else if L.nLate || calm.gone.length}
    <text class="ok" x={f.x.v0} y={fewY}>{t('gactivity.p.ok', { who })}</text>
  {:else}
    <text class="b" x={f.x.v0} y={fewY - 8}>{who}</text>
    <text class="m" x={f.x.v0} y={fewY + 9}>{t(few.length > 1 ? 'gactivity.p.mean' : 'gactivity.rate', { v: per(mean) })}</text>
  {/if}
{/if}
</g>

<style>
  .hit {
    fill: transparent;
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
