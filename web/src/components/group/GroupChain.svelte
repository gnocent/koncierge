<script lang="ts">
  // The chain of a group: machines → members → partitions → leader brokers, as ribbons as wide as the read rate. Member → partition takes the
  // colour of the lag step, partition → broker the colour of the rack of the broker, with a gradient (never a flat fill). Presentation only.
  import type { Position } from '../../lib/api';
  import { duration, rate as shortRate, pct, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { partitionLagSeconds, type AxisCtx } from '../../lib/groupAxes';
  import { buildChain, chainSentence, type ChainNode } from '../../lib/groupChain';
  import { tip } from '../../lib/tip';

  interface Props {
    positions: Position[];
    ctx: AxisCtx;
    usual?: number | null;
    partial?: boolean;
    filtered?: boolean;
    partialNote?: string;
    lag?: number;
    brokerHref?: (id: number) => string;
    onPick?: (topic: string, partition: number) => void;
    onMember?: (id: string) => void;
    onMachine?: (host: string) => void;
    mapHref?: string;
  }
  let { positions, ctx, usual = null, partial = false, filtered = false, partialNote = '', lag = 0, brokerHref, onPick, onMember, onMachine, mapHref }: Props = $props();

  const W = 1000;
  const H = 480;
  const NW = 12;
  const COLS = [0, 300, 600, 840];
  const GAPS = [20, 10, 2, 8];
  const TIER = ['var(--hm-a0)', 'var(--hm-a12)', 'var(--hm-a22)', 'var(--hm-a31)', 'var(--hm-a39)'];
  const NEUTRAL = 'var(--muted)';
  const uid = $props.id();

  const ch = $derived(buildChain(positions, ctx, { usual }));
  const sentence = $derived(chainSentence(positions, { partial, filtered }));
  const cols = $derived([ch.machines, ch.members, ch.partitions, ch.brokers]);
  const k = $derived(Math.min(...cols.map((c, i) => (H - GAPS[i] * Math.max(0, c.length - 1)) / (ch.total || 1))));
  const place = $derived(
    cols.map((c, i) => {
      let y = 0;
      return new Map(c.map((n) => { const o = { n, y, h: Math.max(1.5, n.value * k), a: y, b: y }; y += n.value * k + GAPS[i]; return [n.key, o]; }));
    }),
  );
  const rackColor = (r: number | undefined) => (r === undefined || r < 0 ? NEUTRAL : `var(--series-${(r % 8) + 1})`);
  const tierColor = (x: number | null | undefined) => (x == null ? NEUTRAL : TIER[Math.min(x, TIER.length - 1)]);
  const ribbons = $derived(
    ch.links.flatMap((ls, c) =>
      ls.flatMap((l, i) => {
        const a = place[c].get(l.from), b = place[c + 1].get(l.to);
        if (!a || !b) return [];
        const h = Math.max(l.value * k, 1.5), x1 = COLS[c] + NW, x2 = COLS[c + 1], xm = (x1 + x2) / 2, y1 = a.a, y2 = b.b;
        a.a += h;
        b.b += h;
        const color = c <= 1 ? tierColor(l.tier) : rackColor(l.rack);
        return [{ id: `${uid}-${c}-${i}`, color, d: `M${x1},${y1}C${xm},${y1} ${xm},${y2} ${x2},${y2}L${x2},${y2 + h}C${xm},${y2 + h} ${xm},${y1 + h} ${x1},${y1 + h}Z` }];
      }),
    ),
  );
  const short = (id: string) => (id === '' ? t('group.chain.noMember') : (ctx.members[id]?.client_id ?? id).replace(/^.*-(?=consumer-)/, ''));
  const label = (c: number, n: ChainNode) =>
    c === 0 ? (n.key === '' ? '—' : n.label) : c === 1 ? short(n.key) : c === 3 && n.key === '' ? '—' : c === 2 ? (n.positions!.length > 1 ? t('group.chain.folded', { n: n.positions!.length }) : n.label.replace('/', '·')) : c === 3 ? `b${n.key}${n.rack! >= 0 ? ` · ${[...new Set(Object.values(ctx.brokers).map((b) => b.rack ?? '').filter(Boolean))].sort()[n.rack!]}` : ''}` : n.label;
  const tipText = (c: number, n: ChainNode) => {
    const r = shortRate(n.value), l = label(c, n);
    if (n.tier === undefined) return t('group.chain.tipNoTier', { label: l, rate: r });
    const secs = Math.max(-1, ...(n.positions ?? []).map((p) => partitionLagSeconds(p.lag ?? 0, usual, positions.length) ?? -1));
    return t('group.chain.tip', { label: l, rate: r, time: secs < 0 ? '—' : duration(secs * 1000) });
  };
  const click = (c: number, n: ChainNode) => {
    if (c === 0) onMachine?.(n.key);
    else if (c === 1) onMember?.(n.key);
    else if (c === 2 && n.positions?.length === 1) onPick?.(n.positions[0].topic, n.positions[0].partition);
  };
  const titles = $derived(['group.chain.machine', 'group.chain.member', 'group.chain.partition', 'group.chain.broker'] as const);
  const sentenceText = $derived.by(() => {
    if (partial || filtered) return partialNote;
    if (!sentence) return '';
    const s = pct(sentence.share * 100), n = sentence.parts.map((p) => `${p.topic}·${p.partition}`);
    return sentence.k === 1 ? t('group.chain.sentence1', { a: n[0], share: s }) : sentence.k === 2 ? t('group.chain.sentence2', { a: n[0], b: n[1], share: s }) : t('group.chain.sentenceK', { k: sentence.k, share: s });
  });
  const empty = $derived(ch.members.length === 0 || ch.partitions.length === 0);
</script>

<div class="chain" data-testid="group-chain">
  {#if sentenceText}<p class="phrase" data-testid="group-chain-sentence">{sentenceText}</p>{/if}
  {#if empty}
    <p class="vide" data-testid="group-chain-empty">{t('group.chain.empty', { n: num(lag) })}{#if mapHref} <a href={mapHref}>{t('group.chain.map')}</a>{/if}</p>
  {:else}
    <svg viewBox={`-4 -22 ${W + 8} ${H + 26}`} role="img" aria-label={t('group.chain.title')}>
      <defs>
        {#each ribbons as r (r.id)}
          <linearGradient id={r.id} x1="0" x2="1" y1="0" y2="0"><stop offset="0" stop-color={r.color} stop-opacity=".55" /><stop offset="1" stop-color={r.color} stop-opacity=".2" /></linearGradient>
        {/each}
        {#each cols as nodes, c (c)}
          {#each nodes as n (n.key)}
            {@const nc = c === 3 ? rackColor(n.rack) : tierColor(n.tier)}
            <linearGradient id={`${uid}-n-${c}-${n.key}`} x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color={nc} stop-opacity=".95" /><stop offset="1" stop-color={nc} stop-opacity=".5" /></linearGradient>
          {/each}
        {/each}
      </defs>
      {#each titles as h, c (h)}<text x={COLS[c]} y="-8" class="hd">{t(h)}</text>{/each}
      {#each ribbons as r (r.id)}<path d={r.d} fill={`url(#${r.id})`} />{/each}
      {#each cols as nodes, c (c)}
        {#each nodes as n (n.key)}
          {@const o = place[c].get(n.key)!}
          {@const col = c === 3 ? rackColor(n.rack) : tierColor(n.tier)}
          <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
          <g data-testid="group-chain-node" data-level={c === 3 ? undefined : (n.tier ?? undefined)} data-col={['machine', 'member', 'partition', 'broker'][c]} data-key={n.key} class:clic={c <= 1 || c === 2} use:tip={tipText(c, n)} onclick={() => click(c, n)}>
            <rect x={COLS[c]} y={o.y} width={NW} height={o.h} rx="2" fill={`url(#${uid}-n-${c}-${n.key})`} />
            <rect x={COLS[c]} y={o.y + o.h - 1.5} width={NW} height="1.5" rx=".75" fill={col} />
            {#if o.h > 11}
              <text x={COLS[c] + NW + 6} y={o.y + Math.min(o.h / 2, 12) + 4} class="lb">{label(c, n)}</text>
              {#if c === 3 && brokerHref && n.key !== ''}<a href={brokerHref(Number(n.key))} aria-label={t('group.chain.broker.open', { id: n.key })}><text x={COLS[c] + NW + 6 + label(c, n).length * 7 + 6} y={o.y + Math.min(o.h / 2, 12) + 4} class="lb">↗</text></a>{/if}
            {/if}
          </g>
        {/each}
      {/each}
    </svg>
  {/if}
</div>

<style>
  .chain { display: flex; flex-direction: column; gap: var(--s2); min-width: 0; }
  .phrase { margin: 0; font-size: var(--t2); }
  .vide { color: var(--muted); }
  svg { width: 100%; height: auto; overflow: visible; }
  .hd { font-size: var(--t1); font-weight: 600; fill: var(--muted); }
  .lb { font-size: var(--t1); fill: var(--fg); }
  .clic { cursor: pointer; }
</style>
