<script lang="ts">
  // What the comparison with an older date says, in the column: its state in a sentence, and what is gone since (it has no place on the drawing).
  import Info from '../../components/Info.svelte';
  import type { FlowCompare } from '../../lib/api/flow';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { goneLines, type Compared } from './compare';

  let {
    said,
    compare,
    vs,
    playHref,
    onreload,
  }: {
    said: Compared;
    compare: FlowCompare | undefined;
    vs: number;
    playHref: string;
    onreload: () => void;
  } = $props();

  const gone = $derived(said.state === 'summary' ? goneLines(compare) : []);
</script>

<div class="cmp">
  {#if said.state === 'failed'}
    <p class="warnline" role="alert" data-testid="flow-compare-failed">{said.text} <button type="button" onclick={onreload} data-testid="flow-compare-retry">{t('flow.compare.retry')}</button></p>
  {:else if said.state === 'silent'}
    <p class="warnline" role="alert" data-testid="flow-compare-silent">{said.text}</p>
  {:else if said.state === 'none'}
    <p class="muted" data-testid="flow-compare-none">{said.text}</p>
  {:else}
    <p data-testid="flow-compare-summary">
      {said.text}
      {#if said.totals}<span data-testid="flow-compare-totals">{said.totals}</span>{/if}
      {#if said.rules}<Info text={t('flow.compare.rules')} />{/if}
    </p>
    <a href={playHref} data-testid="flow-compare-play">▶ {t('flow.compare.play', { vs: dateTime(vs), at: dateTime(said.recent) })}</a>
  {/if}
  {#if said.hidden}<p class="muted" data-testid="flow-compare-hidden">{t('flow.compare.hidden')}</p>{/if}
  {#if gone.length}
    <div data-testid="flow-compare-gone">
      <h3>{t('flow.compare.gone.title', { vs: dateTime(vs) })} <span class="muted">{gone.length}</span> <Info text={t('flow.compare.gone.help')} /></h3>
      <ul>
        {#each gone as g (g.id)}
          <li data-testid={`flow-gone-${g.id}`}><b>{g.name}</b> <span class="muted">{g.words}</span></li>
        {/each}
      </ul>
    </div>
  {/if}
</div>

<style>
  .cmp {
    display: grid;
    gap: var(--s1);
    min-width: 0;
    padding-bottom: var(--s2);
    margin-bottom: var(--s2);
    border-bottom: 1px solid var(--border);
    font-size: var(--t2);
  }
  p,
  h3,
  ul {
    margin: 0;
  }
  h3 {
    font-size: var(--t2);
  }
  ul {
    max-height: 8rem;
    overflow: auto;
    padding: 0;
    list-style: none;
  }
  li {
    overflow-wrap: anywhere;
  }
</style>
