<script lang="ts">
  // Export and import of the settings as a YAML file. The export is the text as it was saved, never a structure written again, so no
  // secret is in it; the whole document adds the bootstrap sections, and leaves out what the configuration file keeps for a secret
  // written inline. The import is tried first (a dry run): what it would change section by section, what it ignores (the bootstrap
  // keys, which only the file sets), what it refuses (all or nothing) and the first error of the validation; only then is it applied.
  import Blocks from './Blocks.svelte';
  import SettingsApplied from './SettingsApplied.svelte';
  import SettingsDiff from './SettingsDiff.svelte';
  import SettingsLdap from './SettingsLdap.svelte';
  import SettingsLdapTest from './SettingsLdapTest.svelte';
  import SettingsMaskingNote from './SettingsMaskingNote.svelte';
  import SettingsWeaker from './SettingsWeaker.svelte';
  import { ApiError } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { confirmedOf, exportUrl, maskingHot, problemOf, RETRYABLE, settingsApi, shownWeaker, type ImportResult, type SettingsOverview, type SettingsProblem, type Weakening } from '../lib/settings';

  // The import stays open in the repair mode (the file alone is read, or no version held at the start): it is how the settings are repaired,
  // and what the server answers to it is shown as it is.
  let { overview, onchange, onlost }: { overview: SettingsOverview; onchange: () => void; onlost: () => void } = $props();

  // The largest document the server takes (1 MiB); a larger file is not read.
  const MAX = 1024 * 1024;

  // --- export ----------------------------------------------------------------------------------------------------
  let scope = $state<'settings' | 'full'>('settings');
  const fileName = $derived(`koncierge-${scope === 'full' ? 'config' : 'settings'}-v${overview.saved}.yaml`);
  const kept = $derived(overview.sections.filter((s) => s.where === 'file' && s.reason === 'secret_inline'));

  // --- import ----------------------------------------------------------------------------------------------------
  let text = $state('');
  let fileLabel = $state('');
  let preview = $state.raw<ImportResult | null>(null);
  let previewed = $state('');
  let problem = $state.raw<SettingsProblem | null>(null);
  let failure = $state('');
  let done = $state.raw<ImportResult | null>(null);
  let comment = $state('');
  let busy = $state(false);
  let confirmed = $state(false);

  // The box of the confirmation, which asks the current password when a weakening can send a secret elsewhere, and a refusal it can answer.
  let box = $state<ReturnType<typeof SettingsWeaker> | null>(null);
  let retry = $state.raw<SettingsProblem | null>(null);
  // The list of the last refusal that gave one: the box shows it, whole, and the write confirms exactly it.
  let learnt = $state.raw<Weakening[] | null>(null);
  // An import that changes the directory carries the proof of the directory (a real account tried, the current password), as the section
  // does: the preview refuses it for lack of the proof (ldap_needs_test), then the fields are offered and the preview is asked again.
  let needsProof = $state(false);
  let ldap = $state<ReturnType<typeof SettingsLdap> | null>(null);
  const proofReady = $derived(!needsProof || !!ldap?.ready());

  const stale = $derived(!!preview && previewed !== text);
  const weaker = $derived(shownWeaker(preview?.weaker, learnt));
  const boxReady = $derived(weaker.length === 0 || (box?.ready() ?? true));
  const applicable = $derived(!!preview && !stale && !!preview.can_apply && (preview.changed?.length ?? 0) > 0 && boxReady && proofReady && (weaker.length === 0 || confirmed));

  function reset() {
    preview = problem = done = retry = learnt = null;
    failure = '';
    confirmed = false;
  }

  function edit(v: string) {
    text = v;
    needsProof = false;
    fileLabel = '';
    done = null;
  }

  async function pickFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const f = input.files?.[0];
    input.value = '';
    if (!f) return;
    reset();
    needsProof = false;
    if (f.size > MAX) {
      failure = t('settings.import.tooLarge');
      return;
    }
    text = await f.text();
    fileLabel = `${f.name} · ${Math.max(1, Math.round(f.size / 1024))} Ko`;
  }

  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 404 && !problemOf(e)) {
      onlost();
      return;
    }
    const p = problemOf(e);
    if (p) problem = p;
    else failure = (e as Error).message;
  }

  async function tryIt() {
    if (busy || !text.trim()) return;
    // The proof, once it is offered, goes with the preview too (the server then tries the document as it would apply it).
    const proof = needsProof ? ldap?.take() : undefined;
    busy = true;
    reset();
    try {
      preview = await settingsApi.import({ base_version: overview.saved, text, dry_run: true, ...proof });
      previewed = text;
      if (preview.refused?.some((r) => r.code === 'ldap_needs_test')) needsProof = true;
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }

  async function apply() {
    if (busy || !applicable) return;
    // The password leaves with this request, and the field is emptied (the proof of the directory carries its own).
    const proof = needsProof ? ldap?.take() : undefined;
    if (needsProof && !proof) return;
    const password = needsProof ? undefined : box?.take();
    busy = true;
    retry = null;
    const sent = text;
    try {
      done = await settingsApi.import({
        base_version: overview.saved,
        text: sent,
        comment: comment.trim() || undefined,
        ...(confirmed ? { confirm_weaker: true, confirmed: confirmedOf(weaker) } : {}),
        ...(password ? { current_password: password } : {}),
        ...proof,
      });
      preview = problem = null;
      confirmed = false;
      needsProof = false;
      text = '';
      fileLabel = '';
      comment = '';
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

  const statusWord = (s: string) => t(`settings.import.status.${s}` as 'settings.import.status.added');
  /** Where an error of the document is: the section and the line in its text, or the line in the file. */
  const where = (p: SettingsProblem) => (p.section ? `${tk(`settings.name.${p.section}`)}${p.line ? `, ${t('settings.line', { n: p.line })}` : ''}` : p.line ? t('settings.import.fileLine', { n: p.line }) : '');
</script>

<div class="cols">
  <section class="box" aria-label={t('settings.export.title')} data-testid="settings-export">
    <h4>{t('settings.export.title')}</h4>
    <Blocks
      label={t('settings.export.scope')}
      name="settings-scope"
      value={scope}
      choices={[
        { value: 'settings', text: t('settings.export.settings') },
        { value: 'full', text: t('settings.export.full') },
      ]}
      onchange={(v) => (scope = v)}
    />
    <p class="muted small">{scope === 'full' ? t('settings.export.fullNote') : t('settings.export.settingsNote', { n: overview.saved })}</p>
    {#if scope === 'full' && kept.length}
      <p class="muted small" data-testid="settings-export-left">{t('settings.export.left', { names: kept.map((s) => tk(`settings.name.${s.key}`)).join(', ') })}</p>
    {/if}
    <div class="row actions">
      <a class="btn go" href={exportUrl(scope)} download data-testid="settings-export-link">{t('settings.export.download', { name: fileName })}</a>
      <span class="muted small">{t('settings.export.audited')}</span>
    </div>
  </section>

  <section class="box" aria-label={t('settings.import.title')} data-testid="settings-import">
    <h4>{t('settings.import.title')}</h4>
    <div class="drop">
      <label class="fld">
        <span><b>{t('settings.import.drop')}</b> {t('settings.import.dropHint')}</span>
        <input type="file" accept=".yaml,.yml,text/yaml,text/plain" onchange={pickFile} data-testid="settings-import-file" aria-label={t('settings.import.file')} />
      </label>
      {#if fileLabel}<p class="small mono" data-testid="settings-import-name">{fileLabel}</p>{/if}
      <textarea
        data-testid="settings-import-text"
        aria-label={t('settings.import.text')}
        value={text}
        oninput={(e) => edit(e.currentTarget.value)}
        rows="8"
        spellcheck="false"
      ></textarea>
    </div>
    <div class="row actions">
      <button type="button" onclick={tryIt} disabled={busy || !text.trim()}>{t('settings.import.try')}</button>
      <span class="muted small">{t('settings.import.tryNote')}</span>
    </div>

    {#if done}
      {#if done.status === 'saved'}
        <SettingsApplied result={done} head={t('settings.import.done', { n: done.version?.id ?? 0 })} testid="settings-imported" />
        {#if done.ldap_test}<SettingsLdapTest test={done.ldap_test} />{/if}
      {:else}
        <div class="toast" role="status" data-testid="settings-imported"><div><b>{t('settings.import.unchanged')}</b></div></div>
      {/if}
    {/if}

    {#if failure}
      <div class="bar bad" role="alert" data-testid="settings-import-error">{t('common.error', { msg: failure })}</div>
    {:else if problem?.code === 'version_conflict'}
      <div class="bar warn" role="status" data-testid="settings-conflict">
        <span><b>{t('settings.conflict.by', { who: problem.by ?? '' })}</b> {t('settings.import.conflict', { n: problem.current ?? 0, when: problem.ts ? dateTime(problem.ts) : '' })}</span>
      </div>
    {:else if problem}
      <div class="bar bad" role="alert" data-testid="settings-import-error">
        <span><b>{t('settings.import.refused')}</b> {tk(`settings.error.${problem.code}`, { msg: problem.error }, problem.error)}</span>
      </div>
    {/if}

    {#if preview}
      <div class="stack" data-testid="settings-preview">
        <h5>{t('settings.import.preview')}</h5>
        {#if stale}<div class="bar warn" role="status">{t('settings.import.stale')}</div>{/if}

        {#if preview.error}
          <div class="bar bad" role="alert" data-testid="settings-import-error">
            <span>
              <b>{t('settings.import.refused')}</b>
              {#if where(preview.error)}<span class="mono">{where(preview.error)}</span> : {/if}{preview.error.error}
            </span>
          </div>
        {/if}

        {#if preview.refused?.length}
          <div class="bar bad" role="alert" data-testid="settings-import-refused">
            <span>
              <b>{tn('settings.import.refusedSections', preview.refused.length)}</b>
              {t('settings.import.allOrNothing')}
            </span>
          </div>
          <ul class="chg">
            {#each preview.refused as r (r.section)}
              <li data-refused={r.section}>
                <span class="chip">{tk(`settings.name.${r.section}`)}</span>
                <span>{tk(`settings.refused.${r.code}`, { msg: r.reason }, r.reason)}</span>
                {#if r.fields?.length}<span class="mono">{r.fields.join(', ')}</span>{/if}
              </li>
            {/each}
          </ul>
        {/if}

        {#if preview.sections.length}
          <ul class="chg" data-testid="settings-import-sections">
            {#each preview.sections as s (s.key)}
              <li data-imported={s.key} data-status={s.status}>
                <span class="chip">{tk(`settings.name.${s.key}`)}</span>
                <b>{statusWord(s.status)}</b>
                {#if s.status !== 'unchanged'}
                  {t('settings.diff.lines', { added: s.added, removed: s.removed })}
                  <span class="tg {s.apply === 'restart' ? 'cold' : 'hot'}">{t(s.apply === 'hot' ? 'settings.tag.hot' : s.apply === 'partial' ? 'settings.tag.partialMode' : 'settings.tag.cold')}</span>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}

        {#if preview.ignored.length}
          <div class="bar warn" role="status" data-testid="settings-import-ignored">
            <span><b>{t('settings.import.ignored')}</b> <span class="mono">{preview.ignored.join(', ')}</span>. {t('settings.import.ignoredWhy')}</span>
          </div>
        {/if}

        {#if preview.can_apply}
          {#if (preview.changed?.length ?? 0) === 0}
            <div class="bar ok" role="status" data-testid="settings-nothing">{t('settings.import.nothing')}</div>
          {:else}
            <div class="bar ok" role="status" data-testid="settings-valid">{t('settings.import.valid')}</div>
            {#if preview.diff?.length}
              <details>
                <summary>{t('settings.import.lines')}</summary>
                <SettingsDiff diff={preview.diff} />
              </details>
            {/if}
            {#if maskingHot(preview.diff)}<SettingsMaskingNote diff={preview.diff} done={false} />{/if}
            {#if weaker.length}<SettingsWeaker bind:this={box} {weaker} bind:confirmed password={!needsProof} />{/if}
            {#if retry}
              <div class="bar bad" role="alert" data-testid="settings-import-error" data-code={retry.code}>{tk(`settings.error.${retry.code}`, { msg: retry.error }, retry.error)}</div>
              {#if retry.test}<SettingsLdapTest test={retry.test} />{/if}
            {/if}
            <label class="fld">
              <span>{t('settings.comment')} <span class="muted">{t('settings.comment.hint')}</span></span>
              <input type="text" maxlength="500" bind:value={comment} aria-label={t('settings.comment.label')} />
            </label>
          {/if}
        {/if}

        {#if needsProof}<SettingsLdap bind:this={ldap} {onlost} />{/if}

        <div class="row actions">
          <button type="button" class="go" onclick={apply} disabled={!applicable || busy}>{t('settings.import.apply', { n: overview.saved + 1 })}</button>
          <button
            type="button"
            onclick={() => {
              reset();
              needsProof = false;
            }}>{t('settings.rollback.cancel')}</button
          >
          {#if applicable}<span class="muted small">{preview.applies === 'hot' ? t('settings.applies.hot') : t('settings.applies.restart')}</span>{/if}
        </div>
      </div>
    {/if}
  </section>
</div>

<style>
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 22rem), 1fr));
    gap: var(--s3);
    align-items: start;
  }
  .box {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .stack {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  h4,
  h5 {
    margin: 0;
    font-size: var(--t2);
  }
  h5 {
    font-size: var(--t1);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .drop {
    display: grid;
    gap: var(--s1);
    padding: var(--s3);
    border: 2px dashed var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t1);
    background: var(--layer);
    min-width: 0;
  }
  .drop textarea {
    width: 100%;
    min-width: 0;
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.5;
    resize: vertical;
  }
  .drop input[type='file'] {
    max-width: 100%;
  }
  .btn {
    display: inline-block;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    overflow-wrap: anywhere;
  }
  .btn:hover {
    text-decoration: none;
  }
  .go {
    background: var(--go-bg);
    color: var(--go-ink);
    border-color: var(--go-border);
    font-weight: 600;
    box-shadow: var(--go-shadow);
  }
  button.go:disabled {
    background: var(--layer);
    color: var(--muted);
    border-color: var(--border);
    box-shadow: none;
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
    min-width: 0;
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
  .toast {
    display: flex;
    gap: var(--s2);
    padding: var(--s2) var(--s2);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 9%, var(--panel));
    border: 1px solid color-mix(in srgb, var(--ok) 40%, var(--border));
    font-size: var(--t1);
  }
  .fld {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .fld > span {
    color: var(--muted);
  }
  .fld input[type='text'] {
    width: 100%;
    min-width: 0;
  }
</style>
