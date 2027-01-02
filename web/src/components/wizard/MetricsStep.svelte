<script lang="ts">
  // Step "Metrics" (optional): the agent of each broker (JMX or Jolokia), each broker ticked or crossed, the cause under the broker that fails.
  import { api, ApiError, type AgentLine, type FileLine } from '../../lib/api';
  import { untrack } from 'svelte';
  import { t, tk, tn } from '../../lib/i18n';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import CopyBlock from './CopyBlock.svelte';
  import OutsideFiles from './OutsideFiles.svelte';
  import { racksSeen } from './racks.svelte';
  import { clusterBody, namesSecretFile, portMissing, portOf, type MetricsForm, type SecurityForm } from './cluster';

  // read: the agents read at the last test, for the summary of the step Name (null = not tested).
  let { addresses, security = $bindable(), metrics = $bindable(), read = $bindable(null) }: { addresses: string[]; security: SecurityForm; metrics: MetricsForm; read?: { n: number; total: number } | null } = $props();

  const sources = [
    { source: 'prometheus', icon: 'pic-jmx' },
    { source: 'jolokia', icon: 'pic-jolo' },
  ] as const;
  let lines = $state<AgentLine[] | null>(null);
  let outside = $state<FileLine[] | null>(null);
  let testing = $state(false);
  let failure = $state('');
  // "Later" shows chosen only once the person clicked it: nothing is picked on arrival.
  let later = $state(false);

  const on = $derived(metrics.source !== 'none');
  // A file of secrets named in the metrics asks for the password too, unless the step Security already got it.
  const needsPassword = $derived(on && namesSecretFile(security, metrics));
  // The password typed at the step Security is kept: the field shows only when it is missing, or once the server said it is wrong.
  const hadPassword = untrack(() => security.password !== '');
  let wrongPassword = $state(false);
  const askPassword = $derived(needsPassword && (!hadPassword || wrongPassword));
  const good = $derived(lines?.filter((l) => l.state === 'ok').length ?? 0);
  // The agents grouped by the rack that Security saw for their broker.
  const racks = $derived.by(() => {
    const m = new Map<string, AgentLine[]>();
    for (const l of lines ?? []) {
      const r = racksSeen.byId[l.id] ?? '';
      m.set(r, [...(m.get(r) ?? []), l]);
    }
    return [...m];
  });
  // The lines of the install steps, to copy: the port typed, else the one of the tool.
  const jmxOpts = $derived(`KAFKA_OPTS=-javaagent:/opt/jmx_exporter/jmx_prometheus_javaagent.jar=${portOf(metrics.port) ?? 9404}:/opt/jmx_exporter/kafka.yml`);
  const joloOpts = $derived(`KAFKA_OPTS=-javaagent:/opt/jolokia/jolokia-agent.jar=port=${portOf(metrics.port) ?? 8778},host=0.0.0.0,policyLocation=file:///opt/jolokia/jolokia-access.xml`);
  const restrict = $derived(`<restrict>\n  <remote><host>${t('wizard.metrics.step.address')}</host></remote>\n  <commands><command>read</command></commands>\n</restrict>`);

  function pick(s: MetricsForm['source']) {
    metrics.source = metrics.source === s ? 'none' : s;
    later = false;
    lines = null;
    read = null;
  }
  async function test() {
    testing = true;
    failure = '';
    lines = null;
    read = null;
    outside = null;
    try {
      // A file out of the secrets folder gives {files} in place of the lines.
      const r = (await api.checkClusterMetrics(clusterBody(addresses, security, { metrics }), security.password)) as AgentLine[] | null | { files: FileLine[] };
      if (r && !Array.isArray(r)) outside = r.files;
      else lines = r ?? [];
      read = lines ? { n: lines.filter((l) => l.state === 'ok').length, total: lines.length } : null;
    } catch (e) {
      if (e instanceof ApiError && e.code === 'current_password_invalid') wrongPassword = true;
      failure = e instanceof ApiError && e.code === 'current_password_invalid' ? t('wizard.field.passwordWrong') : e instanceof ApiError && e.code === 'current_password_required' ? t('wizard.refused.current_password_required') : (e as Error).message;
    } finally {
      testing = false;
    }
  }
</script>

