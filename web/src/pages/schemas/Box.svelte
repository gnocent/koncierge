<script lang="ts">
  // The box of a subject, at the foot of the column: that of its topic when it has one, the subject first.
  import Around from '../../components/frame/Around.svelte';
  import type { SchemaUsage } from '../../lib/api/schemas';
  import type { Target } from '../../lib/around';
  import { keep } from '../../lib/links';

  let { cluster, at, subject, usage, open = false, query }: {
    cluster: string;
    at: number | undefined;
    subject: string;
    /** What is known of who uses it; that of another subject says nothing. */
    usage?: SchemaUsage;
    /** The page of the subject is the one in view. */
    open?: boolean;
    /** What the list shows: the way back returns to it. */
    query?: Record<string, string>;
  } = $props();

  const topic = $derived(usage?.subject === subject && !usage.no_topic ? usage.topics[0]?.name : undefined);
  const said = $derived({ name: subject, open, query });
  const target = $derived<Target>(topic ? { kind: 'topic', name: topic, subject: said } : { kind: 'subject', ...said });
</script>

<!-- On the page of a subject without a topic the box would have nothing to say: none is drawn. -->
{#if topic || !open}
  <Around {cluster} {target} {keep} {at} titled={open} testids={{ subjectTestid: 'schema-open', selfTestid: 'schema-card-topic', messagesTestid: 'schema-card-messages', flowTestid: 'schemas-flow-physical' }} />
{/if}
