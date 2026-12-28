<script lang="ts">
  // In progress: the answer and its figures, the line of choice, and the one card of the drawing (the stairs, what they disturb, the
  // other works, on one clock). The screen keeps the gestures and says « Que faire ? ».
  import type { Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import { api } from '../../../lib/api';
  import { textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { headingOf } from '../../../lib/operations';
  import { router } from '../../../lib/router.svelte';
  import { isTable } from '../address';
  import Burden, { burdenHeight } from './Burden.svelte';
  import type { LiveData } from './data.svelte';
  import { pick } from './pick';
  import { stairs } from './stairs';
  import Stairs from './Stairs.svelte';
  import type { LiveTop } from './top';
  import Work, { workHeight } from './Work.svelte';

  let { cluster, data, top, at, historyHref, recentHref, declare, table, form: declaring }: {
    cluster: string;
    data: LiveData;
    top: LiveTop | null;
    at: number | undefined;
    historyHref: string;
    /** The history over the longest window of the foot. */
    recentHref: string;
    /** Absent for a person who cannot declare. */
    declare: (() => void) | undefined;
    table: Snippet;
    /** The form that declares, while it is open: it takes the card. */
    form?: Snippet | undefined;
  } = $props();

  // The example of an empty screen names a rack of this cluster; none is read, none is said.
  let rack = $state.raw<{ cluster: string; name: string } | null>(null);
  $effect(() => {
    const c = cluster;
    if (!nothing || rack?.cluster === c) return;
    api.map(c).then((m) => (rack = { cluster: c, name: m.racks.find((r) => r.name)?.name ?? '' }), () => {});
  });

  // The clock starts after the column of the names; above the first line, the hour of now and the name of what is drawn.
  const X0 = 226, HEAD = 80, AXIS = 40, ROOM = 392, FIT = 428;
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const measure = (text: string) => textWidth(text, `13px ${family}`);
  const live = $derived(data.live);
  const laid = (w: number) => (live ? stairs({ live, now: data.readAt, x0: X0, x1: w - 16, height: Math.max(150, Math.min(ROOM, FIT - under)), textWidth: measure, words: { t, tn } }) : null);
  // Its height does not depend on the width.
  const whole = $derived(laid(1100));
  const under = $derived(live ? burdenHeight(live) + workHeight(live) : 0);
  const height = $derived((whole ? HEAD + whole.height + AXIS : 0) + under);
  const nothing = $derived(!!live && !whole && !live.work?.length);
  const chosen = $derived(live ? pick(live, router.query.get('lu')) : undefined);
  const unit = $derived(chosen?.kind === 'unit' ? chosen.name : chosen?.kind === 'broker' ? `seen:${chosen.id}` : undefined);
  // A line gathered from several units opens the first one not checked.
  const choose = (units: string[]) => {
    const done = new Set((live?.operation?.units ?? []).filter((u) => u.state === 'checked' || u.state === 'marked').map((u) => u.unit));
    const id = units.find((u) => !done.has(u)) ?? units[0];
    router.set({ op: null, lu: id.startsWith('seen:') ? `broker:${id.slice(5)}` : `unit:${id}` }, false);
  };
  // With nothing to follow there is nothing to draw nor to tabulate: the one card says so.
  const form = $derived(isTable(router.query) && !nothing ? 'table' : 'map');
  // Only the signs of what is drawn.
  const legend = $derived.by(() => {
    if (!whole || form === 'table') return undefined;
    const kinds = new Set(whole.rows.flatMap((r) => r.segs.map((g) => g.kind)));
    const all: [boolean, Snippet, Parameters<typeof t>[0]][] = [
      [kinds.has('down'), down, 'opb.sign.down'],
      [kinds.has('catching'), catching, 'opb.sign.catching'],
      [kinds.has('checked'), checked, 'opb.sign.checked'],
      [kinds.has('expected'), expected, 'opb.sign.expected'],
      [kinds.has('gap'), gap, 'opb.sign.gap'],
    ];
    all.push([!!live?.held?.length, heldSign, 'opb.sign.held']);
    return all.filter(([on]) => on).map(([, signe, key]) => ({ signe, texte: t(key) }));
  });
  const title = $derived(live?.operation && (live.operation.state === 'active' || !live.seen_open?.length) ? headingOf(live.operation.operation) : t('opb.stairs.seen'));
</script>

{#snippet down()}<Sign kind="stuck" />{/snippet}
{#snippet catching()}<Sign kind="frame" tone="warn" />{/snippet}
{#snippet checked()}<Sign paint="url(#gd-ok)" />{/snippet}
{#snippet expected()}<Sign kind="frame" dashed />{/snippet}
{#snippet heldSign()}<Sign paint="url(#op-warn)" />{/snippet}
{#snippet gap()}<Sign kind="missing" />{/snippet}

{#if at !== undefined}
  <Card testid="operations-live-card">
    <Empty testid="operations-live-past" picto="operations" phrase={t('opb.past')} action={{ texte: t('opb.past.history'), testid: 'operations-live-history', href: historyHref }} />
  </Card>
{:else if declaring}
  <Card testid="operations-live-card">
    <div class="form">{@render declaring()}</div>
  </Card>
{:else}
  {#if top && (!nothing || live?.stale)}<div class="figures"><Indicators testid="operations-live-top" verdict={top.verdict} items={top.items} /></div>{/if}
  {#if data.poll.status === 'failed'}
    <p class="failed" role="alert">{t('operation.failed', { msg: data.poll.message })} <button type="button" onclick={() => data.poll.reload()}>{t('opb.retry')}</button></p>
  {/if}
  {#if live && !nothing}
    <ChoiceLine
      name="operations-live"
      question={t('opb.question')}
      vues={[
        { forme: 'drawing', id: 'map', testid: 'operations-live-drawing' },
        { forme: 'table', id: 'table', testid: 'operations-live-table' },
      ]}
      vue={form}
      onvue={(id) => router.set({ as: id === 'table' ? 'table' : null }, false)}
    />
  {/if}
  {#if form === 'table' && live}
    {@render table()}
  {:else}
    <Card testid="operations-live-card" plein legende={legend}>
      {#if !live}
        <Empty testid="operations-live-reading" phrase={t('common.loading')} />
      {:else if nothing}
        <Empty testid="operations-live-empty" picto="operations" phrase={t('opb.empty')} action={declare ? { texte: t('operation.declare'), testid: 'operations-live-declare', onclick: declare } : undefined}>
          {#snippet exemple()}
            {#if rack?.cluster === cluster && rack.name}<p data-testid="operations-live-example">{t('opb.empty.example', { rack: rack.name })}</p>{/if}
            {#if live.ended}<p><a data-go href={recentHref} data-testid="operations-live-recent">{tn('opb.empty.recent', live.ended, { n: count(live.ended) })}</a></p>{/if}
          {/snippet}
        </Empty>
      {:else if height}
        <DrawDefs />
        <DrawBox label={t('opb.question')} h={height}>
          {#snippet children(w, _h)}
            {@const s = laid(w)}
            {#if s}
              <DrawPicto name="operations" x={24} y={HEAD - 29} />
              <text class="b" x="50" y={HEAD - 16} font-size="15">{title}</text>
              <Stairs {s} top={HEAD} low={HEAD + s.height + under} {w} {family} now={data.readAt} planned={live.operation?.state === 'programmed' && !live.seen_open?.length} chosen={unit} onpick={(row) => choose(row.units)} />
            {/if}
            {@const low = s ? HEAD + s.height : 0}
            <Burden {live} {s} top={low} {w} now={data.readAt} />
            <Work {live} {s} top={low + burdenHeight(live)} {w} now={data.readAt} chosen={chosen?.kind === 'job' ? chosen.id : undefined} />
          {/snippet}
        </DrawBox>
      {/if}
    </Card>
  {/if}
{/if}

<style>
  .figures {
    min-width: 0;
    margin-bottom: var(--s2);
  }
  .form {
    min-width: 0;
    padding: var(--s2) var(--s3);
  }
  .failed {
    margin: 0 0 var(--s2);
    color: var(--bad-ink);
  }
</style>
