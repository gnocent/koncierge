<script lang="ts">
  // The files that the server refused to read (outside the secrets folder), as Security draws them: the file crossed, the folder expected, a button to copy it.
  import type { FileLine } from '../../lib/api';
  import { t, tk } from '../../lib/i18n';
  import { copyText } from '../../lib/clipboard';

  let { files }: { files: FileLine[] } = $props();
  let copied = $state(false);
  const dir = $derived(files.find((f) => f.expected_dir)?.expected_dir);
</script>

<div class="lines" data-testid="wizard-outside-files">
  {#each files as f}
    <div class="line" data-testid="wizard-file-line" data-state={f.state}>
      <div class={f.state === 'ok' ? 'ok' : 'bad'}>{f.state === 'ok' ? '✓' : '✗'} <b class="addr">{f.path}</b></div>
      {#if f.state !== 'ok'}<div class="cause" data-testid="wizard-file-cause">{tk(`wizard.file.${f.state}`)}</div>{/if}
    </div>
  {/each}
  {#if dir}
    <div class="cause" data-testid="wizard-secrets-dir">{t('wizard.file.dir')} <code>{dir}</code>
      <button onclick={async () => (copied = await copyText(dir))} data-testid="wizard-secrets-dir-copy">{copied ? '✓' : t('wizard.copy')}</button>
    </div>
  {/if}
</div>

<style>
  .lines > div { padding: var(--s1) 0; }
  .addr { font-family: var(--mono, monospace); }
  .cause { margin-left: var(--s5); color: var(--bad); font-size: var(--t2); }
  .cause code { background: var(--surface-2, var(--border-strong)); border-radius: var(--r2); padding: var(--s1) var(--s2); }
</style>
