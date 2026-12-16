<script lang="ts">
  // The assignment of a consumer group in its Description: the partitions of ONE topic read, a cell each (a block of them past 240),
  // coloured by the member that holds it; a partition no member holds is hatched. A group that assigns itself, or with no member, gets a sentence.
  import type { GroupDetail } from '../../lib/api';
  import { assignGrid } from '../../lib/groupAssign';
  import { memberLabels } from '../../lib/groupFil';
  import { t, tn } from '../../lib/i18n';

  let { group, lu }: { group: GroupDetail; lu: string | null } = $props();

  const uid = `asg${Math.random().toString(36).slice(2, 8)}`;
  const topics = $derived((group.topics ?? []).map((s) => s.topic));
  let picked = $state<string | null>(null);
  const topic = $derived(lu && topics.includes(lu) ? lu : picked && topics.includes(picked) ? picked : (topics[0] ?? null));
  const manual = $derived(group.summary.coordination === 'manual');
  const sorted = $derived(
    [...(group.group.members ?? [])]
      .map((m) => ({ m, host: (m.client_host ?? '').replace(/^\//, ''), label: m.client_id || m.id }))
      .sort((a, b) => a.host.localeCompare(b.host) || a.label.localeCompare(b.label) || a.m.id.localeCompare(b.m.id)),
  );
  const names = $derived(memberLabels(sorted.map((s) => ({ id: s.m.id, label: s.label }))));
  const grid = $derived(topic === null ? null : assignGrid(sorted.map((s) => s.m), topic, group.topics?.find((s) => s.topic === topic)?.partitions ?? 0));
  const total = $derived(grid && grid.cells.length ? grid.cells[grid.cells.length - 1].to + 1 : 0);
  const machines = $derived.by(() => {
    const out: { host: string; items: { i: number; name: string }[] }[] = [];
    sorted.forEach((s, i) => {
      let g = out[out.length - 1];
      if (!g || g.host !== s.host) out.push((g = { host: s.host, items: [] }));
      g.items.push({ i, name: names[i] });
    });
    return out;
  });
  // A colour a member: the series of the charts, the next lap lighter.
  const colour = (i: number) => {
    const c = `var(--series-${(i % 8) + 1})`;
    return i < 8 ? c : `color-mix(in srgb, ${c} 60%, var(--surface))`;
  };
  const COLS = 60, W = 16, H = 22;
  const cols = $derived(Math.max(1, Math.min(COLS, grid?.cells.length ?? 1)));
  const rows = $derived(Math.ceil((grid?.cells.length ?? 0) / cols));
  const cellTip = (c: { from: number; to: number; owner: number | null }) => {
    const p = c.from === c.to ? `p${c.from}` : `p${c.from}–${c.to}`;
    return c.owner === null ? t('group.desc.assign.tipFree', { p }) : t('group.desc.assign.tip', { p, member: names[c.owner] });
  };
  const sub = $derived(
    (grid && grid.per > 1
      ? t('group.desc.assign.subGrouped', { n: total, topic: topic ?? '', per: grid.per })
      : t('group.desc.assign.sub', { n: total, topic: topic ?? '' })) + (group.summary.protocol ? ` · ${group.summary.protocol}` : ''),
  );
</script>

<section class="panel zone" aria-label={t('group.desc.assign.title')} data-testid="group-desc-assign">
  <header>
    <h2>{t('group.desc.assign.title')}</h2>
    {#if grid && grid.cells.length && !manual && sorted.length}<span class="muted key" data-testid="group-desc-assign-sub">{sub}</span>{/if}
  </header>
  {#if manual}
    <p class="muted" data-testid="group-desc-assign-none">{t('group.desc.assign.manual')}</p>
  {:else if !sorted.length}
    <p class="muted" data-testid="group-desc-assign-none">{t('group.desc.assign.noMember')}</p>
  {:else if !grid || !grid.cells.length}
    <p class="muted" data-testid="group-desc-assign-none">{t('group.desc.assign.noTopic')}</p>
  {:else}
    {#if topics.length > 1 && !(lu && topics.includes(lu))}
      <div class="topics" role="group" aria-label={t('group.desc.assign.topics')}>
        {#each topics as tp (tp)}
          <button type="button" class="act small" aria-pressed={tp === topic} onclick={() => (picked = tp)} data-testid="group-desc-assign-topic" data-topic={tp}>{tp}</button>
        {/each}
      </div>
    {/if}
    <svg viewBox="0 0 {cols * W} {rows * H}" width="100%" role="img" aria-label={sub} preserveAspectRatio="xMinYMin meet" style:max-height="{rows * 40}px">
      <defs>
        <pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" class="hatch" /></pattern>
        <linearGradient id="{uid}-s" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" class="lit" stop-opacity="0.28" /><stop offset="0.5" class="lit" stop-opacity="0" /><stop offset="1" class="shade" stop-opacity="0.16" />
        </linearGradient>
      </defs>
      {#each grid.cells as c, k (c.from)}
        {@const x = (k % cols) * W + 1}
        {@const y = Math.floor(k / cols) * H + 1}
        <g data-testid="group-desc-assign-cell" data-from={c.from} data-to={c.to} data-owner={c.owner === null ? '' : sorted[c.owner].m.id}>
          <title>{cellTip(c)}</title>
          <rect {x} {y} width={W - 2} height={H - 2} rx="2" fill={c.owner === null ? `url(#${uid}-h)` : colour(c.owner)} class:free={c.owner === null} />
          <rect {x} {y} width={W - 2} height={H - 2} rx="2" fill="url(#{uid}-s)" pointer-events="none" />
        </g>
      {/each}
    </svg>
    <div class="legend">
      {#each machines as g (g.host)}
        <span class="machine">
          <span class="host muted">{g.host}</span>
          {#each g.items as it (it.i)}<span class="who"><i style:background={colour(it.i)}></i>{it.name}</span>{/each}
        </span>
      {/each}
      {#if grid.unassigned > 0}<span class="who" data-testid="group-desc-assign-free"><i class="hatched"></i>{tn('group.desc.assign.free', grid.unassigned)}</span>{/if}
    </div>
  {/if}
</section>

<style>
  .zone { padding: var(--s2) var(--s3) var(--s3); min-width: 0; }
  header { display: flex; align-items: baseline; flex-wrap: wrap; gap: var(--s1) var(--s3); margin-bottom: var(--s2); }
  h2 { margin: 0; font-size: var(--t3); }
  .key { font-size: var(--t1); }
  p { margin: 0; }
  .topics { display: flex; flex-wrap: wrap; gap: var(--s1); margin-bottom: var(--s2); }
  .lit { stop-color: var(--surface); }
  .shade { stop-color: var(--text); }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .free { stroke: var(--border); stroke-width: 0.5; }
  .legend { display: flex; flex-wrap: wrap; gap: var(--s1) var(--s3); margin-top: var(--s2); font-size: var(--t1); }
  .machine { display: inline-flex; flex-wrap: wrap; align-items: baseline; gap: var(--s1) var(--s2); }
  .who { display: inline-flex; align-items: center; gap: var(--s1); min-width: 0; }
  .who i { width: 10px; height: 10px; border-radius: var(--r1); flex: none; }
  .who i.hatched { background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--muted) 45%, transparent) 0 2px, transparent 2px 4px); border: 1px solid var(--border); }
</style>
