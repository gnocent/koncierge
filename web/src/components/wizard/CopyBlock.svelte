<script lang="ts">
  // A text to copy, in a box, with its button: the commands and the files that the assistant gives to run with the tools of Kafka.
  import { copyText } from '../../lib/clipboard';
  import { t } from '../../lib/i18n';

  let { text, testid }: { text: string; testid: string } = $props();
  // The text copied: another one, after a change of the form, is not.
  let copied = $state('');
  async function copy() {
    if (await copyText(text)) copied = text;
  }
</script>

<pre class="mono" data-testid={testid}>{text}</pre>
<button type="button" onclick={copy} data-testid={`${testid}-copy`}>{copied === text ? '✓' : t('wizard.copy')}</button>

<style>
  pre {
    margin: var(--s1) 0;
    padding: var(--s1) var(--s2);
    max-height: 18rem;
    overflow: auto;
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--well);
    font-size: var(--t1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
</style>
