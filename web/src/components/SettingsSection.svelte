<script lang="ts">
  // One section of the settings, as the YAML text the server holds. The text is checked by the server (a dry run of the save: the
  // whole document is validated, the other sections and the configuration file counted) and shows what it changes; only then can it
  // be saved, with a comment, as the next version. Someone who saved meanwhile is named, and nothing of theirs is overwritten.
  import { tick, untrack } from 'svelte';
  import SettingsApplied from './SettingsApplied.svelte';
  import SettingsDiff from './SettingsDiff.svelte';
  import SettingsLdap from './SettingsLdap.svelte';
  import SettingsLdapTest from './SettingsLdapTest.svelte';
  import SettingsMaskingNote from './SettingsMaskingNote.svelte';
  import SettingsWeaker from './SettingsWeaker.svelte';
  import { panel } from '../pages/settings/panel.svelte';
  import { openDraft } from '../pages/settings/facts';
  import { holder, parts } from '../pages/settings/yamlParts';
  import { copyText } from '../lib/clipboard';
  import { ApiError } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, tk, tn } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { confirmedOf, maskingHot, problemOf, shownWeaker, staleConflict, spendsProof, settingsApi, type SectionText, type SettingsProblem, type SettingsSection, type Weakening, type WriteResult } from '../lib/settings';

  let {
    info,
    locked,
    draft,
    ondraft,
    onchange,
    onlost,
    onsee,
  }: {
    info: SettingsSection;
    /** The server runs without the sections of the database (-settings-from-yaml, or no version held at the start): nothing can be saved. */
    locked: boolean;
    /** The text being written and the section as it was read then, kept by the page when another section is opened. */
    draft?: { text: string; from: SectionText };
    ondraft: (draft: { text: string; from: SectionText } | null) => void;
    /** A version was saved: the page reads the sections again. */
    onchange: () => void;
    /** The server answered 404 to a super administrator: the role may have been taken away. */
    onlost: () => void;
    /** Shows what a version changed (the history). */
    onsee: (version: number) => void;
  } = $props();

  const key = $derived(info.key);

  let loaded = $state.raw<SectionText | null>(null);
  let text = $state('');
  let checked = $state.raw<WriteResult | null>(null);
  let checkedText = $state('');
  let problem = $state.raw<SettingsProblem | null>(null);
  let problemText = $state('');
  let failure = $state('');
  let conflict = $state.raw<{ p: SettingsProblem; theirs: SectionText | null } | null>(null);
  let saved = $state.raw<WriteResult | null>(null);
  let comment = $state('');
  let busy = $state(false);
  let confirmed = $state(false);
  // The list of the last refusal that gave one: the box shows it, whole, and the write confirms exactly it.
  let learnt = $state.raw<Weakening[] | null>(null);
  let area = $state<HTMLTextAreaElement | null>(null);
  let conflictBox = $state<HTMLElement>();
  // The directory: its change carries a proof (a real account tried, the current password), asked of the fields of SettingsLdap.
  let ldap = $state<ReturnType<typeof SettingsLdap> | null>(null);
  const isLdap = $derived(key === 'auth.ldap');
  const proofReady = $derived(!isLdap || !!ldap?.ready());
  // The box of the confirmation: it asks the current password too when a weakening can send a secret elsewhere (not for the directory,
  // whose proof carries it).
  let box = $state<ReturnType<typeof SettingsWeaker> | null>(null);

  const modified = $derived(!!loaded && text !== loaded.text);
  // After a fall back, an unchanged text is still worth saving: it replaces the version that the start refused.
  const canCheck = $derived(modified || !!loaded?.replaces);
  const verified = $derived(!!checked && checked.status === 'dry_run' && checkedText === text);
  // What the check found, and what a refusal of the save adds to it (the server's word at the write is the last one).
  const weaker = $derived(verified && checked ? shownWeaker(checked.weaker, learnt) : []);
  const boxReady = $derived(weaker.length === 0 || (box?.ready() ?? true));
  const readOnly = $derived(info.read_only || locked);
  const nothing = $derived(!!checked && checked.status === 'unchanged' && checkedText === text);
  const next = $derived((loaded?.base_version ?? 0) + 1);
  /** How the server would put the text in force, from its own dry run (the mode of the section when it says nothing). */
  const hint = $derived.by(() => {
    const how = checked?.would_apply?.find((w) => w.key === key)?.apply ?? info.apply;
    return t(how === 'hot' ? 'settings.applies.hot' : how === 'partial' ? 'settings.applies.partial' : 'settings.applies.restart');
  });
  const rows = $derived(Math.min(30, Math.max(8, text.split('\n').length + 1)));

  function clear() {
    checked = problem = conflict = saved = learnt = null;
    failure = '';
    confirmed = false;
  }

  async function load(k = key) {
    try {
      const read = await settingsApi.section(k);
      const open = openDraft(draft, read);
      loaded = open.loaded;
      text = open.text;
      if (open.stale) {
        conflict = { p: await staleConflict(read), theirs: read };
        // The panel may still be scrolled down to where the text was being written.
        await tick();
        conflictBox?.scrollIntoView({ block: 'nearest' });
      }
      // A link of the banner of a refused version names the line of the error: the text is the one of that version.
      const line = Number(router.query.get('line'));
      if (line > 0 && !draft) void tick().then(() => goto(line));
    } catch (e) {
      fail(e);
    }
  }

  // The section opened is read once; the page opens another one in a new instance.
  $effect(() => {
    const k = key;
    untrack(() => void load(k));
  });

  function edit(v: string) {
    text = v;
    saved = null;
    ondraft(loaded && v !== loaded.text ? { text: v, from: loaded } : null);
  }

  function discard() {
    if (!loaded) return;
    text = loaded.text;
    clear();
    ondraft(null);
  }

  function fail(e: unknown) {
    if (e instanceof ApiError && e.status === 404) {
      onlost();
      return;
    }
    const p = problemOf(e);
    if (p) {
      problem = p;
      problemText = text;
      // The server found more than what was shown, or the same again: its list is the one to show, and confirm again.
      if (p.weaker?.length) learnt = p.weaker;
      if (p.code === 'confirm_weaker') confirmed = false;
    } else failure = (e as Error).message;
  }

  /** The server's check of the text: valid and what it changes, or the first error with its line. */
  async function check() {
    // The check asks for no proof: the save does, and the server tries the account again there.
    if (!loaded || busy) return;
    busy = true;
    clear();
    try {
      checked = await settingsApi.save(key, { base_version: loaded.base_version, text, dry_run: true });
      checkedText = text;
    } catch (e) {
      await refused(e);
    } finally {
      busy = false;
    }
  }

  async function save() {
    if (!loaded || busy || !verified || !proofReady || !boxReady || (weaker.length > 0 && !confirmed)) return;
    // The proof of the directory was typed once and is kept by SettingsLdap: it goes with this request, and is emptied after it (below).
    const proof = isLdap ? ldap?.proof() : undefined;
    if (isLdap && !proof) return;
    // The password of the box leaves with this request, and the field is emptied: it is typed again for the next.
    const current = isLdap ? undefined : box?.take();
    busy = true;
    const sent = text;
    const confirm = confirmed ? confirmedOf(weaker) : undefined;
    // What was checked stays while the save is refused (the confirmation, the password to retype): it goes when the save goes through.
    problem = conflict = saved = null;
    failure = '';
    try {
      const r = await settingsApi.save(key, {
        base_version: loaded.base_version,
        text: sent,
        comment: comment.trim() || undefined,
        ...(confirm ? { confirm_weaker: true, confirmed: confirm } : {}),
        ...(current ? { current_password: current } : {}),
        ...proof,
      });
      checked = learnt = null;
      confirmed = false;
      saved = r;
      comment = '';
      ondraft(null);
      await load();
      onchange();
      ldap?.clear();
    } catch (e) {
      await refused(e);
      // Spent by a refusal for a password; whatever else refuses (a confirmation, a conflict) keeps it.
      if (spendsProof(problem)) ldap?.clear();
    } finally {
      busy = false;
    }
  }

  // The proof of the directory is typed once and kept for the save: a text that changes puts it away.
  $effect(() => {
    void text;
    ldap?.clear();
  });

  /** A refusal: the conflict reads the section again, to say whether the other one touched it too. */
  async function refused(e: unknown) {
    const p = problemOf(e);
    if (p?.code === 'version_conflict') {
      checked = null;
      confirmed = false;
      let theirs: SectionText | null = null;
      try {
        theirs = await settingsApi.section(key);
      } catch {
        /* said without it */
      }
      conflict = { p, theirs };
      return;
    }
    fail(e);
  }

  /** Takes one's own text up on the version of the other: it is checked again before it is written. */
  async function takeUp() {
    if (!conflict?.theirs) return;
    loaded = conflict.theirs;
    clear();
    ondraft(text !== loaded.text ? { text, from: loaded } : null);
    onchange();
  }

  async function startOver() {
    if (!conflict?.theirs) return;
    loaded = conflict.theirs;
    text = loaded.text;
    clear();
    ondraft(null);
    onchange();
  }

  const same = $derived(!!conflict?.theirs && !!loaded && conflict.theirs.text === loaded.text);

  /** The line of the error, quoted, and the words around it. */
  const errorLine = $derived(problem?.code === 'invalid_settings' && problem.line && !problem.from_file && (!problem.section || problem.section === key) ? problem.line : 0);
  const errorLineText = $derived(errorLine ? (problemText.split('\n')[errorLine - 1] ?? '') : '');

  function goto(n: number) {
    if (!area) return;
    const lines = text.split('\n');
    const start = lines.slice(0, n - 1).reduce((a, l) => a + l.length + 1, 0);
    area.focus();
    area.setSelectionRange(start, start + (lines[n - 1]?.length ?? 0));
    area.scrollTop = Math.max(0, (n - 3) * lineHeight());
  }

  // The margin of the numbers follows the text, and the list at its right says which items are on screen.
  let scrolled = $state(0);
  let seen = $state(30);
  const lineHeight = () => (area ? parseFloat(getComputedStyle(area).lineHeight) || 20 : 20);
  function follow() {
    if (!area) return;
    scrolled = area.scrollTop;
    seen = Math.floor(area.clientHeight / lineHeight());
  }
  $effect(() => {
    void [area, rows];
    untrack(follow);
  });
  const count = $derived(text.split('\n').length - (text.endsWith('\n') ? 1 : 0));
  const numbers = $derived(Array.from({ length: text.split('\n').length }, (_, i) => i + 1));
  const items = $derived(key === 'clusters' || key === 'teams' ? parts(text) : []);
  const wrong = $derived(errorLine ? holder(items, errorLine) : -1);
  const first = $derived(area ? Math.floor(scrolled / lineHeight()) + 1 : 1);
  const onScreen = (line: number) => line >= first && line < first + seen;

  /** What the title says of the text: the version it is, or that it is being written. */
  const subtitle = $derived.by(() => {
    if (!loaded) return '';
    const applied = (info.state ?? 'applied') === 'applied';
    if (modified) return t(applied ? 'settingsDefaults.yaml.sub.draft' : 'settingsDefaults.yaml.sub.draftSaved', { n: loaded.base_version });
    return t(applied ? 'settingsDefaults.yaml.sub' : 'settingsDefaults.yaml.sub.saved', { n: loaded.base_version });
  });

  let copied = $state(false);
  async function copy() {
    copied = await copyText(text);
  }

  $effect(() => {
    panel.side = side;
    panel.said = { kind: 'yaml', line: errorLine };
    return () => {
      panel.side = undefined;
      panel.said = null;
    };
  });

  const when = (ms?: number) => (ms ? dateTime(ms) : '');
