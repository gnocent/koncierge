<script lang="ts">
  // The form of the export of the figures: the period and the bound of the series, then one group for each destination (OTLP, Elasticsearch).
  // A destination is there when its key is: "Remove" takes it away. The headers of OTLP and the secrets written inline are not fields (the
  // files of the secrets are chosen, the rest is kept and counted as advanced).
  import FormField from './form/FormField.svelte';
  import FormGroup from './form/FormGroup.svelte';
  import FormList from './form/FormList.svelte';
  import FormSecret from './form/FormSecret.svelte';
  import FormToggle from './form/FormToggle.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import Default from '../pages/settings/Default.svelte';
  import { untouched } from '../pages/settings/facts';
  import { goDuration } from '../lib/goDuration';
  import { t } from '../lib/i18n';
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

  interface Export {
    interval?: string;
    max_series?: number;
    otlp?: { url?: string; ca_file?: string };
    elastic?: { urls?: string[]; username?: string; password_file?: string; api_key_file?: string; ca_file?: string; prefix?: string; bulk_max_docs?: number };
  }

  // internal/config/config_export.go: validateExport; internal/config/config.go: MinExportInterval, prefixPattern. The rest (the files, "otlp or elastic is required") is the server's.
  const MIN_INTERVAL = 15_000;
  const MAX_BULK = 10_000;
  const PREFIX = /^[a-z0-9][a-z0-9._-]{0,99}$/;
  const http = (u: string) => /^https?:\/\//.test(u);

  function validate(value: unknown): Record<string, string> {
    const e: Record<string, string> = {};
    const x = (value ?? {}) as Export;
    if (x.interval !== undefined) {
      const ms = goDuration(x.interval);
      if (ms === null) e.interval = t('settings.form.export.err.duration');
      else if (ms < MIN_INTERVAL) e.interval = t('settings.form.export.err.interval');
    }
    if (x.max_series !== undefined && (!Number.isInteger(x.max_series) || x.max_series < 1)) e.max_series = t('settings.form.export.err.series');
    if (x.otlp) {
      if (!x.otlp.url) e['otlp.url'] = t('settings.form.export.err.urlRequired');
      else if (!http(x.otlp.url)) e['otlp.url'] = t('settings.form.export.err.url');
    }
    const el = x.elastic;
    if (el) {
      if (!el.urls?.length) e['elastic.urls'] = t('settings.form.export.err.urlsRequired');
      el.urls?.forEach((u, i) => {
        if (!http(u)) e[`elastic.urls[${i}]`] = t('settings.form.export.err.url');
      });
      if (el.username !== undefined && el.api_key_file !== undefined) e['elastic.api_key_file'] = t('settings.form.export.err.oneAuth');
      else if (el.username !== undefined && el.password_file === undefined) e['elastic.password_file'] = t('settings.form.export.err.passwordNeeded');
      else if (el.username === undefined && el.password_file !== undefined) e['elastic.username'] = t('settings.form.export.err.usernameNeeded');
      if (el.prefix !== undefined && !PREFIX.test(el.prefix)) e['elastic.prefix'] = t('settings.form.export.err.prefix');
      if (el.bulk_max_docs !== undefined && (!Number.isInteger(el.bulk_max_docs) || el.bulk_max_docs < 1 || el.bulk_max_docs > MAX_BULK)) {
        e['elastic.bulk_max_docs'] = t('settings.form.export.err.bulk', { n: MAX_BULK });
      }
    }
    return e;
  }

  const form = formOf('export', {
    known: [
      'interval',
      'max_series',
      'otlp.url',
      'otlp.ca_file',
      'elastic.urls',
      'elastic.username',
      'elastic.password_file',
      'elastic.api_key_file',
      'elastic.ca_file',
      'elastic.prefix',
      'elastic.setup',
      'elastic.bulk_max_docs',
    ],
    empty: () => ({}),
    validate,
  });

  const x = $derived((form.draft ?? {}) as Export);
  const general = $derived(t('settings.form.export.generalSummary', { interval: x.interval ?? '1m', n: x.max_series ?? 500000 }));
  const errs = (prefix: string) => form.errorsUnder(prefix);
