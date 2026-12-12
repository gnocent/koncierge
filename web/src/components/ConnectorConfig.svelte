<script lang="ts">
  // The configuration of a connector, replaced as a whole: the JSON that is edited holds the
  // configuration as the connector shows it, the secrets as ********. A value left at ******** keeps
  // the secret in place, which Koncierge never reads out; a secret is changed by typing it again, whole.
  // The preview validates the result with the plugin and says what changes, key by key.
  import { untrack } from 'svelte';
  import type { ActionBody, ActionPlan, ActionResult } from '../lib/api';
  import { parseSettings, settingsText } from '../lib/connectSettings';
  import { t } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import ManagedLine from './connect/ManagedLine.svelte';

  let {
    cluster,
    connect,
    connector,
    config,
    managed,
    onclose,
    ondone,
  }: {
    cluster: string;
    connect: string;
    connector: string;
    /** The configuration as it was read, masked: what the editor starts from, and keeps. */
    config: Record<string, string>;
    /** What the configuration says of who drives the connectors of this Connect cluster; empty: it does not say. */
    managed?: string;
    onclose: () => void;
    ondone?: (result?: ActionResult, plan?: ActionPlan) => void;
  } = $props();

  // The page reads the connector again every 30 seconds: what is being typed stays.
  let json = $state(untrack(() => settingsText(config)));
  const parsed = $derived(parseSettings(json));
  const badJson = $derived('bad' in parsed ? (parsed.bad === 'flat' ? t('connector.json.flat', { key: parsed.key ?? '' }) : t(`connector.json.${parsed.bad}`)) : '');

  const request = $derived.by((): ActionBody | null => {
    if (!('ok' in parsed) || !Object.keys(parsed.ok).length) return null;
    return { kind: 'connector.config', connect, connector, settings: parsed.ok };
  });
</script>

<ActionPanel
  {cluster}
  title={t('connector.config.title', { name: connector })}
  help={t('connector.config.help', { name: connector })}
  {request}
  label={t('connector.config.confirm')}
  {notes}
  {onclose}
  {ondone}
>
  <label class="wide">
    {t('connector.config.json')}
    <textarea class="json mono" rows={Math.min(16, Math.max(6, Object.keys(config).length + 2))} spellcheck="false" bind:value={json} aria-invalid={!!badJson} data-testid="connector-config-json"></textarea>
  </label>
  <p class="muted wide hint" data-testid="connector-config-secret-help">{t('connector.config.secretHelp')}</p>
  {#if badJson}<p class="err wide" role="alert" data-testid="connector-config-json-error">{badJson}</p>{/if}
</ActionPanel>

{#snippet notes()}<ManagedLine {managed} />{/snippet}

<style>
  .wide {
    flex: 1 1 100%;
    margin: 0;
  }
  .json {
    width: 100%;
    font-size: var(--t1);
  }
  .hint {
    font-size: var(--t1);
  }
  .err {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
  [aria-invalid='true'] {
    border-color: var(--bad);
  }
</style>
