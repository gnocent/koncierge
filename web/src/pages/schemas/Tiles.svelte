<script module lang="ts">
  import { date as day } from '../../lib/groupSay';

  import type { SchemaItem as Item } from '../../lib/api/ecosystem';
  import { t as say, tn as sayN } from '../../lib/i18n';
  import { topicless } from './fields';

  /** The name a serializer gives: the topic, and whether it is its key or its value. */
  export const lost = (it: Item) => it.no_topic === 'topic_absent';

  /** A subject in a few words: what it is, its last version, its date or why it has no topic; `red`: it no longer reads. */
  export function words(it: Item, red = false): string {
    if (it.err) return say('schemas.gone');
    if (it.unread) return say('sch.list.unread');
    const at = it.version_at;
    const last = red ? say('sch.list.broken') : it.deleted ? say('sch.list.deleted') : lost(it) ? say('sch.list.noTopic') : at ? day(at / 1000) : '';
    return [split(it).what, it.version ? `v${it.version}` : '', last].filter(Boolean).join(' · ');
  }

  export function split(it: Item): { name: string; what: string } {
    const m = it.subject.match(/^(.*)-(key|value)$/);
    if (m) return { name: m[1], what: say(m[2] === 'key' ? 'sch.list.key' : 'sch.list.value') };
    if (it.referenced_by) return { name: it.subject, what: sayN('sch.list.sharedBy', it.referenced_by) };
    const why = topicless(it);
    // A tile is narrow: the short words, the full ones are under « Qui relit quoi ».
    return { name: it.subject, what: why ? say(why === 'sch.noTopic.byName' ? 'sch.tile.byName' : why) : '' };
  }
</script>

