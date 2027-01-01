<script lang="ts">
  // A new connector: the Connect cluster (when there are several), the plugin among those it
  // has (source or sink, then blocks that a filter narrows), the name, the settings that the
  // plugin defines (those it requires first, a secret in a masked field) and, for what no field
  // says, a JSON object. The preview is the validation by the plugin itself: its error for a
  // setting stands beside the setting, and the connector cannot be created while one stands.
  // The fields win over the JSON for a key that both give.
  import { untrack } from 'svelte';
  import { errorText } from '../lib/actions';
  import { api, type ActionBody, type ActionPlan, type ActionResult, type ConnectField, type ConnectPlugin } from '../lib/api';
  import { parseSettings, settingErrors } from '../lib/connectSettings';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import ManagedLine from './connect/ManagedLine.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';

  let {
    cluster,
    connects,
    connect: first,
    managed,
    onclose,
    ondone,
  }: {
    cluster: string;
    /** The Connect clusters that answer. */
    connects: string[];
    /** The one chosen to start with. */
    connect: string;
    /** What the configuration says of who drives the connectors of a Connect cluster; empty: it does not say. */
    managed?: (connect: string) => string | undefined;
    onclose: () => void;
    ondone?: (result?: ActionResult, plan?: ActionPlan) => void;
  } = $props();

  // What a name of connector takes, as the server checks it.
  const NAME = /^[a-zA-Z0-9._-]{1,255}$/;
  // Set by the name and the plugin, not typed as settings.
  const OWN = ['name', 'connector.class'];
  // Past this many settings that no plugin requires, a filter.
  const FILTER = 12;

  let connect = $state(untrack(() => first));
  let plugins = $state.raw<ConnectPlugin[] | null>(null);
  let failure = $state('');
  let type = $state<'' | 'source' | 'sink'>('');
  let plugin = $state('');
  let fields = $state.raw<ConnectField[] | null>(null);
  let name = $state('');
  // What is typed in a field; a secret apart, so that the JSON never holds it.
  let values = $state<Record<string, string>>({});
  let secrets = $state<Record<string, string>>({});
  let json = $state('');
  let more = $state(false);
  let q = $state('');
  let plan = $state.raw<ActionPlan | null>(null);

  $effect(() => {
    const where = connect;
    const ctrl = new AbortController();
    untrack(() => {
      plugins = null;
      failure = '';
      plugin = '';
      fields = null;
    });
    api
      .connectPlugins(cluster, where, ctrl.signal)
      .then((p) => (plugins = p))
      .catch((e) => !ctrl.signal.aborted && (failure = errorText(e)));
    return () => ctrl.abort();
  });

  $effect(() => {
    const [where, cls] = [connect, plugin];
    const ctrl = new AbortController();
    untrack(() => {
      fields = null;
      values = {};
      secrets = {};
    });
    if (!cls) return;
    api
      .connectFields(cluster, where, cls, ctrl.signal)
      .then((f) => (fields = f))
      .catch((e) => !ctrl.signal.aborted && (failure = errorText(e)));
    return () => ctrl.abort();
  });

  // --- the plugin --------------------------------------------------------------------------
  const short = (c: string) => c.slice(c.lastIndexOf('.') + 1);
  /** The class by the name that the block bears: the short one, the whole class when two share it. */
  const labels = $derived.by(() => {
    const count = new Map<string, number>();
    for (const p of plugins ?? []) count.set(short(p.class), (count.get(short(p.class)) ?? 0) + 1);
    return new Map((plugins ?? []).map((p) => [(count.get(short(p.class)) ?? 0) > 1 ? p.class : short(p.class), p] as const));
  });
  const names = $derived([...labels].filter(([, p]) => !type || p.type === type).map(([l]) => l));
  const picked = $derived([...labels].find(([, p]) => p.class === plugin)?.[0]);
  const types = $derived<Choice<'' | 'source' | 'sink'>[]>([
    { value: '', key: 'all', text: t('connect.health.all'), tag: plugins ? num(plugins.length) : undefined },
    ...(['source', 'sink'] as const).map((k) => ({ value: k, text: t(`connect.type.${k}`), tag: plugins ? num(plugins.filter((p) => p.type === k).length) : undefined })),
  ]);
  const connectChoices = $derived<Choice<string>[]>(connects.map((c) => ({ value: c, text: c })));

  function pick(p: string[]) {
    plugin = (p[0] && labels.get(p[0])?.class) || '';
    plan = null;
  }

  // --- the settings ------------------------------------------------------------------------
  const shown = $derived((fields ?? []).filter((f) => !OWN.includes(f.name)));
  const needed = $derived(shown.filter((f) => f.required));
  const rest = $derived(shown.filter((f) => !f.required));
  const kept = $derived.by(() => {
    const n = q.trim().toLowerCase();
    return n ? rest.filter((f) => f.name.toLowerCase().includes(n) || (f.doc ?? '').toLowerCase().includes(n)) : rest;
  });
  const errors = $derived(settingErrors(plan?.blockers));
  const strays = $derived(Object.keys(errors).filter((k) => !shown.some((f) => f.name === k) && !OWN.includes(k)));
  const restErrors = $derived(rest.some((f) => errors[f.name]));
  $effect(() => {
    if (restErrors) more = true;
  });
  const parsed = $derived(parseSettings(json));

  const settings = $derived.by((): Record<string, string> | null => {
    if (!('ok' in parsed)) return null;
    const out = { ...parsed.ok };
    if (out['connector.class'] === plugin) delete out['connector.class'];
    if (out.name === name) delete out.name;
    for (const [k, v] of Object.entries({ ...values, ...secrets })) if (v !== '') out[k] = v;
    return out;
  });
  const request = $derived.by((): ActionBody | null => {
    if (!plugin || !NAME.test(name) || !settings) return null;
    return { kind: 'connector.create', connect, connector: name, plugin, settings };
  });
  const badJson = $derived('bad' in parsed ? (parsed.bad === 'flat' ? t('connector.json.flat', { key: parsed.key ?? '' }) : t(`connector.json.${parsed.bad}`)) : '');

  const boolean = (f: ConnectField): Choice<string>[] => [
    { value: '', key: 'default', text: f.default ? t('connector.default', { value: f.default }) : t('create.default') },
    { value: 'true', text: 'true' },
    { value: 'false', text: 'false' },
  ];
  const secret = (f: ConnectField) => f.secret;
  // The fields that the server says are secrets (the type, the name, secret_settings): masked, and their values are not shown in the equivalent call either.
  const secretNames = $derived((fields ?? []).filter(secret).map((f) => f.name));
