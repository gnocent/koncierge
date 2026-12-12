<script lang="ts">
  // What the topics of the list are: the applications' (the default), those of Kafka, of Streams, of Connect, the other technical
  // ones, or all. The technical topics stay out of the way unless asked for; the line under the blocks says how many are hidden.
  import type { NatureCounts, TopicNature } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { listFilters } from '../lib/listFilters';
  import { router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import Blocks, { type Choice } from './Blocks.svelte';

  // What the list itself says: the technical topics that the default hides, and the topics each nature would list, both at the other
  // filters of the list, search included. They come with each page of it, so that nothing is asked again here.
  let { natures, hidden, note = false, bar = false }: { natures?: NatureCounts; hidden?: NatureCounts; /** Only the lines under the blocks: the choices are in the drawer of the filters (v34). */ note?: boolean; /** Only the button « hide the technical topics », for the bar of actions (v34). */ bar?: boolean } = $props();

  type Chosen = TopicNature | 'all';
  const ORDER: Chosen[] = ['user', 'kafka', 'streams', 'connect', 'other', 'all'];
  const TECHNICAL = ORDER.filter((n) => n !== 'user' && n !== 'all') as TopicNature[];

  const named = $derived(listFilters(router.query, 'topics').nature as Chosen | undefined);
  const q = $derived(router.query.get('q') ?? '');
  // A search by name looks everywhere, unless a nature was chosen: the server says the same.
  const chosen = $derived<Chosen>(named ?? (q ? 'all' : 'user'));

  const applications = $derived(natures === undefined ? null : (natures.user ?? 0));
  const hiddenTotal = $derived(Object.values(hidden ?? {}).reduce((a, b) => a + b, 0));
  // The technical topics of the list, those shown for a problem included (the line says how many of them): « 28 masqués (...), dont 1 affiché pour un problème ».
  const technical = $derived(TECHNICAL.reduce((a, n) => a + (natures?.[n] ?? 0), 0));
  const shownForProblem = $derived(Math.max(technical - hiddenTotal, 0));
  const found = $derived(Object.values(natures ?? {}).reduce((a, b) => a + b, 0));
  const word = (n: Chosen) => t(`nature.${n}` as never);
  const choices = $derived<Choice<Chosen>[]>(
    ORDER.map((n) => ({
      value: n,
      key: n,
      text: word(n),
      tag: n === 'user' || n === 'all' || !natures?.[n as TopicNature] ? undefined : num(natures[n as TopicNature]!),
    })),
  );
  const detail = $derived(
    TECHNICAL.filter((n) => natures?.[n])
      .map((n) => `${tk(`nature.short.${n}`)} ${num(natures![n]!)}`)
      .join(', '),
  );
  const pick = (v: Chosen) => router.set({ nature: v === 'user' && !q ? null : v, offset: null });
</script>

{#if bar}
  {#if chosen === 'all' && !q && technical > 0}
    <span data-testid="nature-shown"><button type="button" class="more" onclick={() => pick('user')} aria-label={t('nature.hideN', { n: num(technical) })} use:tip={t('nature.hideN', { n: num(technical) })} data-testid="nature-hide">{t('nature.hideShort', { n: num(technical) })}</button></span>
  {/if}
{:else}
{#if !note}<Blocks label={t('nature.label')} {choices} value={chosen} onchange={pick} name="org-nature" />{/if}
{#if note}<div class="room">{@render lines()}</div>{:else}{@render lines()}{/if}
{#snippet lines()}
{#if chosen === 'user' && hiddenTotal > 0}
  <p class="hidden" data-testid="nature-hidden">
    {#if applications === 0}<b>{t('nature.noApplication')}</b>{/if}
    <b>{t(applications === 0 ? 'nature.hiddenAlone' : 'nature.hidden', { n: num(technical) })}</b> ({detail}){#if shownForProblem > 0}, <span data-testid="nature-trouble">{tn('nature.trouble', shownForProblem)}</span>{/if}.
    <button type="button" class="more" onclick={() => pick('all')} data-testid="nature-show-all">{t('nature.showN', { n: num(technical) })}</button>
  </p>
{:else if chosen === 'all' && !q && technical > 0 && !note}
  <p class="hidden" data-testid="nature-shown">
    <button type="button" class="more" onclick={() => pick('user')} data-testid="nature-hide">{t('nature.hideN', { n: num(technical) })}</button>
  </p>
{:else if !named && q}
  <p class="hidden" data-testid="nature-search-note">
    {#if natures}<b data-testid="nature-search-count">{tn('nature.results', found)}, {tn('nature.ofTechnical', technical)}</b>.{/if}
    {t('nature.searchNote')}
  </p>
{/if}
{/snippet}
{/if}

<style>
  /* the note keeps its line whether it has something to say or not, so the block under it starts at the same y in every view, with or without the counts */
  .room {
    font-size: 0.84rem;
    min-height: 1lh;
  }
  .hidden {
    flex: 1 1 100%;
    margin: 0;
    font-size: 0.84rem;
    color: var(--muted);
  }
  .hidden b {
    color: var(--text);
    font-weight: 600;
  }
  .more {
    margin-left: 0.4rem;
    padding: 0.05rem 0.5rem;
    font-size: 0.8rem;
  }
</style>
