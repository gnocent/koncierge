<script lang="ts">
  import { t, tn, type Key } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import { fieldLines } from '../../lib/messages/shapeStrip';
  import type { Message, Structure } from '../../lib/api/messages';
  import { middle } from '../../lib/messages/label';
  import TypeLegend from './TypeLegend.svelte';

  // The fields of a reading (v33, C4a, figure 3): those in default first (absent from some messages, or seen with more than one type), the others folded.
  // The bar is the share of the messages that have the field, split by the type seen. Only types and counts: never a value.
  let { items, structure }: { items: Message[]; structure: Structure } = $props();

  const LIMIT = 40;
  const VAR: Record<string, string> = { text: '--ty-s', number: '--ty-n', boolean: '--ty-b', object: '--ty-o', list: '--ty-a', null: '--ty-0', masked: '--ty-m' };
  const GLYPH: Record<string, string> = { text: 'abc', number: '123', boolean: 'V/F', object: '{ }', list: '[ ]', null: '∅', masked: '•••' };
  const lines = $derived(fieldLines(items, structure.fields, structure.shapes));
  let every = $state(false);
  const allOdd = $derived(lines.filter((l) => l.odd));
  const odd = $derived(every ? lines : allOdd.slice(0, LIMIT));
  const oddHidden = $derived(every ? 0 : allOdd.length - odd.length);
  const rest = $derived(every ? 0 : lines.length - allOdd.length);
  const name = (path: string[]) => path.map((s, i) => (s === '[]' ? '[]' : i ? `.${s}` : s)).join('');
  // What the screen writes: the server's {*} told in words, the name cut in the middle to stay in its frame (the whole name is the tooltip).
  const shown = (path: string[]) => name(path.map((s) => (s === '{*}' ? t('msgshape.varying') : s)));
  const word = (g: string) => t(`msgcmp.type.${g}` as Key);
  const STEP = 38;
  const BAR = 560;
  const height = $derived(odd.length * STEP + (rest > 0 ? 40 : 0) + (oddHidden > 0 ? 40 : 0) + 8);
</script>

<svg class="fields" viewBox="0 0 1180 {Math.max(40, height)}" role="img" aria-label={t('msgshape.fields')} data-testid="shape-fields">
  {#each odd as l, i (l.path.join('\u0000'))}
    {@const y = i * STEP + 4}
    <g data-testid="field-row" data-path={name(l.path)} data-types={l.types.map((x) => x.genre).join(',')} data-have={l.have}>
      <text class="cf" x={22 + (l.path.length - 1) * 16} y={y + 18}>{middle(shown(l.path), Math.max(10, 27 - 2 * (l.path.length - 1)))}<title>{shown(l.path)}</title></text>
      <rect x="300" y={y + 3} width={BAR} height="22" rx="6" fill="var(--layer)" stroke="var(--border)" />
      {#each l.types as ty, j (ty.genre)}
        {@const before = l.types.slice(0, j).reduce((a, x) => a + x.n, 0)}
        <rect x={300 + (before / l.total) * BAR} y={y + 3} width={Math.max(3, (ty.n / l.total) * BAR)} height="22" rx="4" fill="var({VAR[ty.genre] ?? '--ty-0'})" opacity=".85" />
        {#if j === 0 && (ty.n / l.total) * BAR > 40}<text x="308" y={y + 18} class="gl">{GLYPH[ty.genre] ?? ''}</text>{/if}
      {/each}
      <text class="cl2" x={300 + BAR + 12} y={y + 18}>{l.types.map((x) => word(x.genre)).join(' · ')} · {num(l.have)}/{num(l.total)}</text>
    </g>
  {/each}
  {#if oddHidden > 0}
    <g role="button" tabindex="0" onclick={() => (every = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), (every = true))} data-testid="field-odd-more">
      <text class="cl2" x="22" y={odd.length * STEP + 26}>▸ {tn('msgshape.foldedOdd', oddHidden)}</text>
    </g>
  {/if}
  {#if rest > 0}
    <g role="button" tabindex="0" onclick={() => (every = true)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), (every = true))} data-testid="field-folded-open">
      <text class="cl2" x="22" y={odd.length * STEP + (oddHidden > 0 ? 66 : 26)} data-testid="field-folded">▸ {tn('msgshape.folded', rest)}</text>
    </g>
  {/if}
</svg>
<TypeLegend />
<p class="muted small">{t('msgshape.sample', { n: num(items.filter((m) => m.shape !== undefined).length) })}</p>

<style>
  .fields { width: 100%; height: auto; display: block; }
  .cf { font-weight: 600; font-size: var(--t1); font-family: var(--mono); fill: var(--text); }
  .cl2 { font-size: var(--t1); font-family: var(--font); fill: var(--muted); }
  .gl { font-weight: 700; font-size: var(--t1); font-family: var(--mono); fill: #fff; }
</style>
