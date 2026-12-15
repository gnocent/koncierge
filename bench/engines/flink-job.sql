-- The simplest job of Flink that reads a topic (SQL client, recette/engines_test.go replaces the two
-- words in capitals): the source is the Kafka connector with a fixed group, from the start of the
-- topic, the sink prints every record to the standard output of the task manager
-- (the proof that the job reads, named by its group). Flink assigns the partitions itself (no group protocol) and
-- commits its positions into Kafka only when a checkpoint completes.
__CHECKPOINT__
SET 'parallelism.default' = '2';
CREATE TABLE src (v STRING) WITH (
  'connector' = 'kafka',
  'topic' = 'eng-t',
  'properties.bootstrap.servers' = 'kc-engines-k:9092',
  'properties.group.id' = '__GROUP__',
  'scan.startup.mode' = 'earliest-offset',
  'format' = 'raw'
);
CREATE TABLE sink (v STRING) WITH ('connector' = 'print', 'print-identifier' = '__GROUP__');
INSERT INTO sink SELECT v FROM src;
