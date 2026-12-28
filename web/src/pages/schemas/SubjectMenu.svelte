<script lang="ts">
  // The menu of a subject, the same in the column of the list and in that of a subject: the ways to its other views.
  import ObjectMenu, { type Entree } from '../../components/frame/ObjectMenu.svelte';
  import { t } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';

  let { subject, base, topic }: { subject: string; base: string; topic?: string } = $props();

  // With a topic, the box of the column leads to it and to its messages; without one, the two ways stay, greyed.
  const ouvrir = $derived<Entree[]>([
    ...(topic
      ? []
      : [
          { key: 'topic', picto: 'cylinder' as const, label: t('sch.detail.goTopic'), testid: 'schema-card-topic', off: t('sujets.card.noTopic') },
          { key: 'messages', picto: 'messages' as const, label: t('sch.field.messages'), testid: 'schema-card-messages', off: t('sujets.card.noTopic') },
        ]),
    { key: 'events', picto: 'events', label: t('sch.field.events'), href: href(`${base}/events`, { kind: 'schema' }), testid: 'schema-card-events' },
    { key: 'journal', picto: 'note', label: t('sch.field.journal'), href: `${base}/journal`, testid: 'schema-card-journal' },
  ]);
</script>

<div class="go"><ObjectMenu {ouvrir} cle={`s:${subject}`} titre={subject} testid="schema-card-menu" /></div>

<style>
  .go {
    margin-top: var(--s2);
  }
</style>
