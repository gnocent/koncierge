#!/usr/bin/env bash
# Downloads, once, the jars of the Kafka connector of Flink and of Spark: the images flink:1.20-java17 and
# apache/spark:4.0.1 do not carry them. They go in banc-consoles/engines/jars/ (ignored by git), from Maven
# Central, in versions fixed to the images:
#   - Flink 1.20: flink-sql-connector-kafka 3.4.0-1.20 (one fat jar, the Kafka client is inside);
#   - Spark 4.0.1, Scala 2.13: spark-sql-kafka-0-10, spark-token-provider-kafka-0-10, kafka-clients 3.9.1 and
#     commons-pool2 2.12.0 (the versions that the pom of spark-sql-kafka-0-10 4.0.1 names).
# Each jar is checked against the SHA-1 written below (computed on the jars of the first download, which Maven Central
# had checked against the SHA-1 it publishes next to them): when it is downloaded, and by --check, which also tells a
# jar that is not a file (a directory that Docker made for a missing mount) or whose content differs. A jar that is
# here and right is not downloaded again. The pass (recette/pass-engines.sh) only checks them and never downloads.
#
#   banc-consoles/engines/jars.sh            download what is missing or wrong
#   banc-consoles/engines/jars.sh --check    only say what is missing or wrong (exit status 1 when one is)
set -euo pipefail
cd "$(dirname "$0")"
central=https://repo1.maven.org/maven2

# The jars of the two engines: the SHA-1, then the path in the repository.
jars=(
	"266330f8f26fec4957339b5ff31aa67b81c31462 org/apache/flink/flink-sql-connector-kafka/3.4.0-1.20/flink-sql-connector-kafka-3.4.0-1.20.jar"
	"75ffc494b738b91fc675fe087ac57417ac408a29 org/apache/spark/spark-sql-kafka-0-10_2.13/4.0.1/spark-sql-kafka-0-10_2.13-4.0.1.jar"
	"398ca8e587f74a0677f6c0a9ff73b4cbdee1f1e4 org/apache/spark/spark-token-provider-kafka-0-10_2.13/4.0.1/spark-token-provider-kafka-0-10_2.13-4.0.1.jar"
	"86ca079953ed5606257ff298c24666b26da6985b org/apache/kafka/kafka-clients/3.9.1/kafka-clients-3.9.1.jar"
	"458563f69fbdaebf7daadfe10dc3a22e42a7de50 org/apache/commons/commons-pool2/2.12.0/commons-pool2-2.12.0.jar"
)

mkdir -p jars
bad=0
for entry in "${jars[@]}"; do
	want=${entry%% *}
	path=${entry#* }
	name=${path##*/}
	if [ -e "jars/$name" ] || [ -L "jars/$name" ]; then
		if [ ! -f "jars/$name" ]; then
			echo "jars.sh: banc-consoles/engines/jars/$name is not a file (a directory made by Docker?): remove it and run banc-consoles/engines/jars.sh" >&2
			bad=1
			continue
		fi
		got=$(sha1sum "jars/$name" | cut -d' ' -f1)
		if [ "$got" = "$want" ]; then continue; fi
		if [ "${1:-}" = "--check" ]; then
			echo "jars.sh: $name has the SHA-1 $got, wanted $want (remove it and run banc-consoles/engines/jars.sh)" >&2
			bad=1
			continue
		fi
		echo "$name has the SHA-1 $got, wanted $want: downloaded again"
	elif [ "${1:-}" = "--check" ]; then
		echo "jars.sh: $name is missing from banc-consoles/engines/jars/ (run banc-consoles/engines/jars.sh)" >&2
		bad=1
		continue
	fi
	echo "downloading $name"
	curl -fsSL --retry 3 -o "jars/$name.part" "$central/$path"
	got=$(sha1sum "jars/$name.part" | cut -d' ' -f1)
	if [ "$want" != "$got" ]; then
		rm -f "jars/$name.part"
		echo "jars.sh: $name: SHA-1 $got after the download, wanted $want" >&2
		exit 1
	fi
	mv -f "jars/$name.part" "jars/$name"
done
exit $bad
