<script lang="ts">
  // What a word found, across the domains: here, elsewhere, where it comes from and how it changes.
  import type { BrokerSetting } from '../../../lib/api/home';
  import { t } from '../../../lib/i18n';
  import { isApart, lookOf, originOf } from './all';
  import { changeOf } from './rail';
  import { router } from '../../../lib/router.svelte';
  import { hereText, thereText } from './say';
  import Mid from './Mid.svelte';

  let { rows, word, id, compared, unsure, others }: { rows: BrokerSetting[]; word: string; id: number; compared: boolean; unsure: string[]; others: Map<string, number[]> } = $props();

  /** The key cut around the word, to light it. */
  function cut(key: string): [string, string, string] {
    const w = word.trim().toLowerCase();
    const i = key.toLowerCase().indexOf(w);
    return i < 0 ? [key, '', ''] : [key.slice(0, i), key.slice(i, i + w.length), key.slice(i + w.length)];
  }
  const there = (x: BrokerSetting): string => thereText(x, id, compared, unsure, others.get(x.key)) ?? '—';
  const change = (x: BrokerSetting) => {
    const c = changeOf(x);
    return t(c === 'hot' ? 'bset.found.hot' : c === 'restart' ? 'bset.found.restart' : `bset.change.${c}`);
  };
</script>

<div class="scroll">
  <table data-testid="broker-settings-found">
    <thead>
      <tr><th>{t('bset.found.key')}</th><th>{t('bset.found.here')}</th><th>{t('bset.found.there')}</th><th>{t('bset.found.origin')}</th><th>{t('bset.found.change')}</th></tr>
    </thead>
    <tbody>
      {#each rows as x (x.key)}
        {@const [before, hit, after] = cut(x.key)}
        <tr class:odd={isApart(x)} data-testid="broker-setting-{x.key}" data-state={x.state}>
          <td title={x.key}><button class="pick" onclick={() => router.set({ lu: x.key })}>{before}<mark>{hit}</mark>{after}</button></td>
          <td class="here" class:posed={lookOf(x) !== 'plain'} title={x.state === 'masked' ? t('bset.maskedBy') : x.value}><Mid text={hereText(x)} weight={lookOf(x) !== 'plain' ? 600 : 400} /></td>
          <td title={there(x)}><Mid text={there(x)} /></td>
          <td>{t(`bset.origin.${originOf(x.source)}`)}</td>
          <td>{change(x)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .scroll {
    max-height: 34rem;
    overflow: auto;
  }
  table {
    width: 100%;
    min-width: 34rem;
    table-layout: fixed;
    border-collapse: collapse;
    font-size: var(--t2);
  }
  th:first-child {
    width: 32%;
  }
  th:nth-child(2),
  th:nth-child(3) {
    width: 13%;
  }
  th:nth-child(4) {
    width: 25%;
  }
  th {
    text-align: left;
    font-weight: 400;
    color: var(--muted);
  }
  th,
  td {
    padding: var(--s2);
    border-bottom: 1px solid var(--border);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pick {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: inherit;
  }
  .posed {
    font-weight: 600;
  }
  .odd {
    box-shadow: inset 4px 0 0 var(--warn);
  }
  .odd .here {
    color: var(--warn-ink);
  }
  mark {
    background: none;
    color: var(--accent);
    font-weight: 600;
  }
</style>
