<script lang="ts">
  // The band of a consumer group: its name and what it does, then a line a partition, read up to where it is and not read after. Too
  // many for a line each, one body with its uneven edge; without a position, one bar at its worst age.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { textWidth } from '../../../lib/fitText';
  import { count, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { Row } from './facts';
  import { bodyPaths, lostBox, type Band, type Frame } from './frame';
  import { apartSay, membersSay, rowSay, stateSay } from './say';

  let { band, f, now }: { band: Band; f: Frame; now: number } = $props();

  const g = $derived(band.reader);
  const behind = $derived(g.kind === 'late' || g.kind === 'stopped');
  const x = $derived(f.scale.x);
  const c = $derived(band.y + band.h / 2);
  const a1 = $derived(f.cols.a1);
  const at = (age: number | null) => x(age ?? f.scale.span);

  // Two lines at most, the second one cut with an ellipsis.
  function wrap(text: string, room: number): string[] {
    const fits = (s: string) => textWidth(s, '600 15px sans-serif') <= room;
    if (fits(text)) return [text];
    let cut = text.length - 1;
    while (cut > 1 && !fits(text.slice(0, cut))) cut--;
    const dash = Math.max(text.lastIndexOf('-', cut - 1), text.lastIndexOf('.', cut - 1), text.lastIndexOf('_', cut - 1));
    if (dash > cut / 2) cut = dash + 1;
    let rest = text.slice(cut);
    if (!fits(rest)) {
      while (rest.length > 1 && !fits(`${rest}…`)) rest = rest.slice(0, -1);
      rest += '…';
    }
    return [text.slice(0, cut), rest];
  }
  const room = $derived(f.cols.a0 - f.cols.name - 35 - (band.mode === 'rows' ? 40 : 12));
  const crowd = $derived(!!f.sheaf || f.lines.length > 0);
  const step = $derived(crowd ? 15 : 17);
  const slack = $derived(crowd ? 4 : 0);
  const names = $derived(wrap(g.group, room));
  const tone = $derived(g.tone === 'bad' ? 'bad' : g.tone === 'warn' ? 'warn' : 'm');
  // The few partitions that make its delay, named on the drawing where they are too thin to be read.
  const far = $derived(g.kind === 'late' && g.from.far?.length && (band.mode === 'body' || band.mode === 'bars') ? g.from.far : null);
  const flag = $derived.by(() => {
    if (!far) return null;
    const ids = far.map((p) => p.partition).sort((a, b) => a - b).slice(0, 4).map((p) => `p${p}`);
    const text = ids.join(', ') + ((g.from.far_total ?? far.length) > ids.length ? '…' : '');
    const w = textWidth(text, '600 13px sans-serif') + 16;
    return { text, w, x: Math.max(f.cols.a0 + 4, x(Math.max(...far.map((p) => p.age_ms / 1000))) - w - 12) };
  });
  const lines = $derived.by(() => {
    const n = { t, tn };
    const count = g.from.far_total ?? far?.length ?? 0;
    const total = g.rows?.[0]?.id === null ? null : g.rows?.length;
    const all = [
      { cls: g.kind === 'ok' ? 'ok' : `b ${tone}`, text: !far ? stateSay(g, now, n) : total ? tn('tread.far', count, { total }) : tn('tread.farAny', count) },
      { cls: 'm', text: membersSay(g, n) },
      ...(g.from.gap_ms === undefined || far ? [] : [{ cls: 'm', text: apartSay(g, n) }]),
    ];
    // A state too long for the column of the named partitions takes two lines, at its comma.
    const said = band.mode === 'rows' ? all.flatMap((l) => (textWidth(l.text, '600 13px sans-serif') > room ? l.text.split(/(?<=,) /).map((text) => ({ cls: l.cls, text })) : [l])) : all;
    // As many as the band holds under the name; a crowd sets them closer, into the room between two bands.
    return said.slice(0, Math.max(1, Math.floor((band.h + slack - names.length * 18) / step)));
  });
  const top = $derived(c - (names.length * 18 + lines.length * step) / 2 + 13);

  const hh = $derived(Math.min(28, band.p - Math.min(3, band.p * 0.2)));
  const body = $derived(band.mode === 'body' ? bodyPaths(g.rows!, f.scale, a1, band.y, band.h) : null);
  const why = $derived(g.from.no_positions ? t(`tread.why.${g.from.no_positions}`) : g.kind === 'unmeasured' ? t('tread.why.unknown') : '');
  const whyFull = $derived([why, g.from.no_positions === 'lag_unread' ? g.from.lag_unreadable : ''].filter(Boolean).join(' : '));
</script>

<g data-testid={`consumer-${g.group}`} data-state={g.word}>
  <DrawPicto name="people" x={f.cols.name + 2} y={top - 16} size={24} />
  <title>{g.group}</title>
  {#each names as name, i (i)}<text class="b" x={f.cols.name + 35} y={top + i * 18} font-size="15">{name}</text>{/each}
  {#each lines as l, i (i)}<text class={l.cls} x={f.cols.name + 35} y={top + names.length * 18 + i * step}>{l.text}</text>{/each}

  {#if band.mode === 'body' && body}
    <path d={body.read} fill="url(#tr-read)" class="s-read" />
    <path d={body.left} class={behind ? 's-left' : 's-fresh'} fill={behind ? 'url(#tr-left)' : undefined} />
    <path d={body.edge} class="edge" class:behind />
    <path d={body.unknown} class="s-unknown" fill="url(#gd-missing)" />
    <path d={body.lost} fill="url(#gd-stuck)" />
  {:else if band.mode === 'single'}
    {@const h = Math.min(28, band.h * 0.5)}
    {#if g.age === null}
      <rect class="s-unknown" x={at(null)} y={c - h / 2} width={a1 - at(null)} height={h} rx="4" fill="url(#gd-missing)" />
    {:else}
      {@const from = at(f.scale.span)}
      {@const here = at(g.age)}
      <rect class="s-read" x={from} y={c - h / 2} width={Math.max(0, here - from)} height={h} rx="4" fill="url(#tr-read)" />
      <rect class={behind ? 's-left' : 's-fresh'} x={here} y={c - h / 2} width={Math.max(0, a1 - here)} height={h} rx="4" fill={behind ? 'url(#tr-left)' : undefined} />
      <path class="mark" class:behind class:open={g.atLeast} d={`M${here} ${c - h / 2 - 3}v${h + 6}`} />
    {/if}
    {#if whyFull}<text class="m said" x={(f.cols.a0 + a1) / 2} y={c + h / 2 + 15} text-anchor="middle">{whyFull}</text>{/if}
  {:else}
    {#each g.rows ?? [] as r, i (i)}
      {@const mid = band.y + (i + 0.5) * band.p}
      {@const y = mid - hh / 2}
      {@const rx = Math.min(4, hh / 4)}
      {@const from = at(r.start)}
      <g>
        <title>{rowSay(r, g.from.type === 'share', { t, tn })}</title>
        {#if r.pastEnd || (r.age === null && r.lag !== 0)}
          <rect class="s-unknown" x={from} {y} width={a1 - from} height={hh} {rx} fill="url(#gd-missing)" />
        {:else if r.age === null}
          <rect class="s-none" x={from} {y} width={a1 - from} height={hh} {rx} />
        {:else}
          {@const here = x(r.age)}
          {#if here - from > 1}<rect class="s-read" class:estimated={g.from.type === 'share'} x={from} {y} width={here - from} height={hh} {rx} fill="url(#tr-read)" />{/if}
          {#if a1 - Math.max(here, from) > 1}<rect class={behind ? 's-left' : 's-fresh'} x={Math.max(here, from)} {y} width={a1 - Math.max(here, from)} height={hh} {rx} fill={behind ? 'url(#tr-left)' : undefined} />{/if}
          {@const gone = lostBox(r, x, a1, f.scale.span)}
          {#if gone}<rect x={gone.x} {y} width={gone.w} height={hh} {rx} fill="url(#gd-stuck)" />{/if}
          <path class="mark" class:behind class:open={r.open} d={`M${here} ${mid - Math.min(band.p, hh + 6) / 2}v${Math.min(band.p, hh + 6)}`} />
        {/if}
        {#if band.mode === 'rows'}
          {#if r.id !== null}<text class="m" x={f.cols.a0 - 6} y={mid + 4} font-size="12" text-anchor="end">p{r.id}</text>{/if}
          {#if r.lag !== null && !r.pastEnd && a1 - Math.max(at(r.age), from) > 120}
            <text x={a1 - 8} y={mid + 4} font-size="12" text-anchor="end">{i ? count(r.lag - r.lost) : t(r.lost ? 'tread.toReadable' : 'tread.toRead', { n: count(r.lag - r.lost) })}</text>
          {/if}
        {/if}
      </g>
    {/each}
  {/if}
  {#if flag}
    <rect class="far" x={flag.x} y={band.y + 4} width={flag.w} height="20" rx="7" />
    <text class="b bad" x={flag.x + flag.w / 2} y={band.y + 18} text-anchor="middle">{flag.text}</text>
  {/if}
</g>

<style>
  .ok {
    fill: var(--ok-ink);
  }
  .far {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .s-read {
    stroke: var(--series-2);
    stroke-width: 0.8;
  }
  .s-left {
    stroke: var(--bad);
    stroke-width: 0.8;
  }
  .s-fresh {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 0.8;
  }
  .s-unknown {
    stroke: var(--muted);
    stroke-width: 0.8;
  }
  .s-none {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .estimated {
    stroke-dasharray: 4 3;
  }
  .mark {
    stroke: var(--series-2);
    stroke-width: 2.6;
  }
  .edge {
    fill: none;
    stroke: var(--series-2);
    stroke-width: 2;
  }
  .behind {
    stroke: var(--bad);
  }
  .open {
    stroke-dasharray: 3 2;
  }
  .said {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
</style>