<h2><Icon name="pic-metr" size={24} />{t('wizard.metrics.title')}</h2>
<p class="muted">{t('wizard.metrics.why')}<Info text={t('wizard.metrics.help')} /></p>
<div class="blocs" data-testid="wizard-metrics-sources">
  {#each sources as s}
    <button class="bloc" class:sel={metrics.source === s.source} aria-pressed={metrics.source === s.source} onclick={() => pick(s.source)} data-testid={`wizard-metrics-${s.source}`}>
      <Icon name={s.icon} size={26} /><span>{tk(`wizard.metrics.${s.source}`)}<small>{tk(`wizard.metrics.${s.source}.sub`)}</small></span>
    </button>
  {/each}
  <button class="bloc" class:sel={later && !on} aria-pressed={later && !on} onclick={() => ((metrics.source = 'none'), (later = true), (lines = null), (outside = null), (read = null))} data-testid="wizard-metrics-later"><Icon name="pic-tard" size={26} /><span>{t('wizard.metrics.later')}</span></button>
</div>
{#if on}
  <label class="champ"><span>{t('wizard.metrics.port')}</span><input type="number" min="1" max="65535" bind:value={metrics.port} oninput={() => ((lines = null), (read = null))} data-testid="wizard-metrics-port" /></label>
  {#if `${metrics.port ?? ''}` !== '' && portMissing(metrics)}<p class="bad" data-testid="wizard-metrics-port-bad">{t('wizard.metrics.portBad')}</p>{/if}
  {#if askPassword}
    <label class="champ"><span>{t('wizard.field.password')}</span>
      <input type="password" autocomplete="off" bind:value={security.password} placeholder={t('wizard.field.passwordPlaceholder')} data-testid="wizard-metrics-password" /></label>
  {/if}
  <div class="row"><button onclick={test} disabled={testing || portOf(metrics.port) === null || (needsPassword && !security.password)} data-testid="wizard-metrics-test">{testing ? t('wizard.addresses.testing') : t('wizard.addresses.test')}</button></div>
{:else if later}
  <p class="warn" data-testid="wizard-metrics-skipped">⚠ {t('wizard.metrics.laterWhy')}</p>
{/if}
{#if failure}<p class="bad" data-testid="wizard-failure">{failure}</p>{/if}
{#if outside}<OutsideFiles files={outside} />{/if}
{#if lines}
  <div class="carte" data-testid="wizard-metrics-result">
    {#each racks as [rack, group]}
     <div class="rack" data-testid="wizard-agent-rack"><small>{rack || t('wizard.security.noRack')}</small>
      {#each group as l}
      <div class="broker" class:ko={l.state !== 'ok'} data-testid="wizard-agent" data-state={l.state}>
        <Icon name="node" size={16} /><span class="addr">{l.id}</span><span class={l.state === 'ok' ? 'ok' : 'bad'}>{l.state === 'ok' ? '✓' : '✗'}</span>
        {#if l.state !== 'ok'}<div class="cause" data-testid="wizard-agent-cause">{l.address} · {tk(`wizard.agent.${l.state}`)}{#if l.cause}<Info text={l.cause} />{/if}</div>{/if}
      </div>
      {/each}
     </div>
    {/each}
    {#if !lines.length}<p class="bad" data-testid="wizard-metrics-verdict">{t('wizard.metrics.none')}</p>
    {:else}<p class={good === lines.length ? 'ok' : 'warn'} data-testid="wizard-metrics-verdict">{good === lines.length ? '✓ ' : ''}{tn('wizard.metrics.read', good, { total: lines.length })}</p>{/if}
  </div>
{/if}

{#if metrics.source === 'prometheus'}
  <details class="install" data-testid="wizard-metrics-install">
    <summary>{t('wizard.metrics.install')}</summary>
    <p class="muted">{t('wizard.metrics.step.jmx1')}</p>
    <CopyBlock text={'/opt/jmx_exporter/jmx_prometheus_javaagent.jar\n/opt/jmx_exporter/kafka.yml'} testid="wizard-metrics-install-files" />
    <p class="muted">{t('wizard.metrics.step.jmx2')}</p>
    <CopyBlock text={jmxOpts} testid="wizard-metrics-install-opts" />
    <p class="muted">{t('wizard.metrics.step.jmx3')}</p>
  </details>
{:else if metrics.source === 'jolokia'}
  <details class="install" data-testid="wizard-metrics-install-jolokia">
    <summary>{t('wizard.metrics.installJolokia')}</summary>
    <p class="muted">{t('wizard.metrics.step.jolo1')}</p>
    <CopyBlock text="/opt/jolokia/jolokia-agent.jar" testid="wizard-jolokia-agent" />
    <p class="muted">{t('wizard.metrics.step.jolo2')} <b class="warn">{t('wizard.metrics.step.jolo2warn')}</b></p>
    <CopyBlock text={restrict} testid="wizard-jolokia-restrict" />
    <p class="muted">{t('wizard.metrics.step.jolo3')}</p>
    <CopyBlock text={joloOpts} testid="wizard-jolokia-opts" />
    <p class="muted">{t('wizard.metrics.step.jolo4')}</p>
  </details>
{/if}

<style>
  .blocs { display: grid; gap: var(--s2); grid-template-columns: repeat(3, 1fr); margin: var(--s3) 0; }
  .bloc { display: flex; align-items: center; gap: var(--s2); text-align: left; border: 1.5px solid var(--border-strong); border-radius: var(--r2); padding: var(--s2) var(--s3); background: var(--surface); cursor: pointer; font-weight: 500; }
  .bloc small { display: block; font-weight: 400; color: var(--muted); font-size: var(--t2); }
  .bloc.sel { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-soft); }
  .champ { display: grid; grid-template-columns: 170px minmax(120px, 280px); gap: var(--s2); align-items: center; margin-bottom: var(--s2); }
  .champ span { color: var(--muted); }
  .row { margin: var(--s3) 0; }
  .addr { font-family: var(--mono, monospace); }
  .warn { color: var(--warn-ink); }
  .carte { display: flex; flex-wrap: wrap; gap: var(--s3); align-items: stretch; }
  .rack { flex: 1; min-width: 160px; border: 1px dashed var(--border-strong); border-radius: var(--r2); padding: var(--s2); background: linear-gradient(180deg, var(--surface), var(--surface-2, var(--surface))); }
  .rack small { display: block; color: var(--muted); margin-bottom: var(--s1); }
  .install { border: 1px solid var(--border-strong); border-radius: var(--r2); padding: var(--s2) var(--s3); margin: var(--s3) 0; }
  .install summary { cursor: pointer; font-weight: 600; }
  .install p { margin: var(--s1) 0; }
  .muted { color: var(--muted); }
  .broker { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s1); }
  .broker .cause { flex-basis: 100%; margin-left: var(--s4); color: var(--bad); font-size: var(--t2); }
  .carte p { flex-basis: 100%; margin: 0; }
</style>
