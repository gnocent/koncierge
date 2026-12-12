<script lang="ts">
  // The choice of what the curves of a page carry of the chronicle (v33, lot D4a): nothing, the object itself, or the object and its
  // neighbours. In three blocks, as the other short choices; it stays in the address (`marks`) and holds for every curve of the page.
  import { MARKS_SCOPES, type MarksScope } from '../lib/marks';
  import type { MarksContext } from '../lib/marksRead.svelte';
  import { t, type Key } from '../lib/i18n';
  import { dateTime } from '../lib/format';
  import CurveIcon from './CurveIcon.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import Info from './Info.svelte';

  let { scope, onchange, read, compact = false }: { scope: MarksScope; onchange: (s: MarksScope) => void; /** What the page read: its states are said here, once for every curve. */ read?: MarksContext; /** The explanations go in a bubble (kept in the page as hidden text) and a state takes one line. */ compact?: boolean } = $props();

  // The states that make a curve without marks: said once, with the reason, never as an error that the curve would share.
  const state = $derived.by<{ id: string; picto: 'events' | 'caution' | 'stamp' | 'lock'; title: string; body: string } | null>(() => {
    if (!read || scope === 'none') return null;
    if (read.failed) return { id: 'error', picto: 'caution', title: t('marks.error.title'), body: read.live === false ? t('marks.error.bodyPast') : t('marks.error.body') };
    if (!read.loaded) return null;
    if (read.partial) return { id: 'partial', picto: 'stamp', title: t('marks.partial.title'), body: t('marks.partialWhy', { n: 200 }) };
    if (!read.marks.length) return { id: 'empty', picto: 'events', title: t('marks.empty.title'), body: t('marks.empty.body') };
    return null;
  });
  const noGestures = $derived(!!read && scope !== 'none' && read.loaded && !read.gestures);
  // A window that ends now is always pending: it is said discreetly, next to the other states, never in their place.
  const waiting = $derived(!!read && scope !== 'none' && read.loaded && read.pending);
  const aside = $derived(!!read && scope === 'near' && read.loaded ? [read.nearToday ? { id: 'near-today', text: t('act.nearToday', { at: dateTime(read.nearAt) }) } : null, read.nearMore ? { id: 'near-more', text: t('act.nearMore', { n: read.nearMore }) } : null].filter((x) => x !== null) : []);
  const shown = $derived([state, noGestures ? { id: 'no-gestures', picto: 'lock' as const, title: t('marks.noGestures.title'), body: t('marks.noGestures.body') } : null].filter((s) => s !== null));

  const choices = $derived<Choice<MarksScope>[]>(MARKS_SCOPES.map((s) => ({ value: s, text: t(`marks.${s}` as Key) })));
</script>

<div class="pick" data-testid="marks-pick">
  {#if compact}
    <div class="row">
      <Blocks label={t('marks.label')} {choices} value={scope} {onchange} name="marks" />
      <Info text={[t('marks.hint'), waiting ? t('marks.pending.note') : '', ...aside.map((a) => a.text)].filter(Boolean).join(' ')} />
    </div>
    <p class="sr">{t('marks.hint')}</p>
    {#if waiting}<p class="sr" data-testid="marks-pending">{t('marks.pending.note')}</p>{/if}
    {#each aside as a (a.id)}<p class="sr" data-testid={`marks-${a.id}`}>{a.text}</p>{/each}
  {:else}
  <Blocks label={t('marks.label')} {choices} value={scope} {onchange} name="marks" />
  <p class="muted hint">{t('marks.hint')}</p>
  {#if waiting}<p class="muted hint" data-testid="marks-pending">{t('marks.pending.note')}</p>{/if}
  {#each aside as a (a.id)}<p class="muted hint" data-testid={`marks-${a.id}`}>{a.text}</p>{/each}
  {/if}
  {#each shown as s (s.id)}
      <div class="co" class:one={compact} role="status" data-testid={`marks-state-${s.id}`} title={compact ? [s.title, s.body].filter(Boolean).join(' · ') : undefined}>
        <CurveIcon name={s.picto} size={20} />
        <div><b>{s.title}</b>{#if s.body}<p>{s.body}</p>{/if}</div>
      </div>
  {/each}
</div>

<style>
  .pick {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    margin: var(--s1) 0 var(--s2);
  }
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well, var(--layer));
  }
  .co p {
    margin: var(--s1) 0 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  .hint {
    margin: 0;
    font-size: var(--t1);
  }
  .row {
    display: flex;
    align-items: center;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  /* A state on one line: title then sentence, cut with an ellipsis (the title attribute carries the whole). */
  .co.one {
    align-items: center;
    padding: var(--s1) var(--s3);
  }
  .co.one > div {
    display: flex;
    gap: var(--s2);
    align-items: baseline;
    min-width: 0;
    white-space: nowrap;
  }
  .co.one b {
    flex: none;
  }
  .co.one p {
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
