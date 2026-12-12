<script lang="ts">
  import { t } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import { barHeight, strip, type Bar } from '../../lib/messages/shapeStrip';
  import type { Message } from '../../lib/api/messages';

  // The strip of the shapes of a reading (v33, C4a, figure 2): a band per partition, in the order of the offsets; the height of a bar is the size of the message
  // (logarithmic scale), its colour is its shape. Over 6 partitions or 120 messages: groups in the order of the dates. Clicking a bar goes to the message.
  let { items, onpick, label }: { items: Message[]; onpick: (b: Bar) => void; label: string } = $props();

  const s = $derived(strip(items));
  const COLORS = ['var(--accent)', 'var(--warn)', 'var(--series-4)', 'var(--ty-n)', 'var(--ty-b)', 'var(--ty-o)'];
  const LANE = 46;
  const W = 1136;
  const colorOf = (b: Bar) => (b.kind === 'invalid' ? 'var(--bad)' : b.kind === 'shape' && b.rank >= 0 ? COLORS[b.rank] : 'var(--border-strong)');
  const bw = $derived(s.mode === 'lanes' ? Math.max(3, Math.min(48, Math.floor(W / Math.max(1, ...s.lanes.map((l) => l.bars.length))) - 4)) : 0);
  const GROUP_COLOR = (k: string) => (k === 'invalid' ? 'var(--bad)' : k === 'grey' || k === 'noValue' || k === 'noShape' ? 'var(--border-strong)' : COLORS[Number(k)]);
</script>

{#if s.mode === 'lanes'}
  <svg class="strip" viewBox="0 0 1180 {s.lanes.length * LANE + 8}" role="group" aria-label={label} data-testid="shape-strip" data-mode="lanes">
    {#each s.lanes as lane, li (lane.partition)}
      {@const base = li * LANE + 38}
      <text class="cx" x="0" y={base - 4}>p{lane.partition}</text>
      <path d="M34 {base}H1170" stroke="var(--border-strong)" />
      {#each lane.bars as b, i (b.offset)}
        {@const h = barHeight(b.size, s.maxSize, 6, 32)}
        <g class="bar" role="button" tabindex="0" onclick={() => onpick(b)} onkeydown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onpick(b);
          }
        }} data-testid="strip-bar" data-kind={b.kind} data-rank={b.rank} data-offset={b.offset} data-partition={b.partition}>
          <title>p{b.partition} · offset {num(b.offset)}</title>
          <rect x={44 + i * (bw + 4)} y={base - h} width={bw} height={h} rx="3" fill={colorOf(b)} opacity={b.kind === 'shape' && b.rank === 0 ? 0.55 : 0.95} stroke={b.kind === 'noValue' || b.kind === 'noShape' ? 'var(--muted)' : 'none'} stroke-dasharray={b.kind === 'noValue' || b.kind === 'noShape' ? '3 3' : undefined} />
        </g>
      {/each}
    {/each}
  </svg>
{:else}
  <svg class="strip" viewBox="0 0 1180 90" role="group" aria-label={t('msgshape.grouped', { total: num(s.total), groups: s.groups.length, size: s.size })} data-testid="shape-strip" data-mode="grouped">
    {#each s.groups as g, i (i)}
      {@const w = Math.max(3, Math.floor(1136 / s.groups.length) - 3)}
      {@const x = 22 + i * (w + 3)}
      <g class="bar" role="button" tabindex="0" onclick={() => onpick(g.first)} onkeydown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onpick(g.first);
          }
        }} data-testid="strip-group" data-n={g.n}>
        <title>{g.n} · p{g.first.partition} · offset {num(g.first.offset)}</title>
        {#each Object.entries(g.counts) as [k, n], j (k)}
          {@const before = Object.entries(g.counts).slice(0, j).reduce((a, [, c]) => a + c, 0)}
          <rect {x} y={8 + (before / g.n) * 56} width={w} height={Math.max(1, (n / g.n) * 56)} fill={GROUP_COLOR(k)} opacity={k === '0' ? 0.55 : 0.95} data-kind={k} />
        {/each}
      </g>
    {/each}
    <text class="cl2" x="22" y="84">{t('msgshape.grouped', { total: num(s.total), groups: s.groups.length, size: s.size })}</text>
  </svg>
{/if}

<style>
  .strip { width: 100%; height: auto; display: block; }
  .cx { font-size: var(--t1); font-family: var(--font); fill: var(--muted); }
  .cl2 { font-size: var(--t1); font-family: var(--font); fill: var(--muted); }
  .bar { cursor: pointer; }
  .bar:focus-visible rect { outline: 2px solid var(--accent); }
</style>
