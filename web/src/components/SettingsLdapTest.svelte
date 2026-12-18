<script lang="ts">
  // What a test of a directory saw, as the server says it: where it stopped when it did not succeed, and what it found (the account,
  // whether its own bind was accepted, how many groups, the global role they give, whether the person would be let in).
  import { t, tk } from '../lib/i18n';
  import type { DirectoryTest } from '../lib/settings';

  let { test }: { test: DirectoryTest } = $props();

  // The class of the error says what to check; an LDAP result code with no sentence of its own gets the generic one with the code.
  const cls = $derived(test.error_class ?? '');
  const classText = $derived(
    cls.startsWith('ldap_') ? tk(`settings.ldap.class.${cls}`, {}, t('settings.ldap.class.ldap', { code: cls.slice(5) })) : tk(`settings.ldap.class.${cls}`, {}, t('settings.ldap.class.other')),
  );

  const yes = (b: boolean) => (b ? t('settings.ldap.yes') : t('settings.ldap.no'));
</script>

<div class="result" class:ok={test.ok} class:bad={!test.ok} role="status" data-testid="settings-ldap-result" data-ok={test.ok} data-stage={test.stage ?? ''}>
  <b>{test.ok ? t('settings.ldap.ok') : tk(`settings.ldap.stage.${test.stage ?? ''}`, {}, t('settings.ldap.failed'))}</b>
  {#if !test.ok && cls}<span class="err" data-testid="settings-ldap-error" data-class={cls}>{classText}</span>{/if}
  <ul class="facts">
    {#if test.account}<li data-fact="account">{t('settings.ldap.fact.account')} <span class="mono">{test.account}</span></li>{/if}
    <li data-fact="found">{t('settings.ldap.fact.found')} <b>{yes(test.found)}</b></li>
    <li data-fact="bound">{t('settings.ldap.fact.bound')} <b>{yes(test.bound)}</b></li>
    <li data-fact="groups">{t('settings.ldap.fact.groups')} <b>{test.groups}</b></li>
    <li data-fact="role">{t('settings.ldap.fact.role')} <b>{t(`settings.ldap.role.${test.role}`)}</b></li>
    <li data-fact="would_login">{t('settings.ldap.fact.wouldLogin')} <b>{yes(test.would_login)}</b></li>
    <li data-fact="super_admin">{t('settings.ldap.fact.superAdmin')} <b>{yes(test.super_admin)}</b></li>
  </ul>
  {#if test.ok && !test.super_admin}
    <p class="nosuper" data-testid="settings-ldap-nosuper">{t('settings.ldap.noSuper')}</p>
  {/if}
</div>

<style>
  .result {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .result.ok {
    background: color-mix(in srgb, var(--ok) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  .result.bad {
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }
  .result.bad > b {
    color: var(--bad-ink);
  }
  .err {
    font-size: var(--t1);
  }
  .nosuper {
    margin: var(--s1) 0 0;
    padding: var(--s1) var(--s2);
    border-left: 3px solid var(--warn);
    background: var(--note);
    color: var(--note-ink);
  }
  .facts {
    margin: 0;
    padding-left: var(--s4);
    display: grid;
    gap: var(--s1);
  }
</style>
