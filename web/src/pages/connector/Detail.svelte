<script lang="ts">
  // The column at the right of one connector, in two parts: what to do, with the ways to do it and the causes; then the task at fault and
  // what the connector is, folded away while something fails.
  import ManagedLine from '../../components/connect/ManagedLine.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import type { Connector, ConnectManaged } from '../../lib/api/ecosystem';
  import { advice, taskWord } from '../../lib/connectSay';
  import { when } from '../../lib/groupSay';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { gesturesOf, type Gesture } from './gestures';
  import { nobodyReads, quietAdvice, workerName } from './top';
  import See from '../../components/frame/See.svelte';

  let {
    part,
    connector,
    now,
    managed,
    ontrace,
    onrestart,
    onconfig,
    shut,
    reads,
    href,
    noAdvice,
  }: {
    /** `todo` goes under the head of the advice of the screen, `object` after it. */
    part: 'todo' | 'object';
    connector: Connector;
    /** Seconds, the date of the view. */
    now: number;
    managed?: ConnectManaged;
    /** A sink: the page of its consumer group. */
    /** For one who may write rules. */
    ontrace: (task: number) => void;
    /** A task, or -1 for the connector; for one who may act, as `onconfig`. */
    onrestart: (task: number) => void;
    onconfig: () => void;
    /** Why one may not act. */
    shut?: string;
    /** One may read the messages of this cluster. */
    reads: boolean;
    href: (path: string, query?: Record<string, string>) => string;
    /** Why nothing is advised: a past date, an old reading. */
    noAdvice?: string;
  } = $props();

  // The task told: the first that failed; none when the connector itself did, or when all is well.
  const task = $derived([...connector.tasks].sort((a, b) => a.id - b.id).find((x) => x.state === 'FAILED'));
  const faulty = $derived(!!task || connector.state === 'FAILED');
  const causes = $derived([...(connector.causes ?? [])].filter((k) => k.task === (task?.id ?? -1)).sort((a, b) => a.rank - b.rank));
  const cause = $derived(causes[0]);
  const quiet = $derived(noAdvice || faulty ? null : quietAdvice(connector));
  // A source that runs and that nobody reads.
  const unread = $derived(quiet === 'csheet.side.nobodyReads' ? nobodyReads(connector) : []);
  const todo = $derived(noAdvice ?? (quiet === null ? advice(cause?.code, cause?.setting, connector.outside, task?.id, { t })
    : quiet === 'csheet.side.nobodyReads' ? tn(quiet, unread.length, { topic: unread[0] }) : t(quiet)));
  // The names to act on stand out in the advice.
  const parts = $derived.by(() => {
    const names = faulty && !noAdvice ? [connector.outside?.place, cause?.setting].filter((x): x is string => !!x) : unread.length === 1 ? unread : [];
    const re = names.map((x) => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|');
    return re ? todo.split(new RegExp(`(${re})`)).map((text) => ({ text, name: names.includes(text) })) : [{ text: todo, name: false }];
  });
  const trace = $derived(task ? task.trace : connector.trace);
  // The deepest reason of the trace in its own words: no stack, no class names, nothing of the service that answered.
  const excerpt = $derived((trace?.split('\n').filter((l) => l.startsWith('Caused by')).at(-1) ?? trace?.split('\n')[0])?.replace(/(?:[\w$.]*(?:Exception|Error): )+/g, '').split(' (Service')[0]);

  const gestures = $derived(faulty && cause && !noAdvice ? gesturesOf({
    gestures: cause.gestures,
    task: task?.id ?? -1,
    held: (connector.sink?.partitions ?? []).filter((p) => p.task === task?.id),
    topics: connector.all_topics,
    shut,
    reads,
    href,
    words: { t },
  }) : []);
  const run = (g: Gesture) => (g.run === 'config' ? onconfig() : onrestart(task?.id ?? -1));

  const rows = $derived.by(() => {
    const out: { label: string; value: string; tone?: 'bad'; testid?: string; whole?: boolean }[] = [];
    if (!faulty) return out;
    out.push({ label: t('csheet.side.state'), value: taskWord(task?.state ?? connector.state, { t }), tone: 'bad' });
    const worker = workerName(task ? task.worker : connector.worker);
    if (worker) out.push({ label: t('csheet.side.worker'), value: worker });
    const since = task ? task.failed_since : connector.failed_since;
    const least = task ? task.failed_since_at_least : connector.failed_since_at_least;
    if (since !== undefined) out.push({ label: t(least ? 'csheet.side.atLeast' : 'csheet.side.since'), value: when(since / 1000, now) });
    out.push({ label: t('connector.sum.managed'), value: t(managed === 'repository' ? 'csheet.side.byRepository' : managed === 'none' ? 'csheet.side.byNobody' : 'csheet.side.undeclared'), testid: 'connector-side-managed' });
    return out;
  });

  // Said in full: the link alone does not name it.
  const group = $derived(connector.type === 'sink' ? (connector.sink?.group ?? connector.group) : undefined);
  const identity = $derived([
    { label: t('connector.sum.type'), value: tk(`connect.type.${connector.type}`, {}, connector.type), testid: 'connector-summary-type' },
    // The package says little and takes three lines: the last word, the whole name in the bubble.
    { label: t('connector.sum.class'), value: connector.class.split('.').at(-1)!, title: connector.class, testid: 'connector-summary-class', whole: true },
    { label: t('connector.sum.worker'), value: connector.worker ?? t('connector.sum.noWorker'), testid: 'connector-summary-worker' },
    ...(group ? [{ label: 'Consumer group', value: group, testid: 'connector-side-group-name', whole: true }] : []),
  ]);
</script>

{#snippet identityCard()}
  <ObjectDetail icon="plug" title={connector.name} rows={identity} links={[]}>
    {#snippet below()}
      <div class="managed" data-testid="connector-summary-managed" data-managed={managed ?? ''}>
        {#if managed}<p>{t('connector.sum.managed')} {t(`connector.sum.managed.${managed}`)}</p>{:else}<ManagedLine {managed} />{/if}
      </div>
    {/snippet}
  </ObjectDetail>
{/snippet}

{#if part === 'todo'}
  <div data-testid="connector-side">
    <p class="todo" data-testid="connector-side-todo">{#each parts as p, i (i)}{#if p.name}<strong>{p.text}</strong>{:else}{p.text}{/if}{/each}</p>
    {#if unread.length === 1}<See href={href(`/t/${encodeURIComponent(unread[0])}`)} testid="connector-side-topic" />{/if}
    {#if gestures.length}
      <ul class="gestures" data-testid="connector-gestures">
        {#each gestures as g, i (i)}
          <li>
            {#if g.href}<a data-go class="act" href={g.href} data-testid={g.testid}>{g.text}</a>
            {:else if g.run}<button type="button" class="act" onclick={() => run(g)} data-testid={g.testid}>{g.text}</button>
            {:else}<span class="shut" data-testid={g.testid}>{g.text}{g.shut ? ` : ${g.shut}` : ''}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if causes.length}
      <div class="causes" data-testid="connector-causes">
        <h4 use:tip={t('connect.causes.help')}>{t('connect.causes.title')}</h4>
        <div data-testid="cause-target" data-task={task?.id ?? -1}>
          {#each causes as c (c.code + c.rank)}
            <div data-testid="cause" data-code={c.code} data-rank={c.rank}>
              <p><b data-testid="cause-title">{t(`connect.cause.${c.code}` as Key)}</b>&nbsp;: {t(`connect.cause.${c.code}.why` as Key)}</p>
              <p class="proof" data-testid="cause-proof" title={`${c.exception} ${c.line}`}><span class="lead">{t('connect.causes.proof')}</span> <code class="mono">{c.exception}</code> <span class="mono">{c.line}</span></p>
            </div>
          {/each}
        </div>
      </div>
    {/if}
  </div>
{:else if faulty}
  <ObjectDetail icon="queue" title={task ? t('csheet.sum.task', { id: task.id }) : t('csheet.title')} {rows} links={[]}>
    {#snippet below()}
      {#if excerpt}<p class="excerpt" data-testid="connector-side-excerpt" use:tip={excerpt}><span>{excerpt}</span></p>{/if}
      {#if trace}<button type="button" class="act" onclick={() => ontrace(task?.id ?? -1)} data-testid="connector-side-trace">{t('csheet.side.trace')}</button>{/if}
    {/snippet}
  </ObjectDetail>
  <details class="identity">
    <summary>{connector.name}</summary>
    {@render identityCard()}
  </details>
{:else}
  {@render identityCard()}
{/if}

<style>
  .identity summary {
    cursor: pointer;
    color: var(--accent);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .todo {
    margin: 0 0 var(--s2);
    overflow-wrap: anywhere;
  }
  .gestures {
    display: grid;
    justify-items: start;
    gap: var(--s2);
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .gestures .act {
    max-width: 100%;
    text-align: left;
    height: auto;
    padding-block: var(--s1);
    white-space: normal;
  }
  .shut {
    color: var(--muted);
  }
  .causes {
    margin: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .causes h4 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .causes p {
    margin: 0 0 var(--s1);
  }
  .proof {
    color: var(--muted);
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }
  .excerpt {
    margin: var(--s1) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--muted);
    font-family: var(--mono, monospace);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  /* The whole trace is one click away: the column keeps room for what follows. */
  .excerpt span {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    overflow: hidden;
  }
  /* A low window: the excerpt stops at a whole line and the way to the whole trace stays in sight under it. */
  @media (max-height: 860px) and (min-width: 801px) {
    .proof {
      -webkit-line-clamp: 1;
      line-clamp: 1;
      word-break: break-all;
    }
    /* The exception says more than the words that introduce it: they stay in the bubble and to a screen reader. */
    .lead {
      position: absolute;
      overflow: hidden;
      width: 1px;
      height: 1px;
      clip-path: inset(50%);
    }
    .excerpt span {
      -webkit-line-clamp: 1;
      line-clamp: 1;
    }
  }
  .managed {
    color: var(--muted);
    font-size: var(--t2);
  }
</style>
