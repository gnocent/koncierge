<script lang="ts">
  // Step "Security": how to connect (four blocks), the files on the server, the check of each file, then of each broker by rack.
  import { api, ApiError, type SecurityCheck, type BrokerLine } from '../../lib/api';
  import { fullDate } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { copyText } from '../../lib/clipboard';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import { racksSeen } from './racks.svelte';
  import { clusterBody, namesSecretFile, type SecurityForm, type SecurityMode } from './cluster';

  // brokers: the brokers joined out of those announced at the last test, for the summary of the step Name (null = not connected).
  let { addresses, form = $bindable(), connected = $bindable(false), brokers = $bindable(null) }: { addresses: string[]; form: SecurityForm; connected: boolean; brokers?: { n: number; total: number } | null } = $props();

  const modes: { mode: SecurityMode; icon: string }[] = [
    { mode: 'none', icon: 'pic-lock0' },
    { mode: 'tls', icon: 'pic-secu' },
    { mode: 'mtls', icon: 'pic-mtls' },
    { mode: 'sasl', icon: 'pic-sasl' },
  ];
  let result = $state<SecurityCheck | null>(null);
  let testing = $state(false);
  let failure = $state('');
  let badPassword = $state(false);
  let copied = $state(false);

  const needsPassword = $derived(namesSecretFile(form));
  const blocked = $derived(testing || (needsPassword && !form.password));
  const outside = $derived(result?.files.find((f) => f.state === 'outside_secrets_dir'));
  const fileFailed = $derived(result?.files.some((f) => f.state !== 'ok') ?? false);
  const racks = $derived.by(() => {
    const m = new Map<string, BrokerLine[]>();
    for (const b of result?.brokers ?? []) m.set(b.rack ?? '', [...(m.get(b.rack ?? '') ?? []), b]);
    return [...m];
  });
  const joined = $derived(result?.brokers?.filter((b) => b.state === 'ok').length ?? 0);

  $effect(() => {
    connected = result?.connection?.state === 'ok';
    brokers = connected && result?.brokers ? { n: joined, total: result.brokers.length } : null;
  });

  function reset() {
    result = null;
    failure = '';
    badPassword = false;
  }
  async function test() {
    reset();
    testing = true;
    try {
      result = await api.checkClusterSecurity(clusterBody(addresses, form), form.password);
      racksSeen.byId = Object.fromEntries((result.brokers ?? []).map((b) => [b.id, b.rack ?? '']));
    } catch (e) {
      if (e instanceof ApiError && e.code === 'current_password_invalid') badPassword = true;
      else failure = (e as Error).message;
    } finally {
      testing = false;
    }
  }
  // Why the connection failed, in the words of the broker lines (the server may say its kind; else it is read from the cause).
  function failKind(c: { kind?: string; cause?: string }): string {
    if (c.kind) return c.kind;
    const low = (c.cause ?? '').toLowerCase();
    if (/sasl|authenticat/.test(low)) return 'sasl';
    if (/tls|x509|certificate/.test(low)) return 'tls';
    if (/refused/.test(low)) return 'refused';
    if (/timeout|timed out|deadline/.test(low)) return 'timeout';
    return 'other';
  }
  const date = (d?: string) => (d ? fullDate(new Date(d).getTime()) : '');
  function cause(f: { state: string; cause?: string; expires?: string }): string {
    return f.state === 'expired' ? t('wizard.file.expired', { date: date(f.expires) }) : tk(`wizard.file.${f.state}`);
  }
</script>

