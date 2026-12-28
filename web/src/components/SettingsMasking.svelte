<script lang="ts">
  // The form of the masking: one rule per line that folds (the topics aimed at, the fields, the method, a category), then the exemptions and
  // the file of the key of the method hash. A rule hides fields of the messages of the topics it names, so the order of the rules is kept as
  // it is written. Any change of this section is a weakening that the step of the diff asks to confirm (the server says it, this form does not).
  import FormField from './form/FormField.svelte';
  import FormGroup from './form/FormGroup.svelte';
  import FormList from './form/FormList.svelte';
  import FormRules from './form/FormRules.svelte';
  import FormSecret from './form/FormSecret.svelte';
  import FormShell from './form/FormShell.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import Default from '../pages/settings/Default.svelte';
  import { untouched } from '../pages/settings/facts';
  import { t, tn } from '../lib/i18n';
  import type { SettingsSection } from '../lib/settings';
  import { formOf } from '../lib/settingsForm.svelte';

  let {
    info,
    locked,
    onchange,
    onlost,
    onsee,
  }: {
    info: SettingsSection;
    locked: boolean;
    onchange: () => void;
    onlost: () => void;
    onsee: (version: number) => void;
  } = $props();

  interface Rule {
    name?: string;
    topics?: string[];
    fields?: string[];
    method?: string;
    category?: string;
  }
  interface Masking {
    rules?: Rule[];
    exempt?: { groups?: string[]; users?: string[] };
    hash_key_file?: string;
  }

  // internal/config/config_actions.go: MaskMethods, in the order the interface lists them, by family.
  const FAMILIES: { label: Parameters<typeof t>[0]; methods: string[] }[] = [
    { label: 'settings.form.masking.fam.all', methods: ['all'] },
    { label: 'settings.form.masking.fam.email', methods: ['email'] },
    { label: 'settings.form.masking.fam.first', methods: ['first-1', 'first-2', 'first-3', 'first-4'] },
    { label: 'settings.form.masking.fam.last', methods: ['last-1', 'last-2', 'last-3', 'last-4'] },
    { label: 'settings.form.masking.fam.initials', methods: ['initials'] },
    { label: 'settings.form.masking.fam.number', methods: ['number-to-zero', 'number-to-negative-one', 'number-to-null'] },
    { label: 'settings.form.masking.fam.hash', methods: ['hash'] },
    { label: 'settings.form.masking.fam.none', methods: ['none'] },
  ];

  // internal/config/config_actions.go: validateMasking. What is only said by the server stays with it: the form of a topic name and of a field path.
  function validate(value: unknown): Record<string, string> {
    const errors: Record<string, string> = {};
    const m = (value ?? {}) as Masking;
    const seen = new Set<string>();
    (m.rules ?? []).forEach((r, i) => {
      const name = r.name ?? '';
      if (name === '') errors[`rules[${i}].name`] = t('settings.form.masking.err.nameRequired');
      else if (seen.has(name)) errors[`rules[${i}].name`] = t('settings.form.masking.err.nameDup');
      seen.add(name);
      if (!r.topics?.length) errors[`rules[${i}].topics`] = t('settings.form.masking.err.topics');
      if (!r.fields?.length) errors[`rules[${i}].fields`] = t('settings.form.masking.err.fields');
      for (const list of ['topics', 'fields'] as const) {
        r[list]?.forEach((p, j) => {
          if (p.trim() === '') errors[`rules[${i}].${list}[${j}]`] = t('settings.form.masking.err.emptyEntry');
        });
      }
      if (!FAMILIES.some((f) => f.methods.includes(r.method ?? ''))) errors[`rules[${i}].method`] = t('settings.form.masking.err.method');
      else if (r.method === 'hash' && !m.hash_key_file) errors[`rules[${i}].method`] = t('settings.form.masking.err.hashKey');
    });
    for (const list of ['groups', 'users'] as const) {
      m.exempt?.[list]?.forEach((p, j) => {
        if (p.trim() === '') errors[`exempt.${list}[${j}]`] = t('settings.form.masking.err.emptyEntry');
      });
    }
    return errors;
  }

  const form = formOf('masking', {
    known: ['rules[].name', 'rules[].topics', 'rules[].fields', 'rules[].method', 'rules[].category', 'exempt.groups', 'exempt.users', 'hash_key_file'],
    empty: () => ({}),
    validate,
  });

  const ruleCount = $derived(form.list('rules').length);
  const one = (list?: string[]) => (list?.length ? list.join(', ') : '—');
  const summary = (item: unknown) => {
    const r = item as Rule;
    return [`${one(r.topics)} → ${one(r.fields)}`, r.method, r.category].filter(Boolean).join(' · ');
  };
  const exemptSummary = $derived.by(() => {
    const m = (form.draft ?? {}) as Masking;
    const parts = [
      m.exempt?.groups?.length ? tn('settings.form.masking.exempt.groups', m.exempt.groups.length) : '',
      m.exempt?.users?.length ? tn('settings.form.masking.exempt.users', m.exempt.users.length) : '',
      m.hash_key_file ? t('settings.form.masking.exempt.key') : '',
    ].filter(Boolean);
    return ruleCount === 0 ? t('settings.form.masking.exempt.idle') : parts.join(' · ') || t('settings.form.masking.exempt.none');
  });
