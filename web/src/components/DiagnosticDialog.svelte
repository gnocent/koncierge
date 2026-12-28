<script lang="ts">
  // The diagnostic bundle: what the file will hold is shown before it is produced, each item can be unchecked and unfolded, and nothing is
  // sent anywhere: the person downloads the zip, reads it and attaches it. The first thing read is that it holds no message data and no secret.
  import { api, diagnosticUrl, type DiagnosticPreview } from '../lib/api';
  import { bytes } from '../lib/format';
  import { t, tk } from '../lib/i18n';

  let { onclose }: { onclose: () => void } = $props();

  let preview = $state<DiagnosticPreview | null>(null);
  let failure = $state('');
  // The items that are unchecked, and the ones that are unfolded.
  let left = $state<string[]>([]);
  let open = $state<Record<string, boolean>>({});
  // True while a new preview is awaited: the link of the old one must not be taken for the one that the checkboxes now describe.
  let loading = $state(true);
  let gen = 0;

  async function load() {
    const mine = ++gen;
    loading = true;
    try {
      const p = await api.konciergeDiagnostic(left);
      if (mine !== gen) return;
      preview = p;
      failure = '';
      loading = false;
    } catch (e) {
      if (mine === gen) {
        failure = (e as Error).message;
        loading = false;
      }
    }
  }
  $effect(() => {
    void left.join(',');
    void load();
  });

  function toggle(name: string) {
    left = left.includes(name) ? left.filter((x) => x !== name) : [...left, name];
  }
  // The files of the bundle, with the ones that are unchecked (they are not in the preview).
  const names = ['LISEZ-MOI.txt', 'version.json', 'configuration.yaml', 'collecte.json', 'erreurs.json', 'base.json', 'clusters.json', 'droits.json'];
  const fileOf = (name: string) => preview?.files.find((f) => f.name === name);
</script>

<div class="dialog" role="dialog" aria-modal="true" aria-label={t('kh.diag.title')} data-testid="diagnostic-dialog">
  <div class="box panel">
    <h2>{t('kh.diag.title')}</h2>
    <p class="first" data-testid="diagnostic-first"><b>{t('kh.diag.first')}</b></p>
    <p class="muted small">{t('kh.diag.help')}</p>
    <p class="clear small" data-testid="diagnostic-clear">{t('kh.diag.clear')}</p>
    {#if failure}
      <p class="bad">{t('common.error', { msg: failure })}</p>
    {:else if !preview}
      <p class="muted">{t('kh.diag.loading')}</p>
    {:else}
      <ul class="files">
        {#each names as name (name)}
          {@const f = fileOf(name)}
          <li data-testid={`diagnostic-file-${name}`} class:off={left.includes(name)}>
            <label>
              <input type="checkbox" checked={!left.includes(name)} disabled={name === 'LISEZ-MOI.txt'} onchange={() => toggle(name)} data-testid={`diagnostic-check-${name}`} />
              <b class="mono">{name}</b>
              {#if name === 'LISEZ-MOI.txt'}<span class="muted small">{t('kh.diag.fixed')}</span>{/if}
            </label>
            <span class="muted small">{tk(`kh.diag.file.${name}`, {}, f?.summary ?? '')}</span>
            {#if f}
              <span class="muted small size">{bytes(f.size)}</span>
              <button type="button" class="link" onclick={() => (open[name] = !open[name])} data-testid={`diagnostic-open-${name}`}>{open[name] ? t('kh.diag.close') : t('kh.diag.open')}</button>
              {#if open[name]}
                <pre data-testid={`diagnostic-content-${name}`}>{f.content}</pre>
                {#if f.truncated}<span class="muted small">{t('kh.diag.cut')}</span>{/if}
              {/if}
            {/if}
          </li>
        {/each}
      </ul>
      <p class="muted small" data-testid="diagnostic-total">{t('kh.diag.total', { n: preview.files.length, size: bytes(preview.size), zipped: bytes(preview.zipped) })} · <code>{preview.name}</code></p>
    {/if}
    <div class="actions">
      <button type="button" onclick={onclose} data-testid="diagnostic-cancel">{t('kh.diag.cancel')}</button>
      <a class="go" href={preview && !loading ? diagnosticUrl(preview.id) : undefined} download={preview?.name} data-testid="diagnostic-download" aria-disabled={!preview || loading}>{t('kh.diag.download')}</a>
    </div>
  </div>
</div>

<style>
  .dialog {
    position: fixed;
    inset: 0;
    z-index: 60;
    display: grid;
    place-items: center;
    background: rgb(10 14 24 / 45%);
    padding: var(--s4);
  }
  .box {
    padding: var(--s4);
    width: min(46rem, 100%);
    max-height: 90vh;
    overflow: auto;
    background: var(--panel);
  }
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  .first {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .clear {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--note-border);
    background: var(--note);
    border-radius: var(--r1);
    color: var(--note-ink);
  }
  .files {
    list-style: none;
    padding: 0;
    margin: var(--s2) 0;
    display: grid;
    gap: var(--s1);
  }
  .files li {
    display: grid;
    grid-template-columns: minmax(11rem, auto) 1fr auto auto;
    gap: var(--s1) var(--s2);
    align-items: baseline;
    padding-bottom: var(--s1);
    border-bottom: 1px solid var(--border);
  }
  .files li.off {
    opacity: 0.55;
  }
  .files pre {
    grid-column: 1 / -1;
    max-height: 18rem;
    overflow: auto;
    margin: var(--s1) 0;
    padding: var(--s2);
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    font-family: var(--mono);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .link {
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--accent);
    padding: 0;
    font-size: var(--t1);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--s2);
    margin-top: var(--s2);
  }
  .go {
    display: inline-flex;
    align-items: center;
    padding: var(--s1) var(--s3);
    border-radius: var(--r1);
    background: var(--go-bg, var(--accent));
    color: #fff;
    font-weight: 600;
  }
  .go[aria-disabled='true'] {
    opacity: 0.5;
    pointer-events: none;
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
