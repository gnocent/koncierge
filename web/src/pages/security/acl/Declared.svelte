<script lang="ts">
  // What a super administrator declares of the settings that the brokers hide: super.users, and what a resource without ACL is. Nothing is
  // written to Kafka. The server checks again, in English: what is refused here is said in the language.
  import { untrack } from 'svelte';
  import Blocks from '../../../components/Blocks.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import { api } from '../../../lib/api';
  import type { SecuritySettings } from '../../../lib/api/security';
  import { t, type Key } from '../../../lib/i18n';

  let {
    cluster,
    settings,
    hidden,
    onclose,
    onchange,
  }: {
    cluster: string;
    settings: SecuritySettings;
    /** What the brokers hide: only that can be declared. */
    hidden: { supers: boolean; byDefault: boolean };
    onclose: () => void;
    /** A declaration was made: the page reads again. */
    onchange?: () => void;
  } = $props();

  type Allow = 'closed' | 'open' | 'unsaid';
  const MAX_NAMES = 100;
  const MAX_LEN = 1024;

  // The form starts from what is declared, and a later reading of the page changes nothing in it.
  const was = untrack(() => settings);
  let names = $state<string[]>(was.declared?.super_users ? [...(was.super_users ?? [])] : []);
  let allow = $state<Allow>(was.declared?.allow_everyone ? (was.allow_everyone_if_no_acl ? 'open' : 'closed') : 'unsaid');
  let draft = $state('');
  let error = $state('');
  let busy = $state(false);

  /** The reason why a name is refused; '' when it is fine. */
  function refusal(raw: string): string {
    const n = raw.trim();
    const i = n.indexOf(':');
    if (n === '' || i < 1 || i === n.length - 1) return t('security.declared.err.form', { name: n });
    if (n === 'User:*') return t('security.declared.err.everyone');
    if (n.includes(';')) return t('security.declared.err.semicolon', { name: n });
    if (/\p{Cc}/u.test(n)) return t('security.declared.err.control');
    if ([...n].length > MAX_LEN) return t('security.declared.err.long');
    return '';
  }

  /** Takes the name being written; false when it is refused (the reason is said). */
  function add(): boolean {
    const n = draft.trim();
    if (n === '') return true;
    const why = refusal(n) || (names.length >= MAX_NAMES && !names.includes(n) ? t('security.declared.err.many') : '');
    if (why) {
      error = why;
      return false;
    }
    if (!names.includes(n)) names = [...names, n];
    draft = '';
    error = '';
    return true;
  }

  async function save() {
    if (!add()) return;
    busy = true;
    try {
      await api.declareSecurity(cluster, { ...(hidden.supers && { super_users: names }), ...(hidden.byDefault && { allow_everyone: allow === 'unsaid' ? null : allow === 'open' }) });
      onchange?.();
      onclose();
    } catch (e) {
      error = t('security.declared.err.failed', { msg: e instanceof Error ? e.message : String(e) });
    } finally {
      busy = false;
    }
  }

  const choices = $derived((['closed', 'open', 'unsaid'] as const).map((v) => ({ value: v as Allow, text: t(`security.declared.${v}` as Key) })));
  const spaced = (n: string) => n.includes(', ');
</script>

<form onsubmit={(e) => { e.preventDefault(); void save(); }} data-testid="security-declared-form">
  <p>{t(hidden.supers && hidden.byDefault ? 'security.declared.note' : 'security.declared.noteOne')}</p>
  {#if hidden.supers}
    <h5>{t('security.ind.supers')}</h5>
    <ul data-testid="security-declared-names">
      {#each names as n (n)}
        <li>
          <CurveIcon name="shield" size={16} />
          <b>{n}</b>
          <button type="button" aria-label={t('security.declared.remove', { name: n })} onclick={() => (names = names.filter((x) => x !== n))} data-testid="security-declared-remove">×</button>
          {#if spaced(n)}<small>{t('security.declared.spaces')}</small>{/if}
        </li>
      {/each}
    </ul>
    <input type="text" autocomplete="off" spellcheck="false" aria-label={t('security.declared.field')} placeholder={t('security.declared.placeholder')} bind:value={draft} onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } }} data-testid="security-declared-input" />
  {/if}
  {#if hidden.byDefault}
    <h5>{t('security.declared.default')}</h5>
    <Blocks label={t('security.declared.default')} bare {choices} value={allow} onchange={(v: Allow) => (allow = v)} name="security-declared-allow" />
  {/if}
  {#if error}<p class="bad" role="alert" data-testid="security-declared-error">{error}</p>{/if}
  <p class="row">
    <button type="submit" class="act" disabled={busy} data-testid="security-declared-save">{t('security.declared.save')}</button>
    <button type="button" class="act" onclick={onclose} data-testid="security-declared-cancel">{t('security.declared.cancel')}</button>
  </p>
</form>

<style>
  h5 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  p,
  small {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  small {
    flex-basis: 100%;
    font-size: var(--t1);
  }
  ul {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    max-height: 18rem;
    margin: 0 0 var(--s1);
    padding: 0;
    overflow-y: auto;
    list-style: none;
  }
  li {
    display: flex;
    flex: none;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    min-height: 32px;
    padding: 0 var(--s2);
    box-sizing: border-box;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
  }
  li b {
    flex: 1;
    min-width: 0;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  li button {
    padding: 0 var(--s1);
    border: 0;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  input {
    width: 100%;
    box-sizing: border-box;
    border-style: dashed;
  }
  .row {
    display: flex;
    gap: var(--s2);
    margin-top: var(--s3);
  }
  .bad {
    margin-top: var(--s2);
    color: var(--bad-ink);
  }
</style>
