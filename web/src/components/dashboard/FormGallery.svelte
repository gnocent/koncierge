<script lang="ts">
  // The gallery of the forms of the editor ("In which form"): a radio group of thumbnails, one drawing and one name each. A refused form stays focusable
  // (aria-disabled) and says why under its name. Arrows move the focus, Space or Enter picks. Labels and reasons arrive already translated.
  import FormIcon from './FormIcon.svelte';
  import { groupForms } from '../../lib/dashboardDraft';
  import { t } from '../../lib/i18n';

  type Choice = { form: string; group?: string; label: string; ok: boolean; why?: string };
  let { choices: given, value, onchange, label }: { choices: Choice[]; value: string; onchange: (form: string) => void; label?: string } = $props();

  // By family (the heading of each), in the order now, time, compare, structure; choices without a family stay in one run, unheaded.
  const groups = $derived(groupForms(given));
  const choices = $derived(groups.length ? groups.flatMap((g) => g.items) : given);
  const rows = $derived(groups.length ? groups : [{ group: '', items: given }]);

  const uid = `fg${Math.random().toString(36).slice(2, 8)}`;
  let els: HTMLElement[] = [];
  // Roving tabindex: the checked thumbnail, or the first one.
  const stop = $derived(Math.max(0, choices.findIndex((c) => c.form === value)));

  function pick(c: Choice) {
    if (c.ok) onchange(c.form);
  }
  function key(e: KeyboardEvent, i: number, c: Choice) {
    if (e.key === ' ' || e.key === 'Enter') {
      e.preventDefault();
      pick(c);
      return;
    }
    const d = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    els[(i + d + choices.length) % choices.length]?.focus();
  }
</script>

<div class="gallery" role="radiogroup" aria-label={label}>
  {#each rows as g (g.group)}
    {#if g.group}<h4 class="family" data-testid="editor-form-group-{g.group}">{t(`dashboard.group.${g.group}` as never)}</h4>{/if}
    <div class="row">
      {#each g.items as c (c.form)}
        {@const i = choices.indexOf(c)}
      <div
        bind:this={els[i]}
        class="thumb"
        class:on={c.form === value}
        class:refused={!c.ok}
        role="radio"
        aria-checked={c.form === value}
        aria-disabled={c.ok ? undefined : 'true'}
        aria-describedby={!c.ok && c.why ? `${uid}-${c.form}` : undefined}
        tabindex={i === stop ? 0 : -1}
        data-testid="editor-form-{c.form}"
        onclick={() => pick(c)}
        onkeydown={(e) => key(e, i, c)}
      >
        <span class="draw"><FormIcon form={c.form} off={!c.ok} /></span>
        <span class="name">{c.label}</span>
        {#if !c.ok && c.why}<small id="{uid}-{c.form}" class="why">{c.why}</small>{/if}
      </div>
    {/each}
    </div>
  {/each}
</div>

<style>
  .gallery {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .family {
    margin: 0;
    font-size: var(--t1);
    font-weight: 600;
    color: var(--muted);
  }
  .row {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
    gap: var(--s2);
  }
  .thumb {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2);
    border-radius: var(--r1);
    border: 2px solid var(--border);
    background: var(--surface);
    cursor: pointer;
    min-width: 0;
  }
  .thumb.refused {
    cursor: not-allowed;
  }
  .thumb:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  /* The chosen thumbnail: a gradient outline. */
  .thumb.on {
    border-color: transparent;
    background:
      linear-gradient(var(--surface), var(--surface)) padding-box,
      linear-gradient(135deg, var(--series-6), var(--accent)) border-box;
  }
  .draw {
    display: block;
  }
  .name {
    font-size: var(--t1);
    font-weight: 600;
    color: var(--text);
  }
  .refused .name,
  .why {
    color: var(--muted);
  }
  .why {
    font-size: var(--t1);
    line-height: 1.3;
  }
</style>
