<script lang="ts">
  // The masking rules that aim at a topic, and whether the account that looks is
  // exempted from them, and why. The rules are declared in the YAML: nothing here
  // edits them.
  import type { TopicMasking } from '../lib/api';
  import { t, tn, type Key } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { session } from '../lib/session.svelte';
  import { tip } from '../lib/tip';
  import ViewSwitch from './frame/ViewSwitch.svelte';

  let { masking, denied }: { masking: TopicMasking | null; denied: boolean } = $props();

  const user = $derived(session.info?.user ?? '');

  // The cards, a field each, are the way in; the table of the rules (v33) is the last view.
  const shape = $derived(router.query.get('as') === 'table' ? 'table' : 'cards');
  const shapes = $derived([
    { id: 'cards', titre: t('donnees.masking.view.cards'), picto: 'shield' as const, testid: 'masking-view-cards' },
    { id: 'table', titre: t('donnees.masking.view.table'), picto: 'table' as const, testid: 'masking-view-table' },
  ]);
  // One card per field: the rules that aim at it, each with its method, its category and its topic pattern.
  const fields = $derived.by(() => {
    const by = new Map<string, NonNullable<typeof masking>['rules']>();
    for (const r of masking?.rules ?? []) by.set(r.field, [...(by.get(r.field) ?? []), r]);
    return [...by];
  });
</script>

<section class="panel zone" aria-label={t('topic.tab.masking')} data-testid="topic-masking">
  {#if denied}
    <p class="muted" data-testid="masking-denied">{t('masking.denied')}</p>
  {:else if !masking}
    <p class="muted">{t('common.loading')}</p>
  {:else if !masking.rules.length}
    <div class="empty" data-testid="masking-empty">
      <p><b>{t('masking.empty')}</b></p>
      <p class="muted small">{t('masking.emptyHelp')}</p>
    </div>
  {:else}
    <div class="bar"><ViewSwitch items={shapes} valeur={shape} onchange={(id) => router.set({ as: id === 'table' ? 'table' : null })} /></div>
    {#if shape === 'cards'}
      <ul class="cards" data-testid="masking-cards">
        {#each fields as [field, rules] (field)}
          <li class="card" data-testid="masking-card" data-field={field}>
            <span class="mono ti" use:tip={field}>{field}</span>
            <span class="muted small">{tn('donnees.masking.rules', rules.length)}</span>
            {#each rules as r (r.rule)}
              <div class="rl" data-testid="masking-card-rule">
                <span>{r.method}</span>
                {#if r.method === 'none'}<span class="badge" use:tip={t('masking.followHelp')}>{t('masking.follow')}</span>{/if}
                <span class="badge">{r.category}</span>
                <span class="mono small">{r.rule}</span>
                <span class="mono small muted">{r.pattern}</span>
              </div>
            {/each}
          </li>
        {/each}
      </ul>
    {:else}
    <table class="data" data-testid="masking-rules">
      <thead>
        <tr>
          <th>{t('masking.col.field')}</th>
          <th>{t('masking.col.method')}</th>
          <th>{t('masking.col.category')}</th>
          <th>{t('masking.col.rule')}</th>
          <th>{t('masking.col.pattern')}</th>
        </tr>
      </thead>
      <tbody>
        {#each masking.rules as r (`${r.rule}|${r.field}`)}
          <tr data-testid="masking-rule">
            <td class="fld"><span class="mono ti" use:tip={r.field}>{r.field}</span></td>
            <td>
              {r.method}
              {#if r.method === 'none'}<span class="badge" use:tip={t('masking.followHelp')}>{t('masking.follow')}</span>{/if}
            </td>
            <td><span class="badge">{r.category}</span></td>
            <td class="mono">{r.rule}</td>
            <td class="mono">{r.pattern}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {/if}
    {#if masking.unmasked}
      <div class="banner info state" data-testid="masking-exempt">
        <span class="badge warn">{t('masking.state.clear')}</span>
        <b>{t('masking.clear')}</b>
        {t(`masking.clearBy.${masking.exempt_by ?? 'user'}` as Key, { user })}
      </div>
    {:else}
      <div class="banner state" data-testid="masking-applies">
        <span class="badge ok">{t('masking.state.masked')}</span>
        <b>{t('masking.masked')}</b>
        {t('masking.maskedWhy', { user })}
      </div>
    {/if}
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
  }
  .empty p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .bar {
    display: flex;
    justify-content: flex-end;
    margin-bottom: var(--s2);
  }
  .cards {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(18rem, 1fr));
    gap: var(--s2);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .rl {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .ti {
    display: block;
    max-width: 22rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state {
    margin: var(--s2) 0 0;
  }
  .banner.info {
    border-color: var(--accent-ring);
    background: color-mix(in srgb, var(--accent) 7%, var(--surface));
  }
  .badge.ok {
    color: var(--ok-ink);
    border-color: color-mix(in srgb, var(--ok) 50%, transparent);
  }
  .badge.warn {
    color: var(--warn-ink);
    border-color: color-mix(in srgb, var(--warn) 55%, transparent);
  }
</style>
