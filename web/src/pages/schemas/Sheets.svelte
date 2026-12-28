<script lang="ts">
  // A few subjects of which none changed: each with the fields of its last version, as a sheet. A click chooses, a second one opens.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { Next } from '../../lib/again.svelte';
  import type { SchemaItem, SchemaVersion } from '../../lib/api/ecosystem';
  import { fitEnd, fitMiddle, textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';
  import type { Cell } from './board';
  import { topicless, topicOf, typeWord } from './fields';
  import { lost, split, words } from './Tiles.svelte';
  import { TYPE_WORDS } from './top';

  let { cells, versionOf, dim = false, marked, nextOf, onpick }: {
    cells: Cell[];
    versionOf: (it: SchemaItem) => SchemaVersion | null | undefined;
    dim?: boolean;
    /** The one the column speaks of, chosen or not. */
    marked: string;
    /** What a second click on this subject does, for its magnifier. */
    nextOf: (subject: string) => Next | undefined;
    onpick: (subject: string) => void;
  } = $props();

  const FONT = '13px sans-serif';
  const LINE_MIN = 18, LINE_MAX = 26;

  /** The fields of a version; a schema that is a bare type (the usual key) is one line. */
  function fieldsOf(it: SchemaItem, v: SchemaVersion | null | undefined) {
    if (v?.fields?.length || !v) return v?.fields ?? [];
    try {
      const bare: unknown = JSON.parse(v.schema);
      const type = typeof bare === 'string' ? bare : (bare as { type?: unknown }).type;
      if (typeof type === 'string' && type !== 'record') return [{ path: `(${split(it).what || type})`, type, kind: type, nullable: false }];
    } catch { /* not a JSON text: Protobuf */ }
    return [];
  }

  const sub = (it: SchemaItem) => {
    const what = split(it).what, type = it.type ? TYPE_WORDS[it.type] : '';
    return what && type ? t('sch.sheet.sub', { what, type }) : what || type;
  };
  // A subject that no serializer named says why no topic is shown.
  function footOf(it: SchemaItem): string {
    if (lost(it)) return t('sch.sheet.absent', { topic: topicOf(it.subject) });
    const why = /-(key|value)$/.test(it.subject) ? undefined : topicless(it);
    return why ? t(why) : '';
  }
</script>

{#each cells as c (c.item.subject)}
  {@const it = c.item}
  {@const version = versionOf(it)}
  {@const fields = fieldsOf(it, version)}
  {@const room = c.h - 92}
  {@const fit = Math.max(1, Math.floor(room / LINE_MIN))}
  {@const shown = fields.length > fit ? fields.slice(0, fit - 1) : fields}
  {@const step = Math.min(LINE_MAX, room / Math.max(5, Math.min(fit, fields.length)))}
  {@const foot = footOf(it)}
  {@const next = nextOf(it.subject)}
  <DrawPick
    label={t('sch.list.choose', { subject: it.subject, words: words(it) })}
    pressed={marked === it.subject}
    zoom={next && { x: c.x + c.w, y: c.y, ...next }}
    onpick={() => onpick(it.subject)}
    data-testid="schema-row"
    data-subject={it.subject}
  >
    <g opacity={dim ? 0.75 : undefined}>
      <title>{it.subject}</title>
      <rect class="sheet" class:chosen={marked === it.subject} x={c.x} y={c.y} width={c.w} height={c.h} rx="10" />
      <svg class="pic" x={c.x + 12} y={c.y + 11} width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">{@html pictos.schema}</svg>
      <text class="b name" x={c.x + 40} y={c.y + 26}>{fitMiddle(split(it).name, c.w - 84, '600 15px sans-serif')}</text>
      <text class="m" x={c.x + 40} y={c.y + 45}>{fitEnd(sub(it), c.w - 130, FONT)}</text>
      {#if it.version}<text class="b" x={c.x + c.w - 12} y={c.y + 26} text-anchor="end">v{it.version}</text>{/if}
      {#if it.own}<text class="m" x={c.x + c.w - 12} y={c.y + 45} text-anchor="end">{it.own}</text>{/if}
      {#each shown as f, i (f.path)}
        {@const y = c.y + 58 + (i + 0.5) * step}
        {@const type = fitEnd(typeWord(f, { t, tn }), c.w * 0.5, FONT)}
        <line x1={c.x + 12} x2={c.x + c.w - 12} y1={y - step / 2} y2={y - step / 2} />
        <text x={c.x + 14} y={y + 4.5}>{fitMiddle(f.path, c.w - 40 - textWidth(type, FONT), FONT)}</text>
        <text class="m" x={c.x + c.w - 14} y={y + 4.5} text-anchor="end">{type}</text>
      {/each}
      {#if fields.length > shown.length}
        <text class="m" x={c.x + 14} y={c.y + 62.5 + (shown.length + 0.5) * step}>{tn('sch.card.others', fields.length - shown.length)}</text>
      {:else if !fields.length}
        <text class="m" x={c.x + 14} y={c.y + 76}>{t(version === undefined && it.version ? 'sch.card.reading' : 'sch.top.unmeasured')}</text>
      {/if}
      {#if foot}
        {#if lost(it)}
          <rect class="absent" x={c.x + 12} y={c.y + c.h - 31} width={c.w - 24} height="22" rx="6" />
          <text class="warn" x={c.x + 22} y={c.y + c.h - 15.5}>{fitMiddle(foot, c.w - 40, FONT)}</text>
        {:else}
          <text class="m" x={c.x + 14} y={c.y + c.h - 13}>{fitEnd(foot, c.w - 24, FONT)}</text>
        {/if}
      {/if}
    </g>
  </DrawPick>
{/each}

<style>
  .sheet {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .sheet.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  text.name {
    font-size: var(--t3);
  }
  line {
    stroke: var(--border);
  }
  .absent {
    fill: var(--surface);
    stroke: var(--warn);
    stroke-dasharray: 5 4;
  }
  .pic :global(.k) {
    fill: none;
    stroke: var(--pic-line);
  }
  .pic :global(.w) {
    fill: var(--pic-paper);
  }
  .pic :global(.i) {
    fill: var(--pic-line);
  }
</style>