<script lang="ts">
  // The tiles of the list of subjects and the heads of its parts: a tile a subject with its last versions as bars, as tall as they have
  // fields. A click chooses, a second one opens.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import type { Next } from '../../lib/again.svelte';
  import type { SchemaItem, SchemaShape } from '../../lib/api/ecosystem';
  import { fitEnd } from '../../lib/fitText';
  import { tint } from '../../lib/groupDraw';
  import { count, date } from '../../lib/groupSay';
  import { timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { isRed, type Board, type Cell, type Title } from './board';

  let { model, since, readAt, dim = false, marked, nextOf, onpick, moreHref }: {
    model: Board;
    /** The start of the period of the changes, ms. */
    since: number;
    /** When what is shown was read, ms. */
    readAt: number;
    /** What is shown was read before the registry stopped answering. */
    dim?: boolean;
    /** The one the column speaks of, chosen or not. */
    marked: string;
    /** What a second click on this subject does, for its magnifier. */
    nextOf: (subject: string) => Next | undefined;
    onpick: (subject: string) => void;
    moreHref: string;
  } = $props();

  const cells = $derived(model.tiles);

  /** The bars of the last versions whose fields were counted, at the right of a tile. */
  function bars(log: SchemaShape[] | undefined, c: Cell, high: number) {
    const shown = (log ?? []).filter((v) => v.fields !== undefined).slice(-8);
    const top = Math.max(1, ...shown.map((v) => v.fields!));
    return shown.map((v, i) => {
      const h = (high * v.fields!) / top;
      return { v: v.version, x: c.x + c.w - 10 - (shown.length - i) * 7, y: c.y + c.h / 2 + 15 - h, h, added: v.added ? Math.min(h, Math.max(3, (high * v.added) / top)) : 0 };
    });
  }
  const barsWidth = (it: SchemaItem) => Math.min(8, it.log?.filter((v) => v.fields !== undefined).length ?? 0) * 7 + 10;

  function said(title: Title): { head: string; more: string } {
    const n = title.n;
    // With subjects not loaded, the families and their counts are those of the loaded ones.
    const shown = model.beyond ? t('sch.list.ofShown', { n: count(model.loaded) }) : '';
    if (title.kind === 'family') return { head: title.name || t('sch.list.otherFamilies'), more: [String(n), shown].filter(Boolean).join(' ') };
    if (title.kind === 'stale') return { head: t('sch.cut.readAt', { time: timeOfDay(readAt) }), more: t('sch.cut.maybe') };
    if (title.kind === 'families') return { head: tn('sch.list.families', n), more: [t('sch.list.oneSquare'), shown].filter(Boolean).join(', ') };
    if (title.kind === 'unchanged') return { head: t('sch.list.unchanged'), more: t('sch.list.latestFirst') };
    const more = model.kind === 'crowd' && title.kind === 'changed' ? t('sch.list.newestFirst') : '';
    return { head: t(title.kind === 'changed' ? 'sch.list.changedSince' : 'sch.list.noneSince', { date: date(since / 1000) }), more };
  }
</script>

{#each model.titles as title (title.y + title.kind + (title.name ?? ''))}
  {@const s = said(title)}
  <text class="b" x="15" y={title.y}>{s.head}<tspan class="more" dx="8">{s.more}</tspan></text>
{/each}

{#each cells as c (c.item.subject)}
  {@const it = c.item}
  {@const mid = c.y + c.h / 2}
  {@const red = isRed(it, since)}
  {@const pill = it.own && c.h >= 46 ? it.level : ''}
  {@const next = nextOf(it.subject)}
  <DrawPick
    label={t('sch.list.choose', { subject: it.subject, words: words(it, red) })}
    pressed={marked === it.subject}
    zoom={next && { x: c.x + c.w, y: c.y, ...next }}
    onpick={() => onpick(it.subject)}
    data-testid="schema-row"
    data-subject={it.subject}
  >
    <g opacity={dim ? 0.75 : undefined}>
      <title>{it.subject}</title>
      <rect class="tile" class:red class:lost={lost(it)} class:chosen={marked === it.subject} x={c.x} y={c.y} width={c.w} height={c.h} rx="9" />
      {#if it.unread}<rect x={c.x + 1} y={c.y + 1} width={c.w - 2} height={c.h - 2} rx="8" fill="url(#gd-missing)" />{/if}
      <text class="b" class:gone={it.deleted} x={c.x + 12} y={mid - 3.5}>{fitEnd(split(it).name, c.w - 24 - barsWidth(it), '600 13px sans-serif')}</text>
      <text class={red ? 'bad' : lost(it) ? 'warn' : 'm'} x={c.x + 12} y={mid + 14.5}>{fitEnd(words(it, red), c.w - 24 - barsWidth(it), '13px sans-serif')}</text>
      {#each bars(it.log, c, pill ? Math.min(16, c.h * 0.24) : Math.min(c.h * 0.6, c.h / 2 + 9)) as b (b.v)}
        <rect class="bar" x={b.x} y={b.y} width="5" height={b.h} rx="1.5" />
        {#if b.added}<rect class="added" x={b.x} y={b.y + b.h - b.added} width="5" height={b.added} rx="1.5" />{/if}
      {/each}
      {#if pill}<text class="m" x={c.x + c.w - 11} y={mid - 6} text-anchor="end">{pill}</text>{/if}
    </g>
  </DrawPick>
{/each}

{#if model.more}
  {@const m = model.more}
  <a href={moreHref} data-testid="schemas-more">
    <rect class="more-box" x={m.x} y={m.y} width={m.w} height={m.h} rx="9" />
    <text class="b link" x={m.x + m.w / 2} y={m.y + m.h / 2 + 4.5} text-anchor="middle">{tn('sch.list.more', m.n)}</text>
  </a>
{/if}

<style>
  .tile {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .tile.red {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tile.lost {
    stroke-dasharray: 5 4;
  }
  .tile.chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .bar {
    fill: var(--border-strong);
  }
  .added {
    fill: var(--series-1);
    opacity: 0.6;
  }
  .gone {
    text-decoration: line-through;
  }
  .more-box {
    fill: transparent;
    stroke: var(--accent);
    stroke-dasharray: 4 4;
  }
  text.link {
    fill: var(--accent);
  }
  .more {
    font-weight: 400;
    fill: var(--muted);
  }
</style>
