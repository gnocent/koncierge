<script lang="ts">
  // A Kafka Streams application keeps more than its positions: a local state and internal topics (changelogs, repartitions) that must stay
  // in agreement with them. Moving the positions alone makes it count twice, or with holes, with no visible error. This says so, lists the
  // internal topics found, prepares the command of the official tool (copy only, with --dry-run: Koncierge never runs it), and holds the
  // agreement that the gesture needs to go on: the box, journaled with the warning. The preview carries `streams_app` until it is ticked.
  import { copyText } from '../lib/clipboard';
  import { save } from '../lib/export';
  import { resetFileName, streamsResetCommand } from '../lib/groupGestures';
  import { t, tn } from '../lib/i18n';
  import Icon from './Icon.svelte';

  let {
    application,
    internal,
    inputs,
    to,
    brokers,
    partial = false,
    file = null,
    agreed,
    onagree,
  }: {
    application: string;
    /** The internal topics that were found, by name. */
    internal: string[];
    /** The topics the application reads, which the command names: its internal topics are never among them (the tool finds and deletes those). */
    inputs: string[];
    /** The target of the gesture. */
    to: string;
    /** Where the brokers are said to be, in the command. */
    brokers: string;
    /** The gesture is not on whole topics (a partition, positions typed): the command reads a file of the positions, never a target that would move more. */
    partial?: boolean;
    /** That file, made from the plan shown (`topic,partition,offset`); null when it could not be made. */
    file?: string | null;
    agreed: boolean;
    onagree: (v: boolean) => void;
  } = $props();

  let shown = $state(false);
  let copied = $state(false);
  const name = $derived(resetFileName(application));
  const command = $derived(partial && file === null ? null : streamsResetCommand(application, inputs.filter((x) => !internal.includes(x)), to, brokers, partial ? name : undefined));
  async function copy() {
    if (command) copied = await copyText(command);
  }
  const download = () => file !== null && save({ name, blob: new Blob([file], { type: 'text/csv;charset=utf-8' }) });
</script>

<section class="streams" role="group" aria-label={t('action.streams.title')} data-testid="streams-warning">
  <p class="head"><Icon name="losses" size={16} /> <strong data-testid="streams-title">{t('action.streams.title')}</strong></p>
  <p>{t('action.streams.why')}</p>
  <p>{t('action.streams.tool')}</p>
  {#if internal.length}
    <ul class="internal" data-testid="streams-internal" aria-label={tn('action.streams.internal', internal.length)}>
      {#each internal as name (name)}<li class="mono">{name}</li>{/each}
    </ul>
  {/if}
  <p>
    <button type="button" onclick={() => (shown = !shown)} aria-expanded={shown} data-testid="streams-command-toggle">{t('action.streams.prepare')}</button>
  </p>
  {#if shown}
    <div class="command" data-testid="streams-command-box">
      {#if command}
        <pre class="mono" data-testid="streams-command">{command}</pre>
        <p class="tools">
          <button type="button" onclick={copy} data-testid="streams-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
          {#if partial && file !== null}<button type="button" onclick={download} data-testid="streams-file">{t('action.streams.file.download', { name })}</button>{/if}
          <span class="muted small">{t('action.streams.dry')}</span>
        </p>
        {#if partial}<p class="muted small" data-testid="streams-file-say">{t('action.streams.file.say', { name })}</p>{/if}
        <p class="muted small" data-testid="streams-inputs-say">{t('action.streams.inputs')}</p>
      {:else}
        <p class="banner warn small" role="status" data-testid="streams-command-none">{t(partial ? 'action.streams.file.none' : 'action.streams.none')}</p>
      {/if}
    </div>
  {/if}
  <h4>{t('action.streams.anyway')}</h4>
  <label class="check"><input type="checkbox" checked={agreed} onchange={(e) => onagree(e.currentTarget.checked)} data-testid="streams-agree" /> {t('action.streams.agree')}</label>
  <p class="muted small">{t('action.streams.journal')}</p>
</section>

<style>
  .streams {
    flex: 1 1 100%;
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--bad);
    border-left-width: 4px;
    border-radius: var(--r1);
    background: var(--panel);
    font-size: var(--t1);
  }
  p,
  h4 {
    margin: 0;
  }
  h4 {
    font-size: var(--t1);
  }
  .head {
    display: flex;
    gap: var(--s1);
    align-items: center;
    color: var(--bad-ink);
  }
  .internal {
    margin: 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .command pre {
    margin: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--layer);
    overflow-x: auto;
    font-size: var(--t1);
  }
  .tools {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .small {
    font-size: var(--t1);
  }
</style>
