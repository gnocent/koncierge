<script lang="ts">
  // Share group › Activity: what waits, since when, and who may read it. The broker holds the positions: nothing here writes. This file
  // puts the figures, the line of choice and the card together.
  import Card from '../../../components/frame/Card.svelte';
  import { minutesAt } from '../../../lib/localDate';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import GroupFilter from '../../../components/group/draw/GroupFilter.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { dateTime } from '../../../lib/format';
  import { readChoice, writeChoice, type Chosen } from '../../../lib/groupChoice';
  import { searchable } from '../../../lib/groupFilter';
  import { t, tn } from '../../../lib/i18n';
  import { prefs } from '../../../lib/prefs.svelte';
  import { router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import type { Snippet } from 'svelte';
  import { brokerHref } from '../../../lib/topology';
  import type { TabProps } from '../tabs';
  import Crowd from './Crowd.svelte';
  import { shareCrowd } from './crowd';
  import Day from './Day.svelte';
  import Detail from './Detail.svelte';
  import { oldest, shareFrame, type ShareFrame } from './frame';
  import Table from './Table.svelte';
  import Tanks from './Tanks.svelte';
  import { departure, pace, topline } from './top';

  let { cluster, name, base, keep, at, win, group, data, droite = $bindable() }: TabProps = $props();

  // Its series all come from the reading `by=all`: nothing is drawn before it.
  const model = $derived(data.grid === 'reading' ? null : data.model);
  // The drawing follows the filter; the answer and the figures are of the whole.
  const shown = $derived(data.grid === 'reading' ? null : data.shown);
  const nothing = $derived(!!model?.rows.length && !!shown && shown !== model && !shown.rows.length);
  const unread = $derived(!!model && !model.rows.length && !group.topics?.length);
  const form = $derived(router.query.get('form') === 'table' ? 'table' : 'map');

  let width = $state(0);
  const top = $derived.by(() => {
    if (!model) return null;
    const broker = group.roles.coordinator?.id;
    const of = (narrow: boolean) => {
      const { verdict, items } = topline({ model, group, events: data.events, period: win, words: { t, tn }, narrow });
      // The arrow of the link takes its place in the line: it is written before the line is measured.
      return { verdict, items: items.map((i) => (i.id === 'type' && broker !== undefined ? { ...i, libelle: `${i.libelle} ↗`, href: brokerHref(keep, base, broker) } : i)) };
    };
    const long = of(false);
    return lineFits(long.verdict, long.items, width) ? long : of(true);
  });

  // The choice: that of the address, else the oldest partition, then the most loaded.
  const picked = $derived(shown ? readChoice(router.query.get('lu'), shown) : null);
  const chosen = $derived(shown && !nothing ? (picked ?? oldest(shown)) : null);
  const onpick = (c: Chosen) => {
    if (picked?.kind !== c.kind || picked.key !== c.key) router.set({ lu: writeChoice(c) }, false);
  };
  let drawing = $state<HTMLElement>();

  $effect(() => {
    droite = chosen && model ? detail : undefined;
    return () => {
      droite = undefined;
    };
  });
  function escape(e: KeyboardEvent) {
    if (e.key === 'Escape' && !e.defaultPrevented && picked && drawing?.contains(document.activeElement)) router.set({ lu: null }, false);
  }

  const frameOf = (w: number, h: number): ShareFrame => shareFrame({ model: shown!, group, w, h, chosen, past: at !== undefined && Date.now() / 1000, offsetMin: minutesAt });
  const read = $derived(shown ? pace(shown) : null);
  const query = $derived(router.query.get('q') ?? '');
  const filterable = $derived(!!model && !unread && searchable(model, query));
  // Filtered by a machine or a member, the day holds whole topics: the series are kept by topic.
  const wholeTopics = $derived(!!query.trim() && !!shown && shown !== model && shown.total.partitions < (group.topics ?? []).filter((x) => shown!.rows.some((r) => r.topic === x.topic)).reduce((a, x) => a + x.partitions, 0));
  // The legend says the signs of what is drawn: the frame is needed outside the drawing too.
  let boxWidth = $state(0);
  let boxHeight = $state(0);
  const drawable = $derived(!!shown && !unread && !nothing && form === 'map');
  const drawn = $derived(drawable && boxHeight > 0 ? frameOf(Math.max(900, boxWidth), boxHeight) : null);
  const labels = $derived(new Map((model?.members ?? []).map((m) => [m.id, m.label])));
  const opens = $derived(new Set((shown?.rows ?? []).filter((r) => r.open).map((r) => r.key.replace('|', '/'))));
  const legend = $derived.by(() => {
    if (!drawn) return undefined;
    const short = boxWidth < 1050;
    const signs: [boolean, Snippet, string][] = [
      [true, scale, t('gshare.sign.scale')],
      [!!drawn.now?.members.length, reader, t('gshare.sign.reads')],
      [!drawn.now, several, t('gshare.sign.several')],
      [true, estimate, t(short ? 'gshare.sign.estimateShort' : 'gshare.sign.estimate')],
    ];
    return signs.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
  });
</script>

{#if top}
  <div class="figures" bind:clientWidth={width}><Indicators testid="group-share-top" verdict={top.verdict} items={top.items} /></div>
{/if}
{#if data.message}
  <p class="failed" role="alert">
    {data.message}{data.readAt ? ` (${t('gshare.lastRead', { time: dateTime(data.readAt) })})` : ''}
    <button type="button" onclick={() => data.retry()}>{t('gshare.retry')}</button>
  </p>
{/if}
{#snippet detail()}
  {#if chosen && shown}<Detail choice={chosen} model={shown} {group} {cluster} {name} {base} {keep} {at} />{/if}
{/snippet}
{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet reader()}<svg width="14" height="12" viewBox="0 0 14 12" aria-hidden="true"><circle class="sign" cx="7" cy="6" r="5.5" /></svg>{/snippet}
{#snippet estimate()}<b>≈</b>{/snippet}
{#snippet several()}<svg width="26" height="12" viewBox="0 0 26 12" aria-hidden="true"><rect class="one" width="12" height="12" rx="2" /><rect class="many" x="14" width="12" height="12" rx="2" /></svg>{/snippet}

<svelte:window onkeydown={escape} />
<ChoiceLine
  name="group-share"
  question={t('gshare.question')}
  vues={[
    { forme: 'drawing', id: 'map', testid: 'group-share-form-map' },
    { forme: 'table', id: 'table', testid: 'group-share-form-table' },
  ]}
  vue={form}
  onvue={(id) => router.set({ form: id === 'table' ? 'table' : null }, false)}
/>
<Card testid="group-share" plein legende={legend}>
  {#if !model || !shown}
    <Empty testid="group-share-reading" phrase={t('gshare.reading')} />
  {:else if unread}
    <Empty testid="group-share-empty" phrase={t('gshare.empty')} />
  {:else if nothing}
    <Empty testid="group-share-nothing" phrase={t('gshare.nothing', { q: router.query.get('q')?.trim() ?? '' })} action={{ texte: t('gshare.unfilter'), testid: 'group-share-unfilter', onclick: () => router.set({ q: null }, false) }} />
  {:else if form === 'map'}
    <DrawDefs />
    <div class="drawing" bind:this={drawing} bind:clientWidth={boxWidth} bind:clientHeight={boxHeight}>
      {#if filterable}
        <div class="find" style:--top="{drawn ? drawn.day.wait + 26 : 0}px">
          <GroupFilter {model} label={t('gshare.find')} testid="group-share-filter" pending={data.pending} partial={data.partial} placeholder={t('gshare.find.short')} />
        </div>
      {/if}
      <DrawBox label={t('gshare.question')} minH={480}>
        {#snippet children(w, h)}
          {@const f = frameOf(w, h)}
          <Day {f} total={shown!.total} win={shown!.win} read={read?.read ?? null} produced={read?.produced ?? null} lag={shown!.total.lag} age={shown!.total.behind} />
          {#if f.now}
            <Tanks {f} {w} {labels} {opens} host={chosen?.kind === 'host' ? chosen.key : null} gone={departure(data.events)} now={shown!.now} {onpick} />
          {:else}
            <Crowd c={shareCrowd({ model: shown!, group, day: f.day, h, chosen })} d={f.day} {w} {onpick} />
          {/if}
          {#if wholeTopics}<text class="m" x={f.day.x0} y={f.day.top - 4} data-testid="group-share-whole-topics">{t('gshare.wholeTopics')}</text>{/if}
        {/snippet}
      </DrawBox>
    </div>
  {:else}
    <div class="rows" bind:this={drawing}><Table model={shown} {group} {chosen} {onpick} /></div>
  {/if}
</Card>

<style>
  /* No box of its own: only what Escape is heard from. */
  .rows { display: contents; }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
    position: relative;
  }
  .find {
    position: absolute;
    top: var(--top);
    right: var(--s3);
    z-index: 2;
  }
  .find :global(.field) {
    flex-basis: 10rem;
    width: 10rem;
    height: 26px;
  }
  @media (max-width: 700px) {
    .find {
      position: static;
      padding: var(--s2) var(--s2) 0;
    }
  }
  .one {
    fill: var(--series-2);
    opacity: 0.35;
  }
  .many {
    fill: var(--series-2);
  }
  .sign {
    fill: color-mix(in srgb, var(--series-2) 24%, var(--surface));
    stroke: var(--series-2);
    stroke-width: 1.4;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
</style>
