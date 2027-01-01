<script lang="ts">
  // The sheet « Add a block » / « Edit the block »: a modal over the board. The choices are held by `Choices` (lib/dashboardDraft.ts);
  // the page judges nothing, the catalogue and the server's answers (the blank block, POST …/draft) say what is possible:
  // each choice asks the server for the verdicts, the preview, the place; « Add » sends the block.
  import { onMount, tick, untrack } from 'svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import { api, dashboardBase, getDashboardCatalogue, postDashboardDraft, type DashboardBlock, type DashboardCatalogue, type DashboardDraft, type DashboardView } from '../../lib/api';
  import { NARROW_PX } from '../../lib/dashboardPage';
  import { blockOf, savedBlockOf, choicesOf, fillMeasure, formChoices, measureGroups, measuresWithout, withQuadrantAxes, placeLine, selectionLine, sizeLadder, startChoices, stepSize, withForm, withMeasure, withObject, withParallelAxes, withCatalogue, toggleAxis, axesOf, chosenAxes, AXES_MIN, AXES_MAX, type Choices } from '../../lib/dashboardDraft';
  import NameChips from './NameChips.svelte';
  import FormGallery from './FormGallery.svelte';
  import PlaceMap from './PlaceMap.svelte';
  import DashboardBlockView from './DashboardBlock.svelte';
  import { t } from '../../lib/i18n';

  let {
    scope,
    cluster,
    view,
    block,
    cell,
    onsave,
    onclose,
  }: {
    /** `global` or the cluster of the board. */
    scope: string;
    cluster?: string;
    view: DashboardView;
    /** The block to edit; absent for a new one. */
    block?: DashboardBlock;
    /** Px of a column of the board, so the preview is at the size the block will have. */
    cell?: number;
    onsave: (b: DashboardBlock) => Promise<void>;
    onclose: () => void;
  } = $props();

  const isGlobal = $derived(scope === 'global');
  const where = $derived(isGlobal ? t('dashboard.scope.global') : scope);
  const editing = $derived(!!block);

  let sheet = $state<HTMLElement>();
  let heading = $state<HTMLElement>();
  let cat = $state.raw<DashboardCatalogue | null>(null);
  let choices = $state.raw<Choices | null>(untrack(() => (block ? choicesOf(block) : null)));
  /** The first cluster of the list: where a new block of the global board starts. */
  let firstCluster = $state<string>();
  let clusters = $state.raw<{ id: string; name: string }[]>([]);
  let failure = $state('');
  let draft = $state.raw<DashboardDraft | null>(null);
  let draftFailure = $state('');
  let saveFailure = $state('');
  let saving = $state(false);
  let seq = 0;
  /** True from a change of choices until the answer of the server to that last change arrives. */
  let stale = $state(true);
  let noCluster = $state(false);

  // The cluster whose catalogue is read: the board's, or on the global board the first one chosen.
  const target = $derived(isGlobal ? (choices?.clusters[0] ?? firstCluster) : cluster);
  let readFor: string | undefined;
  $effect(() => {
    const c = target;
    if (isGlobal && !c) return;
    if (cat && readFor === c) return;
    const ctl = new AbortController();
    getDashboardCatalogue(dashboardBase(cluster), c, ctl.signal).then(
      (r) => {
        // Only a change of cluster touches the choices: an opened block keeps its own.
        const changed = readFor !== undefined && readFor !== c;
        readFor = c;
        cat = r;
        if (!choices) choices = startChoices(c, r);
        else {
          if (choices.measure === '') choices = fillMeasure(choices, r);
          if (changed) choices = withCatalogue(choices, r);
        }
        failure = '';
      },
      (e: unknown) => {
        if (!ctl.signal.aborted) failure = e instanceof Error ? e.message : String(e);
      },
    );
    return () => ctl.abort();
  });

  // The global board: the clusters to choose from, and the first one by default for a new block.
  onMount(() => {
    if (scope !== 'global') return;
    api.clusters().then(
      (l) => {
        clusters = l.map((c) => ({ id: c.id, name: c.name || c.id }));
        firstCluster = l[0]?.id;
        noCluster = l.length === 0;
      },
      (e: unknown) => (failure = e instanceof Error ? e.message : String(e)),
    );
  });

  // Focus, scroll and size of the screen.
  onMount(() => {
    const opener = document.activeElement as HTMLElement | null;
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const mq = window.matchMedia(`(max-width: ${NARROW_PX - 1}px)`);
    const narrow = () => mq.matches && close();
    mq.addEventListener('change', narrow);
    heading?.focus();
    return () => {
      mq.removeEventListener('change', narrow);
      document.body.style.overflow = overflow;
      opener?.focus();
    };
  });

  // The first choice takes the focus once, when the catalogue has come, unless the user has already moved it.
  let focusedFirst = false;
  $effect(() => {
    if (!cat || !choices || focusedFirst) return;
    focusedFirst = true;
    tick().then(() => {
      if (document.activeElement === heading) focusables()[1]?.focus();
    });
  });

  // Closing is ignored while the block is being sent (a refusal would be written in a component that is gone).
  const close = () => {
    if (!saving) onclose();
  };
  const focusables = () => [...(sheet?.querySelectorAll<HTMLElement>('button:not([disabled]), input, [tabindex="0"]') ?? [])];
  function onkey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      if ((e.target as HTMLElement | null)?.closest('input[type=text], input:not([type]), textarea')) return; // Escape belongs to the text field
      e.preventDefault();
      close();
    } else if (e.key === 'Tab') {
      const f = focusables();
      if (!f.length) return;
      const at = f.indexOf(document.activeElement as HTMLElement);
      const next = e.shiftKey ? (at <= 0 ? f.length - 1 : at - 1) : at === f.length - 1 ? 0 : at + 1;
      e.preventDefault();
      f[next].focus();
    }
  }

  const multi = $derived(choices?.form === 'cluster_state');
  function pickCluster(id: string) {
    if (!choices) return;
    if (!multi) choices = { ...choices, clusters: [id] };
  }
  function toggleCluster(id: string) {
    if (!choices) return;
    const has = choices.clusters.includes(id);
    if (has && choices.clusters.length === 1) return;
    choices = { ...choices, clusters: has ? choices.clusters.filter((x) => x !== id) : [...choices.clusters, id] };
  }

  const clusterChoices = $derived<Choice<string>[]>(clusters.map((c) => ({ value: c.id, text: c.name })));
  const objectChoices = $derived<Choice<string>[]>((cat?.objects ?? []).map((o) => ({ value: o.name, text: t(`dashboard.menu.obj.${o.name}` as never), tag: String(o.count) })));
  // Which ones.
  const objectInfo = $derived(cat?.objects.find((o) => o.name === choices?.object));
  const total = $derived(objectInfo?.count ?? 0);
  const limit = $derived(cat?.limits.selection ?? 0);
  const selMode = $derived(choices?.selection.mode ?? 'all');
  const selChoices = $derived<Choice<string>[]>(
    (['all', 'top', 'names', 'pattern'] as const).map((m) => {
      const off = m === 'all' && total > limit;
      return { value: m, text: t(`dashboard.menu.sel.${m}` as never), off, why: off ? t('dashboard.menu.sel.allWhy', { max: limit }) : undefined };
    }),
  );
  function pickMode(m: string) {
    if (!choices) return;
    const by = choices.selection.by ?? choices.measure;
    const sel = m === 'all' ? { mode: 'all' as const } : m === 'top' ? { mode: 'top' as const, n: choices.selection.n ?? 5, by } : m === 'names' ? { mode: 'names' as const, names: choices.selection.names ?? [] } : { mode: 'pattern' as const, pattern: choices.selection.pattern ?? '' };
    choices = { ...choices, selection: sel };
  }
  const setSel = (patch: Partial<Choices['selection']>) => (choices = { ...choices!, selection: { ...choices!.selection, ...patch } });
  const objectWord = $derived(t(`dashboard.menu.obj.${choices?.object ?? 'topic'}` as never).toLowerCase());
  // One object, for « one series per topic »: the short word of a group, the singular of the others.
  const objectOne = $derived(choices?.object === 'group' ? t('dashboard.object.group.short' as never) : t(`dashboard.object.${choices?.object ?? 'topic'}` as never));
  // The reasons of a refused form name objects and windows by their id: they are said in the language of the page.
  function whyWords(p: Record<string, string | number>): Record<string, string | number> {
    const say = (v: string | number, k: string) => String(v).split(', ').map((x) => t(`dashboard.${k}.${x}` as never)).join(', ');
    return { ...p, ...(p.objects !== undefined ? { objects: say(p.objects, 'object') } : {}), ...(p.windows !== undefined ? { windows: say(p.windows, 'window') } : {}) };
  }
  // The number of objects chosen: by prefix the server counts (the blank block), else the choices say it.
  const selN = $derived.by(() => {
    const s = choices?.selection;
    if (!s) return null;
    if (s.mode === 'pattern') return draft?.count ?? null;
    return s.mode === 'all' ? total : s.mode === 'top' ? Math.min(s.n ?? 0, total) : (s.names?.length ?? 0);
  });
  const selCount = $derived.by(() => {
    if (selN === null) return null;
    const l = selectionLine(selN, total, choices!.object);
    if (selN === 1) return t('dashboard.menu.count.one', { n: selN, total, object: t(`dashboard.menu.obj1.${choices!.object}` as never).toLowerCase() });
    return t(l.key as never, { n: selN, total, object: objectWord });
  });
  const catalogueNames = $derived(objectInfo?.names);
  async function suggest(q: string): Promise<string[]> {
    const o = choices?.object;
    const low = q.toLowerCase();
    if (catalogueNames) return catalogueNames.filter((n) => n.toLowerCase().includes(low)).slice(0, 8);
    if (!target) return [];
    if (o === 'topic') return ((await api.topics(target, { q: q || undefined, limit: 8, offset: 0 })).items ?? []).map((r) => r.name);
    if (o === 'group') return ((await api.groups(target, { q: q || undefined, limit: 8, offset: 0 })).items ?? []).map((r) => r.name);
    return [];
  }
  const addPlaceholder = $derived(t(choices?.object === 'topic' || choices?.object === 'group' ? (`dashboard.menu.sel.add.${choices.object}` as never) : 'dashboard.menu.sel.add.other'));
  function endPattern() {
    const p = choices?.selection.pattern ?? '';
    if (p && !p.endsWith('*')) setSel({ pattern: p + '*' });
  }
  const byChoices = $derived<Choice<string>[]>((cat?.measures ?? []).filter((m) => m.object === choices?.object && m.available).map((m) => ({ value: m.name, text: t(`dashboard.measure.${m.name}` as never) })));

  // The forms whose measure is a small fixed choice of their own (the server judges it: the page only poses `measure`).
  const SATURATION_FD = 'broker_fd_used_ratio';
  const SATURATION_MEMORY = 'host_memory_used_ratio';
  const limitChoices = $derived<Choice<string>[]>(
    choices?.object === 'group'
      ? [{ value: '', key: 'retention', text: t('dashboard.menu.limit.retention') }]
      : [
          { value: '', key: 'disk', text: t('dashboard.menu.limit.disk') },
          ...(choices?.object === 'broker' ? [{ value: SATURATION_FD, text: t('dashboard.menu.limit.fd') }] : []),
          ...(choices?.object === 'host' ? [{ value: SATURATION_MEMORY, text: t('dashboard.menu.limit.memory') }] : []),
        ],
  );
  const partMeasureChoices = $derived<Choice<string>[]>((['topic_rate', 'topic_size', 'topic_readers'] as const).map((m) => ({ value: m, text: t(`dashboard.menu.partmeasure.${m}` as never) })));
  const matrixMeasureChoices = $derived<Choice<string>[]>([
    { value: '', key: 'none', text: t('dashboard.menu.matrixmeasure.none') },
    { value: 'group_topic_delay', text: t('dashboard.menu.matrixmeasure.delay') },
  ]);
  /** The measure shown as chosen among `list` (a measure left over from another form is none of them: the empty one). */
  const pickedOf = (list: Choice<string>[]) => (list.some((c) => c.value === choices?.measure) ? choices!.measure : '');
  const setMeasure = (m: string) => (choices = withMeasure(choices!, m));

  // Which measure.
  const mgroups = $derived(cat && choices ? measureGroups(cat, choices.object) : { groups: [], hidden: 0 });
  const measureInfo = $derived(cat?.measures.find((m) => m.name === choices?.measure && m.object === choices?.object));

  // The axes of parallel: several measures ticked, their order is the order of the axes; the bounds switch blocks off.
  const axes = $derived(choices ? chosenAxes(choices) : []);
  const axisGroups = $derived(cat && choices?.form === 'parallel' ? axesOf(cat, choices.object) : []);
  function axisChoice(m: { name: string; agent: boolean }): Choice<string> {
    const on = axes.includes(m.name);
    const off = on ? axes.length <= AXES_MIN : axes.length >= AXES_MAX;
    return { value: m.name, text: t(`dashboard.measure.${m.name}` as never), mark: m.agent, testid: `editor-measure-pick-${m.name}`, off, why: off ? t(on ? 'dashboard.parallel.least' : 'dashboard.parallel.most') : undefined };
  }

  // In which form: the verdicts of the blank block (none before the first answer: everything admitted).
  const gallery = $derived(
    cat
      ? formChoices(cat, draft?.verdicts ?? []).map((f) => ({ form: f.form, group: f.group, label: t(`dashboard.form.${f.form}` as never), ok: f.ok, why: f.why ? t(f.why.key as never, whyWords(f.why.params)) : undefined }))
      : [],
  );
  // The reductions the form chosen admits (the verdict's `reduces`); all of them before the first verdict.
  const verdict = $derived(draft?.verdicts.find((v) => v.form === choices?.form));
  const reduceChoices = $derived<Choice<string>[]>(
    (['each', 'sum', 'max'] as const).map((r) => {
      const off = !!verdict && verdict.reduces.length > 0 && !verdict.reduces.includes(r);
      return { value: r, text: t(`dashboard.reduce.${r}` as never, { object: objectOne }), off, why: off ? t('dashboard.refusal.reduce') : undefined };
    }),
  );
  const scaleChoices = $derived<Choice<string>[]>((['shared', 'own'] as const).map((v) => ({ value: v, text: t(`dashboard.menu.scale.${v}` as never) })));

  const windowChoices = $derived<Choice<string>[]>(
    (cat?.windows ?? []).map((w, i, all) => {
      const off = i > all.indexOf(cat!.max_window);
      return { value: w, text: t(`dashboard.window.${w}` as never), off, why: off ? t('dashboard.refusal.retention') : undefined };
    }),
  );

  // The blank block: every choice asks the server (a short grouping delay); an answer older than the last request is ignored.
  $effect(() => {
    const c = choices;
    stale = true;
    if (!cat || !c || c.clusters.length === 0) return;
    const b = blockOf(c);
    const n = ++seq;
    saveFailure = '';
    const timer = setTimeout(() => {
      postDashboardDraft(dashboardBase(cluster), b).then(
        (d) => {
          if (n !== seq) return;
          draft = d;
          stale = false;
          // A verdict that no longer admits the reduction kept (more objects than the form draws one by one): the first admitted one, as a click on the form would.
          const v = d.verdicts.find((x) => x.form === c.form);
          if (v && v.reduces.length > 0 && !v.reduces.includes(c.reduce)) choices = { ...c, reduce: v.reduces[0] as Choices['reduce'] };
          draftFailure = '';
        },
        (e: unknown) => {
          if (n === seq) draftFailure = e instanceof Error ? e.message : String(e);
        },
      );
    }, 120);
    return () => clearTimeout(timer);
  });

  const reason = $derived(saveFailure || draft?.error?.message || draftFailure);
  const emptySel = $derived(selN === 0);
  const formOk = $derived(!!draft?.block && !draft.error && (verdict?.ok ?? false));
  const canSave = $derived(formOk && !draft?.refuse && !emptySel && !saving && !stale);
  async function save() {
    if (!choices || !canSave) return;
    saving = true;
    saveFailure = '';
    try {
      await onsave(savedBlockOf(choices, verdict));
    } catch (e) {
      saveFailure = e instanceof Error ? e.message : String(e);
    } finally {
      saving = false;
    }
  }

  // Title, size, place.
  const formInfo = $derived(cat?.forms.find((f) => f.name === choices?.form));
  const ladder = $derived(formInfo ? sizeLadder(formInfo) : []);
  const cur = $derived(draft?.block ? { w: draft.block.w, h: draft.block.h } : null);
  const atMin = $derived(!cur || !ladder.length || stepSize(ladder, cur, -1).w === cur.w);
  const atMax = $derived(!cur || !ladder.length || stepSize(ladder, cur, 1).w === cur.w);
  function step(dir: -1 | 1) {
    if (!choices || !cur) return;
    const s = stepSize(ladder, cur, dir);
    choices = { ...choices, w: s.w, h: s.h, sized: true };
  }
  const place = $derived.by(() => {
    if (!draft || !choices) return '';
    const l = placeLine(draft, view, choices.id);
    return t(l.key as never, l.params);
  });
  const before = $derived(Object.fromEntries(view.blocks.filter((b): b is DashboardBlock => 'h' in b).map((b) => [b.id, b.h])));
  // The preview is the block as the board will draw it, at its real size, then made smaller to fit its column: laid out narrower, it
  // would fold what the board shows.
  const GAPPX = 8;
  let previewW = $state(0);
  const CELL = $derived(cell && cell > 0 ? cell : 96);
  const span = (n: number) => n * CELL + (n - 1) * GAPPX;
  const scale = $derived(draft?.block && previewW > 0 ? Math.min(1, previewW / span(draft.block.w)) : 1);
