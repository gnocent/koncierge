<script lang="ts">
  // The map of the cleanup screen (0.50): one tile per topic whose size is above 0, its area the bytes (squarified treemap). The candidates
  // are hatched by reason and can be checked (a click, Space or Enter; each is a checkbox for the readers of the screen), the topics that
  // still serve stay grey. Under the map, what has no surface: « Sans octets », « Taille non lue » and the consumer groups, as pills. A click
  // here stays here (it checks); the links to the sheet of a topic come with the column of the selection.
  import type { CleanupReason } from '../../lib/api/cleanup';
  import { middleCut } from '../../lib/actions';
  import { bytes, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { TOPIC_REASONS, type Aside, type Menage } from '../../lib/menage';
  import { MAP_H, MAP_W, colorKey, daysSince, placeCells, selKey } from '../../lib/menageMap';

  let { m, selected, ontoggle }: { m: Menage; selected: ReadonlySet<string>; ontoggle: (key: string) => void } = $props();

  const tiles = $derived(placeCells(m.cells));
  const parts = (n: number) => tn('menage.partitions', n, { n: num(n) });
  const reasonText = (r: CleanupReason) => t(`menage.reason.${r}` as 'menage.reason.idle');
  const since = (c: { since?: number; atLeastDays?: number }) => {
    const d = daysSince(m.collectedAt, c.since);
    return d !== undefined ? t('menage.since.days', { n: d }) : c.atLeastDays !== undefined ? t('menage.since.atLeast', { n: c.atLeastDays }) : '';
  };
  const groupSince = (g: { since?: number; atLeastDays?: number }) => {
    const d = daysSince(m.collectedAt, g.since);
    return d !== undefined ? t('menage.group.noMembers', { days: d }) : g.atLeastDays !== undefined ? t('menage.group.noMembersAtLeast', { n: g.atLeastDays }) : t('menage.group.never');
  };

  // The reasons of the legend: the ones that have candidates, and the ones that the reading leaves unjudged.
  const legend = $derived(
    [...TOPIC_REASONS, 'no_members' as CleanupReason].flatMap((r) => {
      const off = m.unjudgedReasons.includes(r);
      return off || m.byReason[r] > 0 ? [{ r, n: m.byReason[r], off }] : [];
    }),
  );

  const press = (e: KeyboardEvent, key: string) => {
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault();
      ontoggle(key);
    }
  };
  const detail = (a: Aside) => (a.candidate && a.reason ? `${reasonText(a.reason)} · ${parts(a.partitions)}` : parts(a.partitions));
  const nameTitle = (name: string, extra: string) => `${name} : ${extra}`;
</script>

