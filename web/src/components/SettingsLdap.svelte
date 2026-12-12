<script lang="ts">
  // The proof that a change of the directory carries, and the button that tries it. The server takes a change of `auth.ldap` only with a
  // real account tried against the new directory and the current password of whoever saves (so that a stolen session cannot point the
  // directory, and the password of its service account, elsewhere). The passwords live in this component and nowhere else: not in the
  // state of the page, not in a draft, not in an address, not in the console. `take` hands them over once, for one request, and
  // empties the fields in the same breath: what a request needed has to be typed again for the next.
  // With `keep` (the form and the YAML text of the directory) the proof is typed once instead: the button "Test" does not empty the fields,
  // `proof` hands the same proof over again for the save (the server tries the account once more there), and the page calls `clear` when the
  // draft changes and after the save. The passwords stay in memory of the component that holds them: never in an address, a storage, a store.
  import { onMount } from 'svelte';
  import { ApiError } from '../lib/api';
  import { t, tk } from '../lib/i18n';
  import { problemOf, settingsApi, spendsProof, type DirectoryTest, type LdapProof, type SettingsProblem } from '../lib/settings';
  import SettingsLdapTest from './SettingsLdapTest.svelte';

  // `text` is the text of the section being edited, which the button "Test" tries; the form of the directory gives its `value` (JSON) instead,
  // and hears the result by `ontest` (with the value that was tried); a rollback and an import have neither (the save itself tries the
  // account), and the button is not offered.
  let {
    text,
    value,
    ontest,
    preset,
    onlost,
    keep = false,
    account = $bindable(''),
    accountPassword = $bindable(''),
    current = $bindable(''),
  }: {
    text?: string;
    value?: unknown;
    ontest?: (result: DirectoryTest, tried: unknown) => void;
    /** The account that the field starts with (the one signed in). */
    preset?: string;
    onlost: () => void;
    /** The proof is typed once and kept (see above). */
    keep?: boolean;
    /** Bound by a page that has to keep the proof while this component is not shown (the form, between its steps). */
    account?: string;
    accountPassword?: string;
    current?: string;
  } = $props();
  let busy = $state(false);
  let result = $state.raw<DirectoryTest | null>(null);
  let problem = $state.raw<SettingsProblem | null>(null);
  let failure = $state('');

  onMount(() => {
    if (preset && !account) account = preset;
  });

  const filled = $derived(account.trim() !== '' && accountPassword !== '' && current !== '');

  /** Whether the three fields are filled: the page enables Verify and Save on it. */
  export function ready() {
    return filled;
  }

  /** The proof as it stands, the fields kept (with `keep`). */
  export function proof(): LdapProof | null {
    if (!filled) return null;
    return { current_password: current, ldap_test: { name: account.trim(), password: accountPassword } };
  }

  /** Empties the two passwords. */
  export function clear() {
    current = accountPassword = '';
  }

  /** The proof, once: the passwords are taken out of the fields, which are emptied. */
  export function take(): LdapProof | null {
    if (!filled) return null;
    const proof = { current_password: current, ldap_test: { name: account.trim(), password: accountPassword } };
    current = accountPassword = '';
    return proof;
  }

  // A result is the one of a text: another text has none.
  $effect(() => {
    void text;
    void (value === undefined ? undefined : JSON.stringify(value));
    result = null;
    problem = null;
    failure = '';
  });

  async function run() {
    const sent = keep ? proof() : take();
    if (!sent || busy || (text === undefined && value === undefined)) return;
    busy = true;
    result = null;
    problem = null;
    failure = '';
    const tried = value === undefined ? undefined : $state.snapshot(value);
    try {
      result = text !== undefined ? await settingsApi.ldapTest({ text, ...sent }) : await settingsApi.ldapTest({ value: tried, ...sent });
      ontest?.(result, tried);
    } catch (e) {
      if (e instanceof ApiError && e.status === 404 && !problemOf(e)) onlost();
      else if (problemOf(e)) {
        problem = problemOf(e);
        // Refused for a password (or by the brake): what was typed is spent.
        if (keep && spendsProof(problem)) clear();
      } else failure = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="box" data-testid="settings-ldap">
  <h4>{t('settings.ldap.title')} <span class="req">{t(keep ? 'settings.ldap.requiredOnce' : 'settings.ldap.required')}</span></h4>
  <p class="muted small">{t(keep ? 'settings.ldap.introOnce' : 'settings.ldap.intro')}</p>
  <div class="fields">
    <label class="fld">
      <span>{t('settings.ldap.account')}</span>
      <input type="text" bind:value={account} autocomplete="off" autocapitalize="off" spellcheck="false" data-testid="settings-ldap-account" />
    </label>
    <label class="fld">
      <span>{t('settings.ldap.accountPassword')}</span>
      <input type="password" bind:value={accountPassword} autocomplete="off" data-testid="settings-ldap-account-password" />
    </label>
    <label class="fld">
      <span>{t('settings.ldap.current')}</span>
      <input type="password" bind:value={current} autocomplete="current-password" data-testid="settings-ldap-current" />
    </label>
  </div>
  {#if text !== undefined || value !== undefined}
    <div class="row actions">
      <button type="button" onclick={run} disabled={!filled || busy} data-testid="settings-ldap-test">{t('settings.ldap.test')}</button>
      <span class="muted small">{t('settings.ldap.testNote')}</span>
    </div>
  {/if}
  {#if result}
    <SettingsLdapTest test={result} />
  {:else if problem}
    <div class="bar bad" role="alert" data-testid="settings-ldap-problem" data-code={problem.code}>
      {tk(`settings.error.${problem.code}`, { msg: problem.error }, problem.error)}
    </div>
  {:else if failure}
    <div class="bar bad" role="alert" data-testid="settings-ldap-problem">{t('common.error', { msg: failure })}</div>
  {/if}
</section>

<style>
  .box {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  h4 {
    margin: 0;
    font-size: var(--t2);
  }
  .req {
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .fields {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr));
    gap: var(--s2);
  }
  .fld {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    min-width: 0;
  }
  .fld > span {
    color: var(--muted);
  }
  .fld input {
    width: 100%;
    min-width: 0;
  }
  .bar {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid color-mix(in srgb, var(--bad) 45%, var(--border));
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
</style>
