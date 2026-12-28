<script lang="ts">
  // « Set, the same everywhere »: each setting with its value, the default of Kafka between brackets when it is another. A secret shows none.
  import Cut from './Cut.svelte';
  import Mid from './Mid.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { num } from '../../../lib/format';
  import { span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import type { Kept } from './kept';
  import { originOf } from './all';
  import { hereText, PICTOS, sayValue } from './say';

  let { rows, limit, title }: { rows: Kept[]; limit: number; title: 'bset.kept.title' | 'bset.kept.titleRead' } = $props();
  const shown = $derived(rows.length > limit ? rows.slice(0, limit - 1) : rows);
  const owned = $derived(shown.some((k) => k.kind === 'own'));
  const usual = $derived(shown.some((k) => k.kind === 'far'));
  const veiled = $derived(shown.some((k) => k.kind === 'veiled'));
</script>

<div class="title">
  <h2>{t(title)}</h2>
  {#if owned}<span>{t('bset.kept.ownNote')}</span>{/if}
</div>
<ul data-testid="broker-settings-kept">
  {#each shown as { setting: x, kind } (x.key)}
    <li title="{x.key} = {kind === 'veiled' ? t('bset.maskedBy') : x.value}, {t(`bset.origin.${originOf(x.source)}`)}" data-testid="broker-setting-kept-{x.key}">
      <button class="open" aria-pressed={router.query.get('lu') === x.key} onclick={() => router.set({ lu: x.key })}>
      <CurveIcon name={kind === 'veiled' ? 'lock' : PICTOS[x.domain]} size={16} testid="broker-setting-kept-icon" />
      <span class="key"><Cut name={x.key} /></span>
      <span class="value"
        ><b><Mid text={hereText(x)} weight={700} /></b>{#if kind === 'own'}<i>{t('bset.kept.own')}</i>{:else if kind === 'far'}<i class="far">(<Mid text={sayValue(x.key, x.default!)} />)</i>{/if}</span
      >
      </button>
    </li>
  {/each}
  {#if rows.length > shown.length}
    <li class="more">
      <button data-testid="broker-settings-kept-more" onclick={() => router.set({ view: 'all' })}>{tn('bset.kept.more', rows.length - shown.length, { n: num(rows.length - shown.length) })}</button>
    </li>
  {/if}
</ul>
{#if usual || veiled}
  <p class="signs">
    {#if usual}<span><i>({span(7 * 86400)})</i> {t('bset.sign.usual')}</span>{/if}
    {#if veiled}<span><CurveIcon name="lock" size={14} testid="broker-settings-veiled-sign" /> {t('bset.maskedBy')}</span>{/if}
  </p>
{/if}

<style>
  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .title span,
  .signs {
    font-size: var(--t2);
    color: var(--muted);
  }
  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(17rem, 100%), 1fr));
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: grid;
    min-width: 0;
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
  }
  .open {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
    column-gap: var(--s2);
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 0;
    border-radius: inherit;
    background: none;
    box-shadow: none;
    text-align: left;
    font-family: inherit;
    font-size: inherit;
    color: inherit;
  }
  .open[aria-pressed='true'] {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .open > :global(:first-child) {
    grid-row: span 2;
  }
  .value {
    display: flex;
    align-items: baseline;
    min-width: 0;
  }
  .value b {
    min-width: 0;
  }
  .value .far {
    display: flex;
    flex: none;
    max-width: 40%;
  }
  .key {
    overflow-wrap: anywhere;
    color: var(--muted);
  }
  .value i {
    margin-left: var(--s1);
    font-style: normal;
    color: var(--muted);
    white-space: nowrap;
  }
  li.more {
    display: flex;
    align-items: center;
    justify-content: center;
    border-style: dashed;
  }
  /* A line of text that leads to the whole list, not a button inside the cell. */
  .more button {
    min-height: 24px;
    padding: var(--s2) var(--s3);
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--accent);
    font-family: inherit;
    font-size: inherit;
    font-weight: 600;
  }
  .more button:hover {
    text-decoration: underline;
  }
  .signs {
    display: flex;
    gap: var(--s4);
    margin: var(--s2) 0 0;
  }
  .signs i {
    font-style: normal;
  }
</style>
