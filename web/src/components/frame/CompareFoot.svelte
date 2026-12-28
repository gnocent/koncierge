<script lang="ts">
  // « Comparer à » at the foot: one button that says what the curves on screen are read against, and a panel above it with the three
  // settings (comparison, usual band, marks). They are the address of the curves (`cmp`, `usual`, `marks`); shown only with a curve.
  // A screen that is read whole against an older date (`vs`) has the date in their place: an hour, a day, a week before, or a free one.
  import { PANEL, onEscape } from '../../lib/keys';
  import { dateOf, datedOf, type Dated } from '../../lib/compareDate';
  import { compareChoices, marksChoices, pickCompare, pickUsual, usualChoices } from '../../lib/curveChoices';
  import { asCompare, COMPARES } from '../../lib/curveCompare';
  import { curveFoot, dateFoot } from '../../lib/curveFoot.svelte';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { local, localMoment, offsetText } from '../../lib/localDate';
  import { parseMarksScope } from '../../lib/marks';
  import { router } from '../../lib/router.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';

  const uid = $props.id();
  let button = $state<HTMLButtonElement>();
  let panel = $state<HTMLDivElement>();
  let open = $state(false);

  const cmp = $derived(asCompare(router.query.get('cmp')));
  const usual = $derived(router.query.get('usual') === 'band');
  const marks = $derived(parseMarksScope(router.query.get('marks')));
  const off = $derived(curveFoot.off);

  // The older date of a drawing read whole. The free field is on the clock chosen (the browser's, or UTC); an hour the clock skips is refused.
  const dated = $derived(dateFoot.on);
  const recent = $derived(dated?.recent() ?? 0);
  const vs = $derived(dated ? Number(router.query.get('vs')) || undefined : undefined);
  const choice = $derived<Dated>(datedOf(vs, recent));
  let gap = $state(false);
  const dates = $derived<Choice<Dated>[]>([
    { value: 'none', text: t('curve.cmp.none') },
    ...COMPARES.map((c) => ({ value: c, text: t(`curve.cmp.${c}`) })),
    { value: 'other', text: t('frame.compare.other') },
  ]);
  function pickDate(v: Dated) {
    gap = false;
    if (v !== choice) router.set({ vs: dateOf(v, recent) ?? null });
  }
  function typed(value: string) {
    const m = localMoment(value);
    gap = m.gap;
    if (Number.isFinite(m.ms) && m.ms < recent) router.set({ vs: m.ms });
  }

  const lower = (s: string) => s.charAt(0).toLocaleLowerCase() + s.slice(1);
  // What the curves show, not what the address asks for in vain. The marks are drawn by default: named only when the address asks.
  const active = $derived(
    dated
      ? [choice === 'none' ? '' : choice === 'other' ? dateTime(vs) : lower(t(`curve.cmp.${choice}`))].filter(Boolean)
      : [
          cmp && !off[cmp] ? lower(t(`curve.cmp.${cmp}`)) : '',
          usual && curveFoot.habituel ? t('frame.compare.usual') : '',
          router.query.has('marks') && marks !== 'none' && curveFoot.reperes ? t('frame.compare.marks') : '',
        ].filter(Boolean),
  );

  // Drawn again after a choice, the panel is closed and no event says so.
  $effect(() => {
    open = !!panel?.matches(':popover-open');
  });

  // Above the button, and inside the window.
  function toggled(e: ToggleEvent) {
    open = e.newState === 'open';
    if (!open || !button || !panel) return;
    const at = button.getBoundingClientRect();
    panel.style.left = `${Math.max(8, Math.min(at.left, document.documentElement.clientWidth - panel.offsetWidth - 8))}px`;
    panel.style.bottom = `${window.innerHeight - at.top + 4}px`;
  }

  // Escape closes the panel alone, and not the time band open under it.
  $effect(() =>
    onEscape(PANEL, () => {
      if (!open) return false;
      panel?.hidePopover();
      button?.focus();
      return true;
    }),
  );
</script>

{#if curveFoot.any || dated}
  <div class="compare">
    <button type="button" class="say" bind:this={button} popovertarget={uid} aria-haspopup="dialog" aria-expanded={open} data-testid="foot-compare-button">
      {t('frame.compare', { what: active.length ? active.join(', ') : t('frame.compare.none') })} ▾
    </button>
    <div class="panel" id={uid} popover="auto" role="dialog" aria-label={t(dated ? 'frame.compare.dated' : 'frame.compare.pick')} bind:this={panel} ontoggle={toggled} data-testid="foot-compare-panel">
      {#if dated}
        <Blocks label={t('curve.cmp.label')} choices={dates} value={choice} onchange={pickDate} name="foot-compare" />
        {#if vs !== undefined}
          <div class="free">
            {#if choice === 'other'}
              <label>
                <input type="datetime-local" value={local(vs).slice(0, 16)} max={local(recent).slice(0, 16)} aria-label={t('frame.compare.other')} aria-invalid={gap} onchange={(e) => typed(e.currentTarget.value)} data-testid="foot-compare-date" />
                <span class="muted">{offsetText(vs)}</span>
              </label>
            {/if}
            {#if dated.reload}<button type="button" onclick={dated.reload} data-testid="foot-compare-reload">↻ {t('frame.compare.reload')}</button>{/if}
          </div>
          {#if gap}<p class="gap" role="alert" data-testid="foot-compare-gap">{t('action.reset.gap')}</p>{/if}
        {/if}
      {:else}
        <Blocks label={t('curve.cmp.label')} choices={compareChoices(off)} value={cmp ?? 'none'} onchange={pickCompare} name="foot-compare" />
        <Blocks label={t('curve.usual.label')} choices={usualChoices(!curveFoot.habituel, curveFoot.sansHabituel)} value={usual ? 'band' : 'none'} onchange={pickUsual} name="foot-usual" />
        {#if curveFoot.reperes}
          <Blocks label={t('marks.label')} choices={marksChoices()} value={marks} onchange={(v) => router.set({ marks: v }, false)} name="foot-marks" />
        {/if}
      {/if}
    </div>
  </div>
{/if}

<style>
  .compare {
    min-width: 0;
  }
  .say {
    max-width: 100%;
    padding: var(--s1) var(--s3);
    border-radius: 999px;
    font-size: var(--t2);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .panel {
    position: fixed;
    inset: auto;
    margin: 0;
    max-width: calc(100vw - var(--s4));
    max-height: calc(100vh - var(--s4));
    overflow: auto;
    padding: var(--s2) var(--s3);
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow-3);
  }
  .panel:popover-open {
    display: grid;
    gap: var(--s2);
  }
  .free,
  .free label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .gap {
    margin: 0;
    font-size: var(--t2);
    color: var(--bad-ink);
  }
</style>
