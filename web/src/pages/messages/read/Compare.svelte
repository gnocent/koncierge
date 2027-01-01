<script lang="ts">
  // Two messages of the page side by side: what differs, line by line, then what is the same in one line. Nothing is read again, and a
  // value that the masking hides is neither equal nor different (lib/messages/compare.ts).
  import Blocks from '../../../components/Blocks.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Message, Structure } from '../../../lib/api/messages';
  import { bytes, num, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { pair, sides, sizeRatio } from '../../../lib/messages/compare';
  import { middle } from '../../../lib/messages/label';
  import { cellOf } from './rows';

  let { pair: two, structure, labels, note, onclose, oninvert }: {
    pair: [Message, Message];
    structure: Structure | undefined;
    /** What each side is, when the pair was asked by name. */
    labels?: [string, string];
    note?: string;
    onclose: () => void;
    oninvert: () => void;
  } = $props();

  // « Forme seule »: what each message is made of, with no value of it.
  let shapeOnly = $state(false);
  let box: HTMLElement | undefined = $state();
  $effect(() => {
    box?.focus();
  });

  const p = $derived(pair(structure, two[0], two[1]));
  // A side the masking hid whole is neither compared nor measured: the whole size would give it away.
  const hidden = $derived(p.maskedSides.length > 0 || p.meta.some((r) => r.verdict === 'masked'));
  const sideText = { key: 'msgcmp.sideKey', header: 'msgcmp.sideHeaders', value: 'msgcmp.sideValue' } as const;

  const word = (m: Message, name: string) => {
    const c = cellOf(m, name);
    return c.kind === 'absent' ? null : c.kind === 'tombstone' ? t('mread.list.tombstone') : c.text;
  };
  // A list is not compared by its elements: two that read differently are different all the same.
  const fields = $derived(
    p.rows
      .filter((r) => !r.nested && !(r.a === 'object' && r.b === 'object'))
      .map((r) => {
        const name = r.path.join('.');
        const a = r.a === undefined ? null : (r.aText ?? word(two[0], name));
        const b = r.b === undefined ? null : (r.bText ?? word(two[1], name));
        const kind = r.verdict === 'masked' ? 'masked' : r.verdict === 'same' ? 'same' : r.verdict !== 'notCompared' || a !== b ? 'differs' : 'unsure';
        return { name, a, b, ga: r.a, gb: r.b, kind };
      }),
  );
  const differs = $derived(fields.filter((f) => f.kind === 'differs'));
  const shown = $derived(fields.filter((f) => f.kind === 'differs' || f.kind === 'masked'));
  // A header that both hold alike is one of the things that are the same.
  const same = $derived([
    ...fields.filter((f) => f.kind === 'same'),
    ...p.meta.flatMap((r) => (r.side === 'header' && r.verdict === 'same' ? [{ name: r.name ?? '', a: r.aText ?? null }] : [])),
  ]);
  const unsure = $derived(fields.filter((f) => f.kind === 'unsure'));
  const headers = $derived(p.meta.filter((r) => r.side === 'header' && r.verdict !== 'same'));
  const keyMasked = $derived(p.maskedSides.includes('key'));

  // How the size of the second reads against the first, said in the bubble of both.
  const ratio = $derived.by(() => {
    const r = hidden ? null : sizeRatio(two[0], two[1]);
    return r ? t(r.bigger === 'b' ? 'msgcmp.sizeTimes' : 'msgcmp.sizeDivided', { n: num(r.times) }) : undefined;
  });
  const clip = (x: string | null) => (x === null ? null : middle(x, 60));
  /** In « Forme seule », the type of what is there takes the place of what it says. */
  const told = (x: string | null | undefined, type: string | undefined) => (x === null || x === undefined ? null : shapeOnly && type ? t(`msgcmp.type.${type}` as never) : x);
  const clock = (ms: number) => `${timeOfDay(ms, true).split(' ').pop()},${String(Math.floor(ms) % 1000).padStart(3, '0')}`;

  function keys(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      onclose();
    }
    else if (e.key === 'i' && !e.ctrlKey && !e.metaKey && !e.altKey) oninvert();
  }
</script>