<div class="map" data-testid="menage-map">
  <div class="leg" data-testid="menage-legend">
    {#if m.keeps > 0}
      <span data-testid="menage-legend-keeps">
        <svg viewBox="0 0 14 14" aria-hidden="true"><rect x=".5" y=".5" width="13" height="13" rx="3" fill="url(#mg-g-sert)" class="mg-k-sert" stroke-opacity=".8" /></svg>{t('menage.legend.keeps')} <b>{num(m.keeps)}</b>
      </span>
    {/if}
    {#each legend as l (l.r)}
      {@const k = colorKey(l.r)}
      <span class:off={l.off} data-testid="menage-legend-{l.r}">
        <svg viewBox="0 0 14 14" aria-hidden="true">
          <rect x=".5" y=".5" width="13" height="13" rx="3" fill="url(#mg-g-{k})" />
          <rect x=".5" y=".5" width="13" height="13" rx="3" fill="url(#mg-p-{k})" />
          <rect x=".5" y=".5" width="13" height="13" rx="3" fill="none" class="mg-k-{k}" stroke-opacity=".8" />
        </svg>
        {#if l.off}{t('menage.reason.unjudged', { reason: reasonText(l.r) })}{:else}{reasonText(l.r)} <b>{num(l.n)}</b>{/if}
      </span>
    {/each}
  </div>

  {#if tiles.length}
    <svg class="treemap" viewBox="0 0 {MAP_W} {MAP_H}" role="group" aria-label={t('menage.map.label')}>
      {#each tiles as p (p.cell.name)}
        {@const c = p.cell}
        {@const k = colorKey(c.reason)}
        {@const key = selKey('topic', c.name)}
        {@const on = selected.has(key)}
        {@const info = c.candidate && c.reason ? t('menage.map.cellReason', { name: c.name, reason: reasonText(c.reason), size: bytes(c.bytes), partitions: parts(c.partitions) }) : t('menage.map.cell', { name: c.name, size: bytes(c.bytes), partitions: parts(c.partitions) })}
        {@const mark = Math.min(14, p.w - 4, p.h - 4)}
        {#snippet body()}
          <title>{info}</title>
          <rect x={p.x} y={p.y} width={p.w} height={p.h} rx="4" fill="url(#mg-g-{k})" />
          {#if c.candidate}<rect x={p.x} y={p.y} width={p.w} height={p.h} rx="4" fill="url(#mg-p-{k})" />{/if}
          <rect class="edge mg-k-{k}" x={p.x} y={p.y} width={p.w} height={p.h} rx="4" fill="none" stroke-opacity={c.candidate ? 0.75 : 0.45} stroke-dasharray={c.reason === 'no_reader' ? '5 3' : undefined} />
          {#if p.w > 12}<path d="M{p.x + 4} {p.y + 1.2}H{p.x + p.w - 4}" class="mg-k-{k}" stroke-width="2.4" stroke-linecap="round" fill="none" />{/if}
          {#if p.fit > 0}
            <text class="n" x={p.x + 7} y={p.y + 17}>{middleCut(c.name, p.fit)}</text>
            {#if p.showSize}<text class={c.candidate ? 'd' : 's'} x={p.x + 7} y={p.y + 31}>{bytes(c.bytes)} · {parts(c.partitions)}</text>{/if}
            {#if p.showReason && c.reason}<text class="d" x={p.x + 7} y={p.y + 45}>{middleCut(reasonText(c.reason), p.fit)}</text>{/if}
            {#if p.showSince}<text class="d" x={p.x + 7} y={p.y + 59}>{middleCut(since(c), p.fit)}</text>{/if}
          {/if}
          {#if p.vfit > 0}
            <text class="n" x={p.x + p.w / 2 + 4} y={p.y + 8} transform="rotate(90 {p.x + p.w / 2 + 4} {p.y + 8})">{middleCut(c.name, p.vfit)}</text>
          {/if}
          {#if c.candidate && mark >= 8}<use href={on ? '#mg-i-coche' : '#mg-i-vide'} x={p.x + p.w - mark - 3} y={p.y + p.h - mark - 3} width={mark} height={mark} />{/if}
        {/snippet}
        {#if c.candidate}
          <g class="pick" role="checkbox" aria-checked={on} aria-label={t('menage.map.pick', { name: c.name })} tabindex="0" data-testid="menage-cell-{c.name}" data-checked={on} onclick={() => ontoggle(key)} onkeydown={(e) => press(e, key)}>
            {@render body()}
          </g>
        {:else}
          <g data-testid="menage-cell-{c.name}">{@render body()}</g>
        {/if}
      {/each}
    </svg>
  {/if}

  {#snippet pill(name: string, color: string, text: string, candidate: boolean, testid: string, title: string)}
    {@const key = selKey(color === 'nomembers' ? 'group' : 'topic', name)}
    {@const on = selected.has(key)}
    {#snippet inner()}
      <svg class="fond" aria-hidden="true" preserveAspectRatio="none">
        <rect width="100%" height="100%" rx="8" fill="url(#mg-g-{color})" />
        <!-- The hatching is a band at the side, under the box: the text rests on the plain gradient. -->
        {#if candidate}<rect width="28" height="100%" rx="8" fill="url(#mg-p-{color})" opacity=".8" />{/if}
        <rect x=".5" y=".5" width="calc(100% - 1px)" height="calc(100% - 1px)" rx="8" fill="none" class="mg-k-{color}" stroke-opacity=".75" />
      </svg>
      {#if candidate}<svg class="box" viewBox="0 0 14 14" aria-hidden="true"><use href={on ? '#mg-i-coche' : '#mg-i-vide'} /></svg>{/if}
      <span class="txt"><b>{middleCut(name, 34)}</b><span>{text}</span></span>
    {/snippet}
    {#if candidate}
      <button type="button" class="pill" role="checkbox" aria-checked={on} aria-label={t('menage.map.pick', { name })} {title} data-testid={testid} data-checked={on} onclick={() => ontoggle(key)}>{@render inner()}</button>
    {:else}
      <span class="pill still" {title} data-testid={testid}>{@render inner()}</span>
    {/if}
  {/snippet}

  {#snippet aside(title: string, items: Aside[], testid: string, unread: boolean)}
    <section class="rub" data-testid={testid}>
      <h3>{title}</h3>
      <div class="puces">
        {#each items as a (a.name)}
          {@const text = unread ? (a.candidate && a.reason ? `${reasonText(a.reason)} · ${t('menage.map.unreadItem')}` : t('menage.map.unreadItem')) : detail(a)}
          {@render pill(a.name, colorKey(a.reason), text, a.candidate, `${testid}-${a.name}`, nameTitle(a.name, text))}
        {/each}
      </div>
    </section>
  {/snippet}

  {#if m.noBytes.length}{@render aside(t('menage.map.noBytes'), m.noBytes, 'menage-nobytes', false)}{/if}
  {#if m.unread.length}{@render aside(t('menage.map.unread'), m.unread, 'menage-unread', true)}{/if}
  {#if m.groupsUnjudged}
    <section class="rub" data-testid="menage-groups"><h3>{t('menage.groups.unjudged')}</h3></section>
  {:else if m.groups.length}
    <section class="rub" data-testid="menage-groups">
      <h3>{t('menage.groups.title')}</h3>
      <div class="puces">
        {#each m.groups as g (g.name)}
          {@const text = groupSince(g)}
          {@render pill(g.name, 'nomembers', text, true, `menage-group-${g.name}`, nameTitle(g.name, text))}
        {/each}
      </div>
    </section>
  {/if}
</div>

<style>
  .map {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
  }
  .treemap {
    display: block;
    width: 100%;
    height: auto;
  }
  .leg {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
  .leg span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
  .leg span.off {
    opacity: 0.6;
  }
  .leg svg {
    width: 14px;
    height: 14px;
    flex: none;
  }
  .leg b {
    font-weight: 600;
  }
  .n,
  .s,
  .d {
    font-size: var(--t1);
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
    pointer-events: none;
  }
  .n {
    font-weight: 600;
    fill: var(--text);
  }
  .s {
    fill: var(--muted);
  }
  .d {
    fill: var(--text);
  }
  .pick {
    cursor: pointer;
    outline: none;
  }
  .pick:hover .edge {
    stroke-opacity: 1;
  }
  .pick:focus-visible .edge {
    stroke: var(--accent);
    stroke-opacity: 1;
    stroke-width: 2.5;
  }
  .rub h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
    letter-spacing: 0.02em;
  }
  .puces {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .pill {
    position: relative;
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    max-width: 100%;
    padding: var(--s1) var(--s3) var(--s1) var(--s2);
    border-radius: var(--r1);
    color: var(--text);
    text-align: left;
    overflow: hidden;
  }
  button.pill {
    cursor: pointer;
  }
  button.pill:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .fond {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
  }
  .box {
    position: relative;
    flex: none;
    width: 14px;
    height: 14px;
  }
  .txt {
    position: relative;
    display: flex;
    flex-direction: column;
    min-width: 0;
    font-size: var(--t1);
    line-height: 1.3;
  }
  .txt b {
    font-weight: 600;
    white-space: nowrap;
  }
  .txt span {
    color: var(--muted);
    white-space: nowrap;
  }
</style>
