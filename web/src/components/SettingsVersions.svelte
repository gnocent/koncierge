<script lang="ts">
  // The history of the settings: every save is a version, newest first, with who made it, when, from where and which sections it
  // changed. Two small blocks on each line, « de » and « à », choose the versions to compare (the version before is the default);
  // the difference is worked out by the server, section by section. Going back makes a new version, after a preview.
  import { untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import SettingsDiff from './SettingsDiff.svelte';
  import SettingsRollback from './SettingsRollback.svelte';
  import { dateTime } from '../lib/format';
  import { t, tk } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
  import { exportUrl, settingsApi, type SettingVersion, type SettingsOverview, type VersionDetail } from '../lib/settings';

  let { overview, locked, onchange, onlost }: { overview: SettingsOverview; locked: boolean; onchange: () => void; onlost: () => void } = $props();

  const PAGE = 20;

  let list = $state.raw<SettingVersion[] | null>(null);
  let next = $state<number | undefined>();
  let failure = $state('');
  let detailFailure = $state('');
  let rolling = $state<SettingVersion | null>(null);

  async function load(more = false) {
    try {
      const r = await settingsApi.versions(PAGE, more ? next : undefined);
      list = more ? [...(list ?? []), ...r.versions] : r.versions;
      next = r.next;
      failure = '';
    } catch (e) {
      failure = (e as Error).message;
    }
  }

  // Read again when a version is made, here or by someone else.
  $effect(() => {
    overview.saved;
    untrack(() => void load());
  });

  // --- what one version changes, or two versions compared --------------------------------------------------------
  const shown = $derived(router.num('version'));
  const fromN = $derived.by(() => {
    const a = router.query.get('against');
    return a && /^\d+$/.test(a) ? Number(a) : undefined;
  });
  let detail = $state.raw<VersionDetail | null>(null);
  let asked = 0;

  $effect(() => {
    const [id, against] = [shown, fromN];
    untrack(async () => {
      const n = ++asked;
      detailFailure = '';
      if (id === undefined) {
        detail = null;
        return;
      }
      try {
        const d = await settingsApi.version(id, against);
        if (n === asked) detail = d;
      } catch (e) {
        if (n !== asked) return;
        detail = null;
        detailFailure = (e as Error).message;
      }
    });
  });

  const setFrom = (id: number) => router.set({ against: fromN === id ? null : id });
  const setTo = (id: number) => router.set({ version: id });

  const who = (a: string) => (a === 'system' ? t('settings.actor.system') : a);
  const from = (v: SettingVersion) => (v.source === 'rollback' && v.parent ? t('settings.source.rollback', { n: v.parent }) : t(`settings.source.${v.source}`));
  /** How a version stands: in force, confirmed by a start, waiting for a restart, or left behind. */
  function standing(v: SettingVersion): 'applied' | 'confirmed' | 'pending' | '' {
    if (v.applied) return 'applied';
    if (v.confirmed) return 'confirmed';
    return v.current ? 'pending' : '';
  }
</script>

<section class="pane">
  {#if rolling}
    {#key rolling.id}
      <SettingsRollback
        target={rolling}
        current={overview.saved}
        onclose={() => (rolling = null)}
        onchange={onchange}
        onview={() => {
          if (rolling) router.set({ version: rolling.id, against: null });
          rolling = null;
        }}
        {onlost}
      />
    {/key}
  {/if}

  {#if failure}
    <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
  {:else if !list}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if list.length === 0}
    <p class="muted" data-testid="settings-noversion">{t('settings.version.none')}</p>
  {:else}
    {#if locked}
      <p class="muted small" data-testid="settings-repair-versions">{t('settings.repair.versions')} <a href="/settings?view=exchange">{t('settings.repair.goImport')}</a></p>
    {/if}
    <ul class="vers" data-testid="settings-versions">
      {#each list as v (v.id)}
        {@const st = standing(v)}
        <li class="ver" class:cur={v.current} data-version={v.id}>
          <div class="vh">
            <b class="vn">v{v.id}</b>
            <span>{dateTime(v.ts)}</span>
            <span class="who"><Icon name="user" />&nbsp;{who(v.actor)}</span>
            <span class="src">{from(v)}</span>
            <span class="spacer"></span>
            {#if st}<span class="tg {st === 'confirmed' ? 'ok' : st === 'applied' ? 'hot' : 'pend'}">{t(`settings.state.${st}`)}</span>{/if}
          </div>
          <div class="vb">
            {#each v.sections as s (s)}<span class="chip">{tk(`settings.name.${s}`)}</span>{/each}
            {#if v.comment}<span class="muted comment">{v.comment}</span>{/if}
          </div>
          <div class="vc">
            <span class="muted small">{t('settings.versions.compare')}</span>
            <button type="button" aria-pressed={fromN === v.id} aria-label={t('settings.versions.fromLabel', { n: v.id })} onclick={() => setFrom(v.id)}>{t('settings.versions.from')}</button>
            <button type="button" aria-pressed={shown === v.id} aria-label={t('settings.versions.toLabel', { n: v.id })} onclick={() => setTo(v.id)}>{t('settings.versions.to')}</button>
            <span class="spacer"></span>
            {#if v.current}
              <span class="muted small">{t('settings.versions.current')}</span>
            {:else if !locked}
              <button type="button" onclick={() => (rolling = v)}>{t('settings.versions.rollback')}</button>
            {/if}
          </div>
        </li>
      {/each}
    </ul>
    {#if next}<div><button type="button" onclick={() => load(true)}>{t('settings.versions.older')}</button></div>{/if}
  {/if}

  {#if detailFailure}
    <p class="bad" role="alert">{t('common.error', { msg: detailFailure })}</p>
  {:else if detail}
    <section class="box" data-testid="settings-version-panel" aria-label={t('settings.versions.panel')}>
      <h4>
        {#if detail.against > 0}{t('settings.versions.between', { from: detail.against, to: detail.version.id })}
        {:else}{t('settings.versions.first', { to: detail.version.id })}{/if}
      </h4>
      <p class="muted small">{t('settings.versions.unchanged')}</p>
      {#if detail.diff.length}
        <SettingsDiff diff={detail.diff} />
      {:else}
        <p data-testid="settings-nodiff">{t('settings.versions.nodiff')}</p>
      {/if}
      <details>
        <summary>{t('settings.versions.text', { n: detail.version.id })}</summary>
        <pre class="text" data-testid="settings-version-text">{detail.yaml}</pre>
      </details>
      <div class="row">
        <a href={exportUrl('settings', detail.version.id)} download data-testid="settings-version-export">{t('settings.versions.export', { n: detail.version.id })}</a>
      </div>
    </section>
  {/if}
</section>

<style>
  .pane {
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    padding: var(--s3) var(--s3);
    min-width: 0;
    display: grid;
    gap: var(--s2);
    align-content: start;
  }
  .vers {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s2);
  }
  .ver {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .ver.cur {
    border-color: var(--pick-border);
    box-shadow: 0 0 0 2px var(--accent-ring);
  }
  .vh,
  .vb,
  .vc {
    display: flex;
    gap: var(--s1) var(--s2);
    align-items: center;
    flex-wrap: wrap;
    font-size: var(--t1);
    min-width: 0;
  }
  .vn {
    font-size: var(--t2);
  }
  .who {
    display: inline-flex;
    align-items: center;
  }
  .src {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    color: var(--muted);
  }
  .comment {
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .vc button {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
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
  .tg.ok {
    color: var(--ok-ink);
  }
  .tg.pend {
    background: color-mix(in srgb, var(--warn) 18%, var(--surface));
    border-color: color-mix(in srgb, var(--warn) 55%, var(--border));
    color: var(--warn-ink);
    font-weight: 600;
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
  .box h4 {
    margin: 0;
    font-size: var(--t2);
  }
  .box p {
    margin: 0;
  }
  .text {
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
</style>
