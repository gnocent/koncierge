<script lang="ts">
  // The changed subjects of the list, a card each: the two last versions in small (a bar a field), the fields that come in, go out and
  // change, and in red what no longer reads. A click chooses, a second one opens.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { Next } from '../../lib/again.svelte';
  import type { SchemaItem } from '../../lib/api/ecosystem';
  import type { SchemaDiffOut, SchemaRow } from '../../lib/api/schemas';
  import { fitEnd, fitMiddle } from '../../lib/fitText';
  import { tint } from '../../lib/groupDraw';
  import { when } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';
  import { previousVersion, type Cell } from './board';
  import { badge, type Change } from './Marks.svelte';
  import { split } from './Tiles.svelte';

  let { cells, diffOf, globalLevel, now, dim = false, marked, nextOf, onpick }: {
    cells: Cell[];
    diffOf: (it: SchemaItem) => SchemaDiffOut | null | undefined;
    globalLevel?: string;
    /** The date of the reading, ms. */
    now?: number;
    dim?: boolean;
    /** The one the column speaks of, chosen or not. */
    marked: string;
    /** What a second click on this subject does, for its magnifier. */
    nextOf: (subject: string) => Next | undefined;
    onpick: (subject: string) => void;
  } = $props();

  const LINES = 5;
  const SIGN: Record<Exclude<SchemaRow['state'], 'same'>, Change> = { added: 'plus', removed: 'minus', changed: 'mod' };

  const versionWhen = (it: SchemaItem) => {
    // Only the date of the version itself stands beside its number.
    const at = it.version_at;
    return at ? when(at / 1000, (now ?? at) / 1000) : '';
  };
  function sub(it: SchemaItem): string {
    const what = split(it).what;
    const vars = { what, v: it.version ?? '', when: versionWhen(it) };
    return (what ? t('sch.card.sub', vars) : t('sch.card.subBare', vars)).trim();
  }

  function cannot(it: SchemaItem, short: boolean): string {
    const prev = previousVersion(it);
    if (!it.broken || prev === undefined || !it.version) return '';
    const [a, b] = it.broken === 'forward' ? [prev, it.version] : [it.version, prev];
    return t(short ? 'sch.card.cannotShort' : 'sch.card.cannot', { a, b });
  }

  /** A change that leaves the fields as they were is said in words. */
  function instead(it: SchemaItem): string {
    if (it.change === 'level') return t('sch.card.level', { level: it.level ?? globalLevel ?? '' });
    if (it.change === 'mode') return t('sch.card.mode');
    if (it.change === 'soft_deleted' || it.change === 'hard_deleted') {
      const v = it.change_version;
      return v === undefined ? t('sch.card.deletedSome') : t('sch.card.deleted', { v });
    }
    return '';
  }
  function missing(it: SchemaItem, diff: SchemaDiffOut | null | undefined): string {
    if (previousVersion(it) === undefined) return it.log ? t('sch.card.single') : t('sch.top.unmeasured');
    if (diff === undefined) return t('sch.card.reading');
    if (diff && !diff.comparable) return t('sch.top.notComparable');
    return diff?.fields ? '' : t('sch.top.unmeasured');
  }

  /** The fields of both versions, a bar each, and what joins those that stay. */
  function mini(rows: SchemaRow[], x: number, y: number, w: number, high: number) {
    const inOld = rows.filter((r) => r.old).length, inNew = rows.filter((r) => r.new).length;
    const step = Math.min(10, high / Math.max(1, inOld, inNew)), bw = w * 0.34, tall = Math.max(1, step - 2.4);
    let a = 0, b = 0;
    return {
      bw,
      tall,
      rows: rows.map((r) => {
        const ya = y + a * step, yb = y + b * step;
        if (r.old) a++;
        if (r.new) b++;
        const link = r.old && r.new ? `M${x + bw} ${ya + tall / 2}C${x + w / 2} ${ya + tall / 2} ${x + w / 2} ${yb + tall / 2} ${x + w - bw} ${yb + tall / 2}` : '';
        return { state: r.state, old: r.old ? ya : undefined, new: r.new ? yb : undefined, link };
      }),
      right: x + w - bw,
    };
  }
</script>

