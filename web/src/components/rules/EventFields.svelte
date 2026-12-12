<script lang="ts">
  // The fields of a rule on events (figure 2): what it is about (the fifth block of « Sur quoi »), the types of event by family, the objects,
  // the severity, the clusters, the environments, the name. The form is changed in place; what the form does not know (`extra`) is written back as it is.
  import Blocks from '../Blocks.svelte';
  import type { RuleCatalog } from '../../lib/api';
  import { EVENT_FAMILIES, EVENT_SEVERITIES, familyState, toggleFamily, type EventForm, type EventProblem } from '../../lib/eventEdit';
  import { fieldMessage } from '../../lib/ruleSave';
  import { t } from '../../lib/i18n';

  const SCOPES = ['broker', 'host', 'group', 'topic'] as const;

  let {
    form = $bindable(),
    catalog,
    problems,
    readOnly,
    cluster,
    clusterIds,
    shown = [],
    scopesOffered = true,
    onscope,
  }: {
    form: EventForm;
    catalog: RuleCatalog;
    problems: EventProblem[];
    readOnly: boolean;
    cluster: string;
    clusterIds: string[];
    /** The problems of the server that the form has not found, by field. */
    shown?: EventProblem[];
    /** A new rule may become a rule on a measure again; one that exists keeps its kind. */
    scopesOffered?: boolean;
    /** Another way to say what the rule is about was picked: the rule becomes one on that measure. */
    onscope?: (scope: (typeof SCOPES)[number]) => void;
  } = $props();

  const envName = (e: string) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never);
  const err = (field: string) => [...problems, ...shown].filter((p) => p.field === field).map((p) => fieldMessage(p.field, p.code));
  const toggle = <T,>(list: T[], v: T): T[] => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  const families = Object.keys(EVENT_FAMILIES);
  const famName = (f: string) => t(`rules.evfam.${f}` as never);
  const typeName = (type: string) => t(`event.${type}` as never);
  const checked = (f: string) => EVENT_FAMILIES[f].filter((x) => form.types.includes(x)).length;

  // The families that have a type taken are open; the others are folded with their count, until « more » opens them all.
  let all = $state(false);
  const open = $derived(families.filter((f) => all || checked(f) > 0));
  const folded = $derived(families.filter((f) => !open.includes(f)));

  // The objects: all of them, or those whose name matches (`except` leaves some out).
  type Mode = 'all' | 'match';
  // svelte-ignore state_referenced_locally
  let mode = $state<Mode>(form.match || form.except ? 'match' : 'all');
  function pickMode(m: Mode) {
    mode = m;
    if (m === 'all') {
      form.match = '';
      form.except = '';
    }
  }
  type Where = 'this' | 'all' | 'pick';
  // svelte-ignore state_referenced_locally
  let where = $state<Where>(form.clusters.length === 0 ? 'all' : form.clusters.length === 1 && form.clusters[0] === cluster ? 'this' : 'pick');
  function pickWhere(w: Where) {
    where = w;
    if (w === 'this') form.clusters = [cluster];
    else if (w === 'all') form.clusters = [];
    else if (!form.clusters.length) form.clusters = [cluster];
  }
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

<fieldset disabled={readOnly} class="fields" data-testid="event-fields">
  {#snippet scopeBody()}
    <Blocks
      label={t('rules.ed.f.scope')}
      bare
      name="rule-scope"
      choices={[...(scopesOffered ? SCOPES.map((s) => ({ value: s as string, text: t(`rules.scope.of.${s}` as never) })) : []), { value: 'events', text: t('rules.scope.of.events') }]}
      value="events"
      onchange={(s) => s !== 'events' && onscope?.(s as (typeof SCOPES)[number])}
    />
    <span class="help">{t('rules.ev.scopeHelp')}</span>
  {/snippet}
  {@render field('scope', t('rules.ed.f.scope'), [], scopeBody)}

  {#snippet typesBody()}
    {#each open as f (f)}
      <div class="evf" data-testid="event-family" data-family={f}>
        <span class="evh">{famName(f)}</span>
        <Blocks
          label={famName(f)}
          bare
          name="rule-type"
          choices={EVENT_FAMILIES[f].map((x) => ({ value: x, text: typeName(x) }))}
          values={form.types}
          ontoggle={(x) => (form.types = toggle(form.types, x))}
        />
        {#if !readOnly}<button type="button" class="act sm all" onclick={() => (form.types = toggleFamily(form.types, f))} data-testid="event-family-all">{t(familyState(form.types, f) === 'all' ? 'rules.ev.none' : 'rules.ev.every')}</button>{/if}
      </div>
    {/each}
    {#if folded.length}
      <button type="button" class="more act sm" onclick={() => (all = true)} data-testid="event-more">{folded.map((f) => `${famName(f)} (${EVENT_FAMILIES[f].length})`).join(', ')} ▸</button>
    {:else if all && families.some((f) => checked(f) === 0)}
      <button type="button" class="more act sm" onclick={() => (all = false)} data-testid="event-less">{t('rules.ev.fold')} ▴</button>
    {/if}
    <span class="help">{t('rules.ev.typesHelp')}</span>
  {/snippet}
  {@render field('types', t('rules.ev.f.types'), err('types'), typesBody)}

  {#snippet objectsBody()}
    <Blocks
      label={t('rules.ev.f.objects')}
      bare
      name="rule-objects"
      choices={[{ value: 'all', text: t('rules.ed.obj.all') }, { value: 'match', text: t('rules.ed.obj.match') }]}
      value={mode}
      onchange={(m) => pickMode(m as Mode)}
    />
    {#if mode === 'match'}
      <div class="inline">
        <span class="unit">{t('rules.ed.matchAs')}</span>
        <input class="inp mono" bind:value={form.match} size="22" aria-label={t('rules.ed.matchAs')} data-testid="rule-match" />
        <span class="unit">{t('rules.ed.exceptAs')}</span>
        <input class="inp mono" bind:value={form.except} size="18" aria-label={t('rules.ed.exceptAs')} data-testid="rule-except" />
      </div>
    {/if}
    <span class="help">{t('rules.ev.objectsHelp')}</span>
  {/snippet}
  {@render field('objects', t('rules.ev.f.objects'), [...err('match'), ...err('except')], objectsBody)}

  {#snippet sevBody()}
    <Blocks label={t('rules.ed.f.severity')} bare name="rule-severity" choices={EVENT_SEVERITIES.map((s) => ({ value: s as string, text: t(`events.severity.${s}` as never) }))} value={form.severity || 'warn'} onchange={(s) => (form.severity = s)} />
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
    {#if where === 'pick'}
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
    <span class="help">{t('rules.ev.nameHelp')}</span>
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
  .evf {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .evh {
    font-size: var(--t1);
    font-weight: 600;
    min-width: 7rem;
    color: var(--muted);
  }
  .all {
    margin-left: auto;
  }
  .more {
    align-self: flex-start;
    text-align: left;
    height: auto;
    white-space: normal;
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
