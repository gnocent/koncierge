<script lang="ts">
  // Step "Name" and summary: the name (the id drawn from it, shown), what the add weakens (each one confirmed), then the add itself.
  import { api, ApiError, type AddPlan } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { t, tk, tn } from '../../lib/i18n';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import { clusterBody, idOf, rightsVerdict, secretFiles, type MetricsForm, type Outcomes, type SecurityForm } from './cluster';
  import { refusal } from './refusal';

  let { addresses, security = $bindable(), metrics, name = $bindable(), environment = $bindable(''), principal = '', sim = '', connected = false, reachable = null, outcomes = { rightsMissing: null, rightsUnproved: null, messages: null, metricsRead: null, brokers: null }, goto, onadded }: {
    addresses: string[]; security: SecurityForm; metrics: MetricsForm; name: string; environment?: string; principal?: string; sim?: string; connected?: boolean;
    /** The addresses that answered at the last test (null = not tested). */
    reachable?: number | null;
    /** What the steps Rights and Metrics saw; null while they have not said. */
    outcomes?: Outcomes; goto: (step: 'addresses' | 'security' | 'rights' | 'metrics') => void; onadded: (r: { id: string; restart: boolean }) => void;
  } = $props();
  const ENVS = ['production', 'preproduction', 'qualification', 'development'] as const;
  const ENV_ICON = { production: 'pic-prod', preproduction: 'pic-preprod', qualification: 'pic-recette', development: 'pic-dev' } as const;

  let plan = $state<AddPlan | null>(null);
  let consent = $state(false);
  let adding = $state(false);
  let failure = $state('');
  let badPassword = $state(false);

  const id = $derived(idOf(name));
  const taken = $derived(id !== '' && clusters.list.some((c) => c.id === id));
  const body = $derived(clusterBody(addresses, security, { name, metrics, environment, principal, sim }));
  const weaker = $derived(plan?.weaker ?? []);
  // One sentence from what the assistant knows, which confirms every weakening of the plan; a kind that is not a secret going somewhere gets a line of its own.
  const SECRET_KINDS = ['address_new_with_secret', 'address_changed_with_secret', 'transport_weakened_with_secret', 'secret_file_new', 'secret_file_moved'];
  const others = $derived([...new Set(weaker.filter((w) => !SECRET_KINDS.includes(w.kind)).map((w) => w.kind))]);
  const files = $derived(secretFiles(security, metrics));
  const consentText = $derived(files.length ? t('wizard.weaker.consent', { files: files.join(', '), addresses: addresses.join(', ') }) : t('wizard.weaker.consentNoFile', { addresses: addresses.join(', ') }));
  const needsPassword = $derived(plan?.needs_password ?? false);
  const ready = $derived(!!plan && !taken && id !== '' && (weaker.length === 0 || consent) && (!needsPassword || security.password !== '') && !adding);

  $effect(() => {
    if (!clusters.loaded) clusters.load();
  });
  // The summary is asked again when the name changes (the id drawn can change with it); nothing is written.
  // Only the answer to the last ask counts: an older one must not replace the id shown.
  let asked = 0;
  $effect(() => {
    const b = body;
    const n = ++asked;
    plan = null;
    failure = '';
    if (!idOf(name)) return;
    api.planCluster(b).then(
      (p) => n === asked && (plan = p),
      (e) => n === asked && (failure = e instanceof ApiError ? refusal(e) : (e as Error).message),
    );
  });

  type Line = { step: 'addresses' | 'security' | 'rights' | 'metrics'; icon: string; text: string; state: 'ok' | 'warn' };
  const lines = $derived<Line[]>([
    {
      step: 'addresses', icon: 'pic-adr',
      text: sim ? t('wizard.recap.sim') : reachable === null ? addresses.join(', ') : reachable === addresses.length ? tn('wizard.recap.reachable', reachable) : tn('wizard.recap.reachableSome', reachable, { total: addresses.length }),
      state: sim || (reachable !== null && reachable > 0) ? 'ok' : 'warn',
    },
    {
      step: 'security', icon: 'pic-secu',
      text: tk(`wizard.mode.${security.mode}`) + (outcomes.brokers ? ' · ' + tn('wizard.recap.brokers', outcomes.brokers.n, { total: outcomes.brokers.total }) : sim || connected ? '' : ' · ' + t('wizard.recap.unchecked')),
      state: sim || (connected && !!outcomes.brokers && outcomes.brokers.n === outcomes.brokers.total) ? 'ok' : 'warn',
    },
    {
      step: 'rights', icon: 'pic-droits',
      text: sim ? t('wizard.recap.sim') : outcomes.rightsMissing === null ? t('wizard.recap.unchecked') : rightsText(outcomes),
      state: sim || (outcomes.rightsMissing === 0 && outcomes.rightsUnproved === 0) ? 'ok' : 'warn',
    },
    {
      step: 'metrics', icon: 'pic-metr',
      text: metrics.source === 'none' ? t('wizard.metrics.skipped') : `${tk(`wizard.metrics.${metrics.source}`)} · ${metrics.port}${outcomes.metricsRead ? ' · ' + tn('wizard.metrics.read', outcomes.metricsRead.n, { total: outcomes.metricsRead.total }) : ''}`,
      state: metrics.source === 'none' || metrics.sim || (outcomes.metricsRead !== null && outcomes.metricsRead.total > 0 && outcomes.metricsRead.n === outcomes.metricsRead.total) ? 'ok' : 'warn',
    },
  ]);
  function rightsText(o: Outcomes): string {
    const parts = [];
    if (o.rightsMissing) parts.push(tn('wizard.recap.missing', o.rightsMissing));
    if (o.rightsUnproved) parts.push(tn('wizard.recap.unproved', o.rightsUnproved));
    return parts.length ? parts.join(' · ') : t(rightsVerdict(o.messages));
  }

  async function add() {
    adding = true;
    failure = '';
    badPassword = false;
    try {
      onadded(await api.addCluster(body, { confirmed: weaker, current_password: security.password }));
    } catch (e) {
      if (e instanceof ApiError && e.code === 'current_password_invalid') badPassword = true;
      else failure = e instanceof ApiError ? refusal(e) : (e as Error).message;
    } finally {
      adding = false;
    }
  }