<h2><Icon name="pic-secu" size={24} />{t('wizard.security.title')}</h2>
<p class="muted">{t('wizard.security.why')}</p>
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div oninput={reset} onchange={reset}>
  <div class="blocs" data-testid="wizard-security-modes">
    {#each modes as m}
      <button class="bloc" class:sel={form.mode === m.mode} aria-pressed={form.mode === m.mode} onclick={() => ((form.mode = m.mode), reset())} data-testid={`wizard-security-${m.mode}`}>
        <Icon name={m.icon} size={26} /><span>{tk(`wizard.mode.${m.mode}`)}<small>{tk(`wizard.mode.${m.mode}.sub`)}</small></span>
      </button>
    {/each}
  </div>
  {#if form.mode === 'sasl'}
    <div class="blocs three">
      {#each ['SCRAM-SHA-512', 'SCRAM-SHA-256', 'PLAIN'] as const as mech}
        <button class="bloc" class:sel={form.mechanism === mech} aria-pressed={form.mechanism === mech} onclick={() => ((form.mechanism = mech), reset())} data-testid={`wizard-security-mech-${mech}`}>{mech}</button>
      {/each}
    </div>
    <label class="champ"><span>{t('wizard.field.user')}</span><input bind:value={form.user} data-testid="wizard-security-user" /></label>
    <label class="champ"><span>{t('wizard.field.passwordFile')}<Info text={t('wizard.field.passwordFileHelp')} /></span><input bind:value={form.passwordFile} placeholder="/…/secrets/kafka.pwd" data-testid="wizard-security-passwordfile" /></label>
    <div class="champ"><span>{t('wizard.field.withTls')}</span>
      <span class="yn">
        <button class="bloc" class:sel={form.saslTls} onclick={() => ((form.saslTls = true), reset())} data-testid="wizard-security-sasl-tls-yes">{t('wizard.yes')}</button>
        <button class="bloc" class:sel={!form.saslTls} onclick={() => ((form.saslTls = false), reset())} data-testid="wizard-security-sasl-tls-no">{t('wizard.no')}</button>
      </span>
    </div>
  {/if}
  {#if form.mode === 'tls' || form.mode === 'mtls' || (form.mode === 'sasl' && form.saslTls)}
    <label class="champ"><span>{t('wizard.role.ca')}<Info text={t('wizard.field.pathHelp')} /></span><input bind:value={form.ca} placeholder="/…/secrets/ca.pem" data-testid="wizard-security-ca" /></label>
  {/if}
  {#if form.mode === 'mtls'}
    <label class="champ"><span>{t('wizard.role.certificate')}</span><input bind:value={form.cert} placeholder="/…/secrets/client.pem" data-testid="wizard-security-cert" /></label>
    <label class="champ"><span>{t('wizard.role.key')}</span><input bind:value={form.key} placeholder="/…/secrets/client.key" data-testid="wizard-security-key" /></label>
  {/if}
  {#if needsPassword}
    <label class="champ"><span>{t('wizard.field.password')}<Info text={t('wizard.field.passwordHelp')} /></span>
      <input type="password" autocomplete="off" class:err={badPassword} bind:value={form.password} placeholder={t('wizard.field.passwordPlaceholder')} data-testid="wizard-security-password" />
    </label>
    {#if badPassword}<p class="bad" data-testid="wizard-security-badpassword">{t('wizard.field.passwordWrong')}</p>{/if}
  {/if}
</div>
<div class="row"><button onclick={test} disabled={blocked} data-testid="wizard-security-test">{testing ? t('wizard.addresses.testing') : t('wizard.addresses.test')}</button></div>
{#if failure}<p class="bad" data-testid="wizard-failure">{failure}</p>{/if}

{#if result}
  <div class="lines" data-testid="wizard-security-result">
    {#each result.files as f}
      <div class="line" data-testid="wizard-file-line" data-state={f.state}>
        <div class={f.state === 'ok' ? 'ok' : 'bad'}>{f.state === 'ok' ? '✓' : '✗'} <b class="addr">{f.path}</b></div>
        {#if f.state === 'ok'}
          {#if f.subject || f.expires}<div class="sub" data-testid="wizard-file-detail">{f.subject ?? ''}{f.subject && f.expires ? ' · ' : ''}{f.expires ? t('wizard.file.until', { date: date(f.expires) }) : ''}</div>{/if}
        {:else}
          <div class="cause" data-testid="wizard-file-cause">{cause(f)}{#if f.cause}<Info text={f.cause} />{/if}</div>
        {/if}
      </div>
    {/each}
    {#if outside?.expected_dir}
      <div class="cause" data-testid="wizard-secrets-dir">{t('wizard.file.dir')} <code>{outside.expected_dir}</code>
        <button onclick={async () => (copied = await copyText(outside.expected_dir ?? ''))} data-testid="wizard-secrets-dir-copy">{copied ? '✓' : t('wizard.copy')}</button>
      </div>
    {/if}
    {#if fileFailed}
      <div class="msg" data-testid="wizard-security-verdict">{t('wizard.security.noBrokerTested')}</div>
    {:else if result.connection}
      {#if result.connection.state === 'ok'}
        <div class={joined === result.brokers?.length ? 'ok' : 'warn'} data-testid="wizard-security-verdict">
          {joined === result.brokers?.length ? '✓' : '⚠'} {tn('wizard.security.joined', joined, { total: result.brokers?.length ?? 0 })}<Info text={t('wizard.security.brokersHelp')} />
        </div>
      {:else}
        <div class="bad" data-testid="wizard-security-verdict">✗ {t('wizard.security.connFailed')}{#if result.connection.cause}<Info text={result.connection.cause} />{/if}</div>
        {#if failKind(result.connection) !== 'other'}<div class="cause" data-testid="wizard-connection-cause">{tk(`wizard.broker.${failKind(result.connection)}`)}</div>{/if}
      {/if}
    {/if}
    {#if racks.length}
      <div class="carte" data-testid="wizard-brokers">
        {#each racks as [rack, brokers]}
          <div class="rack" data-testid="wizard-rack"><small>{rack || t('wizard.security.noRack')}</small>
            {#each brokers as b}
              <div class="broker" class:ko={b.state !== 'ok'} data-testid="wizard-broker" data-state={b.state}>
                <Icon name="node" size={16} /><span class="addr">{b.id}</span><span class={b.state === 'ok' ? 'ok' : 'bad'}>{b.state === 'ok' ? '✓' : '✗'}</span>
                {#if b.state !== 'ok'}<div class="cause" data-testid="wizard-broker-cause">{b.address} · {tk(`wizard.broker.${b.kind ?? 'other'}`)}{#if b.cause}<Info text={b.cause} />{/if}</div>{/if}
              </div>
            {/each}
          </div>
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .blocs { display: grid; gap: var(--s2); grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); margin: var(--s3) 0; }
  .blocs.three { grid-template-columns: repeat(3, 1fr); }
  .bloc { display: flex; align-items: center; gap: var(--s2); text-align: left; border: 1.5px solid var(--border-strong); border-radius: var(--r2); padding: var(--s2) var(--s3); background: var(--surface); cursor: pointer; font-weight: 500; }
  .bloc small { display: block; font-weight: 400; color: var(--muted); font-size: var(--t2); }
  .bloc.sel { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-soft); }
  .champ { display: grid; grid-template-columns: 170px 1fr; gap: var(--s2); align-items: center; margin-bottom: var(--s2); }
  .champ span { color: var(--muted); }
  .champ input { font-family: var(--mono, monospace); }
  .champ input.err { border-color: var(--bad); }
  .yn { display: flex; gap: var(--s2); }
  .row { margin: var(--s3) 0; }
  .lines > div { padding: var(--s1) 0; }
  .addr { font-family: var(--mono, monospace); }
  .sub { margin-left: var(--s5); color: var(--muted); font-size: var(--t2); }
  .cause { margin-left: var(--s5); color: var(--bad); font-size: var(--t2); }
  .cause code { background: var(--surface-2, var(--border-strong)); border-radius: var(--r2); padding: var(--s1) var(--s2); }
  .warn { color: var(--warn-ink); }
  .carte { display: flex; gap: var(--s3); align-items: stretch; }
  .rack { flex: 1; border: 1px dashed var(--border-strong); border-radius: var(--r2); padding: var(--s2); background: linear-gradient(180deg, var(--surface), var(--surface-2, var(--surface))); }
  .rack small { display: block; color: var(--muted); margin-bottom: var(--s1); }
  .broker { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s1); padding: var(--s1) 0; }
  .broker.ko .cause { flex-basis: 100%; margin-left: var(--s4); }
</style>
