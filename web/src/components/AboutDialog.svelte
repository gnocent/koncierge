<script lang="ts">
  // « About »: the version at the screen, where its releases are read, the documentation and the site. Koncierge calls nobody here:
  // the links are for the browser, nothing is fetched.
  import { PANEL, onEscape } from '../lib/keys';
  import { session } from '../lib/session.svelte';
  import { prefs } from '../lib/prefs.svelte';
  import { t } from '../lib/i18n';
  import BrandMark from './BrandMark.svelte';

  let { onclose }: { onclose: () => void } = $props();

  const GITHUB = 'https://github.com/gnocent/koncierge';
  const lang = $derived(prefs.lang === 'en' ? 'en' : 'fr');
  const version = $derived((session.info?.version ?? '').replace(/^v/, ''));
  const built = $derived(session.info?.built_ms);
  const date = $derived(built ? new Intl.DateTimeFormat(lang, { day: 'numeric', month: 'long', year: 'numeric' }).format(built) : '');
  let close = $state<HTMLButtonElement | null>(null);

  $effect(() => close?.focus());
  $effect(() =>
    onEscape(PANEL, () => {
      onclose();
      return true;
    }),
  );
</script>

<div class="veil" role="presentation" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="card dialog" role="dialog" aria-modal="true" aria-label={t('about.menu')} data-testid="about-dialog">
    <div class="id">
      <BrandMark size={56} />
      <h2>Koncierge</h2>
      <p class="ver" data-testid="about-version">{t('about.version')} <strong>{version}</strong>{date ? t('about.dated', { date }) : ''}</p>
    </div>
    <div class="releases">
      <a href={`${GITHUB}/releases`} target="_blank" rel="noopener noreferrer" data-testid="about-releases">{t('about.releases')} ↗</a>
      <span class="muted">{t('about.releasesNote')}</span>
    </div>
    <div class="links">
      <a href={`${GITHUB}/tree/main/docs/${lang}`} target="_blank" rel="noopener noreferrer">{t('about.docs')} ↗</a>
      <a href={`https://koncierge.dev/${lang}/`} target="_blank" rel="noopener noreferrer">{t('about.site')} ↗</a>
    </div>
    <div class="foot">
      <span class="muted">{t('about.licence')}</span>
      <button type="button" bind:this={close} onclick={onclose}>{t('common.close')}</button>
    </div>
  </div>
</div>

<style>
  .veil {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 45%);
  }
  .dialog {
    width: min(24rem, calc(100vw - 2rem));
    box-sizing: border-box;
    background: var(--surface);
    box-shadow: var(--shadow-3);
    display: flex;
    flex-direction: column;
    gap: var(--s4);
  }
  .id {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--s1);
  }
  h2,
  p {
    margin: 0;
  }
  .releases {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s3);
    border-radius: var(--r2);
    background: var(--accent-soft);
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s4);
  }
  .foot {
    display: flex;
    justify-content: space-between;
    align-items: center;
    border-top: 1px solid var(--border);
    padding-top: var(--s3);
  }
</style>