{#snippet line(label: string, a: string | null | undefined, b: string | null | undefined, locked: boolean, name?: string, types?: [string?, string?], bubble?: string)}
  <tr data-testid="compare-row" data-name={name ?? label}>
    <th scope="row">{#if locked}<svg width="14" height="14" aria-hidden="true"><DrawPicto name="lock" x={0} y={0} size={14} /></svg>{/if}{label}</th>
    {#each sides(told(a, locked ? undefined : types?.[0]), told(b, locked ? undefined : types?.[1])) as v, i (i)}<td title={bubble ?? v ?? undefined}>{#if v === null}<span class="gone">{t('mread.list.absent')}</span>{:else}{clip(v)}{/if}</td>{/each}
  </tr>
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="cmp" bind:this={box} tabindex="-1" aria-label={t('msgcmp.title')} onkeydown={keys} data-testid="compare">
  <div class="tools">
    <Blocks label={t('msgcmp.title')} name="compare-show" choices={[{ value: 'values', text: t('msgcmp.view.values') }, { value: 'shape', text: t('msgcmp.view.shape') }]} value={shapeOnly ? 'shape' : 'values'} onchange={(v: string) => (shapeOnly = v === 'shape')} bare />
    <button type="button" class="btn" onclick={oninvert} data-testid="compare-invert">{t('msgcmp.invert')}</button>
    <button type="button" class="btn" onclick={onclose} data-testid="compare-close">{t('msgcmp.close')}</button>
  </div>
  {#if note}<p class="rest" data-testid="compare-note-filtered">{note}</p>{/if}
  <table>
    <thead>
      <tr>
        <th class="count" data-testid="compare-count">{p.why === 'ok' ? tn('mread.diff.fields', differs.length) : ''}</th>
        {#each two as m, i (i)}
          <th data-testid={i ? 'compare-head-b' : 'compare-head-a'}><span class="head"><svg width="18" height="18" aria-hidden="true"><DrawPicto name="messages" x={0} y={0} size={18} /></svg><span>{#if labels}<b>{labels[i]}</b>{' · '}{/if}<b>p{m.partition}</b> offset {num(m.offset)}</span><small>{clock(m.timestamp)}</small></span></th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#if !keyMasked}{@render line(t('mread.diff.key'), two[0].key_null ? null : two[0].key.text, two[1].key_null ? null : two[1].key.text, false, undefined, ['text', 'text'])}{/if}
      {#if !hidden}{@render line(t('mread.diff.size'), two[0].size ? bytes(two[0].size) : '—', two[1].size ? bytes(two[1].size) : '—', false, undefined, undefined, ratio)}{/if}
      {@render line(t('mread.diff.producer'), String(two[0].meta?.producer_id ?? '—'), String(two[1].meta?.producer_id ?? '—'), false)}
      {#each headers as h (h.name)}{@render line(t('msgcmp.sideHeader', { name: h.name ?? '' }), h.verdict === 'masked' ? '•••' : h.aText, h.verdict === 'masked' ? '•••' : h.bText, h.verdict === 'masked', h.name, ['text', 'text'])}{/each}
      {#each shown as f (f.name)}{@render line(f.name, f.a, f.b, f.kind === 'masked', undefined, [f.ga, f.gb])}{/each}
    </tbody>
  </table>
  {#each p.maskedSides as side (side)}
    <p data-testid="compare-side" data-side={side}><b>{t(sideText[side])}</b> <span class="muted">{t('msgcmp.v.maskedNotCompared')}</span></p>
  {/each}
  {#if p.root}<p data-testid="compare-root">{t('msgcmp.rootRetyped', { a: t(`msgcmp.type.${p.root.a}` as never), b: t(`msgcmp.type.${p.root.b}` as never) })}</p>{/if}
  {#if p.why !== 'ok' && p.why !== 'maskedValue'}
    <p data-testid="compare-missing">{t(p.why === 'cutShape' ? 'msgshape.cut' : 'msgcmp.noShape')}</p>
  {/if}
  {#if same.length}
    <p class="rest" data-testid="compare-same"><b>{tn('mread.diff.same', same.length)}</b>&nbsp;: {#each same as f, i (f.name)}{i ? ', ' : ''}{f.name}{#if !shapeOnly}{' '}<b>{clip(sides(f.a, f.a)[0]) ?? ''}</b>{/if}{/each}</p>
  {/if}
  {#if unsure.length}<p class="rest" data-testid="compare-unsure">{t('mread.diff.unsure', { list: unsure.map((f) => f.name).join(', ') })}</p>{/if}
</section>

<style>
  .cmp {
    position: absolute;
    inset: 0 0 auto;
    z-index: 4;
    max-height: 100%;
    overflow: auto;
    padding: var(--s3);
    border: 1px solid var(--accent);
    border-radius: var(--r2);
    background: var(--surface);
    outline: none;
  }
  p {
    margin: var(--s2) 0 0;
  }
  .tools {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
    font-size: var(--t2);
  }
  th,
  td {
    height: 28px;
    padding: 0 var(--s3);
    overflow: hidden;
    border-top: 1px solid var(--border);
    text-align: left;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  th:first-child {
    width: 14rem;
    padding-left: var(--s1);
    font-weight: 400;
    color: var(--muted);
  }
  th svg {
    margin-right: var(--s1);
    vertical-align: -2px;
  }
  thead th {
    height: 40px;
    border: 0;
    background: color-mix(in srgb, var(--accent) 6%, var(--surface));
  }
  thead th.count {
    background: none;
    font-weight: 600;
    color: var(--text);
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-weight: 400;
  }
  .head small {
    font-size: var(--t2);
    margin-left: auto;
    color: var(--muted);
  }
  .gone {
    padding: 0 var(--s2);
    border: 1.4px dashed var(--warn);
    border-radius: var(--r1);
    color: var(--warn-ink);
  }
  .rest {
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
    color: var(--muted);
    font-size: var(--t2);
  }
  .rest b {
    color: var(--text);
  }
</style>
