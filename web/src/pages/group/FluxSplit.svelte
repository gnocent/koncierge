<script lang="ts">
  // The ribbon read of a consumer group, divided towards the machines: one branch per machine, as thick as the rate it reads at now.
  // The rates are those of the balance (the whole consumer group), so the branches add up to the ribbon read.
  import type { Balance, GroupMember } from '../../lib/api';
  import { rate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { balance, members, manual = false, height = 140, top = 0 }: {
    balance: Balance | null | undefined; members: GroupMember[] | null | undefined; manual?: boolean;
    /** Height of the Flux lane (the one given to LaneFlux). */
    height?: number;
    /** Height (px) above which nothing is placed: the machine names start below it. */
    top?: number;
  } = $props();
  // The middle of the ribbon read in LaneFlux: below its axis (height / 2) by the gutter (GUT = 13), then half the ribbon (half = height / 2 - TOP - GUT, TOP = 5).
  const trunkY = $derived(height / 2 + 13 + (height / 2 - 5 - 13) / 2);

  const MAX = 6, TRUNK = 26, END = 30, PAD = 6;
  type Branch = { id: string; host: string; label: string; rate: number; count: number; others: boolean };
  const branches = $derived.by<Branch[]>(() => {
    if (manual || !balance?.members?.length || !members?.length) return [];
    const host = new Map(members.map((m) => [m.id, (m.client_host ?? '').replace(/^\//, '')]));
    // The members of a machine are all those of the group on it, at rest or not; the branches are those that read.
    const onHost = new Map<string, number>();
    for (const h of host.values()) if (h) onHost.set(h, (onHost.get(h) ?? 0) + 1);
    const per = new Map<string, { rate: number; count: number }>();
    for (const b of balance.members) {
      const h = host.get(b.id);
      if (!h || !(b.rate && b.rate > 0)) continue;
      const e = per.get(h) ?? { rate: 0, count: 0 };
      e.rate += b.rate; e.count = onHost.get(h) ?? 0;
      per.set(h, e);
    }
    const all = [...per].map(([h, e]) => ({ id: h, host: h, label: h, rate: e.rate, count: e.count, others: false })).sort((a, b) => b.rate - a.rate || a.host.localeCompare(b.host));
    if (all.length <= MAX) return all;
    const rest = all.slice(MAX);
    return [...all.slice(0, MAX), { id: '__others', host: '', label: tn('group.fil.splitOthers', rest.length), rate: rest.reduce((n, b) => n + b.rate, 0), count: rest.reduce((n, b) => n + b.count, 0), others: true }];
  });
  const total = $derived(branches.reduce((n, b) => n + b.rate, 0));
  const start = $derived(Math.max(PAD, top));
  const slot = $derived(branches.length ? (height - PAD - start) / branches.length : 0);
  let w = $state(0);
  const width = $derived(w || 232);
  const f = (n: number) => Math.round(n * 100) / 100;
  // Each branch leaves the trunk on its share of its thickness and ends, at its own thickness, in the middle of its slot.
  const shapes = $derived.by(() => {
    let acc = trunkY - TRUNK / 2;
    return branches.map((b, i) => {
      const t0 = (b.rate / total) * TRUNK;
      const t1 = Math.min(Math.max(t0, 1.5), Math.max(slot - 2, 2));
      const a0 = acc, a1 = acc + t0;
      acc = a1;
      const cy = start + slot * (i + 0.5);
      const b0 = cy - t1 / 2, b1 = cy + t1 / 2;
      const mx = END / 2;
      const top = `M0 ${f(a0)}C${mx} ${f(a0)} ${mx} ${f(b0)} ${END} ${f(b0)}`;
      const bottom = `L${END} ${f(b1)}C${mx} ${f(b1)} ${mx} ${f(a1)} 0 ${f(a1)}Z`;
      return { top, fill: `${top}${bottom}`, cy };
    });
  });
  const hint = (b: Branch) => `${b.others ? b.label : b.host} · ${t('rate.read', { n: rate(b.rate) })} · ${tn('group.fil.membersCount', b.count)}`;
</script>

{#if branches.length && total > 0}
  <div class="split" data-testid="group-fil-split" data-top={start} bind:clientWidth={w} style:height="{height}px" role="img" aria-label={t('group.fil.splitLabel')}>
    <svg {width} {height} aria-hidden="true">
      <defs>
        <linearGradient id="fil-split-g" gradientUnits="userSpaceOnUse" x1="0" x2={END} y1="0" y2="0">
          <stop offset="0" style="stop-color: var(--series-2); stop-opacity: 0.8" />
          <stop offset="1" style="stop-color: color-mix(in srgb, var(--series-2) 35%, transparent)" />
        </linearGradient>
      </defs>
      {#each branches as b, i (b.id)}
        <g data-testid="group-fil-split-branch" data-host={b.others ? '' : b.host} data-others={b.others ? 'true' : undefined}>
          <path class="fill" d={shapes[i].fill} fill="url(#fil-split-g)" />
          <path class="crest" d={shapes[i].top} />
          <title>{hint(b)}</title>
        </g>
      {/each}
    </svg>
    {#each branches as b, i (b.id)}
      <div class="lab" style:top="{f(shapes[i].cy - 8)}px" style:left="{END + 4}px" title={hint(b)}>
        <span class="host">{b.label}</span><span class="n" data-testid="group-fil-split-members" data-host={b.others ? '' : b.host} data-count={b.count} aria-label={tn('group.fil.membersCount', b.count)}>×{b.count}</span><span class="rate">{rate(b.rate)} msg/s</span>
      </div>
    {/each}
  </div>
{/if}

<style>
  .split { position: relative; width: 100%; }
  svg { display: block; position: absolute; inset: 0; overflow: visible; }
  .fill { stroke: none; }
  .crest { fill: none; stroke: var(--series-2); stroke-width: 1; }
  .lab { position: absolute; right: 0; height: 16px; display: flex; gap: var(--s1); align-items: center; line-height: 16px; font-size: var(--t1); min-width: 0; }
  .host { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 0 1 auto; }
  .n { flex: none; white-space: nowrap; color: var(--muted); }
  .rate { flex: none; white-space: nowrap; color: var(--muted); font-variant-numeric: tabular-nums; }
</style>
