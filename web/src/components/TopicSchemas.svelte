<script lang="ts">
  // The subjects that the Schema Registry holds for a topic: the one of its key and
  // the one of its value (<topic>-key, <topic>-value), each with its type, its last
  // version and its compatibility level, and a link to the screen of the schemas.
  import { untrack } from 'svelte';
  import { api, type TopicSchema } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { href, router } from '../lib/router.svelte';
  import ViewSwitch from './frame/ViewSwitch.svelte';

  let { cluster, base, name }: { cluster: string; base: string; name: string } = $props();

  const poll = new Poll();
  let items = $state.raw<TopicSchema[] | null>(null);
  // The registry was never read: no subject is known, which is not "the registry has none".
  let reading = $state(false);

  $effect(() => {
    const [c, n] = [cluster, name];
    untrack(() =>
      poll.start(async (signal) => {
        const list = await api.topicSchemas(c, n, signal);
        if (signal.aborted) return;
        items = list.items;
        reading = list.reading;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  // The map of the subjects is the way in; the lines (the table of v33) are the last view.
  const shape = $derived(router.query.get('as') === 'table' ? 'lines' : 'cards');
  const shapes = $derived([
    { id: 'cards', titre: t('donnees.schemas.view.cards'), picto: 'schema' as const, testid: 'topic-schemas-view-cards' },
    { id: 'lines', titre: t('donnees.schemas.view.lines'), picto: 'configuration' as const, testid: 'topic-schemas-view-lines' },
  ]);

  const open = (subject: string) => href(`${base}/schemas`, { subject });
</script>

<section class="panel zone" aria-label={t('topic.tab.schemas')} data-testid="topic-schemas">
  <header>
    <h2>{t('topic.tab.schemas')}</h2>
    <a href={`${base}/schemas`} data-testid="topic-schemas-all">{t('topic.schemas.all')}</a>
    <span class="spacer"></span>
    {#if items?.length && !reading}<ViewSwitch items={shapes} valeur={shape} onchange={(id) => router.set({ as: id === 'lines' ? 'table' : null })} />{/if}
  </header>
  <p class="muted small">{t('topic.schemas.help')}</p>
  {#if poll.status === 'failed' && !items}
    <p data-testid="topic-schemas-error"><strong>{t('common.error', { msg: poll.message })}</strong></p>
  {:else if !items}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if reading}
    <p class="muted" data-testid="topic-schemas-reading">{t('topic.schemas.reading')}</p>
  {:else if !items.length}
    <p class="muted" data-testid="topic-schemas-none">{t('topic.schemas.none', { topic: name })}</p>
  {:else if shape === 'cards'}
    <div class="cards">
      {#each items as it (it.role)}
        <article class="card" data-testid="topic-schema" data-role={it.role} data-subject={it.subject}>
          <span class="role">{t(`topic.schemas.${it.role}` as Key)}</span>
          <a class="mono subject" href={open(it.subject)} data-testid="topic-schema-open">{it.subject}</a>
          {#if it.unread}
            <span class="muted small" data-testid="topic-schema-unread">{t('topic.schemas.unread')}</span>
          {:else}
            <span class="facts">
              <span class="badge" data-type={it.type}>{t(`schemas.type.${it.type}` as Key)}</span>
              <span class="mono version">v{it.version}</span>
            </span>
            <span class="muted small">{t('schemas.col.level')} <span class="mono" data-testid="topic-schema-level">{it.level}</span></span>
          {/if}
        </article>
      {/each}
    </div>
  {:else}
    <ul>
      {#each items as it (it.role)}
        <li data-testid="topic-schema" data-role={it.role} data-subject={it.subject}>
          <span class="role">{t(`topic.schemas.${it.role}` as Key)}</span>
          <a class="mono" href={open(it.subject)} data-testid="topic-schema-open">{it.subject}</a>
          {#if it.unread}
            <span class="muted small" data-testid="topic-schema-unread">{t('topic.schemas.unread')}</span>
          {:else}
            <span class="badge" data-type={it.type}>{t(`schemas.type.${it.type}` as Key)}</span>
            <span class="mono">v{it.version}</span>
            <span class="muted small">{t('schemas.col.level')} <span class="mono" data-testid="topic-schema-level">{it.level}</span></span>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s2) var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .small {
    font-size: var(--t1);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s1) var(--s3);
    padding: var(--s1) 0;
    border-bottom: 1px solid var(--border);
  }
  li:last-child {
    border-bottom: none;
  }
  .spacer {
    flex: 1;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: var(--s3);
    margin-top: var(--s2);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    min-width: 0;
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .card .subject {
    overflow-wrap: anywhere;
  }
  .facts {
    display: flex;
    align-items: baseline;
    gap: var(--s2);
  }
  .version {
    font-size: var(--t4);
  }
  .role {
    min-width: 4rem;
    color: var(--muted);
    font-size: var(--t1);
  }
</style>
