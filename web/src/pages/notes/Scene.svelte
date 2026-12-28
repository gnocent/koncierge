<script lang="ts">
  // Above the note: its object and what it reads, or who reads it, joined by a ribbon.
  import DrawFlow from '../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, fitMiddle } from '../../lib/fitText';
  import { bytes, rate } from '../../lib/format';
  import { count, date } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { second, type GridObject } from './grid';
  import { band } from './scene';
  import type { Words } from './top';

  type Figures = { members?: number; bytes?: number; rate?: number };

  let {
    object,
    objects,
    others,
    figures,
    linked,
    goneAt,
    words,
  }: {
    object: GridObject;
    /** Every object of the board: what says one of the others is late. */
    objects: GridObject[];
    /** The topics it reads, or its readers; absent: not read. */
    others?: string[];
    figures?: Figures;
    /** Those of the one object at the other end; absent: several, or not read. */
    linked?: Figures;
    /** When it was deleted, ms. */
    goneAt?: number;
    words: Words;
  } = $props();

  let w = $state(0);
  const H = 92;
  const group = $derived(object.kind === 'group');
  const list = $derived(band(others ?? []));
  const gap = $derived(Math.min(62, w * 0.11));
  // On a phone the object takes more: « stopped since » and its date fit.
  const mine = $derived((w - gap) * (w < 420 ? 0.63 : 0.57));
  const far = $derived(w - gap - mine);
  // A consumer group stands at the right of the topics it reads, a topic at the left of its readers.
  const ox = $derived(group ? far + gap : 0);
  const tx = $derived(group ? 0 : mine + gap);
  const two = $derived(list.shown.length + (list.more ? 1 : 0) > 1);
  const ys = $derived(two ? [H / 4 - 1.5, (H * 3) / 4 + 1.5] : [H / 2]);
  const late = (name: string) => objects.find((o) => o.kind !== object.kind && o.name === name && o.level === 'alert');
  const say = (people: boolean, f: Figures | undefined) => {
    const out: string[] = [];
    if (people && f?.members !== undefined) out.push(f.members ? tn('fi.scene.members', f.members, { n: count(f.members) }) : t('fi.scene.noMember'));
    if (!people && f?.bytes !== undefined) out.push(bytes(f.bytes));
    if (f?.rate !== undefined) out.push(`${rate(f.rate)} msg/s`);
    return out.join(', ');
  };
  const sub = $derived(object.kind !== 'gone' ? say(group, figures) : goneAt === undefined ? '' : t('fi.scene.deleted', { date: date(goneAt / 1000) }));
</script>

{#snippet card(name: string, x: number, width: number, cy: number, h: number, people: boolean, alert: boolean, line: string, bad: string)}
  <g>
    <title>{[name, line, bad].filter(Boolean).join(', ')}</title>
    <rect class="box" class:late={alert} {x} y={cy - h / 2} {width} height={h} rx="9" />
    <DrawPicto name={people ? 'people' : 'queue'} x={x + 9} y={cy - 8} size={16} />
    <text class="b" x={x + 31} y={h > 60 ? cy - (bad ? 13 : 4) : cy + 4.5}>{fitMiddle(name, width - 38, '600 13px sans-serif')}</text>
    {#if h > 60}
      <text x={x + 31} y={cy + (bad ? 5 : 14)}>{fitEnd(line, width - 35, '13px sans-serif')}</text>
      {#if bad}<text class="b bad" x={x + 31} y={cy + 23}>{fitEnd(bad, width - 35, '600 13px sans-serif')}</text>{/if}
    {/if}
  </g>
{/snippet}

<div class="scene" bind:clientWidth={w} data-testid="notes-scene">
  {#if w > 0}
    <svg width={w} height={H} viewBox="0 0 {w} {H}">
      {#each list.shown as name, i (name)}
        {@const c = H / 2 + (i - (list.shown.length - 1) / 2) * 14}
        {@const width = list.shown.length > 1 || list.more ? 10 : 16}
        <DrawFlow
          points={group ? [{ x: far, y: ys[i], w: width }, { x: ox, y: c, w: width }] : [{ x: mine, y: c, w: width }, { x: tx, y: ys[i], w: width }]}
          tint={(group ? object.level === 'alert' : !!late(name)) ? 'bad' : 'read'}
          strong
        />
      {/each}
      {@render card(object.name, ox, mine, H / 2, H, group, object.level === 'alert', sub, object.level === 'alert' ? second(object, words.t) : '')}
      {#if !list.shown.length}
        <rect class="none" x={tx + 0.5} y="10" width={Math.max(0, far - 1)} height={H - 20} rx="9" />
        <text class="m" x={tx + far / 2} y={H / 2 + 4.5} text-anchor="middle">
          {object.kind === 'gone' ? t('fi.scene.gone') : others ? t(group ? 'fi.scene.readsNothing' : 'fi.scene.unread') : '–'}
        </text>
      {/if}
      {#each list.shown as name, i (name)}
        {@const o = late(name)}
        {@render card(name, tx, far, ys[i], two ? H / 2 - 3 : H, !group, !!o, two ? '' : say(!group, linked), '')}
      {/each}
      {#if list.more}<text class="m" x={tx + 12} y={ys[1] + 4.5}>{tn('fi.draw.more', list.more, { n: count(list.more) })}</text>{/if}
    </svg>
  {/if}
</div>

<style>
  .scene {
    flex: none;
    min-width: 0;
    height: 92px;
  }
  svg {
    display: block;
    font-size: var(--t2);
    fill: var(--text);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.late {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .none {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-dasharray: 5 4;
  }
  .m {
    fill: var(--muted);
  }
  .b {
    font-weight: 600;
  }
  .bad {
    fill: var(--bad-ink);
  }
</style>
