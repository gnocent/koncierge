<script lang="ts">
  // Export and import of the settings as a YAML file. The export is the text as it was saved, never a structure written again, so no
  // secret is in it; the whole document adds the bootstrap sections, and leaves out what the configuration file keeps for a secret
  // written inline. The import is tried first (a dry run): what it would change section by section, what it ignores (the bootstrap
  // keys, which only the file sets), what it refuses (all or nothing) and the first error of the validation; only then is it applied.
  import { tick, type Snippet } from 'svelte';
  import Blocks from './Blocks.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import ObjectDetail from './group/draw/ObjectDetail.svelte';
  import { trialOf } from '../pages/settings/facts';
  import { blockCenters } from '../pages/settings/measure';
  import { panel } from '../pages/settings/panel.svelte';
  import type { Picto } from '../lib/pictos';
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
  let { overview, ordered, nav, onchange, onlost }: { overview: SettingsOverview; /** The sections in the order of the list at the left. */ ordered: SettingsOverview['sections']; nav: Snippet; onchange: () => void; onlost: () => void } = $props();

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

  // The field of the text opens on « paste » and when there is a text; the button of the file stands for the hidden input.
  let typing = $state(false);
  let picker = $state<HTMLInputElement>();
  let field = $state<HTMLTextAreaElement>();
  async function paste() {
    typing = true;
    await tick();
    field?.focus();
  }
  /** A text pasted on the zone itself, outside the field. */
  function pasted(e: ClipboardEvent) {
    const v = e.clipboardData?.getData('text');
    if (!v || e.target === field) return;
    e.preventDefault();
    reset();
    edit(v);
  }
  function dropped(e: DragEvent) {
    const f = e.dataTransfer?.files[0];
    const v = e.dataTransfer?.getData('text');
    if (!f && !v) return;
    e.preventDefault();
    if (f) void take(f);
    else {
      reset();
      edit(v!);
    }
  }
  function pickFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const f = input.files?.[0];
    input.value = '';
    if (f) void take(f);
  }

  async function take(f: File) {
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

  // --- the drawing: the sections set, tied by a ribbon from their block to their line in the file -----------------
  const PICTOS: Record<string, Picto> = { clusters: 'cluster', teams: 'team', alerts: 'bell', masking: 'lock', 'auth.ldap': 'people', assistant: 'brain', export: 'net-out' };
  const sections = $derived(ordered.filter((s) => s.where === 'database'));
  const set = $derived(sections.filter((s) => s.present));
  const rest = $derived(sections.filter((s) => !s.present));
  let root = $state<HTMLElement>();
  let out = $state<HTMLElement>();
  let sheet = $state<HTMLElement>();
  let at = $state.raw<Record<string, number>>({});
  let ends = $state.raw<{ x: number; y: Record<string, number> }>({ x: 0, y: {} });
  function measure() {
    if (!root || !out || !sheet) return;
    at = blockCenters(root, out);
    const box = out.getBoundingClientRect();
    const y: Record<string, number> = {};
    for (const li of sheet.querySelectorAll<HTMLElement>('[data-sheet]')) y[li.dataset.sheet!] = li.getBoundingClientRect().top + li.offsetHeight / 2 - box.top;
    ends = { x: sheet.getBoundingClientRect().left - box.left, y };
  }
  $effect(() => {
    if (!root || !out) return;
    const seen = new ResizeObserver(measure);
    seen.observe(root);
    seen.observe(out);
    return () => seen.disconnect();
  });
  $effect(() => {
    void [scope, set];
    const frame = requestAnimationFrame(measure);
    return () => cancelAnimationFrame(frame);
  });
  const ribbons = $derived(set.filter((s) => at[s.key] !== undefined && ends.y[s.key] !== undefined).map((s) => `M0 ${at[s.key]}C${ends.x / 2} ${at[s.key]} ${ends.x / 2} ${ends.y[s.key]} ${ends.x} ${ends.y[s.key]}`));
  const bracket = $derived(rest.map((s) => at[s.key]).filter((y) => y !== undefined));

  // What the try says of each section; one that the document does not hold stays as it is here.
  const tried = $derived(new Map((preview?.sections ?? []).map((s) => [s.key, s])));
  const changing = $derived((preview?.sections ?? []).filter((s) => s.status !== 'unchanged'));
  $effect(() => {
    panel.trial = stale ? undefined : trialOf(preview);
    return () => (panel.trial = undefined);
  });
  $effect(() => {
    panel.side = side;
    return () => (panel.side = undefined);
  });

  const statusWord = (s: string) => t(`settings.import.status.${s}` as 'settings.import.status.added');
  /** Where an error of the document is: the section and the line in its text, or the line in the file. */
  const where = (p: SettingsProblem) => (p.section ? `${tk(`settings.name.${p.section}`)}${p.line ? `, ${t('settings.line', { n: p.line })}` : ''}` : p.line ? t('settings.import.fileLine', { n: p.line }) : '');
</script>

{#snippet side()}
  <ObjectDetail
    icon="note"
    title={preview ? fileLabel.split(' · ')[0] || t('settingsPast.ex.pasted') : fileName}
    rows={preview
      ? [
          ...changing.map((s) => ({ label: tk(`settings.name.${s.key}`), value: statusWord(s.status) })),
          { label: t('settingsPast.ex.same'), value: tried.size - changing.length },
          { label: t('settingsPast.ex.absent'), value: sections.filter((s) => !tried.has(s.key)).length },
        ]
      : [
          { label: 'Version', value: overview.saved },
          { label: t('settingsPast.ex.sections'), value: set.length },
          { label: t('settingsPast.ex.secrets'), value: t('settingsPast.ex.none') },
        ]}
    links={[]}
  >
    {#snippet below()}
      <p class="said">{t(preview ? 'settingsPast.ex.kept' : 'settingsPast.ex.full')}</p>
      {#if !preview}
        <p><a class="act" data-go href="/settings?view=versions">{t('settingsPast.ex.history')}</a></p>
        <p><a class="act" data-go href={`/settings?view=versions&version=${overview.saved}`}>{t('settingsPast.ex.text')}</a></p>
      {/if}
    {/snippet}
  </ObjectDetail>
{/snippet}

<div class="ex" bind:this={root}>
  <div class="left">{@render nav()}</div>
  <section class="out" bind:this={out} aria-label={t('settings.export.title')} data-testid="settings-export">
    <svg class="ties" aria-hidden="true">
      {#each ribbons as d (d)}<path class="ribbon" {d} />{/each}
      {#if bracket.length}
        <path class="rest" d="{bracket.map((y) => `M0 ${y}h40`).join('')}M40 {bracket[0]}V{bracket[bracket.length - 1]}" />
        <text x="40" y={bracket[bracket.length - 1] + 20}>{tn('settingsPast.ex.default', bracket.length)}</text>
      {/if}
      {#if at.file !== undefined && scope !== 'full'}
        <path class="rest dashed" d="M0 {at.file}h40" />
        <text x="50" y={at.file + 4}>{t('settingsPast.ex.fileOnly')}</text>
      {/if}
    </svg>
    <h3>{t('settings.export.title')}</h3>
    <p class="muted short" title={scope === 'full' ? t('settings.export.fullNote') : t('settings.export.settingsNote', { n: overview.saved })}>{scope === 'full' ? t('settingsPast.ex.line.full') : tn('settingsPast.ex.line', set.length)}</p>
    <div class="paper" bind:this={sheet}>
      <b class="mono name">{fileName}</b>
      <ul>
        {#each set as s (s.key)}<li data-sheet={s.key}><CurveIcon name={PICTOS[s.key] ?? 'note'} size={18} testid="settings-sheet-picto" />{tk(`settings.name.${s.key}`)}</li>{/each}
        {#if scope === 'full'}<li><CurveIcon name="note" size={18} testid="settings-sheet-picto" />{t('settingsFrame.nav.boot')}</li>{/if}
      </ul>
      <p class="safe"><svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><circle cx="8" cy="8" r="6.800" fill="none" stroke="currentColor" stroke-width="1.4" /><path d="m4.800 8.200 2.200 2.200 4.200-4.600" fill="none" stroke="currentColor" stroke-width="1.6" /></svg><span>{t('settingsPast.ex.noSecret')}</span></p>
      <p class="muted">{t('settings.export.audited')}</p>
    </div>
    <div class="get">
      <Blocks
        bare
        label={t('settings.export.scope')}
        name="settings-scope"
        value={scope}
        choices={[
          { value: 'settings', text: t('settingsPast.ex.these') },
          { value: 'full', text: t('settings.export.full') },
        ]}
        onchange={(v) => (scope = v)}
      />
      <a class="btn go" href={exportUrl(scope)} download data-testid="settings-export-link" aria-label={t('settings.export.download', { name: fileName })} title={t('settings.export.download', { name: fileName })}>{t('settingsPast.ex.download')}</a>
      {#if scope === 'full' && kept.length}
        <p class="muted" data-testid="settings-export-left">{t('settings.export.left', { names: kept.map((s) => tk(`settings.name.${s.key}`)).join(', ') })}</p>
      {/if}
    </div>
  </section>

  <section class="in" aria-label={t('settings.import.title')} data-testid="settings-import">
    <h3>{t('settings.import.title')}</h3>
    <!-- One zone for the file, whichever way it comes: dropped, pasted, chosen. -->
    <div class="drop" role="group" aria-label={t('settings.import.drop')} ondragover={(e) => e.preventDefault()} ondrop={dropped} onpaste={pasted}>
      <CurveIcon name="note" size={34} testid="settings-drop-picto" />
      <b>{t('settings.import.drop')}</b>
      <span class="muted">{t('settingsPast.ex.or')} <button type="button" class="link" onclick={paste}>{t('settingsPast.ex.paste')}</button>, {t('settingsPast.ex.max')}</span>
      <button type="button" onclick={() => picker?.click()}>{t('settingsPast.ex.choose')}</button>
      <input class="hidden" type="file" tabindex="-1" accept=".yaml,.yml,text/yaml,text/plain" bind:this={picker} onchange={pickFile} data-testid="settings-import-file" aria-label={t('settings.import.file')} />
      {#if fileLabel}<p class="small mono" data-testid="settings-import-name">{fileLabel}</p>{/if}
      {#if typing || text}
        <textarea
          bind:this={field}
          data-testid="settings-import-text"
          aria-label={t('settings.import.text')}
          value={text}
          oninput={(e) => edit(e.currentTarget.value)}
          rows="8"
          spellcheck="false"
        ></textarea>
      {/if}
    </div>
    <div class="row actions">
      <button type="button" onclick={tryIt} disabled={busy || !text.trim()}>{t('settings.import.try')}</button>
    </div>

    {#if !preview && !done}
      <ol class="steps">
        <li><b>{t('settingsPast.ex.step1')}</b><span class="muted">{t('settings.import.tryNote')}</span></li>
        <li><b>{t('settingsPast.ex.step2')}</b><span class="muted">{t('settingsPast.ex.step2.how')}</span></li>
        <li><b>{t('settingsPast.ex.step3', { n: overview.saved + 1 })}</b><span class="muted">{t('settingsPast.ex.step3.how')}</span></li>
      </ol>
    {/if}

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
              {#if where(preview.error)}<span class="mono">{where(preview.error)}</span>&nbsp;: {/if}{preview.error.error}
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

        {#if preview.sections?.length}
          <ul class="chg rows" data-testid="settings-import-sections">
            {#each sections as x (x.key)}
              {@const s = tried.get(x.key)}
              <li data-imported={s?.key} data-status={s?.status} class:hit={!!s && s.status !== 'unchanged'} class:absent={!s}>
                <CurveIcon name={PICTOS[x.key] ?? 'note'} size={18} testid="settings-tried-picto" />
                <span>{tk(`settings.name.${x.key}`)}</span>
                <span class="end">
                  {#if !s}{t('settingsPast.ex.notInFile')}
                  {:else}
                    <b>{statusWord(s.status)}</b>
                    {#if s.status !== 'unchanged'}
                      {t('settings.diff.lines', { added: s.added, removed: s.removed })}
                      <span class="tg {s.apply === 'restart' ? 'cold' : 'hot'}">{t(s.apply === 'hot' ? 'settings.tag.hot' : s.apply === 'partial' ? 'settings.tag.partialMode' : 'settings.tag.cold')}</span>
                    {/if}
                  {/if}
                </span>
              </li>
            {/each}
          </ul>
        {/if}

        {#if preview.ignored?.length}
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
  .ex {
    display: grid;
    flex: 1 0 auto;
    grid-template-columns: 18rem minmax(0, 1.25fr) minmax(0, 1fr);
  }
  .left,
  .out,
  .in {
    padding: var(--s3);
    min-width: 0;
  }
  .left,
  .out {
    border-right: 1px solid var(--border);
  }
  .out {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .in {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .ties {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    overflow: visible;
    pointer-events: none;
  }
  .ribbon {
    fill: none;
    stroke: color-mix(in srgb, var(--mute) 45%, transparent);
    stroke-width: 14;
  }
  .rest {
    fill: none;
    stroke: var(--mute);
    stroke-width: 1.6;
  }
  .rest.dashed {
    stroke-dasharray: 3 4;
  }
  .ties text {
    fill: var(--muted);
    font-size: var(--t1);
  }
  .paper,
  .get {
    align-self: flex-end;
    width: min(100%, 17rem);
  }
  .paper {
    position: relative;
    display: grid;
    gap: var(--s1);
    padding: var(--s3);
    margin-top: var(--s3);
    border: 1.5px solid var(--mute);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
  }
  .name {
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .paper ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .paper li {
    display: flex;
    gap: var(--s2);
    align-items: center;
    height: 1.9rem;
    font-weight: 600;
  }
  .get {
    display: grid;
    gap: var(--s2);
    font-size: var(--t1);
  }
  .get .btn {
    text-align: center;
  }
  .said {
    margin: 0;
  }
  .short {
    margin: 0;
  }
  .paper::after {
    content: '';
    position: absolute;
    top: -1.5px;
    right: -1.5px;
    width: 1.5rem;
    height: 1.5rem;
    border-left: 1.5px solid var(--mute);
    border-bottom: 1.5px solid var(--mute);
    background: linear-gradient(to top right, var(--layer) 50%, var(--surface) 50%);
  }
  .safe {
    display: flex;
    gap: var(--s1);
    align-items: center;
  }
  .safe svg {
    flex: none;
    color: var(--ok-ink);
  }
  .get :global(.choice .line) {
    display: flex;
    flex-wrap: nowrap;
  }
  .get :global(.choice .block) {
    flex: 1;
    white-space: nowrap;
  }
  .steps {
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
    counter-reset: step;
    display: grid;
    gap: var(--s3);
    font-size: var(--t1);
  }
  .steps li {
    counter-increment: step;
    position: relative;
    display: grid;
    grid-template-columns: 1.6rem minmax(0, 1fr);
    column-gap: var(--s2);
  }
  .steps li > * {
    grid-column: 2;
  }
  .steps li::before {
    content: counter(step);
    grid-column: 1;
    grid-row: 1 / span 2;
    align-self: start;
    display: grid;
    place-items: center;
    width: 1.6rem;
    height: 1.6rem;
    border: 1.3px solid var(--mute);
    border-radius: 999px;
    background: var(--layer);
    font-weight: 600;
  }
  .steps li:not(:last-child)::after {
    content: '';
    position: absolute;
    left: 0.8rem;
    top: 1.6rem;
    bottom: calc(-1 * var(--s3));
    border-left: 1.5px solid var(--mute);
  }

  .rows li {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .rows li.hit {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .rows li.absent {
    border-style: dashed;
    color: var(--muted);
  }
  .end {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    margin-left: auto;
  }
  @media (max-width: 1360px) {
    .ex {
      grid-template-columns: 15rem minmax(0, 1.1fr) minmax(0, 1fr);
    }
  }
  @media (max-width: 820px) {
    .ex {
      grid-template-columns: minmax(0, 1fr);
    }
    .left,
    .out {
      border-right: 0;
      border-bottom: 1px solid var(--border);
    }
    .paper,
    .get {
      align-self: stretch;
      width: auto;
    }
  }
  .stack {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  h5 {
    margin: 0;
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
    justify-items: center;
    gap: var(--s1);
    padding: var(--s4) var(--s3);
    border: 2px dashed var(--border-strong);
    border-radius: var(--r1);
    font-size: var(--t1);
    text-align: center;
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
  .hidden {
    display: none;
  }
  .link {
    border: 0;
    background: none;
    padding: 0;
    color: var(--accent);
    font-size: var(--t1);
    text-decoration: underline;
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
