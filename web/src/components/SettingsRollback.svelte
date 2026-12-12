<script lang="ts">
  // Going back to a version: the server works out what the copy would change (a dry run), the screen says it, and only then a new
  // version is made, a copy of the old one. The history is never rewritten or erased. An old version may no longer validate with the
  // program that runs now: it is then said, and the text stays readable.
  import { untrack } from 'svelte';
  import SettingsApplied from './SettingsApplied.svelte';
  import SettingsDiff from './SettingsDiff.svelte';
  import SettingsLdap from './SettingsLdap.svelte';
  import SettingsLdapTest from './SettingsLdapTest.svelte';
  import SettingsMaskingNote from './SettingsMaskingNote.svelte';
  import SettingsWeaker from './SettingsWeaker.svelte';
  import { ApiError } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, tk } from '../lib/i18n';
  import { confirmedOf, exportUrl, maskingHot, problemOf, RETRYABLE, settingsApi, shownWeaker, type SettingVersion, type SettingsProblem, type Weakening, type WriteResult } from '../lib/settings';

  let {
    target,
    current,
    onclose,
    onchange,
    onview,
    onlost,
  }: {
    /** The version to go back to. */
    target: SettingVersion;
    /** The current version, the one the copy is made against. */
    current: number;
    onclose: () => void;
    /** A version was made. */
    onchange: () => void;
    /** Show the text of the target, when it cannot be copied. */
    onview: () => void;
    onlost: () => void;
  } = $props();

  let preview = $state.raw<WriteResult | null>(null);
  let problem = $state.raw<SettingsProblem | null>(null);
  let failure = $state('');
  let done = $state.raw<WriteResult | null>(null);
  let comment = $state('');
  let busy = $state(false);
  let confirmed = $state(false);
  // The box of the confirmation, which asks the current password when a weakening can send a secret elsewhere, and a refusal that it can answer.
  let box = $state<ReturnType<typeof SettingsWeaker> | null>(null);
  let retry = $state.raw<SettingsProblem | null>(null);
  // The list of the last refusal that gave one: the box shows it, whole, and the write confirms exactly it.
  let learnt = $state.raw<Weakening[] | null>(null);
  const weaker = $derived(preview ? shownWeaker(preview.weaker, learnt) : []);
  const boxReady = $derived(weaker.length === 0 || (box?.ready() ?? true));
  // A version that changes the directory carries the proof of the directory (a real account tried, the current password), as the section
  // does: the preview says it is needed (422 ldap_needs_test), then the fields are offered and the preview is asked again with them.
  let needsProof = $state(false);
  let ldap = $state<ReturnType<typeof SettingsLdap> | null>(null);
  const proofReady = $derived(!needsProof || !!ldap?.ready());

  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 404 && !problemOf(e)) {
      onlost();
      return;
    }
    const p = problemOf(e);
    if (p?.code === 'ldap_needs_test') needsProof = true;
    if (p) problem = p;
    else failure = (e as Error).message;
  }

  async function verify() {
    const proof = ldap?.take();
    if (!proof || busy) return;
    busy = true;
    problem = null;
    failure = '';
    retry = learnt = null;
    try {
      preview = await settingsApi.rollback(target.id, { base_version: current, dry_run: true, ...proof });
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }

  $effect(() => {
    const [id, base] = [target.id, current];
    untrack(async () => {
      try {
        preview = await settingsApi.rollback(id, { base_version: base, dry_run: true });
      } catch (e) {
        fail(e);
      }
    });
  });

  async function create() {
    if (busy || !preview || !boxReady || !proofReady || (weaker.length > 0 && !confirmed)) return;
    // The password leaves with this request, and the field is emptied (the proof of the directory carries its own).
    const proof = needsProof ? ldap?.take() : undefined;
    if (needsProof && !proof) return;
    const password = needsProof ? undefined : box?.take();
    busy = true;
    retry = null;
    try {
      done = await settingsApi.rollback(target.id, {
        base_version: current,
        comment: comment.trim() || undefined,
        ...(confirmed ? { confirm_weaker: true, confirmed: confirmedOf(weaker) } : {}),
        ...(password ? { current_password: password } : {}),
        ...proof,
      });
      onchange();
    } catch (e) {
      const p = problemOf(e);
      if (p && RETRYABLE.includes(p.code)) {
        // The box stays, to be answered again: the password is typed again; when the server found more than what was shown,
        // its list is the one shown, whole, and the confirmation is to be given again.
        retry = p;
        if (p.weaker?.length) learnt = p.weaker;
        if (p.code === 'confirm_weaker') confirmed = false;
      } else {
        preview = null;
        fail(e);
      }
    } finally {
      busy = false;
    }
  }

  const words = $derived(preview?.diff.reduce((n, d) => n + d.added + d.removed, 0) ?? 0);
  const who = (a: string) => (a === 'system' ? t('settings.actor.system') : a);
</script>

<section class="box" class:refused={!!problem && problem.code === 'invalid_settings'} data-testid="settings-rollback" aria-label={t('settings.rollback.title', { id: target.id })}>
  {#if problem?.code === 'invalid_settings'}
    <h4>{t('settings.rollback.impossible', { id: target.id })}</h4>
    <div class="bar bad" role="alert">
      <span>
        <b>{t('settings.rollback.invalid')}</b>
        {problem.section ? tk(`settings.name.${problem.section}`) + (problem.line ? `, ${t('settings.line', { n: problem.line })}` : '') + ' : ' : ''}{problem.error}
      </span>
    </div>
    <p class="muted small">{t('settings.rollback.readable', { id: target.id })}</p>
    <div class="row actions">
      <button type="button" onclick={onview}>{t('settings.rollback.view', { id: target.id })}</button>
      <a href={exportUrl('settings', target.id)} download>{t('settings.versions.export', { n: target.id })}</a>
      <button type="button" onclick={onclose}>{t('common.close')}</button>
    </div>
  {:else if problem?.code === 'version_conflict'}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <div class="bar warn" role="status" data-testid="settings-conflict">
      <span><b>{t('settings.conflict.by', { who: problem.by ?? '' })}</b> {t('settings.conflict.body', { n: problem.current ?? 0, when: problem.ts ? dateTime(problem.ts) : '', base: current })}</span>
    </div>
    <div class="row actions"><button type="button" onclick={onclose}>{t('common.close')}</button></div>
  {:else if problem?.code === 'ldap_needs_test'}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <div class="bar warn" role="status" data-testid="settings-rollback-proof"><span><b>{t('settings.ldap.proofFor')}</b> {t('settings.ldap.proofForBody')}</span></div>
    <SettingsLdap bind:this={ldap} {onlost} />
    <div class="row actions">
      <button type="button" class="go" onclick={verify} disabled={busy || !proofReady}>{t('settings.ldap.verify')}</button>
      <button type="button" onclick={onclose}>{t('common.close')}</button>
    </div>
  {:else if problem || failure}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <div class="bar bad" role="alert">{problem ? tk(`settings.error.${problem.code}`, { msg: problem.error }, problem.error) : t('common.error', { msg: failure })}</div>
    <div class="row actions"><button type="button" onclick={onclose}>{t('common.close')}</button></div>
  {:else if done}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <SettingsApplied result={done} head={t('settings.rollback.done', { n: done.version?.id ?? 0, id: target.id })} testid="settings-rolled" />
    {#if done.ldap_test}<SettingsLdapTest test={done.ldap_test} />{/if}
    <div class="row actions"><button type="button" onclick={onclose}>{t('common.close')}</button></div>
  {:else if !preview}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <p class="muted loading">{t('common.loading')}</p>
  {:else if preview.status === 'unchanged'}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <div class="bar ok" role="status" data-testid="settings-nothing">{t('settings.rollback.nothing', { id: target.id })}</div>
    <div class="row actions"><button type="button" onclick={onclose}>{t('common.close')}</button></div>
  {:else}
    <h4>{t('settings.rollback.title', { id: target.id })}</h4>
    <p>{t('settings.rollback.body', { n: current + 1, id: target.id, when: dateTime(target.ts), who: who(target.actor) })}</p>
    <ul class="chg">
      {#each preview.diff as d (d.section)}
        <li data-changed={d.section}>
          <span class="chip">{tk(`settings.name.${d.section}`)}</span>
          {t('settings.diff.lines', { added: d.added, removed: d.removed })}
          <span class="tg {d.apply === 'restart' ? 'cold' : 'hot'}">{t(d.apply === 'hot' ? 'settings.tag.hot' : d.apply === 'partial' ? 'settings.tag.partialMode' : 'settings.tag.cold')}</span>
        </li>
      {/each}
    </ul>
    <details>
      <summary>{t('settings.rollback.lines', { n: words })}</summary>
      <SettingsDiff diff={preview.diff} />
    </details>
    <div class="bar ok" role="status"><span>{t('settings.rollback.valid', { id: target.id })}</span></div>
    {#if maskingHot(preview.diff)}<SettingsMaskingNote diff={preview.diff} done={false} />{/if}
    {#if weaker.length}<SettingsWeaker bind:this={box} {weaker} bind:confirmed password={!needsProof} />{/if}
    {#if needsProof}<SettingsLdap bind:this={ldap} {onlost} />{/if}
    {#if retry}
      <div class="bar bad" role="alert" data-testid="settings-rollback-refused" data-code={retry.code}>{tk(`settings.error.${retry.code}`, { msg: retry.error }, retry.error)}</div>
      {#if retry.test}<SettingsLdapTest test={retry.test} />{/if}
    {/if}
    <label class="fld">
      <span>{t('settings.comment')} <span class="muted">{t('settings.comment.hint')}</span></span>
      <input type="text" maxlength="500" bind:value={comment} aria-label={t('settings.comment.label')} />
    </label>
    <div class="row actions">
      <button type="button" class="go" onclick={create} disabled={busy || !boxReady || !proofReady || (weaker.length > 0 && !confirmed)}>{t('settings.rollback.create', { n: current + 1 })}</button>
      <button type="button" onclick={onclose}>{t('settings.rollback.cancel')}</button>
      <span class="muted small">{preview.applies === 'hot' ? t('settings.applies.hot') : t('settings.applies.restart')}</span>
    </div>
  {/if}
</section>

<style>
  .box {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--pick-border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .box.refused {
    border-color: color-mix(in srgb, var(--bad) 50%, var(--border));
  }
  h4 {
    margin: 0;
    font-size: var(--t2);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .chg {
    margin: 0;
    padding: 0;
    list-style: none;
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .chg li {
    display: flex;
    gap: var(--s1) var(--s2);
    flex-wrap: wrap;
    align-items: center;
  }
  .chip {
    display: inline-block;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
  }
  .tg {
    display: inline-flex;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    white-space: nowrap;
    line-height: 1.5;
  }
  .tg.hot {
    background: color-mix(in srgb, var(--ok) 14%, var(--surface));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
    color: var(--ok-ink);
  }
  .tg.cold {
    color: var(--muted);
  }
  .bar {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    font-size: var(--t1);
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .bar.bad {
    background: color-mix(in srgb, var(--bad) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }
  .bar.bad b {
    color: var(--bad-ink);
  }
  .bar.ok {
    background: color-mix(in srgb, var(--ok) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  .bar.warn {
    background: var(--note);
    border-color: var(--note-border);
    color: var(--note-ink);
  }
  .fld {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .fld > span {
    color: var(--muted);
  }
  .fld input {
    width: 100%;
    min-width: 0;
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
