<script lang="ts">
  // The probable causes that the trace of each failed task (or of the connector) shows, the deepest first, each with the line that was
  // recognised and the gestures that go with it. A cause is a pattern of a table written in Koncierge found in the trace: a lead to
  // check, never a certainty. The line is shown here only, like the trace itself; the assistant never gets it.
  import type { Connector, ConnectCause, ConnectGesture } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';

  let {
    connector,
    base,
    canAct,
    onrestart,
    onconfig,
  }: {
    connector: Connector;
    base: string;
    /** The person may act on this cluster: the gestures that write are offered. */
    canAct: boolean;
    onrestart: (task: number) => void;
    onconfig: () => void;
  } = $props();

  /** What fails: the connector itself (-1) and the tasks that failed, each with the causes its trace shows. */
  const targets = $derived.by(() => {
    const byTask = new Map<number, ConnectCause[]>();
    for (const c of connector.causes ?? []) byTask.set(c.task, [...(byTask.get(c.task) ?? []), c]);
    const failed = connector.tasks.filter((x) => x.state === 'FAILED').map((x) => x.id);
    const ids = new Set<number>([...failed, ...byTask.keys(), ...(connector.state === 'FAILED' ? [-1] : [])]);
    return [...ids].sort((a, b) => a - b).map((task) => ({ task, causes: (byTask.get(task) ?? []).sort((a, b) => a.rank - b.rank) }));
  });

  /** The partitions that a task holds (the sink read them), where the message that blocks is often the first one not read. */
  const held = (task: number) => (connector.sink?.partitions ?? []).filter((p) => p.task === task);
  const around = (topic: string, partition: number, position: number) => href(`${base}/messages`, { topic, partition, around: position });

  const label = (g: ConnectGesture, task: number) => t(`connect.gesture.${g}` as Key, { id: task });
</script>

{#if targets.length}
  <section class="causes" data-testid="connector-causes" aria-label={t('connect.causes.title')}>
    <h3>{t('connect.causes.title')}</h3>
    <p class="muted small">{t('connect.causes.help')}</p>
    {#each targets as g (g.task)}
      <div class="target" data-testid="cause-target" data-task={g.task}>
        <h4>{g.task < 0 ? t('connect.causes.connector') : t('connect.causes.task', { id: g.task })}</h4>
        {#each g.causes as c (c.code + c.rank)}
          <div class="cause" class:first={c.rank === 1} data-testid="cause" data-code={c.code} data-rank={c.rank}>
            <p class="what"><b>{c.rank}</b> <b data-testid="cause-title">{t(`connect.cause.${c.code}` as Key)}</b> : {t(`connect.cause.${c.code}.why` as Key)}</p>
            <p class="proof small" data-testid="cause-proof">{t('connect.causes.proof')} <code class="mono">{c.exception}</code> <span class="mono muted">{c.line}</span></p>
            {#if c.rank === 1 && c.gestures.length}
              <p class="gestures small">
                {#each c.gestures as ge (ge)}
                  {#if ge === 'restart_task' && c.task >= 0}
                    {#if canAct}<button type="button" class="act" onclick={() => onrestart(c.task)} data-testid="cause-restart">{label(ge, c.task)}</button>{/if}
                  {:else if ge === 'edit_config'}
                    {#if canAct}<button type="button" class="act" onclick={onconfig} data-testid="cause-config">{label(ge, c.task)}</button>{/if}
                  {:else if ge === 'read_message'}
                    {#each held(c.task) as p (p.topic + p.partition)}
                      <a data-go class="act" href={around(p.topic, p.partition, p.position)} data-testid="cause-read">{label(ge, c.task)}, {t('connect.causes.partition', { n: p.partition })} ↗</a>
                    {/each}
                  {:else if ge === 'open_acls'}
                    <a data-go class="act" href={`${base}/security`} data-testid="cause-acls">{label(ge, c.task)} ↗</a>
                  {:else if ge === 'open_topic'}
                    {#each connector.all_topics.slice(0, 3) as tp (tp)}
                      <a data-go class="act" href={`${base}/t/${enc(tp)}`} data-testid="cause-topic">{label(ge, c.task)} {tp} ↗</a>
                    {/each}
                  {/if}
                {/each}
              </p>
            {/if}
          </div>
        {:else}
          <p class="muted small" data-testid="cause-none">{g.task < 0 ? t('connect.causes.none.connector') : t('connect.causes.none', { id: g.task })}</p>
        {/each}
      </div>
    {/each}
  </section>
{/if}

<style>
  .causes {
    margin: var(--s2) 0;
  }
  h4 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .cause {
    margin: 0 0 var(--s1);
    padding: var(--s1) var(--s2);
    border-left: 3px solid var(--border-strong);
  }
  .cause.first {
    border-left-color: var(--warn);
  }
  .cause:not(.first) {
    opacity: 0.8;
  }
  .cause p {
    margin: var(--s1) 0;
  }
  .proof {
    overflow-wrap: anywhere;
  }
  .gestures {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  a.act {
    text-decoration: none;
  }
</style>
