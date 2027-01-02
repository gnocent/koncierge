<script lang="ts">
  // Step "Rights": what Koncierge can read, tile by tile; for a missing right, the kafka-acls line that grants it.
  import { api, ApiError, type FileLine, type RightTile } from '../../lib/api';
  import { t, tk, tn } from '../../lib/i18n';
  import { closesOthers } from '../../lib/rights';
  import CurveIcon from '../CurveIcon.svelte';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import CopyBlock from './CopyBlock.svelte';
  import OutsideFiles from './OutsideFiles.svelte';
  import { clusterBody, rightsVerdict, type MessagesState, type SecurityForm } from './cluster';

  // missingCount: the rights still missing at the last test, for the summary of the step Name (null = not tested).
  let { addresses, form, missingCount = $bindable(null), unprovedCount = $bindable(null), messages = $bindable(null) }: { addresses: string[]; form: SecurityForm; missingCount?: number | null; unprovedCount?: number | null; messages?: MessagesState | null } = $props();

  const icons: Record<Exclude<RightTile['code'], 'messages'>, string> = { topics: 'pic-topic', groups: 'pic-groupe', broker_configs: 'pic-conf', topic_configs: 'pic-conf', acls: 'pic-acl', log_dirs: 'pic-quota' };
  let tiles = $state<RightTile[] | null>(null);
  let outside = $state<FileLine[] | null>(null);
  let testing = $state(false);
  let failure = $state('');

  // The six first rights count; the seventh, the messages, is optional: it has its own sentence and never holds the add back.
  const six = $derived(tiles?.filter((x) => x.code !== 'messages') ?? []);
  const seventh = $derived(tiles?.find((x) => x.code === 'messages'));
  // One block for the rights of the six that are missing, and for those not proved that have a command (the account sees nothing: an empty list, not a
  // refusal), in the order of the tiles. The same line once (ACL and sizes on disk ask for the same), the messages apart.
  const missing = $derived(six.filter((x) => x.state === 'missing'));
  const unproved = $derived(six.filter((x) => x.state === 'unknown' && !!x.command));
  const crossed = $derived(six.filter((x) => (x.state === 'missing' || x.state === 'unknown') && !!x.command));
  const lines = $derived(crossed.map((x) => x.command as string));
  const grants = $derived([...new Set(lines)].join('\n'));
  const shared = $derived(new Set(lines).size < lines.length);
  const title = $derived(unproved.length === 0 ? tn('wizard.rights.grant', missing.length) : missing.length === 0 ? tn('wizard.rights.grant.unproved', unproved.length) : tn('wizard.rights.grant.mixed', unproved.length, { total: missing.length + unproved.length }));
  const readMessages = $derived(seventh && (seventh.state === 'missing' || seventh.state === 'partial' || (seventh.state === 'none' && !!grants)) ? (seventh.command ?? '') : '');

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
  {#if grants || readMessages}
    <details class="fold" data-testid="wizard-right-howto">
      <summary>{grants ? title : t('wizard.rights.grant.messages')}</summary>
      {#if closesOthers(`${grants}\n${readMessages}`)}<p class="warn" data-testid="wizard-right-closes-note">{t('wizard.rights.closes')}</p>{/if}
      {#if grants}
        <p class="muted">{t('wizard.rights.asAdmin')}</p>
        <CopyBlock text={grants} testid="wizard-right-commands" />
        {#if unproved.length}<p class="muted" data-testid="wizard-right-unproved-note">{t('wizard.rights.unprovedNote')}</p>{/if}
        {#if shared}<p class="muted" data-testid="wizard-right-shared-note">{t('wizard.rights.sameRight')}</p>{/if}
      {/if}
      {#if readMessages}
        <p class="muted">{grants ? t('wizard.rights.apart') : t('wizard.rights.asAdmin')}</p>
        <CopyBlock text={readMessages} testid="wizard-right-messages-command" />
      {/if}
      <p class="muted">{t('wizard.cmd.account.admin')}</p>
      {#if form.mode === 'mtls'}<p class="muted" data-testid="wizard-right-mapped">{t('wizard.rights.mapped')}</p>{/if}
    </details>
  {/if}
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
  .fold { border: 1px solid var(--border-strong); border-radius: var(--r2); padding: var(--s2) var(--s3); margin: var(--s3) 0; }
  .fold summary { cursor: pointer; font-weight: 600; }
  .fold p { margin: var(--s1) 0; }
  .row { margin: var(--s3) 0; }
</style>
