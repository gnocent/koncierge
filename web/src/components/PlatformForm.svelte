<script lang="ts">
  // The form of a new platform access: a name, the groups of the directory that it may represent and the addresses its secret may come from,
  // one entry per line. What is wrong is said under the field with its line, before anything is sent; the button waits. The name taken is the
  // only refusal that comes from the server in the normal way, and it keeps the form filled.
  import FormShell from './form/FormShell.svelte';
  import { ApiError, platformApi, type PlatformAccess } from '../lib/api';
  import { t } from '../lib/i18n';
  import { addressErrors, groupErrors, lines, MAX_IPS, MAX_NAME, NAME_CHARS, type LineError } from '../lib/platform';

  let { oncreated, oncancel }: { oncreated: (a: PlatformAccess & { secret: string }) => void; oncancel: () => void } = $props();

  let name = $state('');
  let groups = $state('');
  let ips = $state('');
  // What was touched shows its errors, and leaving a field touches the ones before it; the button waits for every one, touched or not.
  let touched = $state({ name: false, groups: false, ips: false });
  const leave = (field: 'name' | 'groups' | 'ips') => {
    touched.name = true;
    if (field !== 'name') touched.groups = true;
    if (field === 'ips') touched.ips = true;
  };
  let busy = $state(false);
  let taken = $state('');
  let failure = $state('');
  const uid = $props.id();

  const size = $derived([...name.trim()].length);
  const nameError = $derived(taken ? t('settings.platform.err.taken', { name: taken }) : size === 0 ? t('settings.platform.err.name') : size > MAX_NAME ? t('settings.platform.err.nameLong', { n: size }) : !NAME_CHARS.test(name.trim()) ? t('settings.platform.err.nameChars') : '');
  const nameInvalid = $derived(size === 0 || size > MAX_NAME || !NAME_CHARS.test(name.trim()));
  const groupLines = $derived(lines(groups));
  const ipLines = $derived(lines(ips));
  const groupErrs = $derived(groupLines.length === 0 ? [] : groupErrors(groups));
  const ipErrs = $derived(ipLines.length === 0 ? [] : addressErrors(ips));
  const ipCount = $derived(ipLines.length > MAX_IPS ? t('settings.platform.err.ipsMany', { n: ipLines.length }) : '');
  const invalid = $derived(nameInvalid || groupLines.length === 0 || groupErrs.length > 0 || ipLines.length === 0 || ipErrs.length > 0 || !!ipCount);

  const why = (e: LineError) => t(e.why === 'dn' ? 'settings.platform.err.dn' : e.why === 'all' ? 'settings.platform.err.all' : 'settings.platform.err.address');

  async function create(e: Event) {
    e.preventDefault();
    if (invalid || busy) return;
    busy = true;
    failure = '';
    try {
      oncreated(await platformApi.create(name.trim(), groupLines.map((l) => l.text), ipLines.map((l) => l.text)));
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && err.code === 'exists') taken = name.trim();
      else failure = (err as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="solo" aria-label={t('settings.platform.form.title')} data-testid="platform-form">
  <div class="phd"><h3>{t('settings.platform.form.title')}</h3></div>
  <div class="bar">
    <span><b>{t('settings.platform.permits.title')}</b> {t('settings.platform.permits.body')}</span>
  </div>
  <form class="stack" onsubmit={create}>
    <FormShell label={t('settings.platform.form.name')} labelFor="{uid}-name" error={touched.name || taken ? nameError : ''} hint={t('settings.platform.form.nameHint')} path="platform.name">
      <input id="{uid}-name" type="text" bind:value={name} oninput={() => { taken = ''; touched.name = true; }} onblur={() => leave('name')} autocomplete="off" spellcheck="false" aria-invalid={(touched.name || taken) && nameError ? 'true' : undefined} data-testid="platform-name" />
      {#if size > 48 || ((touched.name || taken) && nameError)}<span class="cnt" class:over={size > MAX_NAME} data-testid="platform-name-count">{size}/{MAX_NAME}</span>{/if}
    </FormShell>
    <FormShell label={t('settings.platform.form.groups')} labelFor="{uid}-groups" hint={t('settings.platform.form.groupsHint')} path="platform.groups">
      <textarea id="{uid}-groups" rows="3" bind:value={groups} oninput={() => (touched.groups = true)} onblur={() => leave('groups')} spellcheck="false" class:bad={touched.groups && (groupErrs.length > 0 || groupLines.length === 0)} aria-invalid={touched.groups && (groupErrs.length > 0 || groupLines.length === 0) ? 'true' : undefined} data-testid="platform-groups"></textarea>
      {#if touched.groups}
        <ul class="lerrs" data-testid="platform-groups-errors">
          {#if groupLines.length === 0}<li role="alert">{t('settings.platform.err.groupsNone')}</li>{/if}
          {#each groupErrs as e (e.line)}<li role="alert"><span><b>{t('settings.platform.err.line', { n: e.line })}</b> <span class="mono">{e.text}</span> {why(e)}</span></li>{/each}
        </ul>
      {/if}
    </FormShell>
    <FormShell label={t('settings.platform.form.ips')} labelFor="{uid}-ips" hint={t('settings.platform.form.ipsHint')} path="platform.ips">
      <textarea id="{uid}-ips" rows="3" bind:value={ips} oninput={() => (touched.ips = true)} onblur={() => leave('ips')} spellcheck="false" class:bad={touched.ips && (ipErrs.length > 0 || ipLines.length === 0 || !!ipCount)} aria-invalid={touched.ips && (ipErrs.length > 0 || ipLines.length === 0 || !!ipCount) ? 'true' : undefined} data-testid="platform-ips"></textarea>
      {#if touched.ips}
        <ul class="lerrs" data-testid="platform-ips-errors">
          {#if ipLines.length === 0}<li role="alert">{t('settings.platform.err.ipsNone')}</li>{/if}
          {#if ipCount}<li role="alert">{ipCount}</li>{/if}
          {#each ipErrs as e (e.line)}<li role="alert"><span><b>{t('settings.platform.err.line', { n: e.line })}</b> <span class="mono">{e.text}</span> {why(e)}</span></li>{/each}
        </ul>
      {/if}
    </FormShell>
    {#if failure}<p class="fail" role="alert" data-testid="platform-failure">{t('common.error', { msg: failure })}</p>{/if}
    <div class="row actions">
      <button type="submit" class="go" disabled={invalid || busy} data-testid="platform-create">{t('settings.platform.form.create')}</button>
      <button type="button" onclick={oncancel} data-testid="platform-cancel">{t('settings.platform.form.cancel')}</button>
      <span class="muted small">{t('settings.platform.form.after')}</span>
    </div>
  </form>
</section>

<style>
  .solo {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .phd h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .stack {
    display: grid;
    gap: var(--s3);
    min-width: 0;
  }
  .bar {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
  }
  textarea {
    width: 100%;
    resize: vertical;
    font-family: var(--mono);
    font-size: var(--t2);
    line-height: 1.5;
  }
  textarea.bad {
    border-color: var(--bad);
  }
  input {
    width: 100%;
    min-width: 0;
  }
  .cnt {
    font-size: var(--t1);
    color: var(--muted);
  }
  .cnt.over {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .lerrs {
    list-style: none;
    margin: var(--s1) 0 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
    color: var(--bad-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .fail {
    margin: 0;
    color: var(--bad-ink);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .actions {
    gap: var(--s2) var(--s2);
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
  .go:disabled {
    background: var(--layer);
    color: var(--muted);
    border-color: var(--border);
    box-shadow: none;
  }
</style>
