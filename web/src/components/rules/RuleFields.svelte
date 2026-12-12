<script lang="ts">
  // The fields of a rule, as blocks and short inputs: what it is about, the measure, the objects, the threshold, how long, the severity, the clusters,
  // the environments, the name. The form is changed in place; what the form does not know (`extra`) is not shown here and is written back as it is.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import RuleConditions from './RuleConditions.svelte';
  import type { RuleCatalog } from '../../lib/api';
  import { bestScale, COMPARES, forBlock, FOR_BLOCKS, OPERATORS, scaledText, scalesOf, SEVERITIES, unscaledText, type FieldProblem, type RuleForm } from '../../lib/ruleEdit';
  import { unitWords } from '../../lib/metrics';
  import { fieldMessage } from '../../lib/ruleSave';
  import { t, tk } from '../../lib/i18n';
  import { untrack } from 'svelte';

  let {
    form = $bindable(),
    catalog,
    problems,
    readOnly,
    cluster,
    clusterIds,
    brokerIds = null,
    shown = [],
    eventsOffered = false,
    onevents,
  }: {
    form: RuleForm;
    catalog: RuleCatalog;
    problems: FieldProblem[];
    readOnly: boolean;
    cluster: string;
    clusterIds: string[];
    /** The brokers of the cluster at its last reading, to offer as blocks; null when not known. */
    brokerIds?: number[] | null;
    /** The problems of the server that the form has not found, by field. */
    shown?: FieldProblem[];
    /** A new rule may be one on events: the fifth block of « Sur quoi ». */
    eventsOffered?: boolean;
    /** The block « Événements » was picked: the rule becomes one on events. */
    onevents?: () => void;
  } = $props();

  const SCOPES = ['broker', 'host', 'group', 'topic'] as const;
  const metric = $derived(catalog.metrics.find((m) => m.name === form.metric));
  const scope = $derived((form.metric.split('.')[0] || 'group') as (typeof SCOPES)[number]);
  const ofScope = $derived(catalog.metrics.filter((m) => m.scope === scope));
  const label = (name: string) => tk(`rules.metric.${name}`, {}, name);
  const envName = (e: string) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never);
  const err = (field: string) => [...problems, ...shown].filter((p) => p.field === field).map((p) => fieldMessage(p.field, p.code));

  // The objects: all of them, those whose name matches, or the brokers named. Chosen here and kept as long as the fields stay.
  type Mode = 'all' | 'one' | 'match' | 'brokers';
  // A match that is one name and nothing else (`^paiements-autorisation$`) is "this group alone": the name is read back from it.
  const exactOf = (m: string): string | null => {
    const found = /^\^((?:[^.*+?^${}()|[\]\\]|\\[.*+?^${}()|[\]\\])+)\$$/.exec(m);
    return found ? found[1].replace(/\\(.)/g, '$1') : null;
  };
  const exact = (name: string) => `^${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`;
  const named = (s: string) => (s === 'group' || s === 'topic') && !!form.match && !form.except && exactOf(form.match) !== null;
  // svelte-ignore state_referenced_locally
  let mode = $state<Mode>(form.brokers.length ? 'brokers' : named(scope) ? 'one' : form.match || form.except ? 'match' : 'all');
  let brokersText = $state(form.brokers.join(', '));
  // svelte-ignore state_referenced_locally
  let oneName = $state(exactOf(form.match) ?? '');
  const objectModes = $derived<Mode[]>(scope === 'broker' ? ['all', 'brokers'] : scope === 'host' ? ['all', 'match', 'brokers'] : ['one', 'match', 'all']);
  // The brokers to offer: those of the cluster, and those the rule names that the cluster does not have ("unknown here"; they stay in the rule).
  const brokerChoices = $derived(
    brokerIds && brokerIds.length
      ? [...new Set([...brokerIds, ...form.brokers])].sort((a, b) => a - b).map((id) => ({ value: id, text: String(id), tag: brokerIds.includes(id) ? undefined : t('rules.ed.brokerUnknown') }))
      : null,
  );
  // Where: this cluster alone, all of them, or a choice.
  type Where = 'this' | 'all' | 'pick';
  // svelte-ignore state_referenced_locally
  let where = $state<Where>(form.clusters.length === 0 ? 'all' : form.clusters.length === 1 && form.clusters[0] === cluster ? 'this' : 'pick');
  let picking = $derived(where === 'pick');

  function pickScope(s: (typeof SCOPES)[number]) {
    if (s === scope) return;
    const first = catalog.metrics.find((m) => m.scope === s);
    if (first) form.metric = first.name;
    form.match = '';
    form.except = '';
    form.brokers = [];
    brokersText = '';
    oneName = '';
    form.vs = '';
    form.floor = '';
    // The conditions added join the objects of the main measure: another kind of object, another set of conditions.
    form.and = [];
    mode = s === 'group' || s === 'topic' ? 'one' : 'all';
  }
  function pickMode(m: Mode) {
    mode = m;
    if (m === 'all') {
      form.match = '';
      form.except = '';
      form.brokers = [];
      brokersText = '';
    } else if (m === 'brokers') {
      form.match = '';
      form.except = '';
    } else if (m === 'one') {
      form.brokers = [];
      brokersText = '';
      form.except = '';
      const name = exactOf(form.match);
      oneName = name ?? '';
      if (name === null) form.match = '';
    } else {
      form.brokers = [];
      brokersText = '';
    }
  }
  function typeOne(text: string) {
    oneName = text;
    form.match = text ? exact(text) : '';
  }
  const toggleBroker = (id: number) => {
    form.brokers = (form.brokers.includes(id) ? form.brokers.filter((x) => x !== id) : [...form.brokers, id]).sort((a, b) => a - b);
    brokersText = form.brokers.join(', ');
  };
  function typeBrokers(text: string) {
    brokersText = text;
    form.brokers = text
      .split(/[\s,]+/)
      .filter((x) => /^\d+$/.test(x))
      .map(Number);
  }
  function pickWhere(w: Where) {
    where = w;
    if (w === 'this') form.clusters = [cluster];
    else if (w === 'all') form.clusters = [];
    else if (!form.clusters.length) form.clusters = [cluster];
  }
  const toggle = <T,>(list: T[], v: T): T[] => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);

  const pickMetric = (name: string) => {
    form.metric = name;
    const m = catalog.metrics.find((x) => x.name === name);
    if (m && ((form.vs === 'peers' && !m.peers) || (form.vs && !m.relative))) {
      form.vs = '';
      form.floor = '';
    }
  };
  // The threshold is typed in the unit that suits it (a duration in s, min or h; a size in octets, Kio...). The rule keeps the figure in the unit of the
  // measure; `typed` is what is in the field while it is typed, so that the text is not rewritten under the fingers.
  const scales = $derived(form.vs ? null : scalesOf(metric?.unit ?? ''));
  let scaleKey = $state<string | null>(null);
  let typed = $state<string | null>(null);
  $effect(() => {
    void form.metric;
    untrack(() => {
      scaleKey = null;
      typed = null;
    });
  });
  // A value changed from outside (a model, a start) is not the text typed any more.
  $effect(() => {
    const v = form.value;
    untrack(() => {
      if (typed !== null && (scale ? unscaledText(typed, scale.factor) : typed) !== v) typed = null;
    });
  });
  const scale = $derived(scales ? (scales.find((s) => s.key === scaleKey) ?? bestScale(scales, form.value)) : null);
  const shownValue = $derived(typed ?? (scale ? scaledText(form.value, scale.factor) : form.value));
  function typeValue(text: string) {
    typed = text;
    if (scale) {
      scaleKey = scale.key;
      form.value = unscaledText(text, scale.factor);
    } else form.value = text;
  }
  // The figure stays as typed and changes its unit: 5 min becomes 5 h.
  function pickScale(key: string) {
    const next = scales?.find((s) => s.key === key);
    if (!next) return;
    const text = shownValue;
    scaleKey = key;
    typed = text;
    form.value = unscaledText(text, next.factor);
  }
  const scaleText = (key: string) => tk(`rules.ed.u.${key}`, {}, key) + (metric?.unit.endsWith('/s') ? '/s' : '');
  const forChoices: Choice<string>[] = [
    ...FOR_BLOCKS.map((f) => ({ value: f, key: f || 'at', text: f ? f.replace('m', ' min').replace('h', ' h') : t('rules.ed.for.at') })),
    { value: 'other', text: t('rules.ed.for.other') },
  ];
  let otherFor = $state(forBlock(form) === 'other');
  const forValue = $derived(otherFor ? 'other' : forBlock(form));
  function pickFor(v: string) {
    if (v === 'other') {
      otherFor = true;
      return;
    }
    otherFor = false;
    form.forText = v;
  }
  const dis = $derived(readOnly);