</script>

{#snippet side()}
  <div class="about" data-testid="settings-yaml-about">
    <h4>{t('settingsDefaults.yaml.title', { name: tk(`settings.name.${key}`) })}</h4>
    <dl>
      <dt>{t('settingsDefaults.yaml.fact.lines')}</dt>
      <dd>{count}</dd>
      <dt>{t('settingsDefaults.file.secrets')}</dt>
      <dd>{t('settingsDefaults.file.secrets.value')}</dd>
      <dt>{t('settingsDefaults.file.applies')}</dt>
      <dd>{t(info.apply === 'hot' ? 'settingsDefaults.masking.fact.applies.value' : info.apply === 'partial' ? 'settings.applies.tag.partial' : 'settingsDefaults.file.applies.value')}</dd>
    </dl>
    <p>{t('settingsDefaults.yaml.secretNote')}</p>
    <div class="row">
      <button type="button" class="linkish" onclick={copy}>{t(copied ? 'settingsDefaults.yaml.copied' : 'settingsDefaults.yaml.copy')}</button>
      <a href="/settings?view=exchange">{t('settings.view.exchange')} ›</a>
    </div>
  </div>
{/snippet}

<div class="stack">
  {#if conflict}
    <div class="stack" bind:this={conflictBox} data-testid="settings-conflict">
      <div class="bar warn" role="status">
        <span>
          <b>{t('settings.conflict.by', { who: conflict.p.by ?? '' })}</b>
          {t('settings.conflict.body', { n: conflict.p.current ?? 0, when: when(conflict.p.ts), base: loaded?.base_version ?? 0 })}
          {#if conflict.theirs && !same}
            <br />{t('settings.conflict.touched', { n: conflict.p.current ?? 0 })}
          {:else if conflict.theirs}
            <br />{t('settings.conflict.free', { n: conflict.p.current ?? 0 })}
          {/if}
        </span>
      </div>
      {#if conflict.theirs}
        {#if !same}
          <details>
            <summary>{t('settings.conflict.theirText', { who: conflict.p.by ?? '' })}</summary>
            <pre class="theirs">{conflict.theirs.text}</pre>
          </details>
        {/if}
        <div class="row views">
          <button type="button" aria-pressed="true" onclick={takeUp}>{t('settings.conflict.takeUp', { n: conflict.p.current ?? 0 })}</button>
          <button type="button" onclick={startOver}>{t('settings.conflict.startOver', { n: conflict.p.current ?? 0 })}</button>
        <button type="button" onclick={() => onsee(conflict?.p.current ?? 0)}>{t('settings.conflict.see', { n: conflict.p.current ?? 0 })}</button>
        </div>
      {/if}
    </div>
  {/if}

  {#if loaded?.replaces}
    <div class="bar warn" role="status" data-testid="settings-replaces">{t('settings.replaces', { n: loaded.text_version ?? 0, m: loaded.replaces })}</div>
  {/if}
  {#if loaded}
    <p class="sub">{subtitle}</p>
    <div class="source" class:listed={items.length > 0}>
      <div class="editor">
        <div class="gutter" aria-hidden="true">
          <div class="numbers" style:transform="translateY({-scrolled}px)">
            {#each numbers as n (n)}<span class:bad={n === errorLine}>{n}</span>{/each}
          </div>
        </div>
        <textarea
          data-testid="settings-text"
          aria-label={t('settings.text.label')}
          bind:this={area}
          value={text}
          oninput={(e) => edit(e.currentTarget.value)}
          onscroll={follow}
          {rows}
          wrap="off"
          spellcheck="false"
          readonly={readOnly}
        ></textarea>
        {#if errorLine}
          <span class="band" aria-hidden="true" data-line={errorLine} style:top="calc({errorLine - 1} * 1.55em + var(--s2) + 1px - {scrolled}px)"></span>
        {/if}
      </div>
      {#if items.length}
        <div class="parts" data-testid="settings-yaml-parts">
          <span class="muted">{tn(key === 'clusters' ? 'settingsDefaults.yaml.clusters' : 'settingsDefaults.yaml.teams', items.length)}, {tn('settingsDefaults.yaml.lines', count)}</span>
          <ul>
            {#each items as p, i (i)}
              <li>
                <button type="button" class:seen={onScreen(p.line)} class:bad={i === wrong} title={t('settingsDefaults.yaml.parts')} onclick={() => goto(p.line)}>
                  <b>{p.name}</b><span class="muted">{p.line}</span>
                </button>
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>
  {:else if !failure}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}

  {#if saved}
    <SettingsApplied result={saved} head={t('settings.saved', { n: saved.version?.id ?? 0 })} testid="settings-saved" />
    {#if saved.ldap_test}<SettingsLdapTest test={saved.ldap_test} />{/if}
  {/if}

  {#if problem && problem.code !== 'version_conflict'}
    <div class="errbox" data-testid="settings-error">
      <div class="bar bad" role="alert">
        <span>
          <b>
            {#if errorLine}{t('settings.error.line', { n: errorLine })}
            {:else if problem.from_file}{t('settings.error.file')}
            {:else if problem.section && problem.section !== key}{t('settings.error.section', { name: tk(`settings.name.${problem.section}`) })}
            {:else}{t('settings.error')}{/if}
          </b>
          {#if errorLine}
            <button type="button" class="linkish" onclick={() => goto(errorLine)}>{t('settings.error.go')}</button>
          {/if}
          <br />
          {tk(`settings.error.${problem.code}`, { msg: problem.error }, problem.error)}
          {#if problem.fields?.length}<span class="mono">{problem.fields.join(', ')}</span>{/if}
        </span>
      </div>
      {#if problem.test}<SettingsLdapTest test={problem.test} />{/if}
      {#if errorLine}
        <div class="quote"><span class="n">{errorLine}</span><span class="c">{errorLineText}</span></div>
      {/if}
    </div>
  {:else if failure}
    <div class="bar bad" role="alert" data-testid="settings-error">{t('common.error', { msg: failure })}</div>
  {/if}

  {#if verified && checked}
    <div class="bar ok" role="status" data-testid="settings-valid">
      <span><b>{t('settings.valid')}</b> {t('settings.valid.body')}</span>
    </div>
    <SettingsDiff diff={checked.diff} />
    {#if maskingHot(checked.diff)}<SettingsMaskingNote diff={checked.diff} done={false} />{/if}
    {#if weaker.length}<SettingsWeaker bind:this={box} {weaker} bind:confirmed password={!isLdap} />{/if}
    <label class="fld">
      <span>{t('settings.comment')} <span class="muted">{t('settings.comment.hint')}</span></span>
      <input type="text" maxlength="500" bind:value={comment} aria-label={t('settings.comment.label')} />
    </label>
  {:else if nothing}
    <div class="bar ok" role="status" data-testid="settings-nothing">{t('settings.nothing')}</div>
  {/if}

  {#if isLdap && !readOnly}
    <SettingsLdap keep bind:this={ldap} {text} {onlost} />
  {/if}

  {#if info.read_only && info.reason}
    <div class="bar warn" role="status" data-testid="settings-readonly">{tk(`settings.reason.${info.reason}`)}</div>
  {:else if locked}
    <div class="bar warn" role="status" data-testid="settings-readonly">
      <span>{t('settings.fromYaml.short')} <a href="/settings?view=exchange">{t('settings.repair.goImport')}</a></span>
    </div>
  {/if}

  {#if !readOnly}
    <div class="row actions">
      <button type="button" onclick={check} disabled={!canCheck || busy || verified}>{t('settings.check')}</button>
      <button type="button" class="go" onclick={save} disabled={!verified || busy || !proofReady || !boxReady || (weaker.length > 0 && !confirmed)}>{t('settings.save', { n: next })}</button>
      <button type="button" onclick={discard} disabled={!modified && !problem && !checked}>{t('settings.discard')}</button>
      <span class="muted small">
        {#if !canCheck}{t('settings.unchanged')}{:else if verified && !proofReady}{t('settings.ldap.needProofOnce')}{:else if verified}{hint}{:else}{t('settings.mustCheck')}{/if}
      </span>
    </div>
  {/if}
</div>

<style>
  .stack {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .sub {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .source {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s3);
    min-width: 0;
  }
  .source.listed {
    grid-template-columns: minmax(0, 1fr) 13rem;
  }
  /* The numbers, the text and the mark of a line share one size and one line height. */
  .editor {
    position: relative;
    display: grid;
    grid-template-columns: 3rem minmax(0, 1fr);
    align-items: stretch;
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    min-width: 0;
    overflow: hidden;
  }
  .gutter {
    position: relative;
    overflow: hidden;
    border-right: 1px solid var(--border);
  }
  .numbers {
    position: absolute;
    inset: 0 0 auto;
    padding: var(--s2) var(--s1) 0 0;
    text-align: right;
    color: var(--muted);
  }
  /* The text stands one transparent border in: the numbers too. */
  .numbers {
    border-top: 1px solid transparent;
  }
  .numbers span {
    display: block;
    height: 1.55em;
  }
  .numbers .bad {
    color: var(--bad-ink);
    font-weight: 700;
  }
  textarea {
    width: 100%;
    font-family: inherit;
    font-size: inherit;
    line-height: inherit;
    background: none;
    border: 1px solid transparent;
    border-radius: 0;
    padding: var(--s2);
    resize: vertical;
    tab-size: 2;
    min-width: 0;
  }
  textarea[readonly] {
    color: var(--muted);
  }
  .band {
    position: absolute;
    left: 0;
    right: 0;
    height: 1.55em;
    background: color-mix(in srgb, var(--bad) 12%, transparent);
    border-left: 4px solid var(--bad);
    pointer-events: none;
  }
  .parts {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    font-size: var(--t1);
    min-width: 0;
    contain: size;
  }
  .parts ul {
    display: grid;
    gap: var(--s1);
    align-content: start;
    margin: 0;
    padding: 0;
    list-style: none;
    overflow-y: auto;
    min-height: 0;
  }
  .parts button {
    display: flex;
    gap: var(--s2);
    justify-content: space-between;
    width: 100%;
    text-align: left;
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .parts button.seen {
    background: var(--accent-soft);
  }
  .parts button.bad {
    border: 2px solid var(--bad);
    color: var(--bad-ink);
  }
  @media (max-width: 1000px) {
    .source.listed {
      grid-template-columns: minmax(0, 1fr);
    }
    .parts {
      contain: none;
      max-height: 12rem;
    }
  }
  .about {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .about h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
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
  .linkish {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0 var(--s1);
    color: var(--accent);
    font-size: inherit;
  }
  .errbox {
    display: grid;
    min-width: 0;
  }
  .errbox .bar:not(:last-child) {
    border-radius: var(--r1) var(--r1) 0 0;
  }
  .quote {
    display: grid;
    grid-template-columns: 2.6rem minmax(0, 1fr);
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    border-left: 3px solid var(--bad);
    background: color-mix(in srgb, var(--bad) 13%, transparent);
    border-radius: 0 0 var(--r1) var(--r1);
  }
  .quote .n {
    text-align: right;
    padding-right: var(--s2);
    color: var(--bad-ink);
    font-weight: 700;
  }
  .quote .c {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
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
