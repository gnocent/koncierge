<script lang="ts">
  // « Nouveau courrier » (figure 7 of the mock-up): the three templates, one taken, and a button that starts the draft. Nothing is created
  // before that click. The incident and the file take their photos in step 37; here a template only gives the draft its shape and its name.
  import { t } from '../../lib/i18n';

  import Blocks from '../Blocks.svelte';

  let {
    busy = false,
    onstart,
    cluster = '',
    choices = [],
    onpick,
  }: {
    busy?: boolean;
    onstart: (tpl: string) => void;
    /** The cluster the templates take their photos on (the link's, or the one picked); empty: the person is asked. */
    cluster?: string;
    choices?: { value: string; text: string }[];
    onpick?: (c: string) => void;
  } = $props();

  const KINDS = ['incident', 'dossier', 'free'] as const;
  let taken = $state<(typeof KINDS)[number]>('incident');
</script>

<section class="tpls-page" data-testid="compose-templates">
  <h2>{t('compose.tpl.title')}</h2>
  <div class="tpls" role="group" aria-label={t('compose.tpl.title')}>
    {#each KINDS as k (k)}
      <button type="button" class="tpl" aria-pressed={taken === k} data-testid={`tpl-${k}`} onclick={() => (taken = k)}>
        <svg class="env" viewBox="0 0 200 88" aria-hidden="true">
          {#if k === 'incident'}
            <rect x="30" y="8" width="140" height="72" rx="6" fill="#fff" stroke="#8b96b5" />
            <path d="M42 24H140" stroke="#171d2b" stroke-width="5" />
            <rect x="42" y="38" width="104" height="9" fill="#c2410c" />
            <rect x="42" y="54" width="30" height="9" fill="#c9d0e6" />
          {:else if k === 'dossier'}
            <g stroke="#8b96b5" fill="#fff">
              <rect x="52" y="6" width="110" height="64" rx="5" />
              <rect x="44" y="12" width="110" height="64" rx="5" />
              <rect x="36" y="18" width="110" height="64" rx="5" />
            </g>
            <path d="M48 34H128M48 48H112M48 62H120" stroke="#c9d0e6" stroke-width="6" />
          {:else}
            <rect x="30" y="8" width="140" height="72" rx="6" fill="#fff" stroke="#8b96b5" stroke-dasharray="6 5" />
          {/if}
        </svg>
        <b>{t(`compose.tpl.${k}`)}</b>
        <small>{t(`compose.tpl.${k}.hint`)}</small>
      </button>
    {/each}
  </div>
  <p class="note">{t('compose.tpl.takes')}</p>
  {#if taken === 'incident'}<p class="note" data-testid="tpl-curve-note">{t('compose.tpl.curveByHand')}</p>{/if}
  {#if taken === 'dossier'}<p class="note" data-testid="tpl-dossier-note">{t('compose.tpl.dossierNote')}</p>{/if}
  {#if taken !== 'free' && choices.length > 1}
    <div class="pick" data-testid="tpl-pick">
      <b>{t('compose.tpl.pickCluster')}</b>
      <Blocks label={t('compose.tpl.pickCluster')} {choices} value={cluster} onchange={(v) => onpick?.(v)} name="tpl-cluster" bare />
    </div>
  {/if}
  {#if taken !== 'free' && !cluster}<p class="note" data-testid="tpl-need-cluster">{t('compose.tpl.needCluster')}</p>{/if}
  <button type="button" class="go" disabled={busy || (taken !== 'free' && !cluster)} data-testid="tpl-start" onclick={() => onstart(taken)}>{t('compose.link.start')}</button>
</section>

<style>
  h2 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .tpls {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
    gap: var(--s2);
  }
  .tpl {
    display: grid;
    gap: var(--s2);
    justify-items: start;
    align-content: start;
    padding: var(--s3) var(--s4);
    text-align: left;
    min-width: 0;
  }
  .tpl small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tpl[aria-pressed='true'] small {
    color: inherit;
  }
  .env {
    width: 100%;
    height: 60px;
  }
  .note {
    margin: var(--s2) 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .go {
    font-weight: 600;
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
  }
</style>