</script>

{#snippet field(name: string, title: string, errs: string[], body: import('svelte').Snippet)}
  <div class="fld" data-testid="rule-field-{name}" data-bad={errs.length > 0}>
    <span class="lab">{title}</span>
    <div class="ctl">
      {@render body()}
      {#each errs as e}<span class="err" data-testid="rule-field-error" data-field={name}>{e}</span>{/each}
    </div>
  </div>
{/snippet}

<fieldset disabled={dis} class="fields">
  {#snippet scopeBody()}
    <Blocks
      label={t('rules.ed.f.scope')}
      bare
      name="rule-scope"
      choices={[...SCOPES.map((s) => ({ value: s as string, text: t(`rules.scope.of.${s}` as never) })), ...(eventsOffered ? [{ value: 'events', text: t('rules.scope.of.events') }] : [])]}
      value={scope}
      onchange={(s) => (s === 'events' ? onevents?.() : pickScope(s as (typeof SCOPES)[number]))}
    />
  {/snippet}
  {@render field('scope', t('rules.ed.f.scope'), [], scopeBody)}

  {#snippet metricBody()}
    <Blocks label={t('rules.ed.f.metric')} bare name="rule-metric" choices={ofScope.map((m) => ({ value: m.name, text: label(m.name), tag: unitWords(m.unit) }))} value={form.metric} onchange={pickMetric} />
    <span class="help">{t('rules.ed.metricHelp')}{metric && !metric.series ? ` ${t('rules.ed.noSeries')}` : ''}</span>
  {/snippet}
  {@render field('metric', t('rules.ed.f.metric'), err('metric'), metricBody)}

  {#snippet objectsBody()}
    <Blocks
      label={t('rules.ed.f.objects')}
      bare
      name="rule-objects"
      choices={objectModes.map((m) => ({ value: m, text: t(m === 'one' ? (scope === 'group' ? 'rules.ed.obj.oneGroup' : 'rules.ed.obj.oneTopic') : (`rules.ed.obj.${m}` as never)) }))}
      value={mode}
      onchange={pickMode}
    />
    {#if mode === 'one'}
      <div class="inline">
        <input class="inp mono" value={oneName} oninput={(e) => typeOne(e.currentTarget.value)} size="30" aria-label={t(scope === 'group' ? 'rules.ed.obj.oneGroup' : 'rules.ed.obj.oneTopic')} placeholder={t(scope === 'group' ? 'rules.ed.oneGroupIs' : 'rules.ed.oneTopicIs')} data-testid="rule-one" />
      </div>
      <span class="help">{t('rules.ed.oneHelp')}</span>
    {:else if mode === 'match'}
      <div class="inline">
        <span class="unit">{t('rules.ed.matchAs')}</span>
        <input class="inp mono" bind:value={form.match} size="26" aria-label={t('rules.ed.matchAs')} data-testid="rule-match" />
        <span class="unit">{t('rules.ed.exceptAs')}</span>
        <input class="inp mono" bind:value={form.except} size="18" aria-label={t('rules.ed.exceptAs')} data-testid="rule-except" />
      </div>
      <span class="help">{t(scope === 'host' ? 'rules.ed.matchHelpHost' : 'rules.ed.matchHelp')}</span>
    {:else if mode === 'brokers'}
      {#if brokerChoices}
        <Blocks label={t('rules.ed.obj.brokers')} bare name="rule-broker" choices={brokerChoices} values={form.brokers} ontoggle={toggleBroker} />
      {:else}
        <div class="inline">
          <input class="inp mono" value={brokersText} oninput={(e) => typeBrokers(e.currentTarget.value)} size="26" placeholder={t('rules.ed.brokersIs')} aria-label={t('rules.ed.obj.brokers')} data-testid="rule-brokers" />
        </div>
      {/if}
      <span class="help">{t(scope === 'host' ? 'rules.ed.brokersHelpHost' : 'rules.ed.brokersHelp')}</span>
    {/if}
  {/snippet}
  {@render field('objects', t('rules.ed.f.objects'), [...err('match'), ...err('except'), ...err('brokers')], objectsBody)}

  {#snippet thresholdBody()}
    <div class="inline">
      <Blocks label={t('rules.ed.f.threshold')} bare name="rule-op" choices={OPERATORS.map((o) => ({ value: o, text: t(`rules.ed.op.${o}` as never) }))} value={form.op} onchange={(o) => (form.op = o)} />
      <input class="inp" value={shownValue} oninput={(e) => typeValue(e.currentTarget.value)} onblur={() => (typed = null)} size="8" inputmode="decimal" aria-label={t('rules.ed.value')} data-testid="rule-value" />
      {#if scales && scale}
        <Blocks label={t('rules.ed.unitPick')} bare name="rule-unit" choices={scales.map((s) => ({ value: s.key, text: scaleText(s.key) }))} value={scale.key} onchange={pickScale} />
      {:else}
        <span class="unit">{form.vs ? t('rules.ed.vsPercent', { ref: t(form.vs === '1h' ? 'rule.vs.1h' : form.vs === 'peers' ? 'rule.vs.peers' : 'rule.vs.1d') }) : metric ? t('rules.ed.unit', { unit: unitWords(metric.unit) }) : ''}</span>
      {/if}
    </div>
    {#if metric?.relative || form.vs}
      <Blocks label={t('rules.ed.f.threshold')} bare name="rule-vs" choices={COMPARES.filter((c) => c !== 'peers' || metric?.peers || form.vs === 'peers').map((c) => ({ value: c, key: c || 'value', text: t(`rules.ed.cmp.${c || 'value'}` as never) }))} value={form.vs} onchange={(v) => ((form.vs = v), v === '' && (form.floor = ''))} />
    {/if}
    {#if form.vs}
      <div class="inline">
        <span class="unit">{t('rules.ed.floor')}</span>
        <input class="inp" bind:value={form.floor} size="6" inputmode="decimal" aria-label={t('rules.ed.floor')} data-testid="rule-floor" />
        {#if metric}<span class="unit">{unitWords(metric.unit)}</span>{/if}
      </div>
      <span class="help">{t(form.vs === 'peers' ? 'rules.ed.floorHelpPeers' : 'rules.ed.floorHelp')}</span>
    {/if}
  {/snippet}
  {@render field('threshold', t('rules.ed.f.threshold'), [...err('op'), ...err('value'), ...err('vs'), ...err('floor')], thresholdBody)}

  <RuleConditions bind:form {catalog} errors={err('and')} readOnly={dis} />

  {#snippet forBody()}
    <Blocks label={t('rules.ed.f.for')} bare name="rule-for" choices={forChoices} value={forValue} onchange={pickFor} />
    {#if otherFor}
      <div class="inline"><input class="inp mono" bind:value={form.forText} size="8" placeholder="90m" aria-label={t('rules.ed.for.other')} data-testid="rule-for-text" /></div>
    {/if}
    <span class="help">{t('rules.ed.forHelp')}</span>
  {/snippet}
  {@render field('for', t('rules.ed.f.for'), err('for'), forBody)}

  {#snippet sevBody()}
    <Blocks label={t('rules.ed.f.severity')} bare name="rule-severity" choices={SEVERITIES.map((s) => ({ value: s, text: t(`events.severity.${s}` as never) }))} value={form.severity || 'warn'} onchange={(s) => (form.severity = s)} />
  {/snippet}
  {@render field('severity', t('rules.ed.f.severity'), err('severity'), sevBody)}

  {#snippet clustersBody()}
    <Blocks
      label={t('rules.ed.f.clusters')}
      bare
      name="rule-clusters"
      choices={[{ value: 'this', text: t('rules.ed.where.this') }, { value: 'all', text: t('rules.ed.where.all') }, { value: 'pick', text: t('rules.ed.where.pick') }]}
      value={where}
      onchange={pickWhere}
    />
    {#if picking}
      <Blocks label={t('rules.ed.f.clusters')} bare name="rule-cluster" choices={clusterIds.map((c) => ({ value: c, text: c }))} values={form.clusters} ontoggle={(c) => (form.clusters = toggle(form.clusters, c))} />
    {/if}
  {/snippet}
  {@render field('clusters', t('rules.ed.f.clusters'), err('clusters'), clustersBody)}

  {#snippet envsBody()}
    <Blocks
      label={t('rules.ed.f.envs')}
      bare
      name="rule-env"
      choices={catalog.environments.map((e) => ({ value: e, text: envName(e) }))}
      values={catalog.environments.filter((e) => !form.offIn.includes(e))}
      ontoggle={(e) => (form.offIn = toggle(form.offIn, e))}
    />
    <span class="help">{t('rules.ed.envsHelp')}</span>
  {/snippet}
  {@render field('off_in', t('rules.ed.f.envs'), err('off_in'), envsBody)}

  {#snippet nameBody()}
    <input class="inp mono" bind:value={form.name} size="34" aria-label={t('rules.ed.f.name')} data-testid="rule-name" />
    <span class="help">{t('rules.ed.nameHelp')}</span>
  {/snippet}
  {@render field('name', t('rules.ed.f.name'), err('name'), nameBody)}
</fieldset>

<style>
  fieldset.fields {
    border: 0;
    margin: 0;
    padding: 0;
    min-width: 0;
  }
  .fld {
    display: grid;
    grid-template-columns: 8.5rem minmax(0, 1fr);
    gap: var(--s1) var(--s2);
    align-items: start;
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
  }
  .lab {
    font-size: var(--t1);
    font-weight: 600;
    padding-top: var(--s1);
  }
  .ctl {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .help {
    font-size: var(--t1);
    color: var(--muted);
  }
  .err {
    font-size: var(--t1);
    color: var(--bad-ink);
  }
  .inline {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
  }
  .unit {
    font-size: var(--t1);
    color: var(--muted);
  }
  .inp {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    font-family: inherit;
  }
  .inp.mono {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  .fld[data-bad='true'] .inp {
    border-color: var(--bad);
  }
  @media (max-width: 40rem) {
    .fld {
      grid-template-columns: 1fr;
    }
  }
</style>