</script>

<h2><Icon name="pic-nom" size={24} />{t('wizard.name.title')}</h2>
<p class="muted">{t('wizard.name.why')}</p>
<label class="champ"><span>{t('wizard.name.label')}</span><input class:err={taken} bind:value={name} placeholder="Prod Paris" data-testid="wizard-name" /></label>
{#if taken}<p class="bad cause" data-testid="wizard-name-taken">{t('wizard.name.taken', { id })}</p>
{:else if id}<p class="muted" data-testid="wizard-name-id">{t('wizard.name.id')} <code>{plan?.id ?? id}</code></p>{/if}
<div class="champ"><span>{t('wizard.env.label')}<Info text={t('wizard.env.help')} /></span>
  <div class="blocs" data-testid="wizard-env">
    {#each ENVS as e}
      <button class="bloc" class:sel={environment === e} aria-pressed={environment === e} onclick={() => (environment = environment === e ? '' : e)} data-testid={`wizard-env-${e}`}><Icon name={ENV_ICON[e]} size={16} />{tk(`wizard.env.${e}`)}</button>
    {/each}
  </div>
</div>

{#if plan}
  <ul class="recap" data-testid="wizard-recap">
    {#each lines as l}
      <li data-testid="wizard-recap-line" data-step={l.step} data-state={l.state}>
        <Icon name={l.icon} size={18} /><span class="k">{tk(`wizard.step.${l.step}`)}</span><span class="v">{l.text}</span>
        {#if l.state === 'warn'}<button class="link" onclick={() => goto(l.step)} data-testid="wizard-recap-fix">{t('wizard.recap.fix')}</button>{/if}
        <span class={l.state === 'ok' ? 'ok st' : 'warn st'}>{l.state === 'ok' ? '✓' : '⚠'}</span>
      </li>
    {/each}
  </ul>
{#if weaker.length}
    <label class="weak" data-testid="wizard-weaker">
      <input type="checkbox" bind:checked={consent} data-testid="wizard-weaker-confirm" />
      <span>⚠ {#if weaker.some((w) => SECRET_KINDS.includes(w.kind))}{consentText}{/if}{#each others as k}{' '}{tk(`settings.weaker.${k}`, {}, t('wizard.weaker.other')).replace(/\s*:$/, '')}.{/each}</span>
    </label>
  {/if}
  {#if needsPassword}
    <label class="champ"><span>{t('wizard.field.password')}</span>
      <input type="password" autocomplete="off" class:err={badPassword} bind:value={security.password} placeholder={t('wizard.field.passwordPlaceholder')} data-testid="wizard-recap-password" /></label>
    {#if badPassword}<p class="bad cause" data-testid="wizard-recap-badpassword">{t('wizard.field.passwordWrong')}</p>{/if}
  {/if}
{/if}
{#if failure}<p class="bad" data-testid="wizard-failure">{failure}</p>{/if}
<div class="row"><button class="primary" disabled={!ready} onclick={add} data-testid="wizard-add">{adding ? t('wizard.addresses.testing') : t('wizard.name.add')}</button></div>

<style>
  .champ { display: grid; grid-template-columns: 170px 1fr; gap: var(--s2); align-items: center; margin-bottom: var(--s2); }
  .champ span { color: var(--muted); }
  .champ input.err { border-color: var(--bad); }
  .cause { margin-left: var(--s5); font-size: var(--t2); }
  .recap { list-style: none; padding: 0; margin: var(--s3) 0; display: grid; gap: var(--s1); }
  .recap li { display: flex; align-items: center; gap: var(--s2); }
  .recap .k { min-width: 90px; color: var(--muted); }
  .recap .st { margin-left: auto; }
  .recap .ok { color: var(--ok); }
  .recap .warn { color: var(--warn); }
  .link { border: 0; background: none; color: var(--accent); cursor: pointer; padding: 0; text-decoration: underline; }
  .blocs { display: grid; gap: var(--s2); grid-template-columns: repeat(4, 1fr); }
  .bloc { display: flex; align-items: center; gap: var(--s2); border: 1.5px solid var(--border-strong); border-radius: var(--r2); padding: var(--s1) var(--s2); background: var(--surface); cursor: pointer; font-weight: 500; }
  .bloc.sel { border-color: var(--accent); box-shadow: 0 0 0 2px var(--accent-soft); }
  .weak { display: flex; gap: var(--s2); align-items: center; color: var(--warn-ink); margin-bottom: var(--s1); }
  .row { margin: var(--s3) 0; }
</style>
