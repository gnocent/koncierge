<script lang="ts">
  // The form of the assistant: the panel (an OpenAI-compatible endpoint, its model, its key as a file of the secrets), the MCP server and the
  // comments on alerts, and the other models of the panel. The key is never typed here: a key written inline keeps the section in the file.
  import FormField from './form/FormField.svelte';
  import FormGroup from './form/FormGroup.svelte';
  import FormRules from './form/FormRules.svelte';
  import FormSecret from './form/FormSecret.svelte';
  import FormToggle from './form/FormToggle.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import Default from '../pages/settings/Default.svelte';
  import { untouched } from '../pages/settings/facts';
  import { goDuration } from '../lib/goDuration';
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

  interface Model {
    name?: string;
    label?: string;
    url?: string;
    api_key_file?: string;
    timeout?: string;
  }
  interface Assistant {
    url?: string;
    model?: string;
    label?: string;
    api_key_file?: string;
    timeout?: string;
    models?: Model[];
    alert_comments?: number;
    transcription?: { url?: string; model?: string; api_key_file?: string; language?: string };
  }

  // internal/config/config.go: validate (assistant); internal/config/config_export.go: MaxAnswer, MaxAlertCommentsSet.
  const MIN_ANSWER = 10_000;
  const MAX_ANSWER = 9 * 60_000;
  const MAX_COMMENTS = 1000;
  const http = (u: string) => /^https?:\/\//.test(u);

  function timeout(v: string | undefined): string {
    if (v === undefined) return '';
    const ms = goDuration(v);
    if (ms === null) return t('settings.form.assistant.err.duration');
    return ms !== 0 && (ms < MIN_ANSWER || ms > MAX_ANSWER) ? t('settings.form.assistant.err.timeout') : '';
  }

  function validate(value: unknown): Record<string, string> {
    const e: Record<string, string> = {};
    const a = (value ?? {}) as Assistant;
    if (a.url !== undefined && !http(a.url)) e.url = t('settings.form.assistant.err.url');
    else if (a.url === undefined && (a.model !== undefined || a.api_key_file !== undefined || (a.models?.length ?? 0) > 0)) e.url = t('settings.form.assistant.err.urlNeeded');
    if (a.url !== undefined && a.model === undefined) e.model = t('settings.form.assistant.err.modelNeeded');
    const tr = a.transcription;
    if (tr?.url !== undefined) {
      if (!http(tr.url)) e['transcription.url'] = t('settings.form.assistant.err.url');
      else if (a.url === undefined) e['transcription.url'] = t('settings.form.assistant.err.trUrlNeeded');
      if (tr.model === undefined) e['transcription.model'] = t('settings.form.assistant.err.modelNeeded');
    } else if (tr?.model !== undefined || tr?.api_key_file !== undefined) e['transcription.url'] = t('settings.form.assistant.err.trNeeded');
    if (tr?.language !== undefined && tr.language !== 'en' && tr.language !== 'fr') e['transcription.language'] = t('settings.form.assistant.err.trLanguage');
    const slow = timeout(a.timeout);
    if (slow) e.timeout = slow;
    if (a.alert_comments !== undefined && (!Number.isInteger(a.alert_comments) || a.alert_comments < 0 || a.alert_comments > MAX_COMMENTS)) {
      e.alert_comments = t('settings.form.assistant.err.comments', { n: MAX_COMMENTS });
    }
    const seen = new Set<string>(a.model === undefined ? [] : [a.model]);
    a.models?.forEach((m, i) => {
      if (!m.name) e[`models[${i}].name`] = t('settings.form.assistant.err.nameRequired');
      else if (seen.has(m.name)) e[`models[${i}].name`] = t('settings.form.assistant.err.nameDup');
      seen.add(m.name ?? '');
      if (m.url !== undefined && !http(m.url)) e[`models[${i}].url`] = t('settings.form.assistant.err.url');
      const s = timeout(m.timeout);
      if (s) e[`models[${i}].timeout`] = s;
    });
    return e;
  }

  const form = formOf('assistant', {
    known: ['url', 'model', 'label', 'api_key_file', 'timeout', 'mcp', 'alert_comments', 'language', 'models[].name', 'models[].label', 'models[].url', 'models[].api_key_file', 'models[].timeout', 'transcription.url', 'transcription.model', 'transcription.api_key_file', 'transcription.language', 'speech'],
    empty: () => ({}),
    validate,
  });

  const a = $derived((form.draft ?? {}) as Assistant & { mcp?: boolean; language?: string });
  const panel = $derived(a.url ? `${a.url} · ${a.model ?? '—'}` : t('settings.form.assistant.off'));
  const voice = $derived(a.transcription?.url ? `${a.transcription.url} · ${a.transcription.model ?? '—'}` : t('settings.form.assistant.trOff'));
  const extras = $derived(`${a.mcp ? t('settings.form.assistant.mcpOn') : t('settings.form.assistant.mcpOff')} · ${a.alert_comments ?? 20}/h · ${a.language ?? 'en'}`);
  const errs = (...paths: string[]) => paths.filter((p) => form.error(p)).length;
</script>

