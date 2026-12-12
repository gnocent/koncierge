<script lang="ts">
  import { t, tn, type Key } from '../../lib/i18n';
  import type { Row, Verdict } from '../../lib/messages/compare';
  import TypePill from './TypePill.svelte';
  import { middle, pathText } from '../../lib/messages/label';

  // The drawing of the comparison (v33, C4a, figure 1): the field in the middle, one pill of its type on each side, a link whose colour says what changed.
  // The pills carry the value only when the view asks for it and the verdict knows it; a masked side is never told a value, a length or a type.
  let { rows, aTitle, aMeta, bTitle, bMeta, ratio, showValues, folded = 0, uncompared = 0 }: { rows: Row[]; aTitle: string; aMeta: string; bTitle: string; bMeta: string; ratio?: string; showValues: boolean; folded?: number; uncompared?: number } = $props();

  const TOP = 64;
  const STEP = 46;
  const height = $derived(TOP + rows.length * STEP + (folded || uncompared ? 50 : 0) + 8);
  const COLOR: Record<Verdict, string> = { same: 'var(--ok)', otherValue: 'var(--accent)', otherWriting: 'var(--accent)', retyped: 'var(--warn)', appears: 'var(--ok)', disappears: 'var(--bad)', masked: 'var(--ty-m)', notCompared: 'var(--border-strong)' };
  const word = (v: Verdict): string => t((v === 'masked' ? 'msgcmp.v.maskedNotCompared' : `msgcmp.v.${v}`) as Key);
  const textOf = (r: Row, side: 'a' | 'b'): string | undefined => (showValues && r[side] !== 'masked' && r[side] !== 'object' ? (side === 'a' ? r.aText : r.bText) : undefined);
</script>

<svg class="tree" viewBox="0 0 1180 {height}" role="img" aria-label={t('msgcmp.aria', { n: rows.filter((r) => r.verdict !== 'same' && r.verdict !== 'notCompared' && r.verdict !== 'masked').length })} data-testid="compare-tree">
  <text class="cb" x="300" y="22" text-anchor="end" data-testid="compare-title-a">{aTitle}</text>
  <text class="cl2" x="300" y="40" text-anchor="end">{aMeta}</text>
  <text class="cb" x="880" y="22" data-testid="compare-title-b">{bTitle}</text>
  <text class="cl2" x="880" y="40">{bMeta}</text>
  {#if ratio}<text class="cl2" x="590" y="30" text-anchor="middle" data-testid="compare-ratio">{ratio}</text>{/if}
  {#each rows as r, i (r.path.join('\u0000'))}
    {@const y = TOP + i * STEP}
    <g data-testid="compare-row" data-verdict={r.verdict} data-path={r.path.join('.')}>
      <TypePill x={68} y={y + 1} genre={r.a} text={textOf(r, 'a')} />
      <TypePill x={880} y={y + 1} genre={r.b} text={textOf(r, 'b')} />
      {#if r.verdict === 'masked'}
        <path d="M300 {y + 14}H880" stroke={COLOR.masked} stroke-width="1.5" stroke-dasharray="2 5" />
      {:else if r.verdict === 'notCompared'}
        <path d="M300 {y + 14}H440M740 {y + 14}H880" stroke={COLOR.notCompared} stroke-width="2" stroke-dasharray="2 5" />
      {:else if r.verdict === 'disappears'}
        <path d="M300 {y + 14}H440" stroke={COLOR.disappears} stroke-width="5" /><circle cx="446" cy={y + 14} r="6" fill={COLOR.disappears} />
      {:else if r.verdict === 'appears'}
        <path d="M740 {y + 14}H880" stroke={COLOR.appears} stroke-width="5" /><circle cx="734" cy={y + 14} r="6" fill={COLOR.appears} />
      {:else if r.verdict === 'retyped'}
        <path d="M300 {y + 14}H440M740 {y + 14}H880" stroke={COLOR.retyped} stroke-width="5" />
        <path d="M440 {y + 14}l10 -8 -4 8 10 8M740 {y + 14}l-10 -8 4 8 -10 8" stroke={COLOR.retyped} stroke-width="2.5" fill="none" />
      {:else if r.verdict === 'same'}
        <path d="M300 {y + 14}H880" stroke={COLOR.same} stroke-width="6" opacity=".35" />
      {:else}
        <path d="M300 {y + 14}H880" stroke={COLOR.otherValue} stroke-width="2" stroke-dasharray={r.verdict === 'otherWriting' ? '6 4' : undefined} />
      {/if}
      <rect x="466" y={y - 5} width="248" height="38" rx="9" fill="var(--panel)" stroke={COLOR[r.verdict]} />
      <text class="cf" x="590" y={y + 12} text-anchor="middle">{middle(pathText(r.path, t('msgshape.varying')), 26)}<title>{pathText(r.path, t('msgshape.varying'))}</title></text>
      <text class="cl2 sm" x="590" y={y + 27} text-anchor="middle" data-testid="compare-verdict">{word(r.verdict)}</text>
    </g>
  {/each}
  {#if folded || uncompared}
    {@const y = TOP + rows.length * STEP + 4}
    <path d="M300 {y + 14}H880" stroke="var(--ok)" stroke-width="12" opacity=".35" />
    <rect x="466" y={y - 2} width="248" height="32" rx="9" fill="var(--panel)" stroke="var(--border)" />
    <text class="cf" x="590" y={y + 18} text-anchor="middle" data-testid="compare-folded">▸ {[folded ? tn('msgcmp.folded', folded) : '', uncompared ? tn('msgcmp.uncompared', uncompared) : ''].filter(Boolean).join(' · ')}</text>
  {/if}
</svg>

<style>
  .tree { width: 100%; height: auto; display: block; }
  .cb { font-weight: 600; font-size: var(--t2); font-family: var(--font); fill: var(--text); }
  .cl2 { font-size: var(--t1); font-family: var(--font); fill: var(--muted); }
  .sm { font-size: var(--t1); }
  .cf { font-weight: 600; font-size: var(--t1); font-family: var(--mono); fill: var(--text); }
  :global(:root) { --ty-s: #2f86c9; --ty-n: #2e9468; --ty-b: #8b5cf6; --ty-o: #d97706; --ty-a: #c2410c; --ty-0: #7a869c; --ty-m: #475569; }
</style>
