<script lang="ts">
  // The command that changes a setting of Kafka, under the advice of the axis Write: to copy, never run by Koncierge.
  import { copyText } from '../../../lib/clipboard';
  import { t } from '../../../lib/i18n';

  let { command }: { command: string | null | undefined } = $props();
  let copied = $state(false);
  const copy = async () => {
    if (command) copied = await copyText(command);
  };
</script>

{#if command}
  <div class="command" data-testid="write-command-box">
    <pre class="mono" data-testid="write-command">{command}</pre>
    <p><button type="button" onclick={copy} data-testid="write-copy">{copied ? t('secret.copied') : t('wr.command.copy')}</button></p>
  </div>
{/if}

<style>
  .command {
    margin-top: var(--s2);
  }
  pre {
    margin: 0 0 var(--s1);
    padding: var(--s2);
    overflow-x: auto;
    font-size: var(--t1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  p {
    margin: 0;
  }
</style>
