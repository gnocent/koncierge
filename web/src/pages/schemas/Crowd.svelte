<script lang="ts">
  // A crowd of subjects: a zone a family, a square a subject, the changed ones in colour. A click chooses, a second one opens.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { Next } from '../../lib/again.svelte';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { isRed, type Zone } from './board';
  import { lost, words } from './Tiles.svelte';

  let { zones, since, marked, width, nextOf, onpick }: {
    zones: Zone[];
    /** The start of the period of the changes, ms. */
    since: number;
    /** The one the column speaks of, chosen or not. */
    marked: string;
    width: number;
    /** What a second click on this subject does, for its magnifier. */
    nextOf: (subject: string) => Next | undefined;
    onpick: (subject: string) => void;
  } = $props();
</script>

{#each zones as z (z.family)}
  <rect x={z.x} y={z.y} width={Math.min(z.w, width - z.x)} height={z.h} rx="10" fill={tint('plain', 'chip')} opacity="0.3" />
  <rect class="edge" x={z.x} y={z.y} width="4" height={z.h} rx="2" />
  <text class="b" x={z.x + 13} y={z.y + 19}>{z.family || t('sch.list.otherFamilies')}</text>
  <text class="m" x={z.x + z.w - 9} y={z.y + 19} text-anchor="end">{z.count}</text>
  {#each z.squares as q (q.item.subject)}
    {@const next = nextOf(q.item.subject)}
    <DrawPick
      label={t('sch.list.choose', { subject: q.item.subject, words: words(q.item, isRed(q.item, since)) })}
      pressed={marked === q.item.subject}
      zoom={next && { x: q.x + q.size, y: q.y, ...next }}
      onpick={() => onpick(q.item.subject)}
      data-testid="schema-row"
      data-subject={q.item.subject}
    >
      <!-- The group tells the snippet that it draws in SVG: a title alone would not. -->
      <g>
        <title>{q.item.subject}, {words(q.item, isRed(q.item, since))}</title>
        <rect
          class="square"
          class:red={isRed(q.item, since)}
          class:none={q.item.level === 'NONE'}
          class:lost={lost(q.item)}
          class:chosen={marked === q.item.subject}
          x={q.x}
          y={q.y}
          width={q.size}
          height={q.size}
          rx="3"
          fill={tint((q.item.changed_at ?? 0) >= since ? 'produced' : 'plain', 'chip')}
        />
        {#if q.item.unread}<rect x={q.x} y={q.y} width={q.size} height={q.size} rx="3" fill="url(#gd-missing)" />{/if}
        {#if q.item.deleted}<path class="struck" d="M{q.x} {q.y + q.size}l{q.size} {-q.size}" />{/if}
      </g>
    </DrawPick>
  {/each}
{/each}

<style>
  .edge {
    fill: var(--disk);
    opacity: 0.75;
  }
  .square {
    stroke: var(--border-strong);
  }
  .square.none {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .square.lost {
    stroke: var(--muted);
    stroke-dasharray: 3 2;
  }
  .square.red {
    fill: color-mix(in srgb, var(--bad) 55%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .struck {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .square.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
