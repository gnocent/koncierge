<script lang="ts">
  // Step "Rights": what Koncierge can read, tile by tile; for a missing right, the kafka-acls line that grants it.
  import { api, ApiError, type FileLine, type RightTile } from '../../lib/api';
  import { t, tk } from '../../lib/i18n';
  import { copyText } from '../../lib/clipboard';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import OutsideFiles from './OutsideFiles.svelte';
  import { clusterBody, rightsVerdict, type MessagesState, type SecurityForm } from './cluster';

  // missingCount: the rights still missing at the last test, for the summary of the step Name (null = not tested).
  let { addresses, form, missingCount = $bindable(null), unprovedCount = $bindable(null), messages = $bindable(null) }: { addresses: string[]; form: SecurityForm; missingCount?: number | null; unprovedCount?: number | null; messages?: MessagesState | null } = $props();

  const icons: Record<Exclude<RightTile['code'], 'messages'>, string> = { topics: 'pic-topic', groups: 'pic-groupe', broker_configs: 'pic-conf', topic_configs: 'pic-conf', acls: 'pic-acl', log_dirs: 'pic-quota' };
  let tiles = $state<RightTile[] | null>(null);
  let outside = $state<FileLine[] | null>(null);
  let testing = $state(false);
  let failure = $state('');
  let copied = $state('');

  // The six first rights count; the seventh, the messages, is optional: it has its own sentence and never holds the add back.
  const six = $derived(tiles?.filter((x) => x.code !== 'messages') ?? []);
  const seventh = $derived(tiles?.find((x) => x.code === 'messages'));
  const missing = $derived([...six.filter((x) => x.state === 'missing'), ...(seventh && (seventh.state === 'missing' || seventh.state === 'partial') ? [seventh] : [])]);

  async function test() {
    testing = true;
    failure = '';
    outside = null;
    missingCount = null;
    unprovedCount = null;
    messages = null;
    try {
      // A file out of the secrets folder gives {files} in place of the tiles.
      const r = (await api.checkClusterRights(clusterBody(addresses, form), form.password)) as RightTile[] | { files: FileLine[] };
      if (Array.isArray(r)) tiles = r;
      else ((tiles = null), (outside = r.files));
      const first = Array.isArray(r) ? r.filter((x) => x.code !== 'messages') : [];
      missingCount = Array.isArray(r) ? first.filter((x) => x.state === 'missing').length : null;
      unprovedCount = Array.isArray(r) ? first.filter((x) => x.state === 'unknown').length : null;
      messages = Array.isArray(r) ? ((r.find((x) => x.code === 'messages')?.state as MessagesState | undefined) ?? null) : null;
    } catch (e) {
      failure = e instanceof ApiError && e.code === 'current_password_invalid' ? t('wizard.field.passwordWrong') : (e as Error).message;
    } finally {
      testing = false;
    }
  }
  async function copy(code: string, text: string) {
    if (await copyText(text)) copied = code;
  }
  test();
</script>

<h2><Icon name="pic-droits" size={24} />{t('wizard.rights.title')}</h2>
<p class="muted">{t('wizard.rights.why')}</p>
{#if failure}<p class="bad" data-testid="wizard-failure">{failure}</p>{/if}
{#if outside}<OutsideFiles files={outside} />{/if}
{#if tiles}
  <div class="tuiles" data-testid="wizard-rights">
    {#each tiles as x}
      {#if x.code === 'messages'}
        <div class="tu seventh" class:av={x.state !== 'ok' && x.state !== 'none'} data-testid="wizard-right" data-code={x.code} data-state={x.state}>
          <CurveIcon name="messages" size={22} testid="wizard-right-picto" />
          <span>{tk('wizard.rights.messages')}{#if x.cause && x.state !== 'ok'}<Info text={x.cause} />{/if}{#if x.state === 'missing'}<small class="off" data-testid="wizard-right-off">{tk('wizard.rights.off.messages')}</small>{/if}{#if x.state === 'partial'}<small class="off">{t('wizard.rights.partialBelow')}</small>{/if}</span>
          <span class="e {x.state === 'ok' ? 'ok' : x.state === 'none' ? 'muted' : 'warn'}" data-testid="wizard-right-state">
            {x.state === 'ok' ? '✓' : x.state === 'missing' ? '✗' : x.state === 'partial' ? t('wizard.rights.partial', { have: String(x.have ?? 0), of: String(x.of ?? 0) }) : x.state === 'none' ? t('wizard.rights.none') : t('wizard.rights.unknown')}
          </span>
        </div>
      {:else}
        <div class="tu" class:ko={x.state === 'missing'} class:av={x.state === 'unknown'} data-testid="wizard-right" data-code={x.code} data-state={x.state}>
          <Icon name={icons[x.code]} size={22} />
          <span>{tk(`wizard.rights.${x.code}`)}{#if x.cause && x.state !== 'ok'}<Info text={x.cause} />{/if}{#if x.state === 'missing'}<small class="off" data-testid="wizard-right-off">{tk(`wizard.rights.off.${x.code}`)}</small>{/if}</span>
          <span class="e {x.state === 'ok' ? 'ok' : x.state === 'missing' ? 'bad' : 'warn'}" data-testid="wizard-right-state">{x.state === 'ok' ? '✓' : x.state === 'missing' ? '✗' : t('wizard.rights.unknown')}</span>
        </div>
      {/if}
    {/each}
  </div>
  {#each missing as x}
    {#if x.command}
      <details data-testid="wizard-right-howto">
        <summary>{t('wizard.rights.howTo')} · {x.code === 'messages' ? t('wizard.rights.messages.short') : tk(`wizard.rights.${x.code}`)}</summary>
        <pre>{x.command}</pre>
        <button onclick={() => copy(x.code, x.command ?? '')} data-testid="wizard-right-copy">{copied === x.code ? '✓' : t('wizard.copy')}</button>
      </details>
    {/if}
  {/each}
  {#if six.every((x) => x.state === 'ok')}<p class="ok" data-testid="wizard-rights-verdict">✓ {t(rightsVerdict(seventh?.state as MessagesState | undefined))}</p>{/if}
{/if}
<div class="row"><button onclick={test} disabled={testing} data-testid="wizard-rights-test">{testing ? t('wizard.addresses.testing') : t('wizard.rights.retest')}</button></div>

<style>
  .tuiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--s2); }
  .tu { display: flex; align-items: flex-start; gap: var(--s2); border: 1px solid var(--border-strong); border-radius: var(--r2); padding: var(--s2) var(--s3); font-weight: 500; }
  .tu.ko { border-color: var(--bad); }
  .tu.av { border-color: var(--warn); }
  .seventh { grid-column: 1 / -1; }
  .e { text-align: right; }
  .muted { color: var(--muted); }
  .off { display: block; font-weight: 400; color: var(--muted); font-size: var(--t2); }
  .e { margin-left: auto; font-weight: 600; }
  .warn { color: var(--warn-ink); }
  details { margin-top: var(--s3); }
  pre { white-space: pre-wrap; word-break: break-all; font-family: var(--mono, monospace); font-size: var(--t2); }
  .row { margin: var(--s3) 0; }
</style>
