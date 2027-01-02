<script lang="ts">
  // The command of the tools of Kafka that does what the gesture previewed does (`plan.kafka`): a copy, for someone
  // who wants to run it outside Koncierge. It says what that skips: the second agreement of a cluster that asks for
  // one, and the trace at the Journal. Never a password: the file of an account has words where it goes.
  import type { ActionPlan } from '../lib/api';
  import { copyText } from '../lib/clipboard';
  import { t, tn } from '../lib/i18n';
  import { fileNamed, passwordSaid } from '../lib/kafkaFiles';
  import CopyBlock from './wizard/CopyBlock.svelte';

  type Kafka = NonNullable<ActionPlan['kafka']>;
  let { kafka, kind, submits }: { kafka: Kafka; kind: string; submits: boolean } = $props();

  let copied = $state('');
  const command = $derived(kafka.file ? fileNamed(kafka.command, t('kafka.file.name')) : kafka.command);
  const count = $derived(kafka.command.split(' &&\n').length);
  const family = $derived(kind.startsWith('acl.') ? 'acl' : kind.startsWith('scram.') ? 'scram' : 'quota');
  // Said before what the command skips: the agreement, then the trace, as the drawings have it.
  const warning = $derived.by(() => {
    const trace = kafka.traced ? t(`kafka.warn.traced.${kind === 'acl.delete' ? 'deleted' : 'created'}`) : t(`kafka.warn.untraced.${family}`);
    if (!submits) return t('kafka.warn.lead') + trace.charAt(0).toLowerCase() + trace.slice(1);
    return t('kafka.warn.lead') + t('kafka.warn.approval') + (kafka.traced ? `. ${trace}` : `, ${t('kafka.warn.and')} ${trace}`);
  });
  async function copy(text: string) {
    if (await copyText(text)) copied = text;
  }
</script>

<div data-testid="action-kafka">
  {#if count > 1}<p class="muted many" data-testid="action-kafka-count">{tn('kafka.count', count)}</p>{/if}
  {#if kafka.file}
    <p class="muted file" data-testid="action-kafka-file-name">{t('kafka.file.say', { name: t('kafka.file.name') })}</p>
    <CopyBlock text={passwordSaid(kafka.file, t('wizard.cmd.password'))} testid="action-kafka-file" />
    <p class="muted file" data-testid="action-kafka-file-note">{t('kafka.file.delete')} {t('kafka.file.escape')}</p>
  {/if}
  <pre class="mono" data-testid="action-kafka-command">{command}</pre>
  <div class="tools">
    <button type="button" onclick={() => copy(command)} data-testid="action-kafka-copy">{copied === command ? t('secret.copied') : t('secret.copy')}</button>
    <span class="warn" data-testid="action-kafka-warning">{warning}</span>
    <span class="muted" data-testid="action-kafka-note">{t('kafka.note')}</span>
  </div>
</div>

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
  .many,
  .file {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
  }
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
</style>