{#snippet unset()}<Default section="assistant" />{/snippet}

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee} drawing={untouched(info) ? unset : undefined}>
  {#snippet fields()}
    <FormGroup title={t('settings.form.assistant.panel')} summary={panel} errors={errs('url', 'model', 'timeout')} open testid="settings-group:panel">
      <div class="two">
        <FormField {form} path="url" label={t('settings.form.assistant.url')} yamlKey="assistant.url" hint={t('settings.form.assistant.urlHint')} mono placeholder="https://" />
        <FormField {form} path="model" label={t('settings.form.assistant.model')} yamlKey="assistant.model" mono />
        <FormField {form} path="label" label={t('settings.form.assistant.label')} yamlKey="assistant.label" hint={t('settings.form.assistant.labelHint')} />
        <FormField {form} path="timeout" label={t('settings.form.assistant.timeout')} yamlKey="assistant.timeout" hint={t('settings.form.assistant.timeoutHint')} mono placeholder="2m" />
      </div>
      <FormSecret {form} path="api_key_file" label={t('settings.form.assistant.key')} yamlKey="assistant.api_key_file" hint={t('settings.form.assistant.keyHint')} />
    </FormGroup>
    <FormGroup title={t('settings.form.assistant.transcription')} summary={voice} errors={errs('transcription.url', 'transcription.model', 'transcription.language')} open testid="settings-group:transcription">
      <div class="two">
        <FormField {form} path="transcription.url" label={t('settings.form.assistant.url')} yamlKey="assistant.transcription.url" hint={t('settings.form.assistant.trUrlHint')} mono placeholder="http://" />
        <FormField {form} path="transcription.model" label={t('settings.form.assistant.trModel')} yamlKey="assistant.transcription.model" mono />
      </div>
      <FormSecret {form} path="transcription.api_key_file" label={t('settings.form.assistant.key')} yamlKey="assistant.transcription.api_key_file" hint={t('settings.form.assistant.trKeyHint')} />
      <FormToggle
        {form}
        path="transcription.language"
        label={t('settings.form.assistant.trLanguage')}
        yamlKey="assistant.transcription.language"
        hint={t('settings.form.assistant.trLanguageHint')}
        choices={[
          { value: '', text: t('settings.form.assistant.trLanguagePlaceholder') },
          { value: 'en', text: 'en' },
          { value: 'fr', text: 'fr' },
        ]}
        fallback=""
      />
      <p class="aide" data-testid="settings-assistant-transcription-privacy">{t('settings.form.assistant.trPrivacy')}</p>
    </FormGroup>
    <FormGroup title={t('settings.form.assistant.extras')} summary={extras} errors={errs('alert_comments')} testid="settings-group:extras">
      <FormToggle
        {form}
        path="mcp"
        label={t('settings.form.assistant.mcp')}
        yamlKey="assistant.mcp"
        hint={t('settings.form.assistant.mcpHint')}
        choices={[
          { value: false, text: t('settings.form.assistant.closed') },
          { value: true, text: t('settings.form.assistant.open') },
        ]}
        fallback={false}
      />
      <FormField {form} path="alert_comments" label={t('settings.form.assistant.comments')} yamlKey="assistant.alert_comments" hint={t('settings.form.assistant.commentsHint')} type="number" min={0} max={MAX_COMMENTS} placeholder="20" />
      <FormToggle
        {form}
        path="language"
        label={t('settings.form.assistant.language')}
        yamlKey="assistant.language"
        hint={t('settings.form.assistant.languageHint')}
        choices={[
          { value: 'en', text: 'en' },
          { value: 'fr', text: 'fr' },
        ]}
        fallback="en"
      />
    </FormGroup>
    <FormGroup title={t('settings.form.assistant.models')} summary={tn('settings.form.assistant.modelsCount', a.models?.length ?? 0)} errors={form.errorsUnder('models')} testid="settings-group:models">
      <FormRules
        {form}
        path="models"
        title={(item, i) => (item as Model).name || t('settings.form.assistant.newModel', { n: i + 1 })}
        summary={(item) => (item as Model).url ?? t('settings.form.assistant.sameEndpoint')}
        blank={() => ({ name: '' })}
        addLabel={t('settings.form.assistant.addModel')}
        emptyTitle={t('settings.form.assistant.noModel')}
        emptyBody={t('settings.form.assistant.noModelBody')}
      >
        {#snippet rule(at)}
          <div class="two">
            <FormField {form} path="{at}.name" label={t('settings.form.assistant.modelName')} yamlKey="assistant.models[].name" hint={t('settings.form.assistant.modelNameHint')} mono />
            <FormField {form} path="{at}.label" label={t('settings.form.assistant.label')} yamlKey="assistant.models[].label" />
            <FormField {form} path="{at}.url" label={t('settings.form.assistant.modelUrl')} yamlKey="assistant.models[].url" hint={t('settings.form.assistant.modelUrlHint')} mono placeholder="https://" />
            <FormField {form} path="{at}.timeout" label={t('settings.form.assistant.timeout')} yamlKey="assistant.models[].timeout" hint={t('settings.form.assistant.modelTimeoutHint')} mono placeholder="2m" />
          </div>
          <FormSecret {form} path="{at}.api_key_file" label={t('settings.form.assistant.key')} yamlKey="assistant.models[].api_key_file" hint={t('settings.form.assistant.modelKeyHint')} />
        {/snippet}
      </FormRules>
    </FormGroup>
  {/snippet}
</SettingsFormPane>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
  .aide {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
