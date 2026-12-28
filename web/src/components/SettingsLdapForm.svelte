<script lang="ts">
  // The form of the directory (auth.ldap). It keeps the rule of the YAML text: a change is taken only with a real account tried against the
  // draft as it stands (the test below, which any change of a field puts away). The diff is held back until the test of this very draft
  // has succeeded; the proof is typed once, kept for the save (the server tries the account again there, on the text it saves).
  // The password of the service account is never a field: it is the file of a secret of the folder of the secrets.
  import FormField from './form/FormField.svelte';
  import FormList from './form/FormList.svelte';
  import FormSecret from './form/FormSecret.svelte';
  import FormToggle from './form/FormToggle.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import Default from '../pages/settings/Default.svelte';
  import { untouched } from '../pages/settings/facts';
  import SettingsLdap from './SettingsLdap.svelte';
  import { t } from '../lib/i18n';
  import type { SettingsSection } from '../lib/settings';
  import { session } from '../lib/session.svelte';
  import { formOf, signature } from '../lib/settingsForm.svelte';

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

  interface Ldap {
    url?: string;
    user_filter?: string;
    user_attribute?: string;
    group_member_attribute?: string;
    operator_groups?: string[];
    reader_groups?: string[];
  }

  // internal/config/config.go: validate (auth.ldap) and attributePattern. The rest (a file that is there, a filter that compiles) is the server's.
  const ATTRIBUTE = /^[A-Za-z][A-Za-z0-9-]*$/;

  function validate(value: unknown): Record<string, string> {
    const e: Record<string, string> = {};
    const l = (value ?? {}) as Ldap;
    if (l.url !== undefined && !/^ldaps?:\/\//.test(l.url)) e.url = t('settings.form.ldap.err.url');
    if (l.user_filter !== undefined && l.user_filter.split('%s').length !== 2) e.user_filter = t('settings.form.ldap.err.filter');
    if (l.user_attribute !== undefined && !ATTRIBUTE.test(l.user_attribute)) e.user_attribute = t('settings.form.ldap.err.attribute');
    if (l.group_member_attribute !== undefined && !ATTRIBUTE.test(l.group_member_attribute)) e.group_member_attribute = t('settings.form.ldap.err.attribute');
    for (const list of ['operator_groups', 'reader_groups'] as const) {
      l[list]?.forEach((g, i) => {
        if (g.trim() === '') e[`${list}[${i}]`] = t('settings.form.ldap.err.group');
      });
    }
    return e;
  }

  const form = formOf('auth.ldap', {
    known: [
      'url',
      'start_tls',
      'ca_file',
      'insecure_skip_verify',
      'bind_dn',
      'bind_password_file',
      'user_base_dn',
      'user_filter',
      'user_attribute',
      'group_base_dn',
      'group_member_attribute',
      'operator_groups',
      'reader_groups',
    ],
    empty: () => ({}),
    validate,
  });

  // The proof is typed once, in the form, at the test; it is kept here, in the memory of this component (no store, no address, no storage),
  // and goes with the save, where the server tries the account again on the exact text. "See the diff" asks for none of it. It is
  // emptied as soon as the draft changes, after the save (done, or refused for a password) and when the section is left (this component
  // goes away with it).
  let account = $state('');
  let accountPassword = $state('');
  let current = $state('');
  const filled = $derived(account.trim() !== '' && accountPassword !== '' && current !== '');
  // The draft that a test succeeded on (its signature): a draft that changed since has no test.
  let tested = $state('');
  const sig = $derived(form.draft === undefined ? '' : signature($state.snapshot(form.draft)));
  const gate = $derived(tested === '' || tested !== sig ? t('settings.form.ldap.mustTest') : filled ? '' : t('settings.ldap.needProofOnce'));
  function forget() {
    accountPassword = current = '';
    tested = '';
  }
  let seen = '';
  $effect(() => {
    const now = sig;
    if (now !== seen) {
      seen = now;
      forget();
    }
  });
  const proof = {
    ready: () => filled,
    get: () => (filled ? { current_password: current, ldap_test: { name: account.trim(), password: accountPassword } } : null),
    clear: forget,
  };

  const yesNo = [
    { value: false, text: t('settings.form.ldap.no') },
    { value: true, text: t('settings.form.ldap.yes') },
  ];
</script>

{#snippet unset()}<Default section="auth.ldap" />{/snippet}

<SettingsFormPane {form} {info} {locked} onchange={() => { forget(); onchange(); }} {onlost} {onsee} drawing={untouched(info) ? unset : undefined} {gate} {proof}>
  {#snippet fields()}
    <div class="two">
      <FormField {form} path="url" label={t('settings.form.ldap.url')} yamlKey="auth.ldap.url" hint={t('settings.form.ldap.urlHint')} mono placeholder="ldaps://" />
      <FormToggle {form} path="start_tls" label={t('settings.form.ldap.startTls')} yamlKey="auth.ldap.start_tls" hint={t('settings.form.ldap.startTlsHint')} choices={yesNo} fallback={false} />
      <FormSecret {form} path="ca_file" label={t('settings.form.ldap.ca')} yamlKey="auth.ldap.ca_file" hint={t('settings.form.ldap.caHint')} />
      <FormToggle
        {form}
        path="insecure_skip_verify"
        label={t('settings.form.ldap.verify')}
        yamlKey="auth.ldap.insecure_skip_verify"
        hint={t('settings.form.ldap.verifyHint')}
        choices={[
          { value: false, text: t('settings.form.ldap.verified') },
          { value: true, text: t('settings.form.ldap.unverified') },
        ]}
        fallback={false}
      />
      <FormField {form} path="bind_dn" label={t('settings.form.ldap.bindDn')} yamlKey="auth.ldap.bind_dn" mono />
      <FormSecret {form} path="bind_password_file" label={t('settings.form.ldap.bindPassword')} yamlKey="auth.ldap.bind_password_file" hint={t('settings.form.ldap.bindPasswordHint')} />
      <FormField {form} path="user_base_dn" label={t('settings.form.ldap.userBase')} yamlKey="auth.ldap.user_base_dn" mono />
      <FormField {form} path="user_filter" label={t('settings.form.ldap.filter')} yamlKey="auth.ldap.user_filter" hint={t('settings.form.ldap.filterHint')} mono placeholder="(uid=%s)" />
      <FormField {form} path="user_attribute" label={t('settings.form.ldap.userAttribute')} yamlKey="auth.ldap.user_attribute" mono placeholder="uid" />
      <FormField {form} path="group_base_dn" label={t('settings.form.ldap.groupBase')} yamlKey="auth.ldap.group_base_dn" hint={t('settings.form.ldap.groupBaseHint')} mono />
      <FormField {form} path="group_member_attribute" label={t('settings.form.ldap.memberAttribute')} yamlKey="auth.ldap.group_member_attribute" hint={t('settings.form.ldap.memberAttributeHint')} mono placeholder="member" />
    </div>
    <FormList {form} path="operator_groups" label={t('settings.form.ldap.operators')} yamlKey="auth.ldap.operator_groups" hint={t('settings.form.ldap.groupsHint')} addLabel={t('settings.form.ldap.addGroup')} />
    <FormList {form} path="reader_groups" label={t('settings.form.ldap.readers')} yamlKey="auth.ldap.reader_groups" addLabel={t('settings.form.ldap.addGroup')} />
    <SettingsLdap keep bind:account bind:accountPassword bind:current value={form.draft} preset={session.info?.user} {onlost} ontest={(r, tried) => (tested = r.ok ? signature(tried) : '')} />
    <p class="muted small">{t('settings.form.ldap.rescue')}</p>
  {/snippet}
  {#snippet proofFields()}
    {#if filled}
      <p class="bar-note muted small" data-testid="settings-ldap-kept">{t('settings.ldap.kept')}</p>
    {:else}
      <SettingsLdap keep bind:account bind:accountPassword bind:current {onlost} />
    {/if}
  {/snippet}
</SettingsFormPane>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
</style>
