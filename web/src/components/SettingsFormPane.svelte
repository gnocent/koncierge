<script lang="ts">
  // The frame of the form of a section: the fields (the `fields` snippet of the section) and, around them, the three steps of a save.
  // 1. The form; "See the diff" is off while a field is in error. 2. The diff of the YAML text of the section, as the server computes it from
  // the value (what the form rewrote without being touched shows too, the comments that go), the weakenings to tick one by one, the current
  // password when an address can receive a secret, a comment. 3. The version saved, and how it is put in force. Someone who saved meanwhile
  // is named and nothing of theirs is overwritten.
  import { onMount, setContext, type Snippet } from 'svelte';
  import { panel } from '../pages/settings/panel.svelte';
  import { changedValues, savedAt, type ValueChange } from '../pages/settings/values';
  import FormAdvanced from './form/FormAdvanced.svelte';
  import SettingsApplied from './SettingsApplied.svelte';
  import SettingsDiff from './SettingsDiff.svelte';
  import SettingsLdapTest from './SettingsLdapTest.svelte';
  import SettingsMaskingNote from './SettingsMaskingNote.svelte';
  import SettingsWeaker from './SettingsWeaker.svelte';
  import { dateTime } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { maskingHot, spendsProof, type LdapProof, type SettingsSection } from '../lib/settings';
  import { router } from '../lib/router.svelte';
  import type { SettingsForm } from '../lib/settingsForm.svelte';

  let {
    form,
    info,
    locked,
    onchange,
    onlost,
    onsee,
    fields,
    drawing,
    gate = '',
    proof,
    proofFields,
  }: {
    form: SettingsForm;
    info: SettingsSection;
    /** The server runs without the sections of the database (-settings-from-yaml, or no version held at the start): nothing can be saved. */
    locked: boolean;
    /** A version was saved: the page reads the sections again. */
    onchange: () => void;
    /** The server answered 404 to a super administrator: the role may have been taken away. */
    onlost: () => void;
    /** Shows what a version changed (the history). */
    onsee: (version: number) => void;
    /** The fields of the section. */
    fields: Snippet;
    /** The section drawn, in place of the fields while the address does not ask for the form (`edit`). */
    drawing?: Snippet;
    /** Why "See the diff" is held back by the section itself (the directory: no test yet), said in place of the hint; empty when it is open. */
    gate?: string;
    /** A section whose save carries a proof (the directory): typed once and kept by the section; `get` hands it over for the save only (the check of the diff asks for none), `ready` says whether it is there, `clear` empties it. */
    proof?: { ready: () => boolean; get: () => LdapProof | null; clear: () => void };
    /** What is shown under the diff for that proof: the notice that it is kept, or its fields when it is gone (refused for a password). */
    proofFields?: Snippet;
  } = $props();

  const drawn = $derived(!!drawing && !router.query.get('edit'));
  const key = $derived(info.key);
  const readOnly = $derived(info.read_only || locked);
  let box = $state<ReturnType<typeof SettingsWeaker> | null>(null);
  const boxReady = $derived(form.weaker.length === 0 || (box?.ready() ?? true));
  const hint = $derived.by(() => {
    const how = form.checked?.would_apply?.find((w) => w.key === key)?.apply ?? info.apply;
    return t(how === 'hot' ? 'settings.applies.hot' : how === 'partial' ? 'settings.applies.partial' : 'settings.applies.restart');
  });
  const stage = $derived(form.saved ? 3 : form.verified ? 2 : 1);
  const when = (ms?: number) => (ms ? dateTime(ms) : '');
  const proofReady = $derived(!proof || proof.ready());

  // The values that change against the saved version: counted at the foot, said above the differences, marked on their fields.
  const values = $derived(form.dirty ? changedValues(form.loaded?.value, form.draft) : []);
  setContext('settings-saved', (path: string) => (form.dirty ? savedAt(form.loaded?.value, form.draft, path) : null));
  const how = $derived(form.checked?.would_apply?.find((w) => w.key === key)?.apply ?? info.apply);
  const counted = $derived(`${tn('settingsFrame.values', values.length)}, ${t(`settingsFrame.values.${how}`)}`);
  const moved = $derived(form.checked?.changes?.find((c) => c.reordered?.count)?.reordered);
  const label = (c: ValueChange) => [c.item, c.key && tk(`settingsFrame.values.${c.key}`, {}, c.key)].filter(Boolean).join(' · ');

  const word = (v: string) => (v === 'true' || v === 'false' ? t(`settingsFrame.values.${v}`) : v || t('settingsFrame.values.unset'));

  $effect(() => {
    panel.draft = !form.saved && (form.dirty || form.conflict) ? { conflict: !!form.conflict, errors: form.errorCount, weaker: form.weaker.length > 0, how } : undefined;
    return () => (panel.draft = undefined);
  });

  // The commands of the first step stand on the line of the legend of the card.
  const footed = $derived(stage === 1 && !readOnly && !!form.loaded && form.failure !== 'novalue' && (!drawn || form.dirty || !!form.problem || !!form.checked));
  $effect(() => {
    if (!footed) return;
    panel.foot = commands;
    return () => (panel.foot = undefined);
  });

  onMount(() => {
    form.onlost = onlost;
    // Opened again: what is saved is read again, and a draft on top of it stays.
    void form.load(true);
  });

  async function save() {
    if (!boxReady || !proofReady) return;
    // The password of the box leaves with this request, and its field is emptied; the proof is sent as it was kept.
    const saved = await form.save(box?.take(), proof?.get() ?? undefined);
    // Spent by a save that went through or that was refused for a password: whatever else refuses (a confirmation, a conflict) keeps it.
    if (saved || spendsProof(form.problem)) proof?.clear();
    if (saved) onchange();
  }

  async function check() {
    await form.check();
  }
