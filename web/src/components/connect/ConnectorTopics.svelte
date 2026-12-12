<script lang="ts">
  // The topics a connector works on, as links to their page. A connector with many (a sink on a pattern) shows the first twelve, and the
  // rest on request, with a filter on their names.
  import { t } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { keep } from '../../lib/links';
  import CurveIcon from '../CurveIcon.svelte';
  import { num } from '../../lib/format';

  let { topics, base }: { topics: string[]; base: string } = $props();

  const FOLD = 12;
  let open = $state(false);
  let text = $state('');
  const needle = $derived(text.trim().toLowerCase());
  const matching = $derived(needle ? topics.filter((x) => x.toLowerCase().includes(needle)) : topics);
  const shown = $derived(open || topics.length <= FOLD ? matching : matching.slice(0, FOLD));
</script>

{#if topics.length}
  {#if topics.length > FOLD}
    <div class="tools">
      <input type="search" placeholder={t('connect.topics.filter')} aria-label={t('connect.topics.filter')} bind:value={text} oninput={() => (open = true)} data-testid="connector-topics-filter" />
      <span class="muted small" data-testid="connector-topics-count">{t('connect.topics.count', { shown: num(shown.length), total: num(topics.length) })}</span>
    </div>
  {/if}
  <ul class="links" data-testid="connector-topics">
    {#each shown as topic (topic)}
      <li><a class="mono" href={keep(`${base}/t/${enc(topic)}`)} data-testid="connector-topic"><CurveIcon name="cylinder" size={14} testid="connector-topic-icon" /> {topic} ↗</a></li>
    {/each}
  </ul>
  {#if topics.length > FOLD && !open}
    <button type="button" class="act more" onclick={() => (open = true)} data-testid="connector-topics-more">{t('connect.topics.more', { n: num(topics.length - FOLD) })}</button>
  {:else if topics.length > FOLD && open && !needle}
    <button type="button" class="act more" onclick={() => (open = false)} data-testid="connector-topics-less">{t('connect.topics.less')}</button>
  {/if}
{:else}
  <p class="muted small" data-testid="connector-no-topics">{t('connect.noTopics')}</p>
{/if}

<style>
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
  }
  .tools {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0 0 var(--s1);
  }
  .tools input {
    min-width: 12rem;
  }
  .small {
    font-size: var(--t1);
  }
  .more {
    margin-top: var(--s1);
  }
</style>