</script>

<svelte:window onkeydown={onkey} />

<div class="veil" data-testid="block-editor-veil">
  <div class="sheet" bind:this={sheet} role="dialog" aria-modal="true" aria-labelledby="block-editor-title" data-testid="block-editor">
    <header>
      <h2 id="block-editor-title" tabindex="-1" bind:this={heading}>{t(editing ? 'dashboard.menu.title.edit' : 'dashboard.menu.title.add')} <span class="where">{where}</span></h2>
      <button type="button" class="close" aria-label={t('dashboard.menu.close')} onclick={close} data-testid="editor-close">✕</button>
    </header>

    {#if failure}
      <p class="bad" role="alert" data-testid="editor-failure">{t('common.error', { msg: failure })}</p>
    {:else if noCluster && isGlobal && !choices}
      <p class="muted" data-testid="editor-no-cluster">{t('dashboard.menu.noCluster')}</p>
    {:else if !cat || !choices}
      <p class="muted">{t('dashboard.menu.loading')}</p>
    {:else}
      <div class="parts">
        <div class="choices">
        {#if isGlobal}
          <section data-testid="editor-cluster">
            <h3>{t('dashboard.menu.q.cluster')}</h3>
            {#if multi}
              <Blocks label={t('dashboard.menu.q.cluster')} bare name="editor-cluster-pick" choices={clusterChoices} values={choices.clusters} ontoggle={toggleCluster} />
            {:else}
              <Blocks label={t('dashboard.menu.q.cluster')} bare name="editor-cluster-pick" choices={clusterChoices} value={choices.clusters[0]} onchange={pickCluster} />
            {/if}
            <p class="note">{t('dashboard.menu.cluster.help')}</p>
          </section>
        {/if}

        <section data-testid="editor-object">
          <h3>{t('dashboard.menu.q.object')}</h3>
          <Blocks label={t('dashboard.menu.q.object')} bare name="editor-object-pick" choices={objectChoices} value={choices.object} onchange={(o) => (choices = withQuadrantAxes(withObject(choices!, o, cat!), cat!))} />
        </section>

        <section data-testid="editor-selection">
          <h3>{t('dashboard.menu.q.selection')} {#if selCount}<span class="count" data-testid="editor-selection-count">{selCount}</span>{/if}</h3>
          <Blocks label={t('dashboard.menu.q.selection')} bare name="editor-selection-pick" choices={selChoices} value={selMode} onchange={pickMode} />
          {#if choices.selection.mode === 'top'}
            <div class="sub">
              <label class="field">{t('dashboard.menu.sel.n')}
                <input type="number" min="1" max={limit} value={choices.selection.n ?? 5} data-testid="editor-selection-n" onchange={(e) => setSel({ n: Math.max(1, Math.min(limit, Number(e.currentTarget.value) || 1)) })} />
              </label>
              <Blocks label={t('dashboard.menu.sel.by')} name="editor-selection-by" choices={byChoices} value={choices.selection.by ?? null} onchange={(m) => setSel({ by: m })} />
            </div>
          {:else if choices.selection.mode === 'names'}
            <div class="sub">
              <NameChips
                names={choices.selection.names ?? []}
                max={limit}
                placeholder={addPlaceholder}
                label={t('dashboard.menu.sel.names')}
                fullText={t('dashboard.menu.sel.full', { max: limit })}
                removeLabel={(name) => t('dashboard.menu.sel.remove', { name })}
                {suggest}
                onchange={(names) => setSel({ names })}
              />
            </div>
          {:else if choices.selection.mode === 'pattern'}
            <div class="sub">
              <label class="field">{t('dashboard.menu.sel.pattern')}
                <input type="text" value={choices.selection.pattern ?? ''} placeholder="orders.*" data-testid="editor-selection-pattern" oninput={(e) => setSel({ pattern: e.currentTarget.value })} onblur={endPattern} />
              </label>
              <p class="note">{t('dashboard.menu.sel.pattern.help')}</p>
            </div>
          {/if}
        </section>

        {#if choices.form === 'saturation'}
          <section data-testid="editor-limit">
            <h3>{t('dashboard.menu.q.limit')}</h3>
            <Blocks label={t('dashboard.menu.q.limit')} bare name="editor-limit-pick" choices={limitChoices} value={pickedOf(limitChoices)} onchange={setMeasure} />
          </section>
        {:else if choices.form === 'partitions' && choices.window !== 'now'}
          <section data-testid="editor-partmeasure">
            <h3>{t('dashboard.menu.q.measure')}</h3>
            <Blocks label={t('dashboard.menu.q.measure')} bare name="editor-partmeasure-pick" choices={partMeasureChoices} value={choices.measure} onchange={setMeasure} />
          </section>
        {:else if choices.form === 'matrix'}
          <section data-testid="editor-matrixmeasure">
            <h3>{t('dashboard.menu.q.measure')}</h3>
            <Blocks label={t('dashboard.menu.q.measure')} bare name="editor-matrixmeasure-pick" choices={matrixMeasureChoices} value={pickedOf(matrixMeasureChoices)} onchange={setMeasure} />
          </section>
        {:else if choices.form === 'parallel'}
          <section data-testid="editor-measure">
            <h3>{t('dashboard.parallel.q')}</h3>
            <p class="note">{t('dashboard.parallel.help')}</p>
            {#each axisGroups as g (g.family)}
              <Blocks label={t(`dashboard.family.${g.family}` as never)} name={`editor-measure-${g.family}`} choices={g.measures.map(axisChoice)} values={axes} ontoggle={(m) => (choices = toggleAxis(choices!, m))} />
            {/each}
            {#if mgroups.hidden > 0}<p class="note" data-testid="editor-measure-hidden">{t('dashboard.menu.noAgent', { n: mgroups.hidden, cluster: target ?? '' })}</p>{/if}
          </section>
        {:else if mgroups.groups.length}
          <section data-testid="editor-measure">
            <h3>{t(choices.form === 'quadrant' ? 'dashboard.quadrant.x' : 'dashboard.menu.q.measure')}</h3>
            {#each mgroups.groups as g (g.family)}
              <Blocks
                label={t(`dashboard.family.${g.family}` as never)}
                name={`editor-measure-${g.family}`}
                choices={g.measures.map((m) => ({ value: m.name, text: t(`dashboard.measure.${m.name}` as never), mark: m.agent, testid: `editor-measure-pick-${m.name}` }))}
                value={choices.measure}
                onchange={(m) => (choices = withQuadrantAxes(withMeasure(choices!, m), cat!))}
              />
            {/each}
            {#if mgroups.hidden > 0}<p class="note" data-testid="editor-measure-hidden">{t('dashboard.menu.noAgent', { n: mgroups.hidden, cluster: target ?? '' })}</p>{/if}
          </section>
        {/if}

        <section data-testid="editor-window">
          <h3>{t('dashboard.menu.q.window')}</h3>
          <Blocks label={t('dashboard.menu.q.window')} bare name="editor-window-pick" choices={windowChoices} value={choices.window} onchange={(w) => (choices = { ...choices!, window: w as Choices['window'] })} />
        </section>

        <section data-testid="editor-form">
          <h3>{t('dashboard.menu.q.form')}</h3>
          <FormGallery label={t('dashboard.menu.q.form')} choices={gallery} value={choices.form} onchange={(f) => (choices = withParallelAxes(withQuadrantAxes(withForm(choices!, f, draft?.verdicts.find((v) => v.form === f)), cat!), cat!))} />
          {#if choices.form === 'quadrant'}
            <div class="options" data-testid="editor-quadrant">
              <h4>{t('dashboard.quadrant.y')}</h4>
              {#each measuresWithout(cat, choices.object, [choices.measure]) as g (g.family)}
                <Blocks
                  label={t(`dashboard.family.${g.family}` as never)}
                  name={`editor-measure-y-${g.family}`}
                  choices={g.measures.map((m) => ({ value: m.name, text: t(`dashboard.measure.${m.name}` as never), mark: m.agent, testid: `editor-measure-y-pick-${m.name}` }))}
                  value={choices.measureY ?? ''}
                  onchange={(m) => (choices = { ...choices!, measureY: m })}
                />
              {/each}
              <h4>{t('dashboard.quadrant.size')}</h4>
              <Blocks label={t('dashboard.quadrant.size')} bare name="editor-size-none" choices={[{ value: '', text: t('dashboard.quadrant.none'), testid: 'editor-measure-size-none' }]} value={choices.measureSize ?? ''} onchange={() => { const { measureSize: _s, ...rest } = choices!; choices = rest; }} />
              {#each measuresWithout(cat, choices.object, [choices.measure, choices.measureY ?? '']) as g (g.family)}
                <Blocks
                  label={t(`dashboard.family.${g.family}` as never)}
                  name={`editor-measure-size-${g.family}`}
                  choices={g.measures.map((m) => ({ value: m.name, text: t(`dashboard.measure.${m.name}` as never), mark: m.agent, testid: `editor-measure-size-pick-${m.name}` }))}
                  value={choices.measureSize ?? ''}
                  onchange={(m) => (choices = { ...choices!, measureSize: m })}
                />
              {/each}
            </div>
          {/if}
          <div class="options" data-testid="editor-options">
            {#if choices.form !== 'quadrant' && choices.form !== 'parallel'}<Blocks label={t('dashboard.menu.reduce')} name="editor-reduce" choices={reduceChoices} value={choices.reduce} onchange={(r) => (choices = { ...choices!, reduce: r as Choices['reduce'] })} />{/if}
            {#if choices.form === 'multiples'}
              <Blocks label={t('dashboard.menu.scale')} name="editor-scale" choices={scaleChoices} value={choices.scale ?? 'shared'} onchange={(v) => (choices = { ...choices!, scale: v as 'shared' | 'own' })} />
            {/if}
            {#if choices.form === 'line' && measureInfo?.usual}
              <label class="check"><input type="checkbox" checked={!!choices.usual} data-testid="editor-usual" onchange={(e) => { const { usual: _u, ...rest } = choices!; choices = e.currentTarget.checked ? { ...rest, usual: true } : rest; }} /> {t('dashboard.menu.usual')}</label>
              <p class="note">{t('dashboard.menu.usual.help')}</p>
            {/if}
          </div>
        </section>

        <section data-testid="editor-title-part">
          <h3>{t('dashboard.menu.titleField')}</h3>
          <input type="text" class="title" maxlength="60" value={choices.title || draft?.block?.title || ''} data-testid="editor-title" aria-label={t('dashboard.menu.titleField')} oninput={(e) => (choices = { ...choices!, title: e.currentTarget.value.slice(0, 60) })} />
        </section>


        <section data-testid="editor-size">
          <h3>{t('dashboard.menu.size')}</h3>
          <div class="step">
            <button type="button" data-testid="editor-size-minus" aria-label={t('dashboard.menu.size.minus')} disabled={atMin} onclick={() => step(-1)}>−</button>
            <span data-testid="editor-size-value">{cur ? `${cur.w}×${cur.h}` : '…'}</span>
            <button type="button" data-testid="editor-size-plus" aria-label={t('dashboard.menu.size.plus')} disabled={atMax} onclick={() => step(1)}>+</button>
            {#if formInfo}<span class="note">{t('dashboard.menu.size.range', { min: `${formInfo.min.w}×${formInfo.min.h}`, max: `${formInfo.max.w}×${formInfo.max.h}` })}</span>{/if}
          </div>
        </section>

        <section data-testid="editor-placing">
          <h3>{t('dashboard.menu.place')}</h3>
          {#if draft?.cells}<PlaceMap cells={draft.cells} current={choices.id} shortened={draft.shortened ?? []} {before} />{/if}
          <p class="note" role="status" data-testid="editor-place">{place}</p>
        </section>

        {#if emptySel}<p class="note" data-testid="editor-empty">{choices.selection.mode === 'pattern' ? t('dashboard.menu.emptySelection', { object: objectWord, pattern: choices.selection.pattern ?? '' }) : t('dashboard.menu.count.none')}</p>{/if}
        </div>
        <section data-testid="editor-preview">
          <h3>{t('dashboard.menu.preview')}</h3>
          <!-- Beside the forms, in sight: a preview left empty without a word would be read as a fault. -->
          {#if reason}<p class="bad" role="alert" data-testid="editor-error">{t('dashboard.menu.refused', { reason })}</p>{/if}
          <div class="inner" bind:clientWidth={previewW}>
          {#if draft?.block && draft.data}
            <div class="live" style="width: {span(draft.block.w) * scale}px; height: {span(draft.block.h) * scale}px">
              <div class="real" style="width: {span(draft.block.w)}px; height: {span(draft.block.h)}px; transform: scale({scale})">
                <DashboardBlockView block={draft.block} {scope} data={draft.data} />
              </div>
            </div>
          {:else if draft && !draft.error}
            <p class="muted" data-testid="editor-preview-none">{t('dashboard.menu.preview.none')}</p>
          {:else if !draft && !reason}
            <p class="muted">{t('dashboard.menu.loading')}</p>
          {/if}
          </div>
        </section>

        <footer>
          <button type="button" data-testid="editor-cancel" onclick={close}>{t('dashboard.menu.cancel')}</button>
          <button type="button" class="primary" data-testid="editor-save" disabled={!canSave} onclick={save}>{t(editing ? 'dashboard.menu.submit.edit' : 'dashboard.menu.submit.add')}</button>
        </footer>
      </div>
    {/if}
  </div>
</div>

<style>
  .veil {
    position: fixed;
    inset: 0;
    z-index: 60;
    display: grid;
    place-items: center;
    padding: var(--s4);
    background: rgb(10 14 24 / 45%);
  }
  .sheet {
    display: grid;
    gap: var(--s3);
    align-content: start;
    width: min(88rem, 100%);
    max-height: 92vh;
    overflow: auto;
    padding: var(--s3);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  header {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .where {
    color: var(--muted);
    font-weight: 400;
  }
  h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .parts {
    display: grid;
    grid-template-columns: minmax(0, 1.2fr) minmax(300px, 1fr);
    gap: var(--s3);
  }
  .choices {
    display: grid;
    gap: var(--s3);
    align-content: start;
    min-width: 0;
  }
  [data-testid='editor-preview'] {
    position: sticky;
    top: 0;
    align-self: start;
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  .note {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .count {
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .sub {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .field {
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .options {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s2);
  }
  .check {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .bad {
    color: var(--bad);
  }
  .title {
    width: 100%;
  }
  .live {
    max-width: 100%;
    overflow: hidden;
  }
  .real {
    transform-origin: 0 0;
  }
  .step {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  footer {
    grid-column: 1 / -1;
    display: flex;
    justify-content: flex-end;
    gap: var(--s2);
  }
</style>