{#each cells as c (c.item.subject)}
  {@const it = c.item}
  {@const diff = diffOf(it)}
  {@const narrow = c.w < 290}
  {@const mw = narrow ? 78 : 104}
  {@const red = cannot(it, narrow)}
  {@const words = instead(it) || missing(it, diff)}
  {@const changes = (words ? [] : (diff?.fields ?? [])).filter((r) => r.state !== 'same')}
  {@const top = c.y + 62}
  {@const high = c.h - 74 - (red ? 30 : 0)}
  {@const fit = Math.max(1, Math.min(LINES, Math.floor(high / 17)))}
  {@const shown = changes.length > fit ? changes.slice(0, fit - 1) : changes}
  {@const step = Math.min(24, high / Math.max(1, Math.min(fit, changes.length)))}
  {@const next = nextOf(it.subject)}
  <DrawPick
    label={t('sch.list.choose', { subject: it.subject, words: [sub(it), red || words].filter(Boolean).join(', ') })}
    pressed={marked === it.subject}
    zoom={next && { x: c.x + c.w, y: c.y, ...next }}
    onpick={() => onpick(it.subject)}
    data-testid="schema-row"
    data-subject={it.subject}
  >
    <g opacity={dim ? 0.75 : undefined}>
      <title>{it.subject}</title>
      <rect class="card" class:red={!!it.broken} class:chosen={marked === it.subject} x={c.x} y={c.y} width={c.w} height={c.h} rx="10" />
      <svg class="pic" x={c.x + 12} y={c.y + 11} width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">{@html pictos.schema}</svg>
      <text class="b name" x={c.x + 40} y={c.y + 26}>{fitMiddle(split(it).name, c.w - 50, '600 15px sans-serif')}</text>
      <text class="m" x={c.x + 40} y={c.y + 45}>{fitEnd(sub(it), c.w - 46, '13px sans-serif')}</text>
      {#if words}
        <text class="m" x={c.x + 14} y={top + 14}>{fitEnd(words, c.w - 28, '13px sans-serif')}</text>
      {:else if diff?.fields}
        {@const m = mini(diff.fields, c.x + 14, top, mw, high)}
        {#each m.rows as r, i (i)}
          {#if r.link}<path class="link" class:moved={r.state === 'changed'} d={r.link} stroke-width={r.state === 'changed' ? 2 : m.tall * 0.7} />{/if}
          {#if r.old !== undefined}<rect class="field" class:out={r.state === 'removed'} class:moved={r.state === 'changed'} x={c.x + 14} y={r.old} width={m.bw} height={m.tall} rx="2" fill={r.state === 'same' ? tint('plain', 'chip') : undefined} />{/if}
          {#if r.new !== undefined}<rect class="field" class:moved={r.state === 'changed' || r.state === 'added'} x={m.right} y={r.new} width={m.bw} height={m.tall} rx="2" fill={r.state === 'added' ? tint('produced', 'chip') : r.state === 'same' ? tint('plain', 'chip') : undefined} />{/if}
        {/each}
        {#each shown as r, i (i)}
          {@const y = top + 8 + i * step}
          {@render badge(SIGN[r.state as Exclude<SchemaRow['state'], 'same'>], c.x + mw + 32, y)}
          <text class={r.state === 'removed' ? 'm' : undefined} x={c.x + mw + 46} y={y + 4.5}>{fitMiddle((r.new ?? r.old)!.path, c.w - mw - 52, '13px sans-serif')}</text>
        {/each}
        {#if changes.length > shown.length}
          <text class="m" x={c.x + mw + 46} y={top + 12.5 + shown.length * step}>{tn('sch.card.others', changes.length - shown.length)}</text>
        {/if}
      {/if}
      {#if red}
        <circle class="no" cx={c.x + 21} cy={c.y + c.h - 19} r="9" />
        <path class="cross" d="M{c.x + 17.5} {c.y + c.h - 22.5}l7 7m0 -7l-7 7" />
        <text class="bad" x={c.x + 37} y={c.y + c.h - 14.5}>{fitEnd(red, c.w - 45, '13px sans-serif')}</text>
      {/if}
    </g>
  </DrawPick>
{/each}

<style>
  .card {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .card.red {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .card.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .card.red.chosen {
    stroke: var(--bad);
    stroke-width: 3;
  }
  text.name {
    font-size: var(--t3);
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
  .link {
    fill: none;
    stroke: var(--border);
  }
  .link.moved {
    stroke: var(--series-1);
  }
  .field.moved {
    stroke: var(--series-1);
  }
  .field.moved:not([fill]),
  .field.out {
    fill: var(--surface);
  }
  .field.out {
    stroke: var(--muted);
    stroke-dasharray: 3 2;
  }
  .no {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .cross {
    stroke: var(--bad);
    stroke-width: 2;
    stroke-linecap: round;
  }
</style>
