<script lang="ts">
  // The notes by subject or by keyword: few, shelves joined to their sheets; many, a tile per shelf and a small sheet per note.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { BoardNote } from '../../lib/api/flow';
  import { fitMiddle as fitText } from '../../lib/fitText';
  import { count, date } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { crowded, lines, shelfCode, shelves, tiles, type Shelf } from './shelves';

  let {
    notes,
    by,
    spoken,
    opened,
    chosen,
    shelfLu,
    opens,
    onpick,
    onshelf,
  }: {
    notes: BoardNote[];
    by: 'subject' | 'keyword';
    /** How many objects each note speaks of. */
    spoken: ReadonlyMap<number, number>;
    opened: number | null;
    onpick: (id: number) => void;
    /** The shelf chosen, as `lu` writes it, and whether a second click on one shows it alone. */
    chosen: string | null;
    shelfLu: (code: string) => string;
    opens: (lu: string) => boolean;
    onshelf: (lu: string) => void;
  } = $props();

  const groups = $derived(shelves(notes, by));
  const many = $derived(crowded(groups));
  const label = (s: Shelf) => (s.kind === 'general' ? t('fi.shelf.general') : s.kind === 'none' ? t('fi.shelf.noKeyword') : s.name);
  const icon = (s: Shelf) => (s.kind === 'team' ? 'team' : s.kind === 'cluster' ? 'cluster' : s.kind === 'general' ? 'note' : 'annotation');
  const why = (n: BoardNote) => {
    if (n.stale) return n.stale.kind === 'gone' ? t(`fi.shelf.gone.${n.stale.object}`) : t('fi.pane.moved', { team: n.stale.team ?? '' });
    const k = spoken.get(n.id) ?? 0;
    return `${k ? tn('fi.shelf.speaks', k, { n: count(k) }) : t('fi.top.noObject')}, ${date(n.updated)}`;
  };
  const tipOf = (s: Shelf) => {
    const old = s.notes.filter((n) => n.stale).length;
    return `${label(s)}, ${tn('fi.top.notes', s.notes.length, { n: count(s.notes.length) })}${old ? `, ${tn('fi.top.stale', old, { n: count(old) })}` : ''}`;
  };
  const luOf = (s: Shelf) => shelfLu(shelfCode(s));
  const zoomAt = (s: Shelf, x: number, y: number) => (opens(luOf(s)) ? { x, y, name: label(s) } : undefined);
  /** A page with its corner folded. */
  const page = (x: number, y: number, z: number) => `M${x} ${y}h${z * 0.62}l${z * 0.38} ${z * 0.38}v${z * 0.87}h${-z}Z`;
</script>

