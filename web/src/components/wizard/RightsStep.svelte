<script lang="ts">
  // Step "Rights": what Koncierge can read, tile by tile; for a missing right, the kafka-acls line that grants it.
  import { api, ApiError, type FileLine, type RightTile } from '../../lib/api';
  import { t, tk } from '../../lib/i18n';
  import { copyText } from '../../lib/clipboard';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import OutsideFiles from './OutsideFiles.svelte';
  import { clusterBody, type SecurityForm } from './cluster';

  // missingCount: the rights still missing at the last test, for the summary of the step Name (null = not tested).
  let { addresses, form, missingCount = $bindable(null), unprovedCount = $bindable(null) }: { addresses: string[]; form: SecurityForm; missingCount?: number | null; unprovedCount?: number | null } = $props();

  const icons: Record<RightTile['code'], string> = { topics: 'pic-topic', groups: 'pic-groupe', broker_configs: 'pic-conf', topic_configs: 'pic-conf', acls: 'pic-acl', log_dirs: 'pic-quota' };
  let tiles = $state<RightTile[] | null>(null);
  let outside = $state<FileLine[] | null>(null);
  let testing = $state(false);
  let failure = $state('');
  let copied = $state('');

  const missing = $derived(tiles?.filter((x) => x.state === 'missing') ?? []);

  async function test() {
    testing = true;
    failure = '';
    outside = null;
    missingCount = null;
    unprovedCount = null;
    try {
      // A file out of the secrets folder gives {files} in place of the tiles.
      const r = (await api.checkClusterRights(clusterBody(addresses, form), form.password)) as RightTile[] | { files: FileLine[] };
      if (Array.isArray(r)) tiles = r;
      else ((tiles = null), (outside = r.files));
      missingCount = Array.isArray(r) ? r.filter((x) => x.state === 'missing').length : null;
      unprovedCount = Array.isArray(r) ? r.filter((x) => x.state === 'unknown').length : null;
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
      <div class="tu" class:ko={x.state === 'missing'} class:av={x.state === 'unknown'} data-testid="wizard-right" data-code={x.code} data-state={x.state}>
        <Icon name={icons[x.code]} size={22} />
        <span>{tk(`wizard.rights.${x.code}`)}{#if x.cause && x.state !== 'ok'}<Info text={x.cause} />{/if}{#if x.state === 'missing'}<small class="off" data-testid="wizard-right-off">{tk(`wizard.rights.off.${x.code}`)}</small>{/if}</span>
        <span class="e {x.state === 'ok' ? 'ok' : x.state === 'missing' ? 'bad' : 'warn'}" data-testid="wizard-right-state">{x.state === 'ok' ? '✓' : x.state === 'missing' ? '✗' : t('wizard.rights.unknown')}</span>
      </div>
    {/each}
  </div>
  {#each missing as x}
    {#if x.command}
      <details data-testid="wizard-right-howto">
        <summary>{t('wizard.rights.howTo')} · {tk(`wizard.rights.${x.code}`)}</summary>
        <pre>{x.command}</pre>
        <button onclick={() => copy(x.code, x.command ?? '')} data-testid="wizard-right-copy">{copied === x.code ? '✓' : t('wizard.copy')}</button>
      </details>
    {/if}
  {/each}
  {#if tiles.every((x) => x.state === 'ok')}<p class="ok" data-testid="wizard-rights-verdict">✓ {t('wizard.rights.allOk')}</p>{/if}
{/if}
<div class="row"><button onclick={test} disabled={testing} data-testid="wizard-rights-test">{testing ? t('wizard.addresses.testing') : t('wizard.rights.retest')}</button></div>

<style>
  .tuiles { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--s2); }
  .tu { display: flex; align-items: flex-start; gap: var(--s2); border: 1px solid var(--line); border-radius: var(--r2); padding: var(--s2) var(--s3); font-weight: 500; }
  .tu.ko { border-color: var(--bad); }
  .tu.av { border-color: var(--warn); }
  .off { display: block; font-weight: 400; color: var(--muted); font-size: var(--t2); }
  .e { margin-left: auto; font-weight: 600; }
  .warn { color: var(--warn-ink); }
  details { margin-top: var(--s3); }
  pre { white-space: pre-wrap; word-break: break-all; font-family: var(--mono, monospace); font-size: var(--t2); }
  .row { margin: var(--s3) 0; }
</style>
