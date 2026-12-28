<script lang="ts">
  // The drawing of a crowd: one line per family, thinner after each check; what a check holds leaves the ribbon there, counted.
  import type { Tint } from '../../lib/groupDraw';
  import { fitMiddle } from '../../lib/fitText';
  import { bytes, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { GATES, familyRibbon, type FamilyLine } from '../../pages/cleanup/gates';
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawDefs from '../group/draw/DrawDefs.svelte';
  import DrawFlow from '../group/draw/DrawFlow.svelte';
  import DrawMark from '../group/draw/DrawMark.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';
  import Zone from '../group/draw/Zone.svelte';

  let { reserve = 0, lines, chosen, onchoose }: { reserve?: number; lines: FamilyLine[]; chosen?: string; onchoose: (key: string) => void } = $props();

  const KINDS: { kind: FamilyLine['kind']; tint: Tint; icon: Picto }[] = [
    { kind: 'topic', tint: 'produced', icon: 'cylinder' },
    { kind: 'group', tint: 'read', icon: 'people' },
    { kind: 'acl', tint: 'rack1', icon: 'lock' },
  ];
  const TOP = 38, HEAD = 24, GAP = 8, FOOT = 34;
  let innerHeight = $state(900);

  const kinds = $derived(KINDS.filter((k) => lines.some((l) => l.kind === k.kind)));
  const rowHeight = $derived(Math.max(24, Math.min(46, Math.floor((innerHeight - 428 - reserve - TOP - FOOT - kinds.length * (HEAD + 4 + GAP)) / Math.max(1, lines.length)))));
  const zones = $derived.by(() => {
    let y = TOP;
    return kinds.map((k) => {
      const rows = lines.filter((l) => l.kind === k.kind);
      const zone = { ...k, y, h: HEAD + 4 + rows.length * rowHeight, rows: rows.map((line, n) => ({ line, y: y + HEAD + (n + 0.5) * rowHeight })) };
      y += zone.h + GAP;
      return zone;
    });
  });
  const end = $derived(zones.length ? zones[zones.length - 1].y + zones[zones.length - 1].h : TOP);
  const height = $derived(end + FOOT);
  const most = $derived(Math.max(1, ...lines.map((l) => l.count)));
  const nameOf = (l: FamilyLine) => (l.folded > 1 ? tn('cls.fam.other', l.folded, { n: num(l.folded) }) : l.name || t('cls.fam.none'));
  const font = () => `600 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const press = (e: KeyboardEvent, key: string) => {
    if (e.key !== ' ' && e.key !== 'Enter') return;
    e.preventDefault();
    onchoose(key);
  };
</script>

<svelte:window bind:innerHeight />

<div data-testid="menage-families">
  <DrawDefs />
  <DrawBox label={t('cls.fam.title')} h={height} minW={720}>
    {#snippet children(W)}
      {@const ow = W > 1000 ? 320 : 270}
      {@const x0 = 14 + ow}
      {@const gx = [0.25, 1.25, 2.25].map((k) => x0 + (k * (W - 24 - x0)) / 3)}
      {#each zones as z (z.kind)}
        <Zone x={14} y={z.y} w={W - 28} h={z.h} tint={z.tint} icon={z.icon} title={t(`cls.draw.kind.${z.kind}`)} />
      {/each}
      {#each GATES as g, i (g)}
        <path class="rail" d="M{gx[i]} 32V{end}" />
        <text class="b" x={gx[i]} y="24" text-anchor="middle">{t(`cls.draw.gate.${g}`)}</text>
      {/each}
      {#each zones as z (z.kind)}
        {#each z.rows as r (r.line.key)}
          {@const l = r.line}
          {@const full = Math.max(3, (rowHeight - 8) * Math.sqrt(l.count / most))}
          {@const rib = familyRibbon(l)}
          {@const right = l.bytes ? `${num(l.count)} · ${bytes(l.bytes)}` : num(l.count)}
          <g class="row" class:chosen={chosen === l.key} role="button" tabindex="0" aria-pressed={chosen === l.key} aria-label={nameOf(l)} onclick={() => onchoose(l.key)} onkeydown={(e) => press(e, l.key)} data-testid="menage-family" data-name={l.name}>
            <title>{nameOf(l)}</title>
            <rect class="box" x="24" y={r.y - rowHeight / 2 + 2} width={ow - 18} height={rowHeight - 4} rx="8" />
            <DrawPicto name={z.icon} x={32} y={r.y - 8} />
            <text class="b" x="54" y={r.y + 4.5}>{fitMiddle(nameOf(l), ow - 170, font())}</text>
            <text class="m" x={ow - 4} y={r.y + 4.5} text-anchor="end">{right}</text>
          </g>
          {#each rib.reaching as part, i (i)}
            {#if part > 0}<DrawFlow tint="kept" points={[{ x: i ? gx[i - 1] : x0 - 4, y: r.y, w: Math.max(2, full * part) }, { x: gx[i], y: r.y, w: Math.max(2, full * part) }]} />{/if}
          {/each}
          {#if rib.through > 0}<DrawFlow tint="kept" strong points={[{ x: gx[2], y: r.y, w: Math.max(2, full * rib.through) }, { x: gx[2] + 30, y: r.y, w: Math.max(2, full * rib.through) }]} />{/if}
          {#each l.held as h, i (i)}
            {#if h}
              {@const said = t('cls.fam.held', { n: num(h), gate: t(`cls.draw.gate.${GATES[i]}`) })}
              <g data-testid="menage-family-held">
                <title>{said}</title>
                <rect class="tag" x={gx[i] - 30} y={r.y - 9} width="60" height="18" rx="9" />
                <text class="b warn" x={gx[i]} y={r.y + 4.5} text-anchor="middle">! {num(h)}</text>
              </g>
            {:else if rib.reaching[i] > 0}
              <DrawMark x={gx[i]} y={r.y} r={8} state="ok" label={t('cls.draw.passed', { gate: t(`cls.draw.gate.${GATES[i]}`) })} />
            {/if}
          {/each}
          {#if l.ready}
            <g><title>{t('cls.fam.through', { n: num(l.ready) })}</title><text class="b ok" x={gx[2] + 40} y={r.y + 4.5}>✓ {num(l.ready)}</text></g>
          {/if}
        {/each}
      {/each}
      <g transform="translate(14 {height - 14})">
        <rect class="key" y="-8" width="30" height="10" />
        <text class="m" x="38" y="2">{t('cls.fam.legend.go')}</text>
        <rect class="tag" x="270" y="-11" width="34" height="16" rx="8" />
        <text class="b warn" x="287" y="1" text-anchor="middle">!</text>
        <text class="m" x="312" y="2">{t('cls.fam.legend.stop')}</text>
      </g>
    {/snippet}
  </DrawBox>
</div>

<style>
  .rail {
    stroke: var(--border);
    stroke-width: 1.5;
    stroke-dasharray: 2 4;
  }
  .row {
    cursor: pointer;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border);
  }
  .row.chosen .box,
  .row:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .tag {
    fill: var(--surface);
    stroke: var(--warn);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .ok {
    fill: var(--ok-ink);
  }
  .key {
    fill: var(--kept);
    opacity: 0.7;
  }
</style>
