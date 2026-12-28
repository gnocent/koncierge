<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { useZoom, zoomWords } from '../../lib/zoomContext';
  import type { Rack } from './facts';

  // From here a box a broker would scroll: a line a machine, a square a broker.
  export const CROWD = 25;
  const ROW = 15;
  const RACK_HEAD = 24;

  const TOP = 56;
  const HEAD = 34;
  const SEAT = 56;
  const SEAT_MOST = 96;
  const PER_ROW = 4;
  const GAP = 14;
  const machineHeight = (n: number, seat = SEAT) => HEAD + Math.ceil(n / PER_ROW) * (seat + 8) + 4;
  const crowded = (racks: Rack[]) => racks.flatMap((r) => r.machines).reduce((n, m) => n + m.brokers.length, 0) >= CROWD;
  export const sameHeight = (racks: Rack[], nexts: number) => {
    const machines = racks.flatMap((r) => r.machines);
    const left = crowded(racks) ? machines.length * ROW + racks.length * (RACK_HEAD + GAP) : machines.reduce((h, m) => h + machineHeight(m.brokers.length) + GAP, 0);
    return TOP + Math.max(left, nexts * 78, 240) + 4;
  };
</script>

<script lang="ts">
  // One version everywhere: the machines by rack, what they make together, and the lines of Kafka that can be reached from there.
  import DrawMark from '../../components/group/draw/DrawMark.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import type { NextLine, Versions } from '../../lib/api';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { rackTint } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { sameVersion, type Facts } from './facts';

  interface Props {
    facts: Facts;
    nexts: NextLine[];
    why: Versions['nexts_why'];
    past: boolean;
    w: number;
    h: number;
    openId: number | null;
    onpick: (id: number) => void;
  }

  let { facts, nexts, why, past, w, h, openId, onpick }: Props = $props();
  const zoom = useZoom();

  const names = $derived(facts.racks.map((r) => r.name));
  const leftW = $derived(Math.round(w * 0.38));
  const boxX = $derived(Math.round(w * 0.45));
  const boxW = $derived(Math.round(w * 0.18));
  const nextX = $derived(Math.round(w * 0.69));
  const nextW = $derived(w - nextX - 20);

  // The seats grow into the height there is, so that the drawing fills its box.
  const seat = $derived.by(() => {
    const all = facts.racks.flatMap((r) => r.machines);
    const rows = all.reduce((n, x) => n + Math.ceil(x.brokers.length / PER_ROW), 0);
    const fixed = TOP + all.length * (HEAD + 4 + GAP) + rows * 8;
    return Math.min(SEAT_MOST, Math.max(SEAT, (h - fixed) / Math.max(1, rows)));
  });
  const machines = $derived.by(() => {
    let y = TOP;
    return facts.racks.flatMap((r) =>
      r.machines.map((m) => {
        const at = { ...m, rack: r.name, y, h: machineHeight(m.brokers.length, seat) };
        y += at.h + GAP;
        return at;
      }),
    );
  });
  const crowd = $derived(crowded(facts.racks));
  const zones = $derived.by(() => {
    const n = facts.racks.reduce((s, r) => s + r.machines.length, 0);
    const rh = Math.min(26, Math.max(ROW, (h - TOP - facts.racks.length * (RACK_HEAD + GAP)) / Math.max(1, n)));
    let y = TOP;
    return facts.racks.map((r) => {
      const at = { name: r.name, y, h: RACK_HEAD + r.machines.length * rh, rows: r.machines.map((m, i) => ({ ...m, c: y + RACK_HEAD + i * rh + rh / 2 - 2 })) };
      y += at.h + GAP;
      return at;
    });
  });
  const perMachine = $derived(Math.max(1, ...facts.racks.flatMap((r) => r.machines).map((m) => m.brokers.length)));
  const nameW = $derived(Math.min(150, leftW * 0.45));
  const sq = $derived(Math.max(6, Math.min(12, (leftW - nameW - 40) / perMachine - 3)));
  const bottom = $derived(crowd ? (zones.length ? zones.at(-1)!.y + zones.at(-1)!.h : TOP) : machines.length ? machines.at(-1)!.y + machines.at(-1)!.h : TOP);
  const boxH = 224;
  const middle = $derived(TOP + Math.max(boxH, bottom - TOP) / 2);
  const boxY = $derived(middle - boxH / 2);
  const cardH = $derived(Math.min(132, (Math.max(bottom, TOP + nexts.length * 78) - TOP - (nexts.length - 1) * 14) / Math.max(1, nexts.length)));
  const featureName = (id: string) => t(`versionsScreen.feature.${id}` as Key);
  // One line of text for each thing the line comes with, two at most; the bubble says them all.
  const subtitle = (n: NextLine) => (n.latest ? [t('versionsScreen.next.latest')] : (n.brings ?? []).slice(0, 2).map((f) => featureName(f.id)));
  const cards = $derived(
    nexts.map((n, i) => {
      const y = TOP + i * (cardH + 14);
      const lines = subtitle(n);
      return { ...n, y, lines, top: y + cardH / 2 + 5 - lines.length * 9 };
    }),
  );

  const bubbleOf = (n: NextLine) => {
    const lines = (n.brings ?? []).map((f) => (f.id === 'share_groups_preview' ? `${featureName(f.id)}. ${t('versionsScreen.feature.share_groups_preview.tip')}` : featureName(f.id)));
    return [...lines, n.url].join('\n');
  };
  const final = $derived(facts.finalized ? t('versionsScreen.cluster.final', { v: facts.finalized.line }) : past ? t('versionsScreen.cluster.finalPast') : t('versionsScreen.cluster.finalUnread'));
  const none = $derived(why ? t(`versionsScreen.next.${why}`) : t('versionsScreen.next.none', { v: facts.version }));
  const fit = (text: string, width: number) => fitMiddle(text, width, '13px sans-serif');
  const key = (e: KeyboardEvent, id: number) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onpick(id);
  };
