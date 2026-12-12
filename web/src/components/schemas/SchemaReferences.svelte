<script lang="ts">
  // The schemas that a schema imports (SCH-10): a name, the subject (looked up in the collection), the version in blocks.
  // Shown for a new subject and for a new version of one; the server says which reference does not exist, before the registry does.
  import Blocks, { type Choice } from '../Blocks.svelte';
  import { api, type SchemaReference } from '../../lib/api';
  import { t } from '../../lib/i18n';

  let { cluster, references = $bindable([]) }: { cluster: string; references: SchemaReference[] } = $props();

  // The versions of the subjects that were looked for, by subject (1 to the last one): what the blocks offer.
  let known = $state.raw<Record<string, number[]>>({});
  let found = $state.raw<string[]>([]);
  let timer: ReturnType<typeof setTimeout> | undefined;

  function look(q: string) {
    clearTimeout(timer);
    if (!q.trim()) return;
    timer = setTimeout(() => {
      api
        .schemas(cluster, { q, limit: 8, offset: 0 })
        .then((p) => {
          found = p.items.map((i) => i.subject);
          known = { ...known, ...Object.fromEntries(p.items.filter((i) => (i.version ?? 0) > 0 && !i.deleted).map((i) => [i.subject, Array.from({ length: i.version ?? 0 }, (_, k) => k + 1)])) };
        })
        .catch(() => {});
    }, 250);
  }

  const set = (i: number, patch: Partial<SchemaReference>) => (references = references.map((r, k) => (k === i ? { ...r, ...patch } : r)));
  const add = () => (references = [...references, { name: '', subject: '', version: 1 }]);
  const remove = (i: number) => (references = references.filter((_, k) => k !== i));
  const choices = (subject: string): Choice<number>[] => (known[subject] ?? []).slice(-6).map((v) => ({ value: v, text: `v${v}` }));
</script>

<div class="refs wide" data-testid="schema-refs">
  <span class="lab">{t('sref.title')}</span>
  {#each references as r, i (i)}
    <div class="row" data-testid="schema-ref">
      <input type="text" class="mono" autocomplete="off" spellcheck="false" placeholder={t('sref.name')} aria-label={t('sref.name')} value={r.name} oninput={(e) => set(i, { name: e.currentTarget.value })} data-testid="schema-ref-name" />
      <input type="text" class="mono" list="sref-found" autocomplete="off" spellcheck="false" placeholder={t('sref.subject')} aria-label={t('sref.subject')} value={r.subject} oninput={(e) => { set(i, { subject: e.currentTarget.value }); look(e.currentTarget.value); }} data-testid="schema-ref-subject" />
      {#if choices(r.subject).length}
        <Blocks label={t('sref.version')} bare choices={choices(r.subject)} value={r.version} onchange={(v: number) => set(i, { version: v })} name={`schema-ref-version-${i}`} />
      {:else}
        <input type="number" min="1" class="ver" aria-label={t('sref.version')} value={r.version} oninput={(e) => set(i, { version: Number(e.currentTarget.value) || 1 })} data-testid="schema-ref-version" />
      {/if}
      <button type="button" class="link" onclick={() => remove(i)} aria-label={t('sref.remove')} data-testid="schema-ref-remove">×</button>
    </div>
  {/each}
  <datalist id="sref-found">{#each found as s (s)}<option value={s}></option>{/each}</datalist>
  <button type="button" class="link" onclick={add} data-testid="schema-ref-add">{t('sref.add')}</button>
</div>

<style>
  .refs { display: grid; gap: var(--s1); }
  .row { display: flex; flex-wrap: wrap; gap: var(--s1); align-items: center; }
  .row input { min-width: 10rem; }
  .ver { width: 5rem; min-width: 0; }
</style>
