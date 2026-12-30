<script lang="ts">
  // Under the cards, in sight while they scroll: the legend (only the signs that are drawn, in the longest words that hold) and the period.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { FleetBlock, FleetItem, FleetSpan } from '../../lib/api/home';
  import { clusters } from '../../lib/clusters.svelte';
  import { textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { diskTone } from '../../lib/limits';
  import type { Size } from './cards';

  interface Props {
    items: FleetItem[];
    /** Those drawn as cards: a tile shows no broker and no configuration. */
    whole: FleetItem[];
    blocks: Record<string, FleetBlock | undefined>;
    /** The size of the cards: only a big one shows the disk of a broker. */
    size: Size;
    /** A card with points has a configuration at fault. */
    config: boolean;
    span: FleetSpan;
    onspan: (span: FleetSpan) => void;
  }

  let { items, whole, blocks, size, config, span, onspan }: Props = $props();

  let w = $state(0);
  const read = $derived(whole.filter((c) => c.state === 'ok'));
  const brokers = $derived(read.flatMap((c) => (blocks[c.id]?.topology?.racks.flatMap((r) => r.hosts.flatMap((h) => h.brokers)) ?? []).map((b) => ({ b, id: c.id }))));
  const down = $derived(brokers.some((x) => !x.b.online));
  const tones = $derived(brokers.filter((x) => x.b.online && x.b.disk !== undefined).map((x) => diskTone(x.b.disk! / 100, clusters.diskTarget(x.id))));
  const warn = $derived(tones.includes('warn'));
  const full = $derived(tones.includes('bad'));
  const unread = $derived(items.some((c) => c.state !== 'ok' || !c.levels?.slots.length || c.levels.slots.some((s) => s.no_history)));
  const when = $derived(t(span === '7d' ? 'park.span.7d' : 'park.span.24h'));

  // The words of each sign, from the longest to the shortest.
  type Sign = { id: string; width: number; words: [string, string, string] };
  const signs = $derived.by((): Sign[] => {
    const out: Sign[] = [{ id: 'racks', width: 22, words: [t('park.foot.racks'), t('park.foot.racks.short'), t('park.foot.racks.short')] }];
    if (size === 'l') out.push({ id: 'disk', width: 17, words: Array(3).fill(t('park.foot.disk')) as [string, string, string] });
    if (down) out.push({ id: 'down', width: 11, words: Array(3).fill(t('park.foot.down')) as [string, string, string] });
    if (warn || full) {
      const both = warn && full;
      out.push({ id: both ? 'both' : warn ? 'warn' : 'full', width: both ? 24 : 11, words: [both ? t('park.foot.warnFull') : warn ? t('park.foot.warn') : t('park.foot.full'), warn ? t('park.foot.warn') : t('park.foot.full'), warn ? t('park.foot.warn') : t('park.foot.full')] });
    }
    out.push({ id: 'produced', width: 16, words: Array(3).fill(t('park.legend.produced')) as [string, string, string] });
    out.push({ id: 'read', width: 16, words: Array(3).fill(t('park.legend.read')) as [string, string, string] });
    out.push({ id: 'health', width: 30, words: [t('park.foot.health.long', { span: when }), t('park.foot.health.mid', { span: when }), t('park.foot.health.short', { span: when })] });
    if (unread) out.push({ id: 'unread', width: 14, words: Array(3).fill(t('park.legend.none')) as [string, string, string] });
    if (config) out.push({ id: 'config', width: 15, words: [t('park.foot.config'), t('park.foot.config.short'), t('park.foot.config.short')] });
    return out;
  });
  // Between two signs, for each length of words: as the classes of `.foot`.
  const GAPS = [16, 12, 8];
  // The longest words that hold in the width left by the period.
  const level = $derived.by(() => {
    for (const k of [0, 1, 2]) {
      const total = signs.reduce((a, s) => a + s.width + 8 + Math.ceil(textWidth(s.words[k], '13px sans-serif')), 0) + GAPS[k] * (signs.length - 1);
      if (total <= w - 24 - 112) return k;
    }
    return 2;
  });
  // Not even the short words hold beside the period: the legend goes under it.
  const wrap = $derived(signs.reduce((a, s) => a + s.width + 8 + Math.ceil(textWidth(s.words[2], '13px sans-serif')), 0) + GAPS[2] * (signs.length - 1) > w - 24 - 112);
</script>

<div class="foot" class:close={level === 1} class:tight={level === 2} class:wrap bind:clientWidth={w}>
  {#each signs as s (s.id)}
    <span>
      {#if s.id === 'racks'}
        <svg width="22" height="18" aria-hidden="true"><rect x=".5" y=".5" width="21" height="17" rx="4" fill="url(#gd-box-rack0)" style:stroke="color-mix(in srgb, var(--rack-1) 55%, var(--surface))" /><rect x="3.5" y="3.5" width="15" height="11" rx="2.5" fill="var(--surface)" style:stroke="color-mix(in srgb, var(--rack-1) 38%, var(--surface))" /><rect x="6" y="6.5" width="4.5" height="5" rx="1" fill="url(#gd-unit-rack0)" /><rect x="11.5" y="6.5" width="4.5" height="5" rx="1" fill="url(#gd-unit-rack0)" /></svg>
      {:else if s.id === 'disk'}
        <svg width="17" height="13" aria-hidden="true"><rect width="17" height="13" rx="3" fill="url(#gd-unit-rack0)" /><rect x="3" y="8" width="11" height="2.6" rx="1.3" fill="#fff" fill-opacity=".34" /><rect x="3" y="8" width="6" height="2.6" rx="1.3" fill="#fff" /></svg>
      {:else if s.id === 'down'}
        <svg width="11" height="11" aria-hidden="true"><rect x=".6" y=".6" width="9.8" height="9.8" rx="2.4" style:fill="color-mix(in srgb, var(--bad) 14%, var(--surface))" stroke="var(--bad)" stroke-width="1.2" /><path d="M3.2 3.2l4.6 4.6M7.8 3.2l-4.6 4.6" stroke="var(--bad)" stroke-width="1.5" stroke-linecap="round" /></svg>
      {:else if s.id === 'warn' || s.id === 'full' || s.id === 'both'}
        <svg width={s.width} height="11" aria-hidden="true">
          {#if s.id !== 'full'}<rect width="11" height="11" rx="2.4" fill="url(#gd-unit-warn)" />{/if}
          {#if s.id !== 'warn'}<rect x={s.id === 'both' ? 13 : 0} width="11" height="11" rx="2.4" fill="url(#gd-unit-bad)" />{/if}
        </svg>
      {:else if s.id === 'produced' || s.id === 'read'}
        <i class="trait" style:background={s.id === 'produced' ? 'var(--series-1)' : 'var(--series-2)'}></i>
      {:else if s.id === 'health'}
        <i class="health"><i style:background="color-mix(in srgb, var(--ok) 42%, var(--surface))"></i><i style:background="color-mix(in srgb, var(--warn) 74%, var(--surface))"></i><i style:background="var(--bad)"></i></i>
      {:else if s.id === 'unread'}
        <svg width="14" height="10" aria-hidden="true"><rect width="14" height="10" rx="2" fill="url(#gd-missing)" /></svg>
      {:else}
        <svg width="15" height="15" aria-hidden="true"><DrawPicto name="checklist" x={0} y={0} size={15} /></svg>
      {/if}
      {s.words[level]}
    </span>
  {/each}
  <span class="spans" role="group" aria-label={t('park.card.foot')}>
    {#each ['24h', '7d'] as const as p (p)}
      <button type="button" aria-pressed={span === p} data-testid={`fleet-span-${p}`} onclick={() => onspan(p)}>{t(`park.span.${p}`)}</button>
    {/each}
  </span>
  {#if wrap}<i class="brk"></i>{/if}
</div>

<style>
  .foot {
    display: flex;
    align-items: center;
    gap: var(--s4);
    box-sizing: border-box;
    width: 100%;
    height: 38px;
    padding: 0 var(--s3);
    color: var(--muted);
    font-size: var(--t2);
    white-space: nowrap;
    overflow: hidden;
  }
  .foot.close {
    gap: var(--s3);
  }
  .foot.tight {
    gap: var(--s2);
  }
  .foot.wrap {
    flex-wrap: wrap;
    height: auto;
    min-height: 38px;
    padding: var(--s1) var(--s3);
  }
  .wrap .spans {
    order: -1;
  }
  .brk {
    order: -1;
    flex-basis: 100%;
    height: 0;
  }
  span {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    flex: none;
  }
  svg {
    display: block;
  }
  .trait {
    width: 16px;
    height: 3px;
    border-radius: 999px;
  }
  .health {
    display: flex;
    width: 30px;
    height: 6px;
    border-radius: 999px;
    overflow: hidden;
  }
  .health i {
    flex: 1;
  }
  .spans {
    margin-left: auto;
    gap: 0;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    overflow: hidden;
  }
  button {
    font-family: inherit;
    font-size: inherit;
    padding: var(--s1) var(--s2);
    border: 0;
    border-radius: 0;
    background: none;
    box-shadow: none;
    color: var(--muted);
    cursor: pointer;
  }
  button[aria-pressed='true'] {
    background: color-mix(in srgb, var(--accent) 14%, var(--surface));
    color: var(--text);
    font-weight: 600;
  }
  button:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: -2px;
  }
</style>
