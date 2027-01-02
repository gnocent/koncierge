<script lang="ts">
  // The assistant "Add a cluster": a full-screen page with a rail of five steps.
  import { api, type AddressLine } from '../lib/api';
  import { href } from '../lib/router.svelte';
  import { t, tk } from '../lib/i18n';
  import Icon from '../components/Icon.svelte';
  import Info from '../components/Info.svelte';
  import SecurityStep from '../components/wizard/SecurityStep.svelte';
  import RightsStep from '../components/wizard/RightsStep.svelte';
  import MetricsStep from '../components/wizard/MetricsStep.svelte';
  import NameStep from '../components/wizard/NameStep.svelte';
  import ClusterAdded from '../components/wizard/ClusterAdded.svelte';
  import { fromCluster, newMetricsForm, newSecurityForm, portMissing, type Outcomes } from '../components/wizard/cluster';
  
  const steps = ['addresses', 'security', 'rights', 'metrics', 'name'] as const;
  const pictures = { addresses: 'adr', security: 'secu', rights: 'droits', metrics: 'metr', name: 'nom' } as const;
  let step = $state<(typeof steps)[number]>('addresses');
  let addresses = $state<string[]>([]);
  let draft = $state('');
  let lines = $state<AddressLine[] | null>(null);
  let testing = $state(false);
  let failure = $state('');
  let security = $state(newSecurityForm());
  let connected = $state(false);
  let metrics = $state(newMetricsForm());
  let name = $state('');
  let environment = $state('');
  let principal = $state('');
  let sim = $state('');
  let ignored = $state<string[]>([]);
  // What the steps proved, for the summary of the last one; emptied below when the addresses or the security change.
  const noOutcomes = (): Outcomes => ({ rightsMissing: null, rightsUnproved: null, messages: null, metricsRead: null, brokers: null });
  let outcomes = $state<Outcomes>(noOutcomes());
  let added = $state<{ id: string; restart: boolean } | null>(null);

  // The link of the tool add_cluster (#c=…) fills the forms and replays the check of the addresses; the password is asked at the summary.
  const prefill = fromCluster(location.hash.slice(1));
  if (prefill) {
    addresses = prefill.addresses;
    security = prefill.security;
    metrics = prefill.metrics;
    name = prefill.name;
    environment = prefill.environment;
    principal = prefill.principal;
    sim = prefill.sim;
    ignored = prefill.ignored;
    // A simulated cluster has no address to test: the assistant opens on its last step.
    if (prefill.sim) step = 'name';
    else queueMicrotask(test);
  }

  // A result proved for other addresses or another security says nothing about these (the password is not part of the connection).
  const proofKey = $derived(JSON.stringify([addresses, { ...security, password: '' }]));
  $effect(() => {
    proofKey;
    outcomes = noOutcomes();
  });

  const lineOf = (a: string) => lines?.find((l) => l.address === a);
  const okCount = $derived(lines?.filter((l) => l.state === 'ok').length ?? 0);

  function add() {
    const a = draft.trim();
    if (a && !addresses.includes(a)) addresses.push(a);
    draft = '';
    lines = null;
  }
  function remove(a: string) {
    addresses = addresses.filter((x) => x !== a);
    lines = null;
  }
  async function test() {
    add();
    if (!addresses.length) return;
    testing = true;
    failure = '';
    try {
      lines = await api.checkClusterAddresses(addresses);
    } catch (e) {
      failure = (e as Error).message;
    } finally {
      testing = false;
    }
  }
</script>

