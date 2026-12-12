# The simplest Structured Streaming query of Spark that reads a topic (spark-submit, the service spark of
# compose.yaml): the Kafka source with a fixed group, from the start of the topic, a sink that swallows
# everything, the checkpoint in a volume. The group, and an optional second option of the source
# (KC_SPARK_OPTION=name=value), come from the environment of the container.
import os

from pyspark.sql import SparkSession

spark = SparkSession.builder.appName("kc-engines").getOrCreate()
reader = (
    spark.readStream.format("kafka")
    .option("kafka.bootstrap.servers", "kc-engines-k:9092")
    .option("subscribe", "eng-t")
    .option("startingOffsets", "earliest")
    .option("kafka.group.id", os.environ["KC_GROUP"])
)
extra = os.environ.get("KC_SPARK_OPTION", "")
if extra:
    name, value = extra.split("=", 1)
    reader = reader.option(name, value)
query = (
    reader.load()
    .selectExpr("CAST(value AS STRING) AS v")
    .writeStream.format("noop")
    .option("checkpointLocation", "/tmp/spark-checkpoint")
    .trigger(processingTime="10 seconds")
    .start()
)
query.awaitTermination()