</script>

{#snippet field(f: ConnectField)}
  <div class="field" data-testid="connector-field" data-name={f.name} data-invalid={errors[f.name] ? '' : undefined}>
    {#if f.type === 'BOOLEAN'}
      <Blocks label={f.name} choices={boolean(f)} value={values[f.name] ?? ''} onchange={(v) => (values[f.name] = v)} name={`connector-field-${f.name}`} />
    {:else}
      <label>
        <span><span class="mono key">{f.name}</span> <span class="type">{f.type}</span>{#if f.required}<span class="need">{t('connector.required')}</span>{/if}</span>
        {#if secret(f)}
          <input type="password" autocomplete="new-password" spellcheck="false" placeholder={f.default} bind:value={secrets[f.name]} aria-invalid={!!errors[f.name]} data-testid={`connector-field-${f.name}`} />
        {:else}
          <input type="text" autocomplete="off" spellcheck="false" placeholder={f.default} bind:value={values[f.name]} aria-invalid={!!errors[f.name]} data-testid={`connector-field-${f.name}`} />
        {/if}
      </label>
    {/if}
    {#if f.doc}<p class="doc">{f.doc}</p>{/if}
    {#if errors[f.name]}<p class="err" role="alert" data-testid={`connector-field-error-${f.name}`}>{errors[f.name]}</p>{/if}
  </div>
{/snippet}

<ActionPanel
  {cluster}
  title={t('connector.create.title', { connect })}
  help={t('connector.create.help', { name: name || t('connector.create.unnamed'), connect })}
  {request}
  secrets={secretNames}
  label={t('connector.create.confirm')}
  {notes}
  {onclose}
  {ondone}
  onplan={(p) => (plan = p)}
>
  {#if connects.length > 1}
    <Blocks label={t('connect.in.cluster')} choices={connectChoices} value={connect} onchange={(v) => (connect = v)} name="connector-create-connect" />
  {/if}

  {#if failure}
    <p class="banner warn wide" role="alert" data-testid="connector-create-error">{failure}</p>
  {:else if !plugins}
    <p class="muted wide loading">{t('common.loading')}</p>
  {:else if !plugins.length}
    <p class="muted wide" data-testid="connector-create-none">{t('connector.create.noPlugin')}</p>
  {:else}
    <Blocks label={t('connector.create.type')} choices={types} value={type} onchange={(v) => (type = v)} name="connector-create-type" />
    <NamePicker names={names} picked={picked ? [picked] : []} onchange={pick} title={t('connector.create.plugin')} name="connector-create-plugin" single />
    {#if plugin}<p class="muted wide cls mono" data-testid="connector-create-class">{plugin}</p>{/if}
  {/if}

  <label class="wide">
    {t('connector.create.name')}
    <input type="text" autocomplete="off" spellcheck="false" bind:value={name} aria-invalid={!!name && !NAME.test(name)} data-testid="connector-create-name" />
  </label>

  {#if plugin}
    {#if !fields}
      <p class="muted wide loading">{t('common.loading')}</p>
    {:else}
      <div class="fields wide" data-testid="connector-create-fields">
        {#each needed as f (f.name)}{@render field(f)}{/each}
        {#if rest.length}
          <details bind:open={more} data-testid="connector-create-more">
            <summary>{tn('connector.create.more', rest.length, { n: num(rest.length) })}</summary>
            {#if rest.length > FILTER}
              <input type="search" class="filter" autocomplete="off" spellcheck="false" placeholder={t('connector.create.filter')} aria-label={t('connector.create.filter')} bind:value={q} data-testid="connector-create-filter" />
            {/if}
            {#each kept as f, i (f.name)}
              {#if f.group && f.group !== kept[i - 1]?.group}<h4 class="group">{f.group}</h4>{/if}
              {@render field(f)}
            {:else}
              <p class="muted nothing">{t('names.nothing')}</p>
            {/each}
          </details>
        {/if}
      </div>
    {/if}
  {/if}

  <label class="wide">
    {t('connector.create.json')}
    <textarea class="json mono" rows="4" spellcheck="false" placeholder={'{ "tasks.max": "2" }'} bind:value={json} aria-invalid={!!badJson} data-testid="connector-create-json"></textarea>
    <span class="muted hint">{t('connector.create.jsonHelp')}</span>
  </label>
  {#if badJson}<p class="err wide" role="alert" data-testid="connector-create-json-error">{badJson}</p>{/if}
  {#each strays as k (k)}
    <p class="err wide" role="alert" data-testid={`connector-field-error-${k}`}><span class="mono">{k}</span>&nbsp;: {errors[k]}</p>
  {/each}
</ActionPanel>

{#snippet notes()}<ManagedLine managed={managed?.(connect)} />{/snippet}

<style>
  .wide {
    flex: 1 1 100%;
    margin: 0;
  }
  .fields {
    display: grid;
    gap: var(--s1);
  }
  .field {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .field label {
    display: grid;
    gap: var(--s1);
  }
  .field input {
    max-width: 34rem;
  }
  .key {
    color: var(--text);
    font-weight: 600;
  }
  .type {
    font-size: var(--t1);
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }
  .need {
    margin-left: var(--s1);
    font-size: var(--t1);
    color: var(--warn-ink);
  }
  .doc {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .err {
    margin: 0;
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  [aria-invalid='true'] {
    border-color: var(--bad);
  }
  details {
    margin-top: var(--s1);
  }
  summary {
    cursor: pointer;
    font-size: var(--t1);
    color: var(--muted);
  }
  .filter {
    display: block;
    margin: var(--s1) 0;
    width: 16rem;
  }
  .group {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 600;
  }
  .json {
    width: 100%;
    font-size: var(--t1);
  }
  .cls {
    margin: 0;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .hint {
    font-size: var(--t1);
  }
</style>
