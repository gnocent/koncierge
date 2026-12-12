<script lang="ts">
  // The message of a channel: its preview on an example (nothing is sent), and, for the type Gabarit, the editor of the template.
  // A super administrator only: the template may hold a token, and the route of the preview is closed to the others.
  import { alertError } from '../../lib/alerts';
  import { api, type ChannelPreview, type ChannelType } from '../../lib/api';
  import { TEMPLATE_VARS } from '../../lib/channels';
  import { t, type Key } from '../../lib/i18n';

  let { channel, type, template, busy, onsave }: { channel: string; type: ChannelType; template: string; busy: boolean; onsave: (template: string) => void } = $props();

  let text = $state('');
  $effect.pre(() => {
    text = template;
  });
  let res = $state<ChannelPreview | undefined>();
  let failed = $state('');
  let working = $state(false);
  const editing = $derived(type === 'template');
  const bad = $derived(!!res?.code);
  const names = $derived((res?.known?.length ? res.known : TEMPLATE_VARS).join(', '));
  const badLine = $derived(res?.line ? (text.split('\n')[res.line - 1] ?? '') : '');

  async function run(): Promise<boolean> {
    working = true;
    failed = '';
    try {
      res = await api.channelPreview(type, editing ? text : undefined);
      return !res.code;
    } catch (e) {
      res = undefined;
      failed = t('al.ch.prev.failed', { why: alertError(e) });
      return false;
    } finally {
      working = false;
    }
  }
  const save = async () => {
    if (await run()) onsave(text);
  };
</script>

<div class="tpl" data-testid="channel-template" data-channel={channel}>
  {#if editing}
    <label class="sl" for={`tpl-${channel}`}>{t('al.ch.tpl')}</label>
    <textarea id={`tpl-${channel}`} rows="6" spellcheck="false" bind:value={text} class:err={bad} data-testid="channel-template-text"></textarea>
    <p class="muted small">{t('al.ch.tpl.vars', { names })}</p>
  {/if}
  <div class="tools">
    <button type="button" class="act" onclick={run} disabled={working || (editing && !text.trim())} data-testid="channel-preview">{t('al.ch.prev.run')}</button>
    {#if editing}<button type="button" class="act" onclick={save} disabled={working || busy || !text.trim()} data-testid="channel-template-save">{t('al.ch.tpl.save')}</button>{/if}
  </div>
  {#if bad && res}
    <div class="banner warn" data-testid="channel-template-error">
      <span>{res.line ? t('al.ch.tpl.line', { line: res.line, why: t(`al.ch.tpl.err.${res.code}` as Key, { name: res.variable ?? '' }) }) : t(`al.ch.tpl.err.${res.code}` as Key, { name: res.variable ?? '' })}</span>
      {#if badLine}<span class="mono wrap" data-testid="channel-template-badline">{badLine}</span>{/if}
      <span class="small">{t('al.ch.tpl.vars', { names })}</span>
    </div>
  {:else if failed}
    <div class="banner warn" data-testid="channel-preview-failed"><span>{failed}</span><button type="button" class="act" onclick={run}>{t('al.ch.prev.retry')}</button></div>
  {:else if res?.body !== undefined}
    <pre class="body mono" data-testid="channel-preview-body">{res.body}</pre>
    <p class="muted small">{t('al.ch.prev.note')}</p>
  {/if}
</div>

<style>
  .tpl {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    max-width: 52rem;
  }
  textarea {
    font-family: var(--mono, monospace);
    font-size: var(--t1);
    width: 100%;
  }
  textarea.err {
    border-color: var(--bad-ink);
  }
  .tools {
    display: flex;
    gap: var(--s2);
  }
  .body {
    margin: 0;
    padding: var(--s2) var(--s2);
    background: var(--tint, transparent);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--t1);
  }
  .banner {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    overflow-wrap: anywhere;
  }
  .sl {
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