{#if added}
  <div class="page"><ClusterAdded id={added.id} restart={added.restart} /></div>
{:else}
<div class="page" data-testid="wizard-page">
  <div class="rail" data-testid="wizard-rail">
    {#each steps as s, i}
      <span class:here={s === step} class:done={i < steps.indexOf(step)} class:later={i > steps.indexOf(step)} title={tk(`wizard.step.${s}`)} data-testid={`wizard-step-${s}`}>
        <Icon name={`pic-${pictures[s]}`} size={20} /><b>{tk(`wizard.step.${s}`)}</b>
      </span>
    {/each}
  </div>
  <h1>{t('wizard.title')}</h1>
  {#if ignored.length}<p class="warn" data-testid="wizard-ignored">⚠ {t('wizard.ignored', { list: ignored.join(', ') })}</p>{/if}
  {#if step === 'addresses'}
    <h2><Icon name="pic-adr" size={24} />{t('wizard.addresses.title')}</h2>
    <p class="muted">
      {t('wizard.addresses.why')}<Info text={t('wizard.addresses.help')} />
    </p>
    <div class="chips">
      {#each addresses as a}
        {@const l = lineOf(a)}
        <span class="chip" class:ko={l && l.state !== 'ok'} title={a} data-testid="wizard-address">
          <span class="txt">{a}</span>
          {#if l}<span class={l.state === 'ok' ? 'ok' : 'bad'}>{l.state === 'ok' ? '✓' : '✗'}</span>{/if}
          <button class="x" aria-label={t('wizard.addresses.remove', { address: a })} onclick={() => remove(a)} data-testid="wizard-address-remove">×</button>
        </span>
      {/each}
      <input
        bind:value={draft}
        placeholder={t('wizard.addresses.placeholder')}
        onkeydown={(e) => e.key === 'Enter' && (e.preventDefault(), add())}
        data-testid="wizard-address-input"
      />
      <button onclick={add} disabled={!draft.trim()} data-testid="wizard-address-add">{t('wizard.addresses.add')}</button>
      <button onclick={test} disabled={testing || (!addresses.length && !draft.trim())} data-testid="wizard-addresses-test">
        {testing ? t('wizard.addresses.testing') : t('wizard.addresses.test')}
      </button>
    </div>
    {#if failure}<p class="bad" data-testid="wizard-failure">{failure}</p>{/if}
    {#if lines}
      <div class="lines" data-testid="wizard-addresses-result">
        {#each lines as l}
          <div class="line" data-testid="wizard-address-line" data-state={l.state}>
            <div class={l.state === 'ok' ? 'ok' : 'bad'}>
              {l.state === 'ok' ? '✓' : '✗'} <b class="addr">{l.address}</b>
            </div>
            {#if l.state !== 'ok'}
              <div class="cause" data-testid="wizard-address-cause">
                {tk(`wizard.state.${l.state}`)}{#if l.cause}<Info text={`${l.cause}. ${t('wizard.cause.help')}`} />{/if}
              </div>
            {/if}
          </div>
        {/each}
        {#if okCount === lines.length}
          <div class="ok" data-testid="wizard-addresses-verdict">✓ {t('wizard.addresses.allOk')}</div>
        {:else if okCount > 0}
          <div data-testid="wizard-addresses-verdict">{t('wizard.addresses.someOk')}</div>
        {:else}
          <div class="bad" data-testid="wizard-addresses-verdict">{t('wizard.addresses.noneOk')}</div>
        {/if}
      </div>
    {/if}
  {:else if step === 'security'}
    <SecurityStep {addresses} bind:form={security} bind:connected bind:brokers={outcomes.brokers} />
  {:else if step === 'rights'}
    <RightsStep {addresses} form={security} bind:missingCount={outcomes.rightsMissing} bind:unprovedCount={outcomes.rightsUnproved} bind:messages={outcomes.messages} />
  {:else if step === 'metrics'}
    <MetricsStep {addresses} bind:security bind:metrics bind:read={outcomes.metricsRead} />
  {:else}
    <NameStep {addresses} bind:security {metrics} bind:name bind:environment {principal} {sim} {connected} {outcomes} reachable={lines ? okCount : null} goto={(s) => (step = s)} onadded={(r) => (added = r)} />
  {/if}
  <div class="foot">
    <a href={href('/settings')} data-testid="wizard-quit">{t('wizard.quit')}</a>
    <span class="grow"></span>
    {#if step !== 'addresses'}<button onclick={() => (step = steps[steps.indexOf(step) - 1])} data-testid="wizard-prev">{t('wizard.prev')}</button>{/if}
    {#if step === 'metrics' && metrics.source !== 'none'}<button onclick={() => ((metrics.source = 'none'), (step = 'name'))} data-testid="wizard-metrics-skip">{t('wizard.skip')}</button>{/if}
    {#if step !== 'name'}<button class="primary" disabled={step === 'addresses' ? okCount === 0 : step === 'security' ? !connected : step === 'metrics' ? portMissing(metrics) : false} onclick={() => (step = steps[steps.indexOf(step) + 1])} data-testid="wizard-next">{step === 'metrics' && metrics.source === 'none' ? t('wizard.skip') : t('wizard.next')}</button>{/if}
  </div>
</div>
{/if}

<style>
  .page { max-width: 760px; margin: var(--s5) auto; padding: var(--s4) var(--s5); background: var(--surface); border: 1px solid var(--border-strong); border-radius: var(--r2); }
  .rail { display: flex; gap: var(--s2); margin-bottom: var(--s5); }
  .rail span { flex: 1; display: flex; align-items: center; gap: var(--s1); font-size: var(--t2); color: var(--muted); padding-bottom: var(--s2); border-bottom: 3px solid var(--border-strong); }
  .rail b { font-weight: inherit; }
  .rail .later :global(svg) { opacity: 0.45; }
  .rail .done { color: var(--ok-ink); border-color: var(--ok); }
  .rail .here { color: var(--accent); border-color: var(--accent); font-weight: 600; }
  .chips { display: flex; flex-wrap: wrap; gap: var(--s2); align-items: center; }
  .chip { display: inline-flex; align-items: center; gap: var(--s2); max-width: 330px; border: 1px solid var(--border-strong); border-radius: var(--r2); padding: var(--s1) var(--s3); font-family: var(--mono, monospace); font-size: var(--t2); }
  .chip.ko { border-color: var(--bad); }
  .txt { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .x { border: 0; background: none; cursor: pointer; padding: 0; }
  .lines { margin-top: var(--s3); }
  .lines > div { padding: var(--s1) 0; }
  h2 { display: flex; align-items: center; gap: var(--s2); }
  .addr { font-family: var(--mono, monospace); }
  .cause { margin-left: var(--s5); color: var(--bad); font-size: var(--t2); }
  .foot { display: flex; align-items: center; gap: var(--s3); margin-top: var(--s5); padding-top: var(--s3); border-top: 1px solid var(--border-strong); }
  .grow { flex: 1; }
  .warn { color: var(--warn-ink); }
  /* On a phone, only the step one is at says its name. */
  @media (max-width: 700px) {
    .page { margin: var(--s3) var(--s2); padding: var(--s3); }
    .rail span:not(.here) { flex: none; }
    .rail span:not(.here) b { display: none; }
  }
</style>