</script>

{#snippet commands()}
  <div class="row actions cmds">
    {#if form.blocked}<span class="muted small">{tn('settings.form.blocked', form.errorCount)}</span>{:else if gate}<span class="muted small">{gate}</span>{/if}
    {#if values.length}<b data-testid="settings-values-count">{counted}</b>{/if}
    <button type="button" onclick={() => form.discard()} disabled={!form.dirty && !form.problem && !form.checked}>{t('settingsFrame.values.cancel')}</button>
    <button type="button" class="go" onclick={check} disabled={!form.canCheck || form.busy || form.blocked || !!gate} title={t(form.canCheck ? 'settings.form.mustDiff' : 'settings.form.noChange')} data-testid="settings-form-diff">{t('settings.form.diff')}</button>
    <!-- Saving is offered once the differences have been seen: at the next step. -->
    <button type="button" disabled>{t('settingsForms.save')}</button>
  </div>
{/snippet}

<div class="stack" data-testid="settings-form" data-stage={stage}>
  {#if form.loaded?.replaces}
    <div class="bar warn" role="status" data-testid="settings-replaces">{t('settings.replaces', { n: form.loaded.text_version ?? 0, m: form.loaded.replaces })}</div>
  {/if}

  {#if stage > 1}
    <p class="steps" aria-label={t('settings.form.steps')}>
      <span>1 {t('settings.form.step.form')}</span> › <span class:on={stage === 2}>2 {t('settings.form.step.diff')}</span> ›
      <span class:on={stage === 3}>3 {form.saved ? t('settings.form.step.saved', { n: form.saved.version?.id ?? 0 }) : t('settings.form.step.save')}</span>
    </p>
  {/if}

  {#if form.failure === 'novalue'}
    <div class="bar bad" role="alert" data-testid="settings-error">{t('settings.form.novalue')}</div>
  {:else if form.failure}
    <div class="bar bad" role="alert" data-testid="settings-error">{t('common.error', { msg: form.failure })}</div>
  {/if}

  {#if form.problem && form.problem.code !== 'version_conflict'}
    <div class="bar bad" role="alert" data-testid="settings-error">
      <span>
        <b>{form.problem.section && form.problem.section !== key ? t('settings.error.section', { name: tk(`settings.name.${form.problem.section}`) }) : t('settings.error')}</b><br />
        {tk(`settings.error.${form.problem.code}`, { msg: form.problem.error }, form.problem.error)}
        {#if form.problem.fields?.length}<span class="mono">{form.problem.fields.join(', ')}</span>{/if}
      </span>
    </div>
    {#if form.problem.test}<SettingsLdapTest test={form.problem.test} />{/if}
  {/if}

  {#if form.conflict}
    <div class="stack" data-testid="settings-conflict">
      <div class="bar warn" role="status">
        <span>
          <b>{t('settings.conflict.by', { who: form.conflict.p.by ?? '' })}</b>
          {t('settings.conflict.body', { n: form.conflict.p.current ?? 0, when: when(form.conflict.p.ts), base: form.loaded?.base_version ?? 0 })}
          {#if form.conflict.theirs && !form.sameAsTheirs}
            <br />{t('settings.form.conflict.touched', { n: form.conflict.p.current ?? 0 })}
          {:else if form.conflict.theirs}
            <br />{t('settings.form.conflict.free', { n: form.conflict.p.current ?? 0 })}
          {/if}
        </span>
      </div>
      {#if form.conflict.theirs}
        {#if !form.sameAsTheirs}
          <details>
            <summary>{t('settings.conflict.theirText', { who: form.conflict.p.by ?? '' })}</summary>
            <pre class="theirs">{form.conflict.theirs.text}</pre>
          </details>
        {/if}
        <div class="row views">
          <button type="button" aria-pressed="true" onclick={() => form.takeUp()}>{t('settings.form.conflict.takeUp', { n: form.conflict.p.current ?? 0 })}</button>
          <button type="button" onclick={() => form.startOver()}>{t('settings.form.conflict.startOver', { n: form.conflict.p.current ?? 0 })}</button>
          <button type="button" onclick={() => onsee(form.conflict?.p.current ?? 0)}>{t('settings.conflict.see', { n: form.conflict.p.current ?? 0 })}</button>
        </div>
      {/if}
    </div>
  {/if}

  {#if stage === 3 && form.saved}
    <SettingsApplied result={form.saved} head={t('settings.saved', { n: form.saved.version?.id ?? 0 })} testid="settings-saved" />
    {#if form.saved.ldap_test}<SettingsLdapTest test={form.saved.ldap_test} />{/if}
    <div class="row actions">
      <button type="button" onclick={() => form.done()} data-testid="settings-form-again">{t('settings.form.back')}</button>
    </div>
  {:else if stage === 2 && form.checked}
    <div class="bar ok" role="status" data-testid="settings-valid">
      <span><b>{t('settings.valid')}</b> {t('settings.valid.body')}</span>
    </div>
    {#if values.length || moved}
      <ul class="values" aria-label={t('settingsFrame.values.title')} data-testid="settings-values">
        {#each values as c, i (i)}
          <li>
            <span>{label(c)}</span>
            <span>
              {#if c.now === undefined}<b class="new">{t('settingsFrame.values.removed')}</b>
              {:else if c.key === ''}<b class="new">{t('settingsFrame.values.added')}</b>
              {:else}{#if c.was !== undefined}<s>{word(c.was)}</s>{' '}{/if}<b class="new">{word(c.now ?? '')}</b>{/if}
            </span>
          </li>
        {/each}
        {#if moved}
          <li><span>{t('settingsFrame.values.order')}</span><span><b class="new">{moved.names.join(', ')}{moved.count > moved.names.length ? ', …' : ''}</b></span></li>
        {/if}
      </ul>
    {/if}
    <SettingsDiff diff={form.checked.diff} />
    {#if maskingHot(form.checked.diff)}<SettingsMaskingNote diff={form.checked.diff} done={false} />{/if}
    {#if form.weaker.length}<SettingsWeaker bind:this={box} weaker={form.weaker} bind:confirmed={form.confirmed} password={!proof} />{/if}
    {#if proofFields}{@render proofFields()}{/if}
    <label class="fld">
      <span>{t('settings.comment')} <span class="muted">{t('settings.comment.hint')}</span></span>
      <input type="text" maxlength="500" bind:value={form.comment} aria-label={t('settings.comment.label')} />
    </label>
    <div class="row actions foot">
      <button type="button" onclick={() => form.back()} disabled={form.busy}>{t('settings.form.back')}</button>
      <button type="button" class="go" onclick={save} disabled={form.busy || !boxReady || !proofReady || (form.weaker.length > 0 && !form.confirmed)}>{t('settings.form.save', { n: form.next })}</button>
      <span class="muted small">{#if form.weaker.length > 0 && !form.confirmed}{t('settings.form.mustConfirm')}{:else if !proofReady}{t('settings.ldap.needProofOnce')}{:else if !boxReady}{t('settings.form.mustPassword')}{:else}{hint}{/if}</span>
    </div>
  {:else}
    {#if form.errorCount > 0}
      <div class="bar bad" role="status" data-testid="settings-form-errors"><b>{tn('settings.form.errors.bar', form.errorCount)}</b></div>
    {/if}
    {#if form.nothing}
      <div class="bar ok" role="status" data-testid="settings-nothing">{t('settings.nothing')}</div>
    {/if}
    {#if form.loaded && form.failure !== 'novalue' && drawn}
      <!-- Outside the fieldset: an object is chosen even when nothing can be written. -->
      {@render drawing!()}
    {:else if form.loaded && form.failure !== 'novalue'}
      <fieldset class="body" disabled={readOnly}>
        {@render fields()}
      </fieldset>
      <FormAdvanced {form} />
    {:else if !form.failure}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}

    {#if info.read_only && info.reason}
      <div class="bar warn" role="status" data-testid="settings-readonly">{tk(`settings.reason.${info.reason}`)}</div>
    {:else if locked}
      <div class="bar warn" role="status" data-testid="settings-readonly">
        <span>{t('settings.fromYaml.short')} <a href="/settings?view=exchange">{t('settings.repair.goImport')}</a></span>
      </div>
    {/if}

  {/if}
</div>

<style>
  /* The commands of a draft stay at the foot of the card while the form scrolls. */
  .foot {
    position: sticky;
    bottom: 0;
    z-index: 2;
    padding: var(--s2) 0;
    background: var(--surface);
    border-top: 1px solid var(--border);
    justify-content: flex-end;
  }
  .cmds {
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
  }
  .values {
    display: grid;
    gap: var(--s1);
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .values li {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr));
    gap: var(--s1) var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    overflow-wrap: anywhere;
  }
  .values s {
    color: var(--muted);
  }
  .new {
    color: var(--accent);
  }
  .stack {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .body {
    display: grid;
    gap: var(--s3);
    border: none;
    padding: 0;
    margin: 0;
    min-width: 0;
  }
  .steps {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .steps .on {
    color: var(--accent);
    font-weight: 600;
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
  .bar.ok {
    background: color-mix(in srgb, var(--ok) 8%, var(--panel));
    border-color: color-mix(in srgb, var(--ok) 40%, var(--border));
  }
  .bar.warn {
    background: var(--note);
    border-color: var(--note-border);
    color: var(--note-ink);
  }
  .bar.bad b {
    color: var(--bad-ink);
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
  .theirs {
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s2) var(--s2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    margin: var(--s1) 0 0;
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
  .small {
    font-size: var(--t1);
  }
</style>
