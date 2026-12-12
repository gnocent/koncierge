<script lang="ts">
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import type { Message, Structure } from '../../lib/api/messages';
  import { differences, pair, split, sizeRatio } from '../../lib/messages/compare';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import CompareTree from './CompareTree.svelte';
  import TypeLegend from './TypeLegend.svelte';
  import { middle } from '../../lib/messages/label';

  // The comparison of two messages of the page (v33, C4a, figure 1). Nothing is read again: the shapes come with the reading and the values are the cells of the lines.
  let { pair: two, structure, aLabel, bLabel, note, onclose, oninvert }: { pair: [Message, Message] | null; structure: Structure | undefined; aLabel?: string; bLabel?: string; note?: string; onclose: () => void; oninvert: () => void } = $props();

  let all = $state(false);
  let withValues = $state(true);
  let box: HTMLElement | undefined = $state();
  $effect(() => {
    box?.focus();
  });

  const p = $derived(two ? pair(structure, two[0], two[1]) : null);
  const diffs = $derived(p ? split(p) : { rows: [], uncompared: 0 });
  const rows = $derived(p ? (all ? p.rows : diffs.rows) : []);
  const uncompared = $derived(all ? 0 : diffs.uncompared);
  const folded = $derived(p && !all ? p.rows.filter((r) => !r.nested && r.verdict === 'same').length : 0);
  // A side the masking hid whole is neither compared nor measured: no size is told while one is hidden (the whole size would give it away).
  const hidden = $derived((p?.maskedSides.length ?? 0) > 0 || !!p?.meta.some((r) => r.verdict === 'masked'));
  const sideText = { key: 'msgcmp.sideKey', header: 'msgcmp.sideHeaders', value: 'msgcmp.sideValue' } as const;
  const registry = $derived(two ? two.filter((m) => m.value.undecoded_why === 'registry').length : 0);
  const cutValue = $derived(!!two?.some((m) => m.value.truncated));
  // Why the fields are not drawn, when they are not.
  const missing = $derived.by(() => {
    if (!p || !two || p.why === 'ok' || p.why === 'maskedValue') return undefined;
    if (registry) return tn('msgcmp.undecoded', registry);
    if (p.why === 'cutShape') return t('msgshape.cut');
    if (p.why === 'noShape' && two.every((m) => m.value.format === 'binary')) return t('msgcmp.notJson');
    return t('msgcmp.noShape');
  });
  const ratio = $derived.by(() => {
    const r = two && !hidden ? sizeRatio(two[0], two[1]) : null;
    return r ? t(r.bigger === 'b' ? 'msgcmp.sizeTimes' : 'msgcmp.sizeDivided', { n: num(r.times) }) : undefined;
  });
  const clip = (x: string | undefined) => (x === undefined ? t('msgcmp.keyAbsent') : x === '' ? t('msgcmp.keyEmpty') : middle(x, 40));
  const metaLabel = (r: { side: 'key' | 'header'; name?: string }) => (r.side === 'key' ? t('msgcmp.sideKey') : t('msgcmp.sideHeader', { name: r.name ?? '' }));
  const metaWord = (v: string) => t((v === 'masked' ? 'msgcmp.v.maskedNotCompared' : v === 'otherValue' ? 'msgcmp.v.differentValues' : `msgcmp.v.${v}`) as never);
  const title = (m: Message, label: string) => t('msgcmp.head', { label, p: m.partition, offset: num(m.offset) });
  const meta = (m: Message) => t('msgcmp.meta', { time: timeOfDay(m.timestamp, true), size: m.size && !hidden ? bytes(m.size) : '—' });
  const views: Choice<'diff' | 'all'>[] = $derived([
    { value: 'diff', text: t('msgcmp.view.diff') },
    { value: 'all', text: t('msgcmp.view.all') },
  ]);
  const shows: Choice<'values' | 'shape'>[] = $derived([
    { value: 'values', text: t('msgcmp.view.values') },
    { value: 'shape', text: t('msgcmp.view.shape') },
  ]);
  // Keyboard: Escape closes, I inverts.
  function keys(e: KeyboardEvent) {
    if ((e.target as HTMLElement).closest('input, textarea, select')) return;
    if (e.key === 'Escape') onclose();
    else if (e.key === 'i' && !e.ctrlKey && !e.metaKey && !e.altKey) oninvert();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="cmp" bind:this={box} tabindex="-1" aria-label={t('msgcmp.title')} onkeydown={keys} data-testid="compare">
  <div class="hd">
    <Blocks label={t('msgcmp.title')} name="compare-view" choices={views} value={all ? 'all' : 'diff'} onchange={(v) => (all = v === 'all')} bare />
    <Blocks label={t('msgcmp.title')} name="compare-show" choices={shows} value={withValues ? 'values' : 'shape'} onchange={(v) => (withValues = v === 'values')} bare />
    <span class="spacer"></span>
    <button type="button" onclick={oninvert} disabled={!two} data-testid="compare-invert">{t('msgcmp.invert')}</button>
    <button type="button" onclick={onclose} data-testid="compare-close">{t('msgcmp.close')}</button>
  </div>
  {#if note}<p class="muted small" data-testid="compare-note-filtered">{note}</p>{/if}
  {#if !two || !p}
    <p data-testid="compare-one">{t('msgcmp.one')}</p>
  {:else}
    {#if cutValue}<p class="muted small" data-testid="compare-note-cut">{t('msgcmp.cutValue', { which: two.flatMap((m, i) => (m.value.truncated ? [title(m, i === 0 ? (aLabel ?? t('msgcmp.first')) : (bLabel ?? t('msgcmp.second')))] : [])).join(' ; ') })}</p>{/if}
    {#each p.maskedSides as side (side)}
      <p class="side" data-testid="compare-side" data-side={side}><b>{t(sideText[side])}</b> <span class="muted">{t('msgcmp.v.maskedNotCompared')}</span></p>
    {/each}
    {#if p.meta.length}
      <ul class="meta" data-testid="compare-meta" aria-label={t('msgcmp.sideKey')}>
        {#each p.meta as r (r.side + (r.name ?? ''))}
          <li data-testid="compare-meta-row" data-side={r.side} data-name={r.name ?? ''} data-verdict={r.verdict}>
            <b>{metaLabel(r)}</b>
            <span class="muted small">{metaWord(r.verdict)}</span>
            {#if withValues && r.verdict !== 'masked' && r.verdict !== 'same'}<span class="mono small" title="{r.aText ?? ''} → {r.bText ?? ''}">{clip(r.aText)} → {clip(r.bText)}</span>{:else if withValues && r.verdict === 'same'}<span class="mono small" title={r.aText}>{clip(r.aText)}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if p.root}<p data-testid="compare-root">{t('msgcmp.rootRetyped', { a: t(`msgcmp.type.${p.root.a}` as never), b: t(`msgcmp.type.${p.root.b}` as never) })}</p>{/if}
    {#if p.why !== 'ok'}
      <p class="heads" data-testid="compare-heads"><span data-testid="compare-head-a"><b>{title(two[0], aLabel ?? t('msgcmp.first'))}</b> · {meta(two[0])}</span><span data-testid="compare-head-b"><b>{title(two[1], bLabel ?? t('msgcmp.second'))}</b> · {meta(two[1])}</span></p>
    {/if}
    {#if missing}<p data-testid="compare-missing">{missing}</p>{:else if p.why === 'ok'}
    <CompareTree {rows} aTitle={title(two[0], aLabel ?? t('msgcmp.first'))} aMeta={meta(two[0])} bTitle={title(two[1], bLabel ?? t('msgcmp.second'))} bMeta={meta(two[1])} {ratio} showValues={withValues} {folded} {uncompared} />
    <TypeLegend />
    {/if}
  {/if}
  <p class="muted small">{t('msgcmp.noReread')}</p>
</section>

<style>
  .cmp { margin: var(--s1) 0 var(--s3); padding: var(--s2) var(--s3); border: 1px solid var(--border); border-radius: var(--r2); background: var(--panel); outline: none; }
  .hd { display: flex; flex-wrap: wrap; gap: var(--s2) var(--s3); align-items: center; margin: 0 0 var(--s2); }
  .spacer { flex: 1; }
  .heads { display: flex; flex-wrap: wrap; gap: var(--s1) var(--s5); margin: var(--s1) 0; }
  .side { margin: var(--s1) 0; }
  .meta { list-style: none; margin: var(--s1) 0 var(--s2); padding: 0; display: flex; flex-wrap: wrap; gap: var(--s1); }
  .meta li { display: flex; flex-direction: column; gap: 0; padding: var(--s1) var(--s2); border: 1px solid var(--border); border-left: 4px solid var(--border-strong); border-radius: var(--r1); background: var(--layer); max-width: 22rem; }
  .meta li[data-verdict='same'] { border-left-color: var(--ok); }
  .meta li[data-verdict='otherValue'] { border-left-color: var(--accent); }
  .meta li[data-verdict='appears'] { border-left-color: var(--ok); }
  .meta li[data-verdict='disappears'] { border-left-color: var(--bad); }
  .meta li[data-verdict='masked'] { border-left-style: dashed; }
</style>
