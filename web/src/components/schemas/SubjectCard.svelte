<script lang="ts">
  // The card of the subject chosen, in the column on the right (v34, lot D5): its version as a gauge, its last change and how well
  // that date is known, the topics it is tied to, the mode of the registry, and the shortcuts to its other views. It reads only what
  // the page already holds for the subject (the list, the detail, the usage): no request of its own.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import type { SchemaItem, SchemaSubject } from '../../lib/api';
  import { dateTime, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { COLUMN_VERSIONS_MAX } from '../../lib/schemas/blocks';

  let {
    subject,
    item,
    detail,
    topics,
    mode,
    base,
  }: {
    subject: string;
    /** The row of the list, when the page holds it. */
    item?: SchemaItem;
    detail: SchemaSubject | null;
    /** The topics the name ties it to, once the usage is read. */
    topics?: string[];
    mode?: string;
    base: string;
  } = $props();

  const enc = encodeURIComponent;
  const version = $derived(detail?.version ?? item?.version);
  const id = $derived(detail?.id ?? item?.id);
  const held = $derived(detail ? detail.versions.length + (detail.deleted_versions?.length ?? 0) : (item?.versions ?? 0));
  const changedAt = $derived(item?.changed_at);
  const precision = $derived(!changedAt ? t('sreg.hist.unknown') : item?.unsigned ? t('sujets.col.unsigned') : t('sreg.hist.datedByGesture'));
  const first = $derived(topics?.[0]);
  // All the shortcuts leave the screen: all go under « Open »; without a topic, the two that need one stay as greyed entries.
  const ouvrir = $derived<Entree[]>([
    first
      ? { key: 'topic', picto: 'cylinder', label: t('sreg.usage.topic'), href: `${base}/t/${enc(first)}`, note: first, testid: 'schema-card-topic' }
      : { key: 'topic', picto: 'cylinder', label: t('sreg.usage.topic'), off: t('sujets.card.noTopic'), testid: 'schema-card-topic' },
    first
      ? { key: 'messages', picto: 'messages', label: t('tab.messages'), href: href(`${base}/messages`, { topic: first }), note: first, testid: 'schema-card-messages' }
      : { key: 'messages', picto: 'messages', label: t('tab.messages'), off: t('sujets.card.noTopic'), testid: 'schema-card-messages' },
    { key: 'events', picto: 'events', label: t('tab.events'), href: href(`${base}/events`, { kind: 'schema' }), testid: 'schema-card-events' },
    { key: 'journal', picto: 'note', label: t('sreg.hist.journal'), href: href(`${base}/journal`), testid: 'schema-card-journal' },
  ]);
</script>

<section class="fiche" aria-label={t('sujets.card.aria', { name: subject })} data-testid="schema-card" data-subject={subject}>
  <h3 class="mono" data-testid="schema-card-name">{subject}</h3>
  <div class="ligne" data-testid="schema-card-version">
    <span class="lab">{t('sujets.card.version')}</span>
    <span class="jauge" role="img" aria-label={tn('sujets.card.held', held, { n: num(held) })} data-n={held}><i style:width={`${(Math.min(held, COLUMN_VERSIONS_MAX) / COLUMN_VERSIONS_MAX) * 100}%`}></i></span>
    <b>{version !== undefined ? t('sujets.card.v', { v: num(version) }) : ''}{id !== undefined ? ` · ${t('sujets.card.id', { id: num(id) })}` : ''}</b>
    <span class="muted">{tn('sujets.card.held', held, { n: num(held) })}</span>
  </div>
  <div class="ligne" data-testid="schema-card-change">
    <span class="lab">{t('sujets.col.changedHead')}</span>
    <b>{changedAt ? dateTime(changedAt) : t('sreg.hist.unknown')}</b>
    <span class="muted" data-testid="schema-card-precision">{precision}</span>
  </div>
  <div class="ligne" data-testid="schema-card-topics">
    <span class="lab">{t('sujets.card.topics')}</span>
    {#if topics === undefined}<span class="muted">{item?.topics !== undefined ? tn('sujets.col.topics', item.topics, { n: num(item.topics) }) : t('common.loading')}</span>
    {:else if topics.length === 0}<span class="muted">{t('sujets.card.noTopic')}</span>
    {:else}<b class="mono">{topics.join(', ')}</b>{/if}
  </div>
  <div class="ligne" data-testid="schema-card-mode">
    <span class="lab">{t('sujets.card.mode')}</span>
    <b class="mono">{mode ?? t('sujets.ind.unknown')}</b>
  </div>
  <div class="raccourcis"><ObjectMenu {ouvrir} cle={`s:${subject}`} titre={subject} testid="schema-card-menu" /></div>
</section>

<style>
  .fiche {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .ligne {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    font-size: var(--t2);
    min-width: 0;
  }
  .lab {
    flex: 0 0 100%;
    font-size: var(--t1);
    color: var(--muted);
  }
  b {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .muted {
    font-size: var(--t1);
    color: var(--muted);
  }
  .jauge {
    display: inline-block;
    width: 64px;
    height: 8px;
    border-radius: var(--r1);
    background: var(--surface-2);
    overflow: hidden;
  }
  .jauge i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .raccourcis {
    display: flex;
  }
</style>