<DrawBox label={t('fi.shelf.label')} minW={520} minH={420}>
  {#snippet children(W, H)}
    <text class="m" x="14" y="25">{t(by === 'subject' ? 'fi.shelf.bySubject' : 'fi.shelf.byKeyword')}</text>
    {#if many}
      {#each tiles(groups, { width: W - 28, height: H }).tiles as g, i (shelfCode(g.shelf))}
        {@const zoom = zoomAt(g.shelf, g.x, g.y)}
        <g data-testid="notes-shelf">
          <title>{zoom ? '' : tipOf(g.shelf)}</title>
          <rect class="shelf" class:on={chosen === luOf(g.shelf)} x={g.x} y={g.y} width={g.w} height={g.h} rx="8" />
          <DrawPick label={tipOf(g.shelf)} pressed={chosen === luOf(g.shelf)} {zoom} onpick={() => onshelf(luOf(g.shelf))}>
            <rect x={g.x} y={g.y} width={g.w} height="24" fill="transparent" />
            <text class="b" x={g.x + 7} y={g.y + 17}>{fitText(label(g.shelf), g.w - 14 - (g.w > 90 ? 24 : 0), '600 13px sans-serif')}</text>
            {#if g.w > 90}<text class="m" x={g.x + g.w - 7} y={g.y + 17} text-anchor="end">{count(g.shelf.notes.length)}</text>{/if}
          </DrawPick>
          {#each g.sheets as s, j (s.note.id)}
            {@const z = tiles(groups, { width: W - 28, height: H }).side}
            <DrawPick label={s.note.title} pressed={s.note.id === opened} onpick={() => onpick(s.note.id)} data-testid="notes-sheet">
              <path class="page" class:stale={!!s.note.stale} class:on={s.note.id === opened} d={page(s.x, s.y, z)}><title>{s.note.title}</title></path>
            </DrawPick>
          {/each}
          {#if g.hidden}<text class="m" x={g.x + g.w - 7} y={g.y + g.h - 5} text-anchor="end">+{count(g.hidden)}</text>{/if}
        </g>
      {/each}
    {:else}
      {@const laid = lines(groups, { width: W - 28, height: H, narrow: W < 620 })}
      {#each laid.ribbons as r, i (i)}
        <DrawFlow points={[{ x: r.from[0], y: r.from[1], w: 7 }, { x: r.to[0], y: r.to[1], w: 7 }]} tint="read" strong={r.note === opened} />
      {/each}
      {#each laid.groups as g (shelfCode(g.shelf))}
        {@const zoom = zoomAt(g.shelf, g.x, g.y)}
        <DrawPick label={tipOf(g.shelf)} pressed={chosen === luOf(g.shelf)} {zoom} onpick={() => onshelf(luOf(g.shelf))} data-testid="notes-shelf">
          <!-- Svelte would read a fragment opening on `title` as HTML: the group keeps it SVG. -->
          <g>
            <title>{zoom ? '' : tipOf(g.shelf)}</title>
            <rect class="shelf" class:on={chosen === luOf(g.shelf)} x={g.x} y={g.y} width={g.w} height={g.h} rx="8" />
            <DrawPicto name={icon(g.shelf)} x={g.x + 8} y={g.y + g.h / 2 - 8} />
            <text class="b" x={g.x + 31} y={g.y + g.h / 2 + 4.5}>{fitText(label(g.shelf), g.w - 62, '600 13px sans-serif')}</text>
            <text class="m" x={g.x + g.w - 10} y={g.y + g.h / 2 + 4.5} text-anchor="end">{count(g.shelf.notes.length)}</text>
          </g>
        </DrawPick>
      {/each}
      {#each laid.notes as n (n.note.id)}
        <DrawPick label={n.note.title} pressed={n.note.id === opened} onpick={() => onpick(n.note.id)} data-testid="notes-sheet">
          <g>
            <title>{n.note.title}</title>
            <rect class="note" class:stale={!!n.note.stale} class:on={n.note.id === opened} x={n.x} y={n.y} width={n.w} height={n.h} rx="8" />
            {#if n.h >= 34}
              <DrawPicto name="note" x={n.x + 10} y={n.y + n.h / 2 - 10} size={20} />
              <text class="b" x={n.x + 40} y={n.y + n.h / 2 - 3}>{fitText(n.note.title, n.w - 50, '600 13px sans-serif')}</text>
              <text class={n.note.stale ? 'warn' : ''} x={n.x + 40} y={n.y + n.h / 2 + 14}>{fitText(why(n.note), n.w - 50, '13px sans-serif')}</text>
            {:else}
              <text class="b" x={n.x + 10} y={n.y + n.h / 2 + 4.5}>{fitText(n.note.title, n.w - 20, '600 13px sans-serif')}</text>
            {/if}
          </g>
        </DrawPick>
      {/each}
    {/if}
  {/snippet}
</DrawBox>

<style>
  .shelf {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .shelf.on {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
  .note,
  .page {
    fill: url(#gt-produced-chip);
    stroke: color-mix(in srgb, var(--series-1) 60%, var(--surface));
    stroke-width: 1.1;
  }
  .note.stale,
  .page.stale {
    fill: url(#gt-warn-chip);
    stroke: var(--warn);
  }
  .note.on,
  .page.on {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
</style>