</script>

{#snippet unset()}<Default section="masking" />{/snippet}

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee} drawing={untouched(info) ? unset : undefined}>
  {#snippet fields()}
    <FormRules
      {form}
      path="rules"
      title={(item, i) => (item as Rule).name || t('settings.form.masking.new', { n: i + 1 })}
      {summary}
      blank={() => ({ name: '', method: 'all' })}
      addLabel={t('settings.form.masking.add')}
      emptyTitle={t('settings.form.masking.empty')}
      emptyBody={t('settings.form.masking.emptyBody')}
      openFirst
    >
      {#snippet rule(at)}
        <div class="two">
          <FormField {form} path="{at}.name" label={t('settings.form.masking.name')} yamlKey="masking.rules[].name" hint={t('settings.form.masking.nameHint')} />
          <FormField {form} path="{at}.category" label={t('settings.form.masking.category')} yamlKey="masking.rules[].category" hint={t('settings.form.masking.categoryHint')} />
        </div>
        <FormList {form} path="{at}.topics" label={t('settings.form.masking.topics')} yamlKey="masking.rules[].topics" hint={t('settings.form.masking.topicsHint')} addLabel={t('settings.form.masking.addTopic')} />
        <FormList {form} path="{at}.fields" label={t('settings.form.masking.fields')} yamlKey="masking.rules[].fields" hint={t('settings.form.masking.fieldsHint')} addLabel={t('settings.form.masking.addField')} />
        <!-- The methods, as blocks grouped by family: one is taken, never a drop-down list. -->
        <FormShell label={t('settings.form.masking.method')} yamlKey="masking.rules[].method" hint={t('settings.form.masking.methodHint')} error={form.error(`${at}.method`)} path="{at}.method">
          <div class="mgrid" role="group" aria-label={t('settings.form.masking.method')}>
            {#each FAMILIES as fam (fam.label)}
              <div class="mfam">
                <span>{t(fam.label)}</span>
                <div class="opt">
                  {#each fam.methods as m (m)}
                    <button type="button" class="mono" aria-pressed={form.get(`${at}.method`) === m} data-testid="settings-toggle:{at}.method:{m}" onclick={() => form.set(`${at}.method`, m)}>{m}</button>
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        </FormShell>
      {/snippet}
    </FormRules>

    <!-- Without a rule there is nothing to be exempt from: the group stays shut and its fields cannot be edited. -->
    <fieldset class="exempt" disabled={ruleCount === 0}>
      <FormGroup title={t('settings.form.masking.exempt')} summary={exemptSummary} errors={form.errorsUnder('exempt')} testid="settings-masking-exempt">
        <FormList {form} path="exempt.groups" label={t('settings.form.masking.groups')} yamlKey="masking.exempt.groups" hint={t('settings.form.masking.groupsHint')} addLabel={t('settings.form.masking.addGroup')} />
        <FormList {form} path="exempt.users" label={t('settings.form.masking.users')} yamlKey="masking.exempt.users" addLabel={t('settings.form.masking.addUser')} />
        <FormSecret {form} path="hash_key_file" label={t('settings.form.masking.key')} yamlKey="masking.hash_key_file" hint={t('settings.form.masking.keyHint')} />
      </FormGroup>
    </fieldset>

    <div class="bar warn" role="status">{t('settings.form.masking.weaker')}</div>
  {/snippet}
</SettingsFormPane>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
  .mgrid {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
  }
  .mfam {
    display: grid;
    gap: var(--s1);
    align-content: start;
  }
  .mfam > span {
    font-size: var(--t1);
    color: var(--muted);
  }
  .opt {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .opt button {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .exempt {
    border: none;
    padding: 0;
    margin: 0;
    min-width: 0;
  }
  .exempt:disabled {
    opacity: 0.55;
  }
  .bar {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--note-border);
    background: var(--note);
    color: var(--note-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
</style>