</script>

<text class="m" x="22" y="28">{t('versionsScreen.col.machines')}</text>
<text class="m" x={boxX} y="28">{t('versionsScreen.col.cluster')}</text>
<text class="m" x={nextX} y="28">{t('versionsScreen.col.nexts')}</text>
{#if !facts.finalized && !past && nexts.length}<text class="warn" x={nextX} y="46" data-testid="versions-unread-final">{t('versionsScreen.col.unreadFinal')}</text>{/if}

{#each crowd ? zones : [] as z (z.name)}
  <DrawFlow tint="ok" points={[{ x: 20 + leftW, y: z.y + z.h / 2 - 18, w: 36 }, { x: boxX, y: middle - 24 + ((z.y - TOP) / Math.max(1, bottom - TOP)) * 48, w: 18 }]} />
  <Zone x={20} y={z.y} w={leftW} h={z.h} tint={rackTint(z.name, names)} icon="rack" title={z.name} />
  {#each z.rows as m (m.name)}
    <text x="34" y={m.c + 4.5}>{fitMiddle(m.name, nameW - 8, '13px sans-serif')}<title>{m.name}</title></text>
    {#each m.brokers as b, i (b.id)}
      {@const said = `${t('versionsScreen.broker', { id: b.id })} · ${b.state === 'version' ? b.label : t(b.state === 'down' ? 'versionsScreen.down' : 'versionsScreen.noVersion')}`}
      <g class="seat" role="button" tabindex="0" aria-pressed={openId === b.id} aria-label={said} use:tip={zoomWords(zoom, b.id)} onclick={() => onpick(b.id)} onkeydown={(e) => key(e, b.id)} data-testid={`versions-broker-${b.id}`}>
        <title>{said}</title>
        <rect class="face" class:ran={b.state === 'version'} class:on={openId === b.id} class:absent={b.state !== 'version'} x={20 + nameW + 14 + i * (sq + 3)} y={m.c - sq / 2} width={sq} height={sq} rx="2" />
        {#if zoom(b.id)}<Loupe x={20 + nameW + 14 + i * (sq + 3) + sq} y={m.c - sq / 2} />{/if}
      </g>
    {/each}
  {/each}
{/each}

{#each crowd ? [] : machines as m (m.rack + m.name)}
  <DrawFlow tint="ok" points={[{ x: 20 + leftW, y: m.y + m.h / 2 - 18, w: 36 }, { x: boxX, y: middle - 24 + ((m.y - TOP) / Math.max(1, bottom - TOP)) * 48, w: 18 }]} />
  <Zone x={20} y={m.y} w={leftW} h={m.h} tint={rackTint(m.rack, names)} icon="machine" title={m.name} right={m.rack} />
  {#each m.brokers as b, i (b.id)}
    {@const sw = (leftW - 40 - (PER_ROW - 1) * 10) / PER_ROW}
    {@const x = 40 + (i % PER_ROW) * (sw + 10)}
    {@const y = m.y + HEAD + Math.floor(i / PER_ROW) * (seat + 8)}
    <g class="seat" role="button" tabindex="0" aria-pressed={openId === b.id} use:tip={zoomWords(zoom, b.id)} onclick={() => onpick(b.id)} onkeydown={(e) => key(e, b.id)} data-testid={`versions-broker-${b.id}`}>
      <rect class="face" class:on={openId === b.id} class:absent={b.state !== 'version'} {x} {y} width={sw} height={seat} rx="8" />
      {#if zoom(b.id)}<Loupe x={x + sw - 8} y={y + 8} />{/if}
      <text class="b" x={x + sw / 2} y={y + seat / 2 - 5} text-anchor="middle">{fit(t('versionsScreen.broker', { id: b.id }), sw - 6)}</text>
      {#if b.state === 'version'}
        <DrawMark x={x + sw / 2 - textWidth(b.label, '13px sans-serif') / 2 - 3} y={y + seat / 2 + 10.5} r={6} state={sameVersion(b.label, facts.version) ? 'ok' : 'bad'} label={t(sameVersion(b.label, facts.version) ? 'versionsScreen.mark.yes' : 'versionsScreen.mark.no')} />
        <text x={x + sw / 2 + 8} y={y + seat / 2 + 15} text-anchor="middle">{b.label}</text>
      {:else}
        <text class={b.state === 'down' ? 'bad' : 'm'} x={x + sw / 2} y={y + seat / 2 + 15} text-anchor="middle">{t(b.state === 'down' ? 'versionsScreen.down' : 'versionsScreen.noVersion')}</text>
      {/if}
    </g>
  {/each}
{/each}

  <rect class="cluster" x={boxX} y={boxY} width={boxW} height={boxH} rx="16" />
  <DrawPicto name="cluster" x={boxX + boxW / 2 - 22} y={boxY + 24} size={44} />
  <text class="b version" x={boxX + boxW / 2} y={boxY + 112} text-anchor="middle">{t('versionsScreen.cluster.version', { v: facts.version })}</text>
  <text x={boxX + boxW / 2} y={boxY + 136} text-anchor="middle">{tn('versionsScreen.cluster.count', facts.onVersion, { total: facts.total })}</text>
  <text class={facts.finalized || past ? 'm' : 'warn'} x={boxX + boxW / 2} y={boxY + 180} text-anchor="middle">{fit(final, boxW - 8)}</text>

{#each cards as c (c.line)}
  <path class="reach" d={`M${boxX + boxW} ${middle}C${(boxX + boxW + nextX) / 2} ${middle} ${(boxX + boxW + nextX) / 2} ${c.y + cardH / 2} ${nextX} ${c.y + cardH / 2}`} />
  <g use:tip={bubbleOf(c)} data-testid={`versions-next-${c.line}`}>
    <rect class="next" x={nextX} y={c.y} width={nextW} height={cardH} rx="12" />
    <DrawPicto name="stamp" x={nextX + 22} y={c.y + cardH / 2 - 14} size={28} />
    <text class="b" x={nextX + 66} y={c.top}>{c.line}</text>
    {#each c.lines as line, i (i)}<text class="m" x={nextX + 66} y={c.top + 19 + i * 17}>{fit(line, nextW - 76)}</text>{/each}
  </g>
{:else}
  <text class="m" x={nextX} y={middle} data-testid="versions-next-none">{fit(none, nextW)}</text>
{/each}

<style>
  .seat {
    cursor: pointer;
  }
  .face {
    fill: var(--surface);
    stroke: var(--border);
  }
  .face.ran {
    fill: var(--ok);
    stroke: var(--ok);
  }
  .face.absent {
    fill: url(#gd-missing);
    stroke-dasharray: 4 3;
  }
  .face.on,
  .seat:focus-visible .face {
    stroke: var(--accent);
    stroke-width: 2;
    stroke-dasharray: none;
  }
  .cluster {
    fill: var(--surface);
    stroke: var(--border);
    stroke-width: 1.5;
  }
  .version {
    font-size: var(--t5);
  }
  .next {
    fill: var(--surface);
    stroke: var(--ok);
    stroke-dasharray: 5 4;
  }
  .reach {
    fill: none;
    stroke: var(--ok);
    stroke-dasharray: 5 4;
    stroke-width: 1.4;
  }
</style>
