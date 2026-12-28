<script lang="ts">
  // Since when each object is silent: a bar from its last sign of life to the reading, the delay and the time nobody watched.
  import { fitMiddle } from '../../lib/fitText';
  import { askedWord, type Held } from '../../pages/cleanup/send';
  import { dateTime, fullDate, num, shortDate } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { offsetsErasedAt } from '../../lib/menage';
  import { lastSign, tickable, why, type Item } from '../../pages/cleanup/gates';
  import DrawBox from '../group/draw/DrawBox.svelte';
  import DrawDefs from '../group/draw/DrawDefs.svelte';
  import DrawPicto from '../group/draw/DrawPicto.svelte';

  interface Props {
    cluster: string;
    asked: ReadonlyMap<string, Held>;
    items: Item[];
    readAt: number;
    idle: number;
    observedDays?: number;
    retentionMinutes?: number;
    selected: ReadonlySet<string>;
    chosen?: string;
    security: boolean;
    ontoggle: (key: string) => void;
    onchoose: (key: string) => void;
  }
  let { cluster, asked, items, readAt, idle, observedDays, retentionMinutes, selected, chosen, security, ontoggle, onchoose }: Props = $props();

  const DAY = 86_400_000, TOP = 38, FOOT = 34;
  let innerHeight = $state(900);
  const rowHeight = $derived(Math.max(24, Math.min(46, Math.floor((innerHeight - 420 - TOP - FOOT) / Math.max(1, items.length)))));
  const rows = $derived(items.map((item) => ({ item, ...lastSign(item.object, readAt) })).sort((a, b) => (a.at ?? Infinity) - (b.at ?? Infinity)));
  const delayAt = $derived(readAt - idle * DAY);
  const watched = $derived(observedDays === undefined ? undefined : readAt - observedDays * DAY);
  const from = $derived(Math.min(delayAt - DAY, watched ?? delayAt, ...rows.flatMap((r) => (r.at === undefined ? [] : [r.at]))));
  const end = $derived(TOP + rows.length * rowHeight);

  // The dates that give the scale: the firsts of the months, or each week back from the reading on a short span.
  const marks = $derived.by(() => {
    const out: number[] = [];
    if (readAt - from > 60 * DAY) {
      const d = new Date(from);
      for (d.setHours(0, 0, 0, 0), d.setDate(1), d.setMonth(d.getMonth() + 1); d.getTime() < readAt; d.setMonth(d.getMonth() + 1)) out.push(d.getTime());
    } else for (let at = readAt - 7 * DAY; at > from; at -= 7 * DAY) out.push(at);
    return out;
  });

  const name = (i: Item) => (i.object.acl ? i.object.acl.principal.replace(/^User:/, '') : i.object.name);
  const font = () => `600 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const press = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== ' ' && e.key !== 'Enter') return;
    e.preventDefault();
    act();
  };
  // What is written at the right of a bar: what holds it, else the date of its last sign.
  function said(r: (typeof rows)[number]): string {
    if (!r.item.ready) {
      const w = why(r.item.stop?.gate);
      return `! ${t(w.key as 'cls.why.held', w.vars)}`;
    }
    if (r.at === undefined) return t('cls.pick.unknown');
    return r.atLeast ? t('menage.since.atLeast', { n: Math.floor((readAt - r.at) / DAY) }) : `✓ ${fullDate(r.at)}`;
  }
  function title(r: (typeof rows)[number]): string {
    const c = r.item.object;
    const erased = c.kind === 'group' ? offsetsErasedAt(c.since, retentionMinutes) : undefined;
    const held = asked.get(r.item.key);
    return [name(r.item), held ? t(askedWord(held), { id: held.id }) : '', said(r), erased === undefined ? '' : t('menage.sel.erased', { date: fullDate(erased) })].filter(Boolean).join(' · ');
  }
</script>

<svelte:window bind:innerHeight />

<div data-testid="menage-frieze">
  <DrawDefs />
  <DrawBox label={t('cls.time.title')} h={end + FOOT} minW={720}>
    {#snippet children(W)}
      {@const nw = W > 1000 ? 300 : 250}
      {@const x0 = nw + 14}
      {@const x1 = W - (W > 1000 ? 220 : 190)}
      {@const X = (at: number) => x0 + Math.max(0, Math.min(1, (at - from) / (readAt - from))) * (x1 - x0)}
      <text class="m" x="14" y="24">{t('cls.time.title')}</text>
      {#if watched !== undefined && watched > from}<rect fill="url(#gd-missing)" opacity="0.55" x={x0} y={TOP} width={X(watched) - x0} height={end - TOP} />{/if}
      <!-- A date too close to the delay, to the reading or to the one before it is not written. -->
      {#each [...marks].sort((a, b) => a - b).reduce<number[]>((kept, at) => (X(at) - x0 > 30 && x1 - X(at) > 110 && Math.abs(X(at) - X(delayAt)) > 100 && (!kept.length || X(at) - X(kept[kept.length - 1]) > 90) ? [...kept, at] : kept), []) as at (at)}
        <path class="mark" d="M{X(at)} {TOP - 6}V{end}" />
        <text class="m" x={X(at)} y="24" text-anchor="middle" data-testid="menage-frieze-mark"><title>{fullDate(at)}</title>{shortDate(at)}</text>
      {/each}
      <path class="delay" d="M{X(delayAt)} {TOP - 6}V{end}" />
      <text class="b acc" x={X(delayAt)} y="24" text-anchor="middle" data-testid="menage-frieze-delay">{t('menage.idle.days', { n: num(idle) })}</text>
      <path class="now" d="M{x1} {TOP - 6}V{end}" />
      <text class="b" x={x1} y="24" text-anchor="middle" data-testid="menage-frieze-now"><title>{dateTime(readAt)}</title>{t('cls.time.now')}</text>
      {#each rows as r, k (r.item.key)}
        {@const y = TOP + (k + 0.5) * rowHeight}
        {@const can = tickable(r.item, security)}
        {@const on = selected.has(r.item.key)}
        {@const request = asked.get(r.item.key)}
        {@const a = r.at === undefined ? undefined : Math.min(X(r.at), x1 - 4)}
        <g data-testid="menage-frieze-row" data-name={r.item.object.name} data-kind={r.item.object.kind} data-checked={on}>
          <title>{title(r)}</title>
          {#if request !== undefined}
            <a href={href(`/c/${enc(cluster)}/approvals`, { approval: request.id })} aria-label={`${name(r.item)} : ${t(askedWord(request), { id: request.id })}`} data-testid="menage-frieze-request">
              <rect class="tick shut" x="18" y={y - 7} width="14" height="14" rx="4" />
            </a>
          {:else if can}
            <g class="tickb" class:on role="checkbox" aria-checked={on} aria-label={name(r.item)} tabindex="0" onclick={() => ontoggle(r.item.key)} onkeydown={(e) => press(e, () => ontoggle(r.item.key))} data-testid="menage-frieze-pick">
              <rect class="hit" x="14" y={y - 11} width="22" height="22" />
              <rect class="tick" x="18" y={y - 7} width="14" height="14" rx="4" />
              {#if on}<path class="check" d="M21.5 {y}l2.5 3l5 -6" />{/if}
            </g>
          {:else}
            <DrawPicto name={r.item.object.kind === 'topic' ? 'cylinder' : r.item.object.kind === 'group' ? 'people' : 'lock'} x={17} y={y - 8} />
          {/if}
          <g class="row" class:chosen={chosen === r.item.key} role="button" tabindex="0" aria-label={name(r.item)} onclick={() => onchoose(r.item.key)} onkeydown={(e) => press(e, () => onchoose(r.item.key))} data-testid="menage-frieze-bar">
            <rect class="hit" x="40" y={y - rowHeight / 2} width={x1 - 40} height={rowHeight} />
            <text class="b" x="42" y={y + 4.5}>{fitMiddle(name(r.item), nw - 40, font())}</text>
            {#if a !== undefined}
              <rect class="bar" class:go={r.item.ready} fill={tint(r.item.ready ? 'kept' : 'plain', 'chip')} x={a} y={y - 7} width={Math.max(4, x1 - a)} height="14" rx="4" />
              <circle class="from" class:go={r.item.ready} cx={a} cy={y} r="5" />
            {/if}
          </g>
          <text class="b" class:warn={!r.item.ready} class:ok={r.item.ready} x={x1 + 14} y={y + 4.5}>{fitMiddle(said(r), W - x1 - 20, font())}</text>
        </g>
      {/each}
      <g transform="translate(14 {end + 20})">
        <rect class="bar go" fill={tint('kept', 'chip')} y="-8" width="24" height="11" rx="3" />
        <text class="m" x="32" y="2">{t('cls.time.go')}</text>
        <rect class="bar" fill={tint('plain', 'chip')} x="230" y="-8" width="24" height="11" rx="3" />
        <text class="m" x="262" y="2">{t('cls.draw.legend.held')}</text>
        <rect fill="url(#gd-missing)" x="350" y="-8" width="24" height="11" rx="3" />
        <text class="m" x="382" y="2">{t('cls.time.unseen')}</text>
      </g>
    {/snippet}
  </DrawBox>
</div>

<style>
  .mark {
    stroke: var(--border);
  }
  .delay {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .now {
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .acc {
    fill: var(--accent);
  }
  .row,
  .tickb {
    cursor: pointer;
  }
  .hit {
    fill: transparent;
  }
  .row.chosen .hit,
  .row:focus-visible .hit {
    stroke: var(--accent);
  }
  .tick {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-width: 1.4;
  }
  .on .tick {
    fill: var(--accent);
    stroke: var(--accent);
  }
  .tick.shut {
    fill: color-mix(in srgb, var(--mute) 35%, var(--surface));
  }
  .check {
    fill: none;
    stroke: var(--surface);
    stroke-width: 1.8;
  }
  .bar {
    stroke: var(--mute);
  }
  .bar.go {
    stroke: var(--kept);
  }
  .from {
    fill: var(--surface);
    stroke: var(--mute);
    stroke-width: 2;
  }
  .from.go {
    stroke: var(--kept);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .ok {
    fill: var(--ok-ink);
  }
</style>
