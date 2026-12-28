<script lang="ts">
  // The history of the settings: a column per version, the oldest at the left, on the lanes of the sections that stand at the left. A box is
  // what a version changed; the line that leaves it, how long its text is kept. The version chosen (`version=`) is told in the right column,
  // and its difference, from the one before or from `against=`, under the columns. Going back makes a new version, after a preview.
  import { tick, untrack, type Snippet } from 'svelte';
  import SettingsDiff from '../../components/SettingsDiff.svelte';
  import SettingsRollback from '../../components/SettingsRollback.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { dateTime, num, shortDate, timeOfDay } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { exportUrl, settingsApi, type SettingVersion, type SettingsOverview, type VersionDetail } from '../../lib/settings';
  import { blockCenters } from './measure';
  import { changeWords, chosenVersion, elapsed, listed, revertEffects, versionColumns, windowLane } from './facts';
  import { panel } from './panel.svelte';

  let { overview, locked, nav, onchange, onlost }: { overview: SettingsOverview; locked: boolean; nav: Snippet; onchange: () => void; onlost: () => void } = $props();

  const PAGE = 20;

  let list = $state.raw<SettingVersion[] | null>(null);
  let next = $state<number | undefined>();
  let failure = $state('');
  let detailFailure = $state('');
  let rolling = $state<SettingVersion | null>(null);
  let skip = $state(0);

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
  const latest = $derived(overview.saved);
  $effect(() => {
    latest;
    // The window comes back to the newest, where the version just made stands.
    untrack(() => {
      skip = 0;
      void load();
    });
  });

  // --- the columns: a window on the list, which the arrows move ---------------------------------------------------
  let width = $state(0);
  const fit = $derived(versionColumns(width));
  const start = $derived(Math.max(0, Math.min(skip, (list?.length ?? 0) - fit)));
  const columns = $derived((list ?? []).slice(start, start + fit).reverse());
  const more = $derived(!!list && (start + fit < list.length || !!next));
  async function older() {
    if (list && start + fit >= list.length && next) await load(true);
    skip = start + fit;
  }

  const shown = $derived(router.num('version'));
  const against = $derived.by(() => {
    const a = router.query.get('against');
    return a && /^\d+$/.test(a) ? Number(a) : undefined;
  });

  // A link names a version that is out of the window: the window goes to it, once. The arrows then leave it behind.
  let brought: number | undefined;
  $effect(() => {
    const at = list?.findIndex((v) => v.id === shown) ?? -1;
    const n = fit;
    untrack(() => {
      if (at < 0 || brought === shown) return;
      brought = shown;
      if (at < start || at >= start + n) skip = at;
    });
  });

  // --- what one version changes, or two versions compared --------------------------------------------------------
  let detail = $state.raw<VersionDetail | null>(null);
  let asked = 0;
  let full = $state(false);
  let diffBox = $state<HTMLElement>();
  // Without a choice, the right column tells the version before the saved one: the first one would go back to.
  const chosen = $derived(chosenVersion(list, shown, detail?.version));

  $effect(() => {
    const [id, from] = [shown, against];
    untrack(async () => {
      const n = ++asked;
      detailFailure = '';
      if (id === undefined) {
        detail = null;
        return;
      }
      try {
        const d = await settingsApi.version(id, from);
        if (n !== asked) return;
        detail = d;
        // A comparison or a text asked for stands under the columns: it is brought to the eyes.
        if (from !== undefined || full) {
          await tick();
          diffBox?.scrollIntoView({ block: 'nearest' });
        }
      } catch (e) {
        if (n !== asked) return;
        detail = null;
        detailFailure = (e as Error).message;
      }
    });
  });

  // What going back to the chosen version would do: its changes against the saved one.
  let back = $state.raw<VersionDetail | null>(null);
  $effect(() => {
    const [id, saved] = [chosen?.id, overview.saved];
    untrack(async () => {
      back = null;
      if (id === undefined || id === saved) return;
      try {
        const d = await settingsApi.version(id, saved);
        if (chosen?.id === id) back = d;
      } catch {
        // The sentence is left out; the preview of the way back says why.
      }
    });
  });

  const show = (id: number, from: number | null = null, text = false) => {
    full = text;
    router.set({ version: id, against: from });
  };
  function goBack(v: SettingVersion) {
    rolling = v;
  }

  /** The day and the hour of a save; the year is said when it is not this one. */
  const saved = (ts: number) => (new Date(ts).getFullYear() === new Date().getFullYear() ? t('settingsPast.side.at', { day: shortDate(ts), time: timeOfDay(ts) }) : dateTime(ts));

  const sectionName = (key: string) => tk(`settings.name.${key}`);
  const who = (a: string) => (a === 'system' ? t('settingsPast.system') : a);
  const how = (v: SettingVersion) => t(`settingsPast.side.how.${v.source}`, { n: v.parent ?? 0 });
  // What the server writes itself when it takes the sections of the file, in the language of the screen.
  const TAKEN: Record<string, 'settingsPast.taken' | 'settingsPast.takenLeft'> = { 'imported once from the configuration file': 'settingsPast.taken', 'sections left in the configuration file, imported once': 'settingsPast.takenLeft' };
  const comment = (v: SettingVersion) => (v.actor === 'system' && TAKEN[v.comment ?? ''] ? t(TAKEN[v.comment!]) : v.comment);
  const note = (v: SettingVersion) => [v.source === 'rollback' || v.source === 'import' ? t(`settings.source.${v.source}`, { n: v.parent ?? 0 }) : '', v.comment ? `« ${comment(v)} »` : ''].filter(Boolean).join(' ');
  function since(v: SettingVersion) {
    const before = list?.[list.findIndex((x) => x.id === v.id) + 1];
    if (!before) return '';
    const e = elapsed(v.ts - before.ts);
    return t(`settingsPast.after.${e.unit}`, { n: e.n });
  }
  const summary = $derived.by(() => {
    if (!list?.length) return '';
    const count = tn('settingsPast.count', overview.saved);
    const [first, last] = [list[list.length - 1], list[0]];
    return t(!next && shortDate(first.ts) === shortDate(last.ts) ? 'settingsPast.sameDay' : 'settingsPast.since', { count, day: shortDate(first.ts) });
  });

  // --- the lanes: the height of each section block at the left, read from the page ----------------------------------
  const sections = $derived(listed(overview.sections).filter((s) => s.where === 'database'));
  let root = $state<HTMLElement>();
  let cols = $state<HTMLElement>();
  let at = $state.raw<Record<string, number>>({});
  function measure() {
    if (!root || !cols) return;
    at = blockCenters(root, cols);
  }
  $effect(() => {
    if (!root || !cols) return;
    const seen = new ResizeObserver(measure);
    seen.observe(root);
    seen.observe(cols);
    return () => seen.disconnect();
  });
  // The blocks move when the words under their names arrive.
  $effect(() => {
    void [columns, overview];
    const frame = requestAnimationFrame(measure);
    return () => cancelAnimationFrame(frame);
  });
  const laned = $derived(sections.some((s) => at[s.key] !== undefined));
  const lanes = $derived(
    sections.map((s) => {
      const per = columns.map((v) => v.changes?.find((c) => c.section === s.key));
      return { key: s.key, y: at[s.key], per, kept: windowLane(list ?? [], start, fit, s.key, s.present) };
    }),
  );
  const height = $derived(laned ? Math.max(...Object.values(at)) + 72 : undefined);

  const lines = (v: SettingVersion) => {
    const c = v.changes ?? [];
    const [a, r] = [c.reduce((n, x) => n + x.lines_added, 0), c.reduce((n, x) => n + x.lines_removed, 0)];
    return [a ? `+ ${num(a)}` : '', r ? `− ${num(r)}` : ''].filter(Boolean).join(', ');
  };
  const revert = $derived.by(() => {
    if (!back || !chosen || back.version.id !== chosen.id) return '';
    const effects = back.version.changes ? revertEffects(back.version.changes, t, sectionName) : back.diff.map((d) => t('settingsPast.effect.section', { what: sectionName(d.section), when: t(`settingsPast.when.${d.apply}`) }));
    return t('settingsPast.revert', { next: overview.saved + 1, id: chosen.id, effects: effects.join(' ; ') || t('settingsPast.revert.none') });
  });
  // « Compare with »: the version before, the saved one, and the others on screen.
  const others = $derived.by(() => {
    if (!chosen || !list) return [];
    // The versions follow each other with no gap.
    const before = chosen.id > 1 ? chosen.id - 1 : undefined;
    return [...new Set([before, overview.saved, ...columns.map((v) => v.id)])].filter((n): n is number => n !== undefined && n !== chosen.id).sort((a, b) => a - b);
  });

  $effect(() => {
    panel.side = side;
    return () => (panel.side = undefined);
  });
