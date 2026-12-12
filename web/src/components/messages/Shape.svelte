<script lang="ts">
  import { t, tn } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import type { Message, Structure } from '../../lib/api/messages';
  import { COLORED, kindOf, ranks, type Bar } from '../../lib/messages/shapeStrip';
  import ShapeStrip from './ShapeStrip.svelte';
  import ShapeFields from './ShapeFields.svelte';

  // The shape of the messages of a reading, folded into one sentence (v33, C4a, figure 2): unfolded, the strip; « Voir les champs » gives figure 3.
  let { items, structure, filtered, onpick, oncompare }: { items: Message[]; structure: Structure; filtered: boolean; onpick: (b: Bar) => void; oncompare: (low: Message, blocking: Message) => void } = $props();

  let open = $state(false);
  let fields = $state(false);
  const withShape = $derived(items.filter((m) => kindOf(m) === 'shape'));
  const cutSet = $derived(new Set(structure.cut_shapes ?? []));
  const dominant = $derived([...ranks(items)].find(([, r]) => r === 0)?.[0]);
  const other = $derived(withShape.filter((m) => m.shape !== dominant && !cutSet.has(m.shape!)).length);
  const cutN = $derived(withShape.filter((m) => cutSet.has(m.shape!)).length);
  const unknown = $derived(items.filter((m) => kindOf(m) === 'noShape').length);
  const invalid = $derived(items.filter((m) => m.invalid_json).length);
  const noValue = $derived(items.filter((m) => m.value_null).length);
  const distinct = $derived(new Set(withShape.map((m) => m.shape)).size);
  const many = $derived(!!structure.too_many || distinct > COLORED);
  // The first change of shape the server saw: the message, and the one before it in its partition among those kept.
  const change = $derived.by(() => {
    const c = structure.changes[0];
    const blocking = c ? items.find((m) => m.partition === c.partition && m.offset === c.offset) : undefined;
    if (!blocking) return null;
    let low: Message | undefined;
    for (const m of items) if (m.partition === blocking.partition && m.offset < blocking.offset && kindOf(m) === 'shape' && (!low || m.offset > low.offset)) low = m;
    return low ? { low, blocking } : null;
  });
</script>

{#if withShape.length || invalid || noValue || unknown || structure.too_many}
  <section class="shape" data-testid="shape">
    <div class="hd">
      {#if withShape.length}<button type="button" class="badge {other ? 'warn' : ''}" aria-expanded={open} onclick={() => (open = !open)} data-testid="shape-summary">{open ? '▾' : '▸'} {other ? tn('msgshape.other', other, { total: num(withShape.length) }) : tn('msgshape.same', withShape.length, { total: num(withShape.length) })}</button>{/if}
      {#if cutN}<span class="badge" data-testid="shape-cut">{tn('msgshape.cutCount', cutN)}</span>{/if}
      {#if unknown}<span class="badge" data-testid="shape-unknown">{tn('msgshape.unknown', unknown)}</span>{/if}
      {#if invalid}<span class="badge bad" data-testid="shape-invalid">{tn('msgshape.invalid', invalid)}</span>{/if}
      {#if noValue}<span class="badge" data-testid="shape-novalue">{t('msgshape.noValue', { n: num(noValue) })}</span>{/if}
      <span class="spacer"></span>
      {#if change}<button type="button" onclick={() => oncompare(change.low, change.blocking)} data-testid="shape-previous">{t('msgshape.previous')}</button>{/if}
      <button type="button" aria-expanded={fields} onclick={() => (fields = !fields)} data-testid="shape-fields-toggle">{t('msgshape.fields')}</button>
    </div>
    {#if structure.too_many}<p class="muted small" data-testid="shape-toomany">{t('msgshape.tooManyServer')}</p>
    {:else if many}<p class="muted small" data-testid="shape-toomany">{t('msgshape.tooMany', { n: num(Math.max(distinct, structure.shapes.length)), total: num(items.length), k: COLORED })}</p>{/if}
    {#if change && filtered}<p class="muted small" data-testid="shape-kept">{t('msgshape.keptNote')}</p>{/if}
    {#if open}<ShapeStrip {items} {onpick} label={t('msgshape.stripLabel', { n: num(items.length) })} /><p class="muted small" data-testid="shape-legend">{t('msgshape.legendStrip')}</p>{/if}
    {#if fields}<ShapeFields {items} {structure} />{/if}
  </section>
{/if}

<style>
  .shape { margin: var(--s2) 0; padding: var(--s2) var(--s3); border: 1px solid var(--border); border-radius: var(--r2); background: var(--panel); }
  .hd { display: flex; flex-wrap: wrap; gap: var(--s1) var(--s2); align-items: center; }
  .spacer { flex: 1; }
  .badge { padding: var(--s1) var(--s2); border: 1px solid var(--border); border-radius: var(--r2); background: var(--layer); font-family: inherit; font-size: inherit; line-height: inherit; font-size: var(--t1); }
  .badge.warn { border-color: var(--warn); }
  .badge.bad { border-color: var(--bad); }
</style>
