<script lang="ts">
  // Two curves on one scale, what a group has in front of it (`intake`: what its topics produce, dashed) and what it reads (`read`,
  // solid), the area between them coloured: red where the production is above the reading (the lag grows), green where the reading is
  // above it (the lag shrinks). The same box as Spark, the same cells (`cells[i]` is the value at `from + (i + ½) × step` seconds, null
  // where nothing was measured: a gap, never a zero). Nothing is drawn between two columns where one of the two is missing.
  import { inBytes } from '../lib/volume';
  import { num, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import { reading, span, type Reading } from '../lib/readout';
  import { tip } from '../lib/tip';

  let {
    read,
    intake,
    from,
    step,
    w = 64,
    h = 14,
    fmt = num,
    testid = 'spark',
    name,
    msgBytes,
    intakeBytes = msgBytes,
  }: { read: (number | null)[]; intake: (number | null)[]; from: number; step: number; w?: number; h?: number; fmt?: (n: number) => string; testid?: string; /** What the two curves are about, before « produit » and « lu » in the bubble. */ name?: string; /** The mean size of their messages: the bytes are said beside. */ msgBytes?: number; /** That of `intake` where it is another; null: not known. */ intakeBytes?: number | null } = $props();

  const PAD = 1;
  const n = $derived(Math.max(read.length, intake.length));
  const top = $derived(Math.max(0, ...read.map((v) => v ?? 0), ...intake.map((v) => v ?? 0)));
  const x = (i: number) => ((i + 0.5) / n) * w;
  const y = (v: number) => h - PAD - (top > 0 ? Math.min(Math.max(v, 0), top) / top : 0) * (h - 2 * PAD);
  const f = (v: number) => Math.round(v * 100) / 100;

  const line = (cells: (number | null)[]) => {
    let d = '';
    let open = false;
    cells.forEach((v, i) => {
      if (v === null) open = false;
      else {
        d += `${open ? 'L' : 'M'}${f(x(i))} ${f(y(v))}`;
        open = true;
      }
    });
    return d;
  };

  /** The pieces of the area between the two curves: each between two columns where both are measured, cut where they cross. */
  const areas = $derived.by(() => {
    const out: { d: string; widening: boolean }[] = [];
    for (let i = 0; i + 1 < n; i++) {
      const [r0, r1, p0, p1] = [read[i], read[i + 1], intake[i], intake[i + 1]];
      if (r0 == null || r1 == null || p0 == null || p1 == null) continue;
      const [d0, d1] = [p0 - r0, p1 - r1];
      const piece = (xa: number, xb: number, ra: number, pa: number, rb: number, pb: number, widening: boolean) =>
        out.push({ d: `M${f(xa)} ${f(y(pa))}L${f(xb)} ${f(y(pb))}L${f(xb)} ${f(y(rb))}L${f(xa)} ${f(y(ra))}Z`, widening });
      if (d0 * d1 >= 0) piece(x(i), x(i + 1), r0, p0, r1, p1, d0 + d1 > 0);
      else {
        // They cross at the fraction s of the way: a piece on each side of it.
        const s = d0 / (d0 - d1);
        const [xc, vc] = [x(i) + s * (x(i + 1) - x(i)), r0 + s * (r1 - r0)];
        piece(x(i), xc, r0, p0, vc, vc, d0 > 0);
        piece(xc, x(i + 1), vc, vc, r1, p1, d1 > 0);
      }
    }
    return out;
  });

  const lastOf = (cells: (number | null)[]) => [...cells].reverse().find((v) => v !== null) ?? null;
  const points = $derived(read.filter((v) => v !== null).length + intake.filter((v) => v !== null).length);
  const said = $derived(
    points === 0
      ? t('spark.none', { from: timeOfDay(from * 1000), to: timeOfDay((from + n * step) * 1000) })
      : t('flow.pair.tip', { from: timeOfDay(from * 1000), to: timeOfDay((from + n * step) * 1000), produced: lastOf(intake) === null ? '—' : fmt(lastOf(intake)!), read: lastOf(read) === null ? '—' : fmt(lastOf(read)!) }),
  );

  // Under the pointer, the white bubble says both values of the column (`lib/readout`); the summary stays for a screen reader, and in the
  // black bubble where nothing was measured.
  const say = (col: number): Reading => {
    const one = (key: string, colour: string, words: string, v: number | null, mean: number | null | undefined) => ({ key, colour, name: name ? `${name}, ${words}` : words, value: v === null ? null : fmt(v), also: inBytes(v, mean ?? undefined) });
    return { when: span((from + col * step) * 1000, step * 1000), lines: [one('intake', 'var(--muted)', t('readout.made'), intake[col] ?? null, intakeBytes), one('read', 'var(--series-1)', t('readout.read'), read[col] ?? null, msgBytes)] };
  };
</script>

<span class="spark" role="img" aria-label={said} data-testid={testid} data-points={points} data-pair="" style:width={`${w}px`} style:height={`${h}px`} use:tip={points === 0 ? said : ''} use:reading={{ n: points === 0 ? 0 : n, top: -2, bottom: h + 2, read: say }}>
  <svg viewBox={`0 0 ${w} ${h}`} width={w} height={h} aria-hidden="true">
    {#each areas as a}
      <path class={a.widening ? 'wide' : 'narrow'} d={a.d} data-testid={`${testid}-area`} data-widening={a.widening} />
    {/each}
    <path class="in" data-curve="intake" d={line(intake)} data-testid={`${testid}-intake`} />
    <path class="rd" data-curve="read" d={line(read)} data-testid={`${testid}-read`} />
  </svg>
</span>

<style>
  .spark {
    display: inline-block;
    vertical-align: middle;
    flex: none;
    cursor: help;
  }
  svg {
    display: block;
    overflow: visible;
  }
  .wide {
    fill: color-mix(in srgb, var(--bad) 26%, transparent);
  }
  .narrow {
    fill: color-mix(in srgb, var(--ok) 26%, transparent);
  }
  .rd,
  .in {
    fill: none;
    stroke-width: 1.3;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .rd {
    stroke: var(--series-1);
  }
  .in {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
</style>
