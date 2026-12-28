<script lang="ts">
  // The list of subjects as a drawing, under the tools of the screen.
  import type { Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import type { SchemaPage } from '../../lib/api/ecosystem';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { again } from '../../lib/again.svelte';
  import { href, router } from '../../lib/router.svelte';
  import { board, cardSubjects, sheetSubjects, type Axis, type Board } from './board';
  import Cards from './Cards.svelte';
  import Crowd from './Crowd.svelte';
  import Cut from './Cut.svelte';
  import Marks from './Marks.svelte';
  import type { SubjectReads } from './reads.svelte';
  import Sheets from './Sheets.svelte';
  import Tiles from './Tiles.svelte';

  let { page, axis, since, filtered, cluster, base, reads, onkind, tools, clusterName, onclear, oncreate, picked }: {
    page: SchemaPage;
    axis: Axis;
    /** The start of the period of the changes, ms. */
    since: number;
    filtered: boolean;
    cluster: string;
    base: string;
    reads: SubjectReads;
    /** Which drawing the size of the box gave. */
    onkind: (kind: Board['kind']) => void;
    tools: Snippet;
    clusterName: string;
    onclear: () => void;
    /** Absent: nothing may be written. */
    oncreate?: () => void;
    /** The subject the column speaks of when none is chosen: it is marked too. */
    picked?: string;
  } = $props();

  const HEAD = 46, FOOT = 30;

  // What is chosen is in the address, so that it holds through a reading.
  const chosen = $derived(router.query.get('lu')?.replace(/^subject:/, '') ?? '');
  const marked = $derived(chosen || (picked ?? ''));
  // Nothing of this drawing can be narrowed: a second click opens the subject.
  const gestures = again({ narrow: () => null, widen: () => null });
  const pick = (subject: string) => gestures.pick(`subject:${subject}`);
  const nextOf = (subject: string) => gestures.next(`subject:${subject}`, subject);
  const moreHref = $derived(href(`${base}/schemas`, axis === 'versions' ? { sort: 'versions', as: 'table' } : { only: 'changed', as: 'table' }));
  const beyond = $derived(Math.max(0, page.total - page.items.length));

  const drawn = $derived(page.items.length > 0);
  const cards = $derived(axis === 'changed' ? cardSubjects(page.items, since) : []);
  const sheets = $derived(axis === 'changed' ? sheetSubjects(page.items, since) : []);
  $effect(() => {
    for (const it of cards) reads.readDiff(cluster, it);
    for (const it of sheets) reads.readVersion(cluster, it);
  });

  // The legend follows the drawing, which only the measured box knows.
  let kind = $state<Board['kind']>('tiles');
  const keepKind = (k: Board['kind']) => () => {
    if (k === kind) return;
    kind = k;
    onkind(k);
  };
</script>

<svelte:window onkeydown={gestures.escape} />

{#snippet bars()}<Marks kind="bars" />{/snippet}
{#snippet lost()}<Marks kind="lost" />{/snippet}
{#snippet changed()}<Marks kind="changed" />{/snippet}
{#snippet same()}<Marks kind="same" />{/snippet}
{#snippet none()}<Marks kind="none" />{/snippet}
{#snippet deleted()}<svg width="12" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="11" height="11" rx="3" fill="none" stroke="var(--border-strong)" /><path d="M0 12L12 0" stroke="var(--text)" stroke-width="1.5" /></svg>{/snippet}
{#snippet unread()}<svg width="12" height="12" aria-hidden="true"><rect x="0.5" y="0.5" width="11" height="11" rx="3" fill="url(#gd-missing)" stroke="var(--border-strong)" /></svg>{/snippet}
{#snippet plus()}<Marks kind="plus" />{/snippet}
{#snippet minus()}<Marks kind="minus" />{/snippet}
{#snippet mod()}<Marks kind="mod" />{/snippet}
{#snippet rest()}<span class="muted">{tn('sch.list.beyond', beyond, { n: num(beyond) })}</span>{/snippet}

<Card
  testid="schemas-card"
  plein
  outils={tools}
  apres={beyond ? rest : undefined}
  legende={!drawn
    ? undefined
    : [
        ...(kind === 'cards'
          ? [{ signe: plus, texte: t('sch.list.legend.in') }, { signe: minus, texte: t('sch.list.legend.out') }, { signe: mod, texte: t('sch.list.legend.mod') }]
          : kind === 'crowd'
            ? [{ signe: changed, texte: t('sch.list.legend.changed') }, { signe: same, texte: t('sch.list.legend.same') }, { signe: none, texte: t('sch.list.legend.none') }]
            : []),
        ...(kind === 'sheets' ? [] : [{ signe: bars, texte: t(kind === 'crowd' ? 'sch.list.legend.version' : 'sch.list.legend.bars') }]),
        ...(kind === 'crowd' && page.items.some((x) => x.deleted) ? [{ signe: deleted, texte: t('sch.list.deleted') }] : []),
        ...(kind === 'crowd' && page.items.some((x) => x.unread) ? [{ signe: unread, texte: t('sch.list.unread') }] : []),
        { signe: lost, texte: t(kind === 'sheets' ? 'sch.list.legend.absent' : 'sch.list.noTopic') },
      ]}
>
  {#if !page.items.length}
    {#if page.stale_since}<Cut {page} cluster={clusterName} />{/if}
    <div class="empty" data-testid="schemas-empty-of" data-state={filtered ? 'filtered' : 'registry'}>
      <Empty
        testid="schemas-empty"
        phrase={filtered ? t('schemas.empty') : t('schemas.emptyRegistry')}
        action={filtered ? { texte: t('sch.empty.clear'), testid: 'schemas-clear', onclick: onclear } : oncreate ? { texte: t('schemas.new'), testid: 'schemas-new-empty', onclick: oncreate } : undefined}
      />
    </div>
  {:else}
    <DrawDefs />
    <div class="stack">
    {#if page.stale_since}<Cut {page} cluster={clusterName} />{/if}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="drawing" onclick={(e) => (e.target as Element).closest('svg.draw') && gestures.outside(e)}>
      <DrawBox label={t('sch.list.draw')} minH={page.stale_since ? 300 : 420}>
        {#snippet children(w, h)}
          {@const model = board({ items: page.items, total: page.total, since, axis, width: w, height: h + HEAD + FOOT, stale: !!page.stale_since })}
          <!-- The layout keeps the room of the tools at its head and of the legend at its foot: both are the card's here. -->
          <g transform="translate(0 {-HEAD})" {@attach keepKind(model.kind)}>
            <Tiles {model} {since} readAt={page.read_at ?? 0} dim={!!page.stale_since} {marked} {nextOf} onpick={pick} {moreHref} />
            <Sheets cells={model.sheets} versionOf={(it) => reads.versionOf(cluster, it)} dim={!!page.stale_since} {marked} {nextOf} onpick={pick} />
            <Crowd zones={model.zones} {since} {marked} width={w} {nextOf} onpick={pick} />
            <Cards cells={model.cards} diffOf={(it) => reads.diffOf(cluster, it)} globalLevel={page.global_level} now={page.read_at} dim={!!page.stale_since} {marked} {nextOf} onpick={pick} />
          </g>
        {/snippet}
      </DrawBox>
    </div>
    </div>
  {/if}
</Card>

<style>
  .stack {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .drawing {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }
  .empty {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 200px;
  }
</style>
