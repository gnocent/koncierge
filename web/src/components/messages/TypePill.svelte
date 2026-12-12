<svelte:options namespace="svg" />
<script lang="ts">
  import { t, type Key } from '../../lib/i18n';
  import type { ShapeGenre } from '../../lib/api/messages';
  import { middle } from '../../lib/messages/label';

  // The pill of a type in the drawing of the comparison: its colour and its glyph say the type, the text its value or its type in words (v33, C4a, figure 1).
  // A side that the masking hides says only « masqué pour vous »: no value, no length. A side without the field is a dashed outline.
  let { x, y, w = 232, genre, text }: { x: number; y: number; w?: number; genre?: ShapeGenre; text?: string } = $props();
  const GLYPH: Record<ShapeGenre, string> = { text: 'abc', number: '123', boolean: 'V/F', object: '{ }', list: '[ ]', null: '∅', masked: '•••' };
  const VAR: Record<ShapeGenre, string> = { text: '--ty-s', number: '--ty-n', boolean: '--ty-b', object: '--ty-o', list: '--ty-a', null: '--ty-0', masked: '--ty-m' };
  const shown = $derived(genre === 'masked' ? t('msgcmp.maskedForYou') : text !== undefined ? middle(text, 20) : genre ? t(`msgcmp.type.${genre}` as Key) : '');
</script>

{#if genre}
  <g data-genre={genre} data-testid="compare-pill">
    <rect {x} {y} width={w} height="26" rx="13" fill="var({VAR[genre]})" fill-opacity=".13" stroke="var({VAR[genre]})" />
    <rect x={x + 3} y={y + 3} width="34" height="20" rx="10" fill="var({VAR[genre]})" />
    <text x={x + 20} y={y + 17} text-anchor="middle" class="gl">{GLYPH[genre]}</text>
    <text x={x + 45} y={y + 17} class="cv">{shown}{#if genre !== 'masked' && text !== undefined && text.length > 20}<title>{text}</title>{/if}</text>
  </g>
{:else}
  <g data-testid="compare-absent">
    <rect {x} {y} width={w} height="26" rx="13" fill="none" stroke="var(--border-strong)" stroke-dasharray="4 4" />
    <text x={x + w / 2} y={y + 17} text-anchor="middle" class="cl2">{t('msgcmp.absent')}</text>
  </g>
{/if}

<style>
  .gl { font-weight: 700; font-size: var(--t1); font-family: var(--mono); fill: #fff; }
  .cv { font-size: var(--t1); font-family: var(--mono); fill: var(--text); }
  .cl2 { font-size: var(--t1); font-family: var(--font); fill: var(--muted); }
</style>