</script>

{#snippet side()}
  {#if chosen}
    <ObjectDetail
      icon="note"
      title={t('settingsPast.version', { n: chosen.id })}
      rows={[
        { label: t('settingsPast.side.saved'), value: saved(chosen.ts) },
        { label: t('settingsPast.side.by'), value: `${who(chosen.actor)}, ${how(chosen)}` },
        { label: t('settingsPast.side.section'), value: chosen.sections.map(sectionName).join(', ') },
        ...(lines(chosen) ? [{ label: t('settingsPast.side.lines'), value: lines(chosen) }] : []),
        ...(chosen.comment ? [{ label: t('settingsPast.side.comment'), value: comment(chosen)! }] : []),
      ]}
      links={[]}
      actions={locked || chosen.current ? [] : [{ text: t('settingsPast.goTo', { n: chosen.id }), onclick: () => goBack(chosen), testid: 'settings-version-back', primary: true }]}
    >
      {#snippet below()}
        {#if revert}<p class="effect" data-testid="settings-version-revert">{revert}</p>{/if}
      {/snippet}
      {#snippet after()}
        <div class="ways">
          {#if others.length}
            <span class="muted">{t('settingsPast.side.compare')}</span>
            <span class="vs">
              {#each others as n (n)}
                <button type="button" class="act" aria-pressed={shown === chosen.id && against === n} aria-label={t('settings.versions.fromLabel', { n })} onclick={() => show(chosen.id, n)}>v{n}</button>
              {/each}
            </span>
          {/if}
          <button type="button" class="act" onclick={() => show(chosen.id, against ?? null, true)}>{t('settingsPast.side.text')}</button>
          <a class="act" href={exportUrl('settings', chosen.id)} download>{t('settings.versions.export', { n: chosen.id })}</a>
        </div>
      {/snippet}
    </ObjectDetail>
  {/if}
{/snippet}

<div class="hist" class:laned bind:this={root}>
  <div class="left">
    <div class="intro">
      <h3>{t('settings.view.versions')}</h3>
      <p class="muted">{summary}</p>
    </div>
    {@render nav()}
  </div>
  <div class="main">
    <div class="intro">
      <p>{t('settingsPast.title')}</p>
      <p class="muted">{t('settingsPast.latest')}</p>
      {#if start > 0 || more}
        <div class="arrows">
          <button type="button" disabled={!more} aria-label={t('settings.versions.older')} title={t('settingsPast.older')} onclick={older}>‹</button>
          <button type="button" disabled={start === 0} aria-label={t('settingsPast.newer')} title={t('settingsPast.newer')} onclick={() => (skip = Math.max(0, start - fit))}>›</button>
        </div>
      {/if}
    </div>

    {#if rolling}
      {#key rolling.id}
        <SettingsRollback
          target={rolling}
          current={overview.saved}
          onclose={() => (rolling = null)}
          {onchange}
          onview={() => {
            if (rolling) show(rolling.id);
            rolling = null;
          }}
          {onlost}
        />
      {/key}
    {/if}

    {#if locked}
      <p class="muted" data-testid="settings-repair-versions">{t('settings.repair.versions')} <a href="/settings?view=exchange">{t('settings.repair.goImport')}</a></p>
    {/if}

    <!-- The preview of the way back takes the place of the columns, whose lanes would not face their sections any more. -->
    <div bind:clientWidth={width}>
    <div bind:this={cols} class:gone={!!rolling}>
      {#if failure}
        <p class="bad" role="alert">{t('common.error', { msg: failure })}</p>
      {:else if !list}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if list.length === 0}
        <p class="muted" data-testid="settings-noversion">{t('settings.version.none')}</p>
      {:else}
        <div class="cols" data-testid="settings-versions" style:grid-template-columns="repeat({Math.max(columns.length, Math.min(fit, 3))}, minmax(0, 1fr))">
          {#each columns as v, i (v.id)}
            <div class="col" class:sel={chosen?.id === v.id} data-version={v.id}>
              <button type="button" class="head" aria-pressed={chosen?.id === v.id} aria-label={t('settings.versions.toLabel', { n: v.id })} title={note(v)} onclick={() => show(v.id)}>
                <span class="top"><b>{t('settingsPast.version', { n: v.id })}</b><span class="muted">{since(v)}</span></span>
                <span class="line">{t('settingsPast.by', { time: timeOfDay(v.ts), who: who(v.actor) })}{#if v.confirmed && !v.applied}<span class="muted">{' · '}{t('settings.state.confirmed')}</span>{/if}</span>
                <span class="line muted">{note(v) || ' '}</span>
              </button>
              <div class="body" style:height={height ? `${height - 88}px` : undefined}>
                {#each lanes as l (l.key)}
                  {@const c = l.per[i]}
                  {#if laned}<span class="stroke" class:kept={l.kept[i]} style:top="{l.y - 88}px"></span>{/if}
                  {#if c || (!v.changes && v.sections.includes(l.key))}
                    {@const w = c ? changeWords(c, tn) : { head: sectionName(l.key), full: sectionName(l.key), names: t('settingsPast.changed') }}
                    <div class="box" style:top={laned ? `${l.y - 88}px` : undefined} data-change={l.key} title="{sectionName(l.key)} : {w.full}, {w.names}">
                      {#if !laned}<span class="muted">{sectionName(l.key)}</span>{/if}
                      <b>{w.head}</b>
                      <span class="muted">{w.names || ' '}</span>
                    </div>
                  {/if}
                {/each}
                {#if laned && i === 0 && at.file !== undefined}<span class="file muted" style:top="{at.file - 88}px">{t('settingsPast.fileLane')}</span>{/if}
              </div>
              <div class="foot">
                {#if v.current && v.applied}
                  <span class="on"><svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" data-testid="settings-version-on"><circle cx="8" cy="8" r="6.800" fill="none" stroke="currentColor" stroke-width="1.4" /><path d="m4.800 8.200 2.200 2.200 4.200-4.600" fill="none" stroke="currentColor" stroke-width="1.6" /></svg>{t('settingsPast.inForce')}</span><span class="sr">{t('settings.versions.current')}</span>
                {:else}
                  {#if v.applied}<span class="on">{t('settingsPast.inForce')}</span>{/if}
                  {#if v.current}<span class="waits">{t('settings.state.pending')}</span><span class="sr">{t('settings.versions.current')}</span>
                  {:else if !locked}<button type="button" class:go={chosen?.id === v.id} aria-label={t('settings.versions.rollback')} onclick={() => goBack(v)}>{t('settingsPast.goBack')}</button>{/if}
                {/if}
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </div>

    </div>

    {#if detailFailure}
      <p class="bad" role="alert">{t('common.error', { msg: detailFailure })}</p>
    {:else if detail}
      <section class="diff" bind:this={diffBox} data-testid="settings-version-panel" aria-label={t('settings.versions.panel')}>
        <h4>
          {#if detail.against > 0}{t('settings.versions.between', { from: detail.against, to: detail.version.id })}
          {:else}{t('settings.versions.first', { to: detail.version.id })}{/if}
        </h4>
        <p class="muted">{t('settings.versions.unchanged')}</p>
        {#if detail.diff.length}
          <SettingsDiff diff={detail.diff} />
        {:else}
          <p data-testid="settings-nodiff">{t('settings.versions.nodiff')}</p>
        {/if}
        <details open={full}>
          <summary>{t('settings.versions.text', { n: detail.version.id })}</summary>
          <pre class="text" data-testid="settings-version-text">{detail.yaml}</pre>
        </details>
        <a href={exportUrl('settings', detail.version.id)} download data-testid="settings-version-export">{t('settings.versions.export', { n: detail.version.id })}</a>
      </section>
    {/if}
  </div>
</div>

<style>
  .hist {
    display: grid;
    flex: 1 0 auto;
    grid-template-columns: 18rem minmax(0, 1fr);
    align-items: stretch;
  }
  .left,
  .main {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    padding: var(--s3);
  }
  .left {
    border-right: 1px solid var(--border);
  }
  @media (max-width: 1360px) {
    .hist {
      grid-template-columns: 15rem minmax(0, 1fr);
    }
  }
  @media (max-width: 820px) {
    .hist {
      grid-template-columns: minmax(0, 1fr);
    }
    .left {
      border-right: 0;
      border-bottom: 1px solid var(--border);
    }
  }
  /* The blocks of the sections start under the heads of the columns, so that each lane runs below them. */
  @media (min-width: 821px) {
    .left .intro {
      min-height: 9rem;
    }
  }
  /* Beside the lanes a section says its name alone, so that the columns and their ways back hold in the window. */
  @media (min-width: 821px) {
    .left :global(.sec .sub) {
      display: none;
    }
    .left :global(.sec) {
      padding-block: var(--s1);
    }
  }
  .intro {
    position: relative;
  }
  h3,
  .intro p {
    margin: 0;
  }
  h3 {
    font-size: var(--t3);
  }
  .arrows {
    position: absolute;
    top: 0;
    right: 0;
    display: flex;
    gap: var(--s1);
  }
  .gone {
    display: none;
  }
  .cols {
    display: grid;
    gap: var(--s2);
  }
  .col {
    display: flex;
    flex-direction: column;
    min-width: 0;
    border: 1.5px solid transparent;
    border-radius: var(--r1);
    padding: var(--s1);
  }
  .col.sel {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent-soft) 50%, transparent);
  }
  .head {
    display: grid;
    align-content: start;
    height: 80px;
    box-sizing: border-box;
    text-align: left;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    font-size: var(--t1);
    min-width: 0;
  }
  .top {
    display: flex;
    justify-content: space-between;
    gap: var(--s1);
    white-space: nowrap;
  }
  .top b {
    font-size: var(--t2);
  }
  .line,
  .box > * {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .body {
    position: relative;
    display: grid;
    align-content: start;
    gap: var(--s1);
  }
  .stroke {
    position: absolute;
    left: calc(-1 * var(--s2));
    right: calc(-1 * var(--s2));
    border-top: 2px dotted var(--border-strong);
    transform: translateY(-1px);
  }
  .stroke.kept {
    border-top: 3px solid color-mix(in srgb, var(--mute) 55%, transparent);
  }
  /* The names take a second line rather than being cut in a word. */
  .box > span.muted:last-child {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    white-space: normal;
  }
  .box {
    display: grid;
    padding: 0 var(--s2);
    border: 1.3px solid var(--mute);
    border-radius: var(--r1);
    background: var(--surface);
    font-size: var(--t1);
    line-height: 1.25;
    min-width: 0;
  }
  .sel .box {
    border-color: var(--accent);
  }
  .laned .box {
    position: absolute;
    left: var(--s1);
    right: var(--s1);
    transform: translateY(-50%);
  }
  .file {
    position: absolute;
    left: var(--s1);
    transform: translateY(-50%);
    font-size: var(--t1);
    white-space: nowrap;
    z-index: 1;
  }
  .foot {
    display: grid;
    justify-items: stretch;
    gap: var(--s1);
    margin-top: var(--s2);
    text-align: center;
    font-size: var(--t1);
  }
  .foot button {
    font-size: var(--t1);
    padding: var(--s1);
  }
  .on {
    display: inline-flex;
    justify-content: center;
    align-items: center;
    gap: var(--s1);
    color: var(--ok-ink);
    font-weight: 600;
  }
  .waits {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .go {
    background: var(--accent);
    border-color: var(--accent);
    color: var(--surface);
    font-weight: 600;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .ways {
    display: grid;
    gap: var(--s1);
    justify-items: start;
  }
  .effect {
    margin: 0;
  }
  .vs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .vs button {
    font-size: var(--t1);
    padding: 0 var(--s2);
  }
  .vs button[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .diff {
    display: grid;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    min-width: 0;
  }
  .diff h4,
  .diff p {
    margin: 0;
  }
  .text {
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.55;
    background: var(--well);
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    padding: var(--s2);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    margin: var(--s1) 0 0;
  }
</style>
