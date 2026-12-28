<script lang="ts">
  // Five clusters at most, one row each: what it is, what comes in and out, and the first of its points. A click chooses it; its
  // name enters it. From six on the rows keep their least height and the card scrolls.
  import Gauge from '../../components/group/draw/Gauge.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { FleetBlock, FleetItem } from '../../lib/api/home';
  import { fitLines, fitMiddle, textWidth } from '../../lib/fitText';
  import { part, per } from '../../lib/groupSay';
  import { nextSaid } from '../../lib/again.svelte';
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { tip } from '../../lib/tip';
  import { t, tn, type Key } from '../../lib/i18n';
  import { clusterLevel } from '../../lib/level';
  import { enc, href } from '../../lib/router.svelte';
  import { rowKey } from './address';
  import Band from './Band.svelte';
  import Curve from './Curve.svelte';
  import Shape from './Shape.svelte';
  import { faults, later, type Morning } from './detail';
  import { point, problems, sayAt, statePoint, type Words } from './says';

  interface Props {
    items: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    chosen: string | null;
    words: Words;
    morning: Morning;
    w: number;
    h: number;
    /** null: back to the cluster chosen of itself. */
    onpick: (id: string | null) => void;
    /** The cluster the address chooses: a second click on it enters it. */
    asked: string | null;
  }

  let { items, blocks, chosen, words, morning, w, h, onpick, asked }: Props = $props();

  const TOP = 8;
  const GAP = 9;
  const rowH = $derived(Math.max(118, Math.min(items.length === 1 ? 270 : 190, (h - TOP - GAP * (items.length - 1)) / items.length)));
  const narrow = $derived(w < 1050);
  const xIn = $derived(narrow ? 190 : 236);
  const xPoint = $derived(Math.round(w * (narrow ? 0.665 : 0.727)));
  const xTopo = $derived(xIn + (narrow ? 56 : 64));
  const xOut = $derived(xTopo + Math.round(w * (narrow ? 0.175 : 0.211)));
  const xEnd = $derived(xOut + (narrow ? 56 : 64));
  const most = $derived(Math.max(1, ...items.filter((c) => c.state === 'ok').flatMap((c) => [c.summary.produce ?? 0, c.summary.read ?? 0])));

  const rows = $derived(
    items.map((c, i) => {
      const y = TOP + i * (rowH + GAP);
      const topology = blocks[c.id]?.topology;
      const brokers = topology?.racks.reduce((n, r) => n + r.hosts.reduce((m, q) => m + q.brokers.length, 0), 0);
      const lost = statePoint(c, words);
      const lines = problems(blocks[c.id]?.lines ?? []);
      const points = [...(lost ? [{ ...lost, severity: c.state === 'reading' ? 'info' : c.state === 'never' ? 'warn' : 'severe' }] : []), ...lines.map((l) => ({ ...point(l, words), severity: l.severity }))];
      // The points, or that there is none, then the grey line of what is in default.
      const fault = faults(c, blocks[c.id]?.summary ?? c.summary, morning, lines, words);
      const clear = clusterLevel(c).niveau === 'ok';
      const all = [
        ...(points.length ? points.map((p, j) => ({ text: p.text, picto: p.picto, tone: p.severity === 'severe' ? 'bad' : j === 0 && p.severity === 'warn' ? 'warn' : '', first: j === 0 }))
          : [{ text: clear ? t('park.row.clear') : t('park.point.unread'), picto: undefined, tone: clear ? 'ok' : 'm', first: false }]),
        ...(fault ? [{ text: fault, picto: undefined, tone: 'm', first: false }] : []),
      ];
      const room = Math.max(1, Math.min(items.length === 1 ? 6 : 3, Math.floor((rowH - 54) / 21)));
      const shown = all.slice(0, room);
      const mid = y + (rowH - 20) / 2;
      const disks = c.summary.storage?.total ? part(c.summary.storage.used, c.summary.storage.total) : null;
      return {
        c, y, mid, shown,
        rest: all.length - shown.length,
        py: mid - (shown.length * 21 + 26) / 2 + 13,
        level: clusterLevel(c).niveau,
        // A cluster not read keeps its last figures, with their hour; never reached, it has none.
        rates: blocks[c.id]?.rates,
        why: blocks[c.id]?.rates ? undefined : blocks[c.id]?.rates_state,
        used: c.summary.storage?.total ? c.summary.storage.used / c.summary.storage.total : null,
        figures: c.state === 'never' || (c.state !== 'ok' && c.summary.produce === undefined && c.summary.read === undefined) ? [] : [
          { v: c.summary.produce, word: t('park.row.produced') },
          { v: c.summary.read, word: t('park.row.read') },
        ].map((f) => ({ text: per(f.v), word: c.state !== 'ok' && c.summary_at ? t('park.row.at', { time: sayAt(c.summary_at) }) : f.word })),
        size: c.state === 'never' ? t('park.row.never') : c.failing_since ? t('park.row.stale', { time: sayAt(c.memo_at ?? c.failing_since) }) : c.partial ? t('park.row.partial') : brokers ? `${tn('park.top.brokers', brokers, { n: brokers })}, ${tn('park.row.racks', topology!.racks.length, { n: topology!.racks.length })}` : '',
        disks: disks && t('park.row.disks', { v: disks }),
        upcoming: later(c, words),
        env: t(`home.environment.${c.environment || 'none'}` as Key) + (c.sim ? `, ${t('home.sim')}` : ''),
      };
    }),
  );
  const period = $derived((items.find((c) => c.levels)?.levels?.span === '7d' ? 7 : 1) * 86_400_000);
  const axisEnd = $derived(items.find((c) => c.levels)?.levels?.to_ms ?? Date.now());
  const curveX = $derived(xEnd + (narrow ? 14 : 18));
  const curveW = $derived(Math.max(20, xPoint - xEnd - (narrow ? 98 : 114)));
  const curveH = $derived(Math.min(30, (rowH - 44) / 2 - 8));
  const key = (e: KeyboardEvent, id: string) => {
    const to = rowKey(items.map((c) => c.id), id, e.key);
    if (to === undefined || (to === id && e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    onpick(to);
    // The focus follows the choice.
    if (to !== null) (e.currentTarget as SVGGElement).ownerSVGElement?.querySelector<SVGGElement>(`[data-row="${CSS.escape(to)}"]`)?.focus();
  };

  /** On two lines where one does not hold: a text of the drawing does not wrap by itself. */
  function twoLines(text: string, avail: number): string[] {
    const font = '12px sans-serif', words = text.split(' ');
    let n = words.length;
    while (n > 1 && textWidth(words.slice(0, n).join(' '), font) > avail) n--;
    return n === words.length ? [text] : [words.slice(0, n).join(' '), fitLines(words.slice(n).join(' '), avail, font, 1)];
  }
</script>

{#each rows as r (r.c.id)}
  <!-- A memo that cannot be made again is not shown as fresh: no colour. -->
  <g data-anchor="carte" data-objet={r.c.name} data-testid={`fleet-block-${r.c.id}`} data-level={r.level} class:stale={r.c.failing_since}>
    <g class="pick" data-row={r.c.id} role="button" tabindex="0" aria-pressed={chosen === r.c.id} use:tip={asked === r.c.id ? nextSaid({ name: r.c.name, open: true }) : ''} aria-label={t('park.row.label', { name: r.c.name, env: r.env, level: t(`park.row.level.${r.level}` as Key) })} onclick={() => onpick(r.c.id)} onkeydown={(e) => key(e, r.c.id)}>
      <rect class="row {r.level}" class:never={r.c.state === 'never'} class:on={chosen === r.c.id} x="14" y={r.y} width={w - 28} height={rowH} rx="10" />
      <DrawPicto name="cluster" x={27} y={r.mid - 32} size={22} />
      {#if asked === r.c.id}<Loupe x={w - 40} y={r.y + 14} />{/if}
      <text class="m" x="57" y={r.mid + 5}>{fitLines(r.env, xIn - 60, '13px sans-serif', 1)}</text>
      <text class="m" x="57" y={r.mid + 24}>{r.size}</text>
      {#if r.upcoming}<text class="m" x="57" y={r.mid + 43}>{r.upcoming}</text>{/if}

      <Shape c={r.c} topology={blocks[r.c.id]?.topology} {most} {xIn} {xTopo} {xOut} {xEnd} mid={r.mid} height={Math.min(rowH - 40, items.length === 1 ? 170 : 112)} />

      {#each r.figures as f, j (j)}
        {@const y = r.mid - 26 + j * 40}
        <Curve cells={r.rates?.[j ? 'read' : 'produced']} side={j ? 'read' : 'produced'} x={curveX} y={y - 4} w={curveW} h={curveH} to={r.rates?.to} {axisEnd} {period} />
        <text class="b" x={xPoint - 18} y={y + 9} text-anchor="end">{f.text}</text>
        <text class="m" x={xPoint - 18} y={y + 24} text-anchor="end" font-size="12">{f.word}</text>
      {/each}

      {#if r.why && r.figures.length}
        {@const said = twoLines(t(`park.rates.${r.why}`), Math.max(64, curveW))}
        {#each said as l, j (j)}
          <rect class="plate" x={curveX + curveW / 2 - Math.max(64, curveW) / 2} y={r.mid - said.length * 8 + j * 16} width={Math.max(64, curveW)} height="16" />
          <text class="m" x={curveX + curveW / 2} y={r.mid - said.length * 8 + j * 16 + 12} font-size="12" text-anchor="middle">{l}</text>
        {/each}
      {/if}

      {#each r.shown as p, j (j)}
        {@const said = fitLines(p.text, w - 28 - xPoint - 23, `${p.first ? 600 : 400} 13px sans-serif`, 1)}
        {#if p.picto}<DrawPicto name={p.picto} x={xPoint} y={r.py + j * 21 - 12.5} size={16} />{/if}
        <text class={p.tone} class:b={p.first} x={xPoint + 23} y={r.py + j * 21}>{#if said !== p.text}<title>{p.text}</title>{/if}{said}</text>
      {/each}
      {#if r.disks}
        {@const gy = r.py + Math.max(1, r.shown.length) * 21 - 3}
        {@const gw = narrow ? 60 : 84}
        <g opacity={r.c.state === 'ok' ? 1 : 0.45}><Gauge x={xPoint + 1} y={gy - 9} w={gw} h={10} v={r.used ?? 0} warn={0.85} bad={0.95} /></g>
        <text class="m" x={xPoint + gw + 10} y={gy}>{r.disks}</text>
      {/if}
      {#if r.rest > 0}<text class="more" x={w - 28} y={r.py + Math.max(1, r.shown.length) * 21 - 3} text-anchor="end">+ {r.rest}</text>{/if}
    </g>
    <g data-anchor="sante"><Band levels={r.c.levels} x={26} y={r.y + rowH - 17} w={w - 52} /></g>
    <a href={href(`/c/${enc(r.c.id)}`)} data-testid={`fleet-enter-${r.c.id}`}>
      <title>{r.c.name}</title>
      <text class="b name" x="57" y={r.mid - 15} font-size={narrow ? 13 : 15}>{fitMiddle(r.c.name, xIn - 60, `600 ${narrow ? 13 : 15}px sans-serif`)}</text>
    </a>
  </g>
{/each}

<style>
  .stale {
    filter: grayscale(1);
  }
  .plate {
    fill: var(--surface);
  }
  .pick {
    cursor: pointer;
  }
  .pick text:not(.b, .more) {
    font-weight: 400;
  }
  .row {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .row.warn {
    stroke: var(--warn);
    stroke-width: 1.4;
  }
  .row.bad {
    fill: color-mix(in srgb, var(--bad) 4%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .row.never,
  .row.mute {
    stroke-dasharray: 5 4;
  }
  .row.on,
  .pick:focus-visible .row {
    stroke: var(--accent);
    stroke-width: 2;
  }
  text.ok {
    fill: var(--ok-ink);
  }
  text.more {
    fill: var(--accent);
    font-weight: 600;
  }
</style>
