<script lang="ts">
  // Why the next one can stop: the other copies of what it holds, broker by broker, each with its tick or what is wrong with it; and what
  // else is asked before a stop. Every count and the verdict come from the server.
  import DrawChip from '../../components/group/draw/DrawChip.svelte';
  import DrawFigure from '../../components/group/draw/DrawFigure.svelte';
  import DrawMark from '../../components/group/draw/DrawMark.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { rackTint } from '../../lib/groupDraw';
  import { t, tk, tn, tnk } from '../../lib/i18n';
  import { climbLayout } from './Climb.svelte';
  import { copiesOf, idRanges, type ClimbFacts } from './facts';

  let {
    facts,
    x0,
    x1,
    h,
    from,
    quorum,
    crowd,
    blind = false,
  }: { facts: ClimbFacts; /** The reading is old or failed. */ blind?: boolean; x0: number; x1: number; h: number; /** Where the climb ends on the left. */ from: number; /** In a crowd: where the line of the next machine and the foot of the machines stand. */ crowd?: { next: number | undefined; foot: number } | undefined; quorum: { leader_id: number; voters: number[] | null } | null | undefined } = $props();

  const TOP = 38;
  const GAP = 10;
  const HEAD = 28;

  const next = $derived(facts.next!);
  const machines = $derived(crowd ? [] : climbLayout(facts, h));
  const foot = $derived(crowd ? crowd.foot : machines.length ? machines.at(-1)!.y + machines.at(-1)!.h : TOP);
  const nextAt = $derived(crowd ? crowd.next : machines.flatMap((m) => m.rows).find((r) => r.lane.next)?.c);
  const names = $derived([...new Set(facts.machines.map((m) => m.rack))]);
  const copies = $derived(copiesOf(facts, !!crowd));
  const most = $derived(Math.max(1, ...copies.racks.flatMap((r) => r.rows.map((x) => x.copies))));

  const w = $derived(x1 - x0);
  const bw = $derived(Math.min(140, Math.max(118, w * 0.26)));
  const zx = $derived(x0 + bw + Math.min(76, w * 0.12));
  const zw = $derived(x1 - zx);
  const long = $derived(zw >= 230);
  const cy = $derived(TOP + Math.min(190, (foot - TOP) / 2 - 20));
  const mid = $derived(x0 + bw / 2);

  const zones = $derived.by(() => {
    const rows = copies.racks.reduce((s, r) => s + r.rows.length, 0);
    const rh = Math.min(40, (foot - TOP - copies.racks.length * (HEAD + 6) - GAP * Math.max(0, copies.racks.length - 1)) / Math.max(1, rows));
    let y = TOP;
    let k = 0;
    return copies.racks.map((r) => {
      const at = { ...r, y, h: HEAD + 6 + r.rows.length * rh, rows: r.rows.map((x, i) => ({ ...x, c: y + HEAD + i * rh + rh / 2, rh: rh - 3, at: (k++ + 0.5) / rows })) };
      y += at.h + GAP;
      return at;
    });
  });

  const name = $derived(facts.nextName!.kind === 'broker' ? t('versionsScreen.broker', { id: facts.nextName!.name }) : facts.nextName!.name);
  const under = $derived(facts.nextDown.length ? t('versionsScreen.down') : facts.nextName!.kind === 'broker' ? t('versionsScreen.climb.stillOn', { v: facts.from ?? '' }) : t('versionsScreen.climb.brokers', { ids: idRanges(next.brokers) }));
  // The other points asked before a stop, then what the server holds against it.
  const points = $derived.by(() => {
    const out: { mark: 'ok' | 'bad' | 'warn' | 'unknown'; text: string }[] = [];
    // Nobody can tell, or the reading is old: nothing gets a tick.
    const good = facts.unsure || blind ? 'unknown' : 'ok';
    out.push(copies.down.length ? { mark: 'bad', text: tn('versionsScreen.verdict.down', copies.down.length) } : { mark: good, text: t('versionsScreen.climb.noOther') });
    const q = next.ready.quorum;
    const voters = quorum?.voters ?? [];
    if (q === 'kept' || q === 'lost') {
      const kept = voters.filter((id) => !next.brokers.includes(id) && !copies.down.includes(id)).length;
      out.push({ mark: q === 'kept' ? good : 'bad', text: voters.length ? t('versionsScreen.climb.quorum', { n: kept, total: voters.length }) : t(`versionsScreen.climb.quorum.${q}`) });
    }
    for (const code of next.ready.reasons ?? []) {
      const n = (next.ready.counts as unknown as Record<string, number> | undefined)?.[code];
      const said = n ? tnk(`ready.r.${code}`, n) : tk(`ready.r.${code}`, {}, '');
      const text = said && n ? `${num(n)} ${said}` : said;
      if (text) out.push({ mark: next.ready.verdict === 'no' ? 'bad' : 'warn', text });
    }
    return out.slice(0, 4);
  });
  // A point wider than the column of the card runs on the next line.
  const lines = $derived(
    points.flatMap((p) => {
      const out = [''];
      for (const word of p.text.split(' ')) {
        const longer = out.at(-1) ? `${out.at(-1)} ${word}` : word;
        if (out.at(-1) && textWidth(longer, '13px sans-serif') > zx - x0 - 27) out.push(word);
        else out[out.length - 1] = longer;
      }
      return out.map((text, i) => ({ mark: p.mark, first: !i, text }));
    }),
  );
  const voters = $derived((quorum?.voters ?? []).filter((id) => !next.brokers.includes(id) && !copies.down.includes(id)));
  const rackOf = (id: number) => facts.machines.find((m) => m.lanes.some((l) => l.id === id))?.rack;
