<script lang="ts">
  // A subject opened: its verdict and figures, then in one card its name, the three ways to look at it, its versions and the view chosen.
  import type { Snippet } from 'svelte';
  import Card from '../../components/frame/Card.svelte';
  import Indicators, { type Indicateur } from '../../components/frame/Indicators.svelte';
  import Blocks from '../../components/Blocks.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import type { SchemaCompat, SchemaShape, SchemaSubject } from '../../lib/api/ecosystem';
  import type { SchemaDiffOut, SchemaUsage } from '../../lib/api/schemas';
  import { fitMiddle } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';
  import { href, router } from '../../lib/router.svelte';
  import Marks from './Marks.svelte';
  import Rail from './Rail.svelte';
  import { subjectTop, type Dated } from './top';

  export type View = 'diff' | 'full' | 'text' | 'history';

  let { subject, base, view, detail, gone, error, diff, usage, draft, now, shapes, from, to, dates, onversion, form, body }: {
    subject: string;
    base: string;
    view: View;
    detail: SchemaSubject | null;
    /** The registry no longer has the subject. */
    gone: boolean;
    /** Why its detail could not be read. */
    error?: string;
    diff?: SchemaDiffOut;
    usage?: SchemaUsage;
    /** A schema tried against the subject, drawn after its versions. */
    draft?: SchemaCompat;
    /** The date of the view, ms. */
    now: number;
    shapes: SchemaShape[];
    from?: number;
    to?: number;
    dates: Map<number, Dated>;
    onversion: (version: number, older: boolean) => void;
    /** A gesture open in place of the drawing. */
    form?: Snippet;
    body: Snippet;
  } = $props();

  const back = $derived(href(`${base}/schemas`, Object.fromEntries(['q', 'type', 'level', 'only', 'offset', 'as', 'sort', 'win'].map((k) => [k, router.query.get(k)]))));
  const to_ = (v: View) => href(`${base}/schemas`, { ...Object.fromEntries(router.query), view: v });
  const known = $derived(detail && !detail.unread && !gone ? detail : undefined);
  const top = $derived(detail && !gone ? subjectTop({ subject: detail, diff, usage, draft, now, words: { t, tn } }) : undefined);
  const figures = $derived.by<Indicateur[]>(() => {
    const where: Record<string, string> = { changes: to_('diff'), level: to_('history'), readers: to_('full'), type: to_('text') };
    return known ? (top?.items ?? []).map((i) => ({ ...i, href: where[i.id] })) : [];
  });

  const railShapes = $derived(draft?.diff?.fields
    ? [...shapes, { version: 0, deleted: false, fields: draft.diff.fields_new, added: draft.diff.fields.filter((r) => r.state === 'added').length, removed: draft.diff.fields.filter((r) => r.state === 'removed').length }]
    : shapes);

  // The name is cut in the middle to the room the head leaves it.
  let room = $state(0);
  const views = $derived((['diff', 'full', 'text'] as const).map((v) => ({ value: v as View, text: t(`sch.view.${v}`), testid: `schema-view-${v}` })));
</script>

{#snippet plus()}<Marks kind="plus" />{/snippet}
{#snippet minus()}<Marks kind="minus" />{/snippet}
{#snippet mod()}<Marks kind="mod" />{/snippet}
{#snippet kept()}<Marks kind="kept" />{/snippet}
{#snippet changed()}<Marks kind="changed" />{/snippet}
{#snippet bars()}<Marks kind="bars" />{/snippet}

{#snippet head()}
  <div class="head">
    <a class="act sm back" href={back} data-testid="schemas-back">‹ <span class="long">{t('sch.subject.back')}</span><span class="short">{t('sch.subject.backShort')}</span></a>
    <svg class="pic" width="20" height="20" viewBox="0 0 24 24" aria-hidden="true">{@html pictos.schema}</svg>
    <h2 class:deleted={detail?.deleted} title={subject} data-testid="schema-subject" bind:clientWidth={room}>{room ? fitMiddle(subject, room, '600 15px sans-serif') : subject}</h2>
    {#if known?.deleted}<span class="badge off" data-testid="schema-deleted">{t('schemas.deleted')}</span>{/if}
    <Blocks label={t('sreg.view')} choices={views} value={view} onchange={(v) => router.set({ view: v }, false)} name="schema-view" bare />
  </div>
{/snippet}

{#if top}<Indicators verdict={top.verdict} items={figures} testid="schemas-indicators" />{/if}
<Card testid="schema-detail" plein outils={head} legende={known && !form && view === 'diff'
  ? [{ signe: plus, texte: t('sch.list.legend.in') }, { signe: minus, texte: t('sch.list.legend.out') }, { signe: mod, texte: t('sch.list.legend.mod') }, { signe: kept, texte: t('sch.diff.kept') }, shapes.length > 16 ? { signe: changed, texte: t('sch.diff.railMany') } : { signe: bars, texte: t('sch.list.legend.bars') }]
  : undefined}>
  <DrawDefs />
  {#if gone}
    <p class="muted said" data-testid="schema-gone">{t('schemas.gone')}</p>
  {:else if error && !detail}
    <p class="said" data-testid="schema-error"><strong>{t('common.error', { msg: error })}</strong></p>
  {:else if !detail}
    <p class="muted loading said">{t('common.loading')}</p>
  {:else if detail.unread}
    <p class="muted said" data-testid="schema-unread">{t('sreg.unread.detail')}</p>
  {:else}
    <div class="stack">
      {#if detail.deleted}<p class="muted note" data-testid="schema-deleted-note">{t('schemas.deleted.note')}</p>{/if}
      {#if form}
        <div class="said">{@render form()}</div>
      {:else}
        <Rail shapes={railShapes} {from} {to} latest={detail.version} {dates} onpick={onversion} />
        {@render body()}
      {/if}
    </div>
  {/if}
</Card>

<style>
  .head {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .back {
    flex: none;
    text-decoration: none;
  }
  .short {
    display: none;
  }
  @media (max-width: 1350px) {
    .long {
      display: none;
    }
    .short {
      display: inline;
    }
  }
  .pic {
    flex: none;
  }
  h2 {
    flex: 1 1 12rem;
    min-width: 0;
    margin: 0;
    overflow: hidden;
    white-space: nowrap;
    font-size: var(--t3);
    font-weight: 600;
  }
  h2.deleted {
    color: var(--muted);
    text-decoration: line-through;
  }
  .stack {
    display: flex;
    flex-direction: column;
    min-height: 100%;
  }
  .stack > :global(.box.fill) {
    flex: 1 0 0;
  }
  .said {
    padding: var(--s2) var(--s3);
  }
  .note {
    margin: 0;
    padding: var(--s1) var(--s3);
    font-size: var(--t1);
  }
</style>
