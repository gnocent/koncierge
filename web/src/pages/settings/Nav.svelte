<script lang="ts">
  // The sections at the left, in three groups (set, still at their default, kept in the file): one word each, and a sign that says when
  // a change takes effect (at once, at a restart, both; a lock for the file).
  import { onMount } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import { t, tk, tn, type Key, type PluralKey } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { settingsApi, standing, type SettingsSection } from '../../lib/settings';
  import { listed, navWord, untouched } from './facts';

  let {
    sections,
    picked,
    platform,
    waiting = 0,
    onpick,
  }: {
    sections: SettingsSection[];
    /** The key of the section open: a section, `bootstrap` or `platform`. */
    picked: string | undefined;
    platform: { off: 'local' | 'mcp' | null; count?: number };
    onpick: (key: string) => void;
    /** How many clusters differ from what runs. */
    waiting?: number;
  } = $props();

  const PICTOS: Record<string, Picto> = { clusters: 'cluster', teams: 'team', alerts: 'bell', masking: 'lock', 'auth.ldap': 'people', assistant: 'brain', export: 'net-out' };

  // How people sign in today, for a directory not described yet.
  let auth = $state<string>();
  onMount(async () => {
    try {
      auth = ((await settingsApi.bootstrap()) as { auth?: { mode?: string } }).auth?.mode;
    } catch {
      auth = undefined;
    }
  });

  const held = $derived(listed(sections));
  const groups = $derived(
    [
      { title: t('settingsFrame.nav.done'), list: held.filter((s) => s.where === 'database' && !untouched(s)), boot: false },
      { title: t('settingsFrame.nav.default'), list: held.filter((s) => s.where === 'database' && untouched(s)), boot: false },
      { title: t('settingsFrame.nav.file'), list: held.filter((s) => s.where !== 'database'), boot: true },
    ].filter((g) => g.list.length || g.boot),
  );

  function said(s: SettingsSection) {
    if (s.state === 'failed' || s.state === 'refused') return standing(s).tag;
    if (s.state === 'pending' || s.state === 'partial') return s.key === 'clusters' && waiting ? tn('settingsFrame.nav.changed', waiting) : t('settingsFrame.nav.waits');
    const w = navWord(s, auth);
    if (!w) return '';
    return w.n === undefined ? tk(w.key) : tn(w.key as PluralKey, w.n);
  }
  const name = (key: string) => tk(`settings.name.${key}`);
  const platformState = $derived(platform.off ? t(`settingsFrame.nav.platform.${platform.off}` as Key) : platform.count === undefined ? '' : tn('settingsFrame.nav.platform.count', platform.count));
</script>

<nav class="secnav" aria-label={t('settings.sections')} data-testid="settings-sections">
  {#each groups as g (g.title)}
    <p class="hd">{g.title}</p>
    <div class="blocks">
      {#each g.list as s (s.key)}
        {#if s.where === 'database'}
          <button type="button" class="sec {standing(s).tone}" class:dflt={untouched(s)} aria-current={picked === s.key ? 'true' : undefined} data-section={s.key} onclick={() => onpick(s.key)} title={s.key}>
            <CurveIcon name={PICTOS[s.key] ?? 'note'} size={24} testid="settings-section-picto" />
            <span class="words"><b>{name(s.key)}</b><span class="sub">{said(s)}</span></span>
            <span class="sign" data-state={s.state} title={standing(s).tag}>
              {#if s.apply !== 'restart'}<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path class="flash" d="M9 1 3 9.200h4.400L5.800 15 12 6.600H7.600z" /></svg>{/if}
              {#if s.apply !== 'hot'}<svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path class="round" d="M12.600 5.400a5.600 5.600 0 1 0 1 3.600" /><path class="head" d="M13.600 2v4h-4z" /></svg>{/if}
              <span class="sr">{standing(s).tag}</span>
            </span>
          </button>
        {:else}
          <span class="sec file" data-testid="settings-ro-{s.key}" title={(s.fields ?? []).join(', ')}>
            <CurveIcon name={PICTOS[s.key] ?? 'note'} size={24} testid="settings-section-picto" />
            <span class="words"><b>{name(s.key)}</b><span class="sub">{t('settings.sub.secret', { fields: (s.fields ?? []).join(', ') })}</span></span>
            <CurveIcon name="lock" size={16} testid="settings-section-lock" />
          </span>
        {/if}
      {/each}
      {#if g.boot}
        <button type="button" class="sec" aria-current={picked === 'bootstrap' ? 'true' : undefined} data-testid="settings-nav-bootstrap" onclick={() => onpick('bootstrap')}>
          <CurveIcon name="note" size={24} testid="settings-section-picto" />
          <span class="words"><b>{t('settingsFrame.nav.boot')}</b><span class="sub">{t('settings.tag.readOnly')}</span></span>
          <CurveIcon name="lock" size={16} testid="settings-section-lock" />
        </button>
      {/if}
    </div>
  {/each}
  <button type="button" class="platform" aria-current={picked === 'platform' ? 'true' : undefined} data-testid="settings-nav-platform" title={t('settingsFrame.nav.platform', { state: platformState })} onclick={() => onpick('platform')}>
    {t('settingsFrame.nav.platform', { state: platformState })}
  </button>
</nav>

<style>
  .secnav {
    display: grid;
    gap: var(--s1);
    align-content: start;
    min-width: 0;
  }
  .hd {
    margin: var(--s2) 0 0;
    color: var(--muted);
    font-size: var(--t1);
  }
  .blocks {
    display: grid;
    gap: var(--s1);
  }
  @media (max-width: 820px) {
    .blocks {
      grid-template-columns: repeat(auto-fill, minmax(min(100%, 13.5rem), 1fr));
    }
  }
  .sec {
    display: flex;
    gap: var(--s2);
    align-items: center;
    padding: var(--s2);
    text-align: left;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .sec.dflt {
    border: 1px dashed var(--border-strong);
  }
  .sec.dflt :global(svg:first-child) {
    opacity: 0.55;
  }
  .sec.pend {
    border: 2px solid var(--warn);
  }
  .sec.bad {
    border: 2px solid var(--bad);
  }
  button.sec[aria-current] {
    border: 2px solid var(--accent);
    background: var(--accent-soft);
    color: inherit;
  }
  .words {
    display: grid;
    flex: 1;
    min-width: 0;
  }
  .sub {
    color: var(--muted);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .pend .sub {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .bad .sub {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .sign {
    display: flex;
    color: var(--mute);
  }
  .flash {
    fill: color-mix(in srgb, currentColor 22%, transparent);
    stroke: currentColor;
    stroke-width: 1.3;
    stroke-linejoin: round;
  }
  .round {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.6;
    stroke-linecap: round;
  }
  .head {
    fill: currentColor;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .platform {
    justify-self: start;
    max-width: 100%;
    margin-top: var(--s2);
    padding: var(--s1) 0;
    border: 0;
    background: none;
    color: var(--muted);
    font-size: var(--t1);
    text-align: left;
  }
  .platform[aria-current] {
    color: var(--accent);
    font-weight: 600;
  }
</style>