</script>

{#snippet unset()}<Default section="export" />{/snippet}

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee} drawing={untouched(info) ? unset : undefined}>
  {#snippet fields()}
    <FormGroup title={t('settings.form.export.general')} summary={general} errors={form.errorsUnder('interval') + form.errorsUnder('max_series')} open testid="settings-group:general">
      <div class="two">
        <FormField {form} path="interval" label={t('settings.form.export.interval')} yamlKey="export.interval" hint={t('settings.form.export.intervalHint')} mono placeholder="1m" />
        <FormField {form} path="max_series" label={t('settings.form.export.series')} yamlKey="export.max_series" hint={t('settings.form.export.seriesHint')} type="number" min={1} placeholder="500000" />
      </div>
    </FormGroup>
    <FormGroup title="OTLP" summary={x.otlp ? (x.otlp.url ?? '—') : t('settings.form.export.absent')} errors={errs('otlp')} open={!!x.otlp} testid="settings-group:otlp">
      <div class="two">
        <FormField {form} path="otlp.url" label={t('settings.form.export.otlpUrl')} yamlKey="export.otlp.url" hint={t('settings.form.export.otlpUrlHint')} mono placeholder="https://" />
        <FormSecret {form} path="otlp.ca_file" label={t('settings.form.export.ca')} yamlKey="export.otlp.ca_file" hint={t('settings.form.export.caHint')} />
      </div>
      {#if x.otlp}
        <div class="row">
          <button type="button" onclick={() => form.set('otlp', undefined)} data-testid="settings-destination-remove:otlp">{t('settings.form.export.remove')}</button>
        </div>
      {/if}
    </FormGroup>
    <FormGroup title="Elasticsearch" summary={x.elastic ? (x.elastic.urls?.[0] ?? '—') : t('settings.form.export.absent')} errors={errs('elastic')} open={!!x.elastic} testid="settings-group:elastic">
      <FormList {form} path="elastic.urls" label={t('settings.form.export.esUrls')} yamlKey="export.elastic.urls" hint={t('settings.form.export.esUrlsHint')} addLabel={t('settings.form.export.addUrl')} />
      <div class="two">
        <FormField {form} path="elastic.username" label={t('settings.form.export.username')} yamlKey="export.elastic.username" hint={t('settings.form.export.authHint')} />
        <FormSecret {form} path="elastic.password_file" label={t('settings.form.export.passwordFile')} yamlKey="export.elastic.password_file" />
        <FormSecret {form} path="elastic.api_key_file" label={t('settings.form.export.apiKeyFile')} yamlKey="export.elastic.api_key_file" hint={t('settings.form.export.apiKeyHint')} />
        <FormSecret {form} path="elastic.ca_file" label={t('settings.form.export.ca')} yamlKey="export.elastic.ca_file" hint={t('settings.form.export.caHint')} />
        <FormField {form} path="elastic.prefix" label={t('settings.form.export.prefix')} yamlKey="export.elastic.prefix" hint={t('settings.form.export.prefixHint')} mono placeholder="koncierge" />
        <FormField {form} path="elastic.bulk_max_docs" label={t('settings.form.export.bulk')} yamlKey="export.elastic.bulk_max_docs" hint={t('settings.form.export.bulkHint')} type="number" min={1} max={MAX_BULK} placeholder="2000" />
      </div>
      <FormToggle
        {form}
        path="elastic.setup"
        label={t('settings.form.export.setup')}
        yamlKey="export.elastic.setup"
        hint={t('settings.form.export.setupHint')}
        choices={[
          { value: true, text: t('settings.form.export.yes') },
          { value: false, text: t('settings.form.export.no') },
        ]}
        fallback={true}
      />
      {#if x.elastic}
        <div class="row">
          <button type="button" onclick={() => form.set('elastic', undefined)} data-testid="settings-destination-remove:elastic">{t('settings.form.export.remove')}</button>
        </div>
      {/if}
    </FormGroup>
  {/snippet}
</SettingsFormPane>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
</style>