</script>

<text class="m" x={x0} y="24">{t('versionsScreen.climb.col.next')}</text>
{#if zones.length}<text class="m" x={zx} y="24">{t(long ? 'versionsScreen.climb.col.copies' : 'versionsScreen.climb.col.copiesShort')}</text>{/if}

{#if nextAt !== undefined}
  <path class="link" class:wait={facts.wait} d={`M${from - 6} ${nextAt}C${from + 12} ${nextAt} ${from + 8} ${cy} ${x0} ${cy}`} />
{/if}

{#each zones as z (z.rack)}
  <Zone x={zx} y={z.y} w={zw} h={z.h} tint={rackTint(z.rack, names)} icon="rack" title={z.rack} right={tn('versionsScreen.climb.copies', z.copies)} edge="right" />
  {#each z.rows as r (r.id)}
    {@const said = r.down ? t('versionsScreen.down') : r.late ? t(long ? 'versionsScreen.climb.lateOf' : 'versionsScreen.climb.late', { n: r.late, total: r.copies }) : !r.copies ? t('versionsScreen.climb.none') : long ? t('versionsScreen.climb.upToDate', { n: num(r.copies) }) : num(r.copies)}
    {#if r.copies}
      <DrawFlow tint={rackTint(z.rack, names)} strong={!r.late} points={[{ x: x0 + bw - 6, y: cy - 50 + r.at * 100, w: 2 + (7 * r.copies) / most }, { x: zx + 10, y: r.c, w: 2 + (9 * r.copies) / most }]} />
    {/if}
    <g data-testid={`versions-copies-${r.name ?? r.id}`}>
      <rect class="row" class:late={r.late > 0 || r.down} x={zx + 10} y={r.c - r.rh / 2} width={zw - 24} height={r.rh} rx="8" />
      <DrawPicto name={r.name ? 'machine' : 'broker'} x={zx + 20} y={r.c - 8} />
      <text class="b" x={zx + 42} y={r.c + 4.5}>{r.name ? fitMiddle(r.name, zw - 150, '600 13px sans-serif') : t('versionsScreen.broker', { id: r.id })}</text>
      {#if !r.down && r.copies}
        <DrawMark x={x1 - 39 - textWidth(said, r.late ? '600 13px sans-serif' : '13px sans-serif')} y={r.c} r={6} state={r.late ? 'bad' : 'ok'} label={t(`versionsScreen.mark.${r.late ? 'no' : 'yes'}`)} />
      {/if}
      <text class={r.down || r.late ? 'bad b' : r.copies ? '' : 'm'} x={x1 - 26} y={r.c + 4.5} text-anchor="end">{said}</text>
    </g>
  {/each}
{/each}

<g data-testid="versions-next-unit">
  <rect class="card" x={x0} y={cy - 78} width={bw} height="156" rx="14" />
  <DrawPicto name={facts.nextName!.kind === 'broker' ? 'broker' : 'machine'} x={mid - 16} y={cy - 66} size={32} />
  <text class="b" x={mid} y={cy - 14} text-anchor="middle" font-size="15">{fitMiddle(name, bw - 8, '600 15px sans-serif')}</text>
  <text class="m" x={mid} y={cy + 4} text-anchor="middle">{fitMiddle(under, bw - 8, '13px sans-serif')}</text>
  {#if next.ready.counts.partitions !== undefined}
    <DrawFigure x={mid} y={cy + 40} value={num(next.ready.counts.partitions)} words={tn('versionsScreen.climb.partitions', next.ready.counts.partitions)} />
  {/if}
</g>
{#each lines as p, i (i)}
  {#if p.first}<DrawMark x={x0 + 6} y={cy + 97.5 + i * 20} r={6} state={p.mark} label={t(`versionsScreen.mark.${p.mark === 'ok' ? 'yes' : p.mark === 'bad' ? 'no' : p.mark === 'unknown' ? 'unknown' : 'watch'}`)} />{/if}
  <text x={x0 + 17} y={cy + 102 + i * 20}>{p.text}</text>
{/each}
{#each voters.slice(0, 7) as id, i (id)}
  <DrawChip x={x0 + i * 32} y={cy + 110 + lines.length * 20} w={28} tint={rackTint(rackOf(id), names)} text={String(id)} />
{/each}

<style>
  .link {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .link.wait {
    stroke: var(--warn);
  }
  .row {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .row.late {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .card {
    fill: var(--surface);
    stroke: var(--border);
    stroke-width: 1.5;
  }
</style>
