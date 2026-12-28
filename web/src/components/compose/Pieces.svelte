<script lang="ts">
  // The photos of a draft, on the left of the sheet (figure 3 of the mock-up): put in order (by the arrows, which the keyboard reaches, or
  // by dragging), ticked in or out of the mail, commented, removed. A photo does not change after it is taken: only these gestures act on it.
  import { tick } from 'svelte';
  import { composeApi, type MessageDraft } from '../../lib/api';
  import { draft } from '../../lib/draft.svelte';
  import { timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let { d }: { d: MessageDraft } = $props();
  const pieces = $derived(d.pieces ?? []);
  const KINDS = ['issue', 'alert', 'group', 'topic', 'broker', 'curve', 'fleet', 'view', 'screen', 'incident', 'events', 'config', 'bars'];
  const kind = (k: string) => (KINDS.includes(k) ? t(`compose.kind.${k}` as never) : k);

  /** While the send panel is open, the photos are the ones that were read: nothing moves. */
  const locked = $derived(draft.reviewing === d.id || (d.sent_ms ?? 0) > 0);
  let failure = $state('');
  let dragged = $state(0);

  async function run(f: () => Promise<unknown>) {
    if (locked) return;
    failure = '';
    try {
      await draft.gesture(d.id, f);
    } catch (e) {
      failure = t('compose.draft.failed', { msg: e instanceof Error ? e.message : String(e) });
    }
  }

  /** Puts a photo at a place; `dir` is the arrow that was pressed, whose button keeps the focus (or the other one, at an end). */
  async function move(id: number, to: number, dir?: 'up' | 'down') {
    const ids = pieces.map((p) => p.id);
    const from = ids.indexOf(id);
    if (from < 0 || to < 0 || to >= ids.length || to === from) return;
    ids.splice(from, 1);
    ids.splice(to, 0, id);
    await run(() => composeApi.orderMessagePhotos(d.id, ids));
    if (!dir) return;
    await tick();
    const card = document.querySelector(`[data-piece="${id}"]`);
    const want = card?.querySelector<HTMLButtonElement>(`[data-dir="${dir}"]`);
    (want && !want.disabled ? want : card?.querySelector<HTMLButtonElement>(`[data-dir="${dir === 'up' ? 'down' : 'up'}"]`))?.focus();
  }
</script>

<section class="pieces" aria-label={t('compose.photos.title')}>
  <h2>{t('compose.photos.title')}</h2>
  {#if pieces.length === 0}
    <p class="empty" data-testid="pieces-empty">{t('compose.photos.empty')}</p>
  {:else}
    <p class="hint">{t('compose.photos.hint')}</p>
    <ol>
      {#each pieces as p, i (p.id)}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <li
          class="card"
          class:left={!p.kept}
          class:masked={p.masked}
          draggable={!locked}
          data-testid="piece"
          data-piece={p.id}
          data-kept={p.kept}
          title={t('compose.photos.drag')}
          ondragstart={() => (dragged = p.id)}
          ondragover={(e) => e.preventDefault()}
          ondrop={(e) => {
            e.preventDefault();
            const id = dragged;
            dragged = 0;
            if (id) void move(id, i);
          }}
        >
          {#if p.masked}
            <span class="kind">{kind(p.kind)}</span>
            <b data-testid="piece-title">{t('compose.photos.masked')}</b>
            <small data-testid="piece-masked-why">{t('compose.photos.maskedGeneric')}</small>
            {#if p.clusters?.length}<small data-testid="piece-masked-clusters">{p.clusters.join(' · ')}</small>{/if}
          {:else}
            <span class="kind">{kind(p.kind)}</span>
            <b data-testid="piece-title">{p.title}</b>
            <small>{t('compose.photos.frozen', { when: timeOfDay(p.at) })}{p.object ? ` · ${p.object}` : ''}</small>
            {#if p.hasImage}
              <img src={composeApi.messagePhotoImage(d.id, p.id)} alt={t('compose.photos.image')} loading="lazy" />
            {/if}
            {#if p.bars.length}
              <div class="bars" aria-hidden="true">
                {#each p.bars.slice(0, 3) as b (b.label)}
                  <span style:width={`${Math.max(4, Math.min(100, (b.value / Math.max(...p.bars.map((x) => x.value), 1)) * 100))}%`}></span>
                {/each}
              </div>
            {/if}
          {/if}
          <div class="acts">
            {#if !p.masked}
              <label class="keep"><input type="checkbox" checked={p.kept} disabled={locked} data-testid="piece-kept" onchange={(e) => {
                  const kept = e.currentTarget.checked; // read now: the event is gone when the line of writes gets to it
                  void run(() => composeApi.changeMessagePhoto(d.id, p.id, { kept }));
                }} />{p.kept ? t('compose.photos.kept') : t('compose.photos.left')}</label>
            {/if}
            <button type="button" data-dir="up" data-testid="piece-up" aria-label={t('compose.photos.up')} title={t('compose.photos.up')} disabled={locked || i === 0} onclick={() => move(p.id, i - 1, 'up')}>↑</button>
            <button type="button" data-dir="down" data-testid="piece-down" aria-label={t('compose.photos.down')} title={t('compose.photos.down')} disabled={locked || i === pieces.length - 1} onclick={() => move(p.id, i + 1, 'down')}>↓</button>
            <button type="button" disabled={locked} data-testid="piece-remove" aria-label={t('compose.photos.remove')} title={t('compose.photos.remove')} onclick={() => run(() => composeApi.deleteMessagePhoto(d.id, p.id))}>✕</button>
          </div>
          {#if !p.masked}
            <input class="note" type="text" value={p.note} placeholder={t('compose.photos.note')} aria-label={t('compose.photos.note')} disabled={locked} data-testid="piece-note" onchange={(e) => {
              const note = e.currentTarget.value;
              void run(() => composeApi.changeMessagePhoto(d.id, p.id, { note }));
            }} />
          {/if}
        </li>
      {/each}
    </ol>
  {/if}
  {#if failure}<p class="warn" role="alert" data-testid="pieces-failure">{failure}</p>{/if}
</section>

<style>
  h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  ol {
    display: grid;
    gap: var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .card {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
    min-width: 0;
    cursor: grab;
  }
  .card.left {
    opacity: 0.6;
    border-style: dashed;
  }
  .card.masked {
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
  }
  .kind {
    justify-self: start;
    padding: 0 var(--s2);
    font-size: var(--t1);
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 999px;
  }
  b,
  small {
    overflow-wrap: anywhere;
  }
  small,
  .hint,
  .empty {
    color: var(--muted);
    font-size: var(--t1);
  }
  .hint {
    margin: 0 0 var(--s2);
  }
  img {
    max-width: 100%;
    border-radius: var(--r1);
    border: 1px solid var(--border);
  }
  .bars {
    display: grid;
    gap: var(--s1);
  }
  .bars span {
    display: block;
    height: 6px;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    align-items: center;
  }
  .keep {
    display: flex;
    gap: var(--s1);
    align-items: center;
    margin-right: auto;
    font-size: var(--t1);
  }
  .note {
    width: 100%;
    box-sizing: border-box;
  }
  .warn {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--warn);
  }
</style>
