#!/usr/bin/env bash
# Données identiques pour toutes les consoles : topics, messages JSON, ACL,
# utilisateur SCRAM, quota, puis trafic continu et consumer groups (traffic.sh).
# Usage (banc démarré) : bash banc-consoles/seed.sh
set -euo pipefail
# le harnais vient du dépôt kafkabeat (variable KAFKABEAT pour un autre emplacement)
cd "${KAFKABEAT:?set KAFKABEAT to the kafkabeat checkout}"
H=/tmp/kc-harness
go build -o "$H" ./bench/harness
# un broker par rack
B=localhost:29092,localhost:29192,localhost:29292

kx() { docker exec -i -e JMX_PORT= kafka-a-1 /opt/kafka/bin/"$@"; }
kt() { kx kafka-topics.sh --bootstrap-server kafka-a:9092 "$@"; }

# Topics en facteur 3 : le placement par défaut tient compte des racks (dc-a,
# dc-b, dc-c) et met un réplica dans chaque rack. Le harnais ne crée
# qu'en facteur 1, d'où kafka-topics.sh ; il sert ensuite à produire/consommer.
kt --create --topic orders --partitions 6 --replication-factor 3
kt --create --topic clickstream --partitions 12 --replication-factor 3
kt --create --topic payments --partitions 3 --replication-factor 3
kt --create --topic audit-log --partitions 4 --replication-factor 3 --config cleanup.policy=compact
# topic déséquilibré exprès : 2 partitions sans réplica, toutes deux sur le
# nœud 1 (min ISR 1, sinon le min ISR 2 du cluster refuse les écritures)
kt --create --topic legacy-events --replica-assignment 1,1 --config min.insync.replicas=1
# topic concentré exprès sur un seul hôte : facteur 3 mais ses réplicas sont les
# brokers 1, 2 et 3, tous sur kafka-a (une panne de l'hôte perd tout)
kt --create --topic hot-events --replica-assignment 1:2:3,2:3:1,3:1:2

# messages JSON avec clé (clé|valeur)
python3 - <<'EOF' > /tmp/kc-orders.txt
import json, random
random.seed(7)
status = ["created", "paid", "shipped", "delivered", "cancelled"]
for i in range(3000):
    cust = f"C{random.randint(1, 400):04d}"
    print(f"{cust}|" + json.dumps({"order_id": f"O{100000 + i}", "customer": cust, "status": random.choice(status),
          "amount": round(random.uniform(5, 900), 2), "currency": "EUR", "items": random.randint(1, 6)}))
EOF
python3 - <<'EOF' > /tmp/kc-payments.txt
import json, random
random.seed(11)
for i in range(600):
    print(f"P{i:05d}|" + json.dumps({"payment_id": f"P{i:05d}", "order_id": f"O{100000 + random.randint(0, 2999)}",
          "method": random.choice(["card", "transfer", "wallet"]), "ok": random.random() > 0.05}))
EOF
kp() { kx kafka-console-producer.sh --bootstrap-server kafka-a:9092 --topic "$1" --property parse.key=true --property key.separator='|'; }
kp orders < /tmp/kc-orders.txt
kp payments < /tmp/kc-payments.txt
python3 -c 'import json
for i in range(40): print(f"user-{i%10}|" + json.dumps({"user": f"user-{i%10}", "action": "login", "seq": i}))' > /tmp/kc-audit.txt
kp audit-log < /tmp/kc-audit.txt
python3 -c 'import json
for i in range(120): print(f"sensor-{i%6}|" + json.dumps({"sensor": f"sensor-{i%6}", "temp": 20 + (i * 7) % 15, "seq": i}))' > /tmp/kc-hot.txt
kp hot-events < /tmp/kc-hot.txt
printf 'legacy-1\nlegacy-2\n' | kx kafka-console-producer.sh --bootstrap-server kafka-a:9092 --topic legacy-events

# sécurité : ACL, utilisateur SCRAM (mot de passe de banc), quota client
kx kafka-acls.sh --bootstrap-server kafka-a:9092 --add --allow-principal User:billing --operation Read --topic orders --group billing
kx kafka-acls.sh --bootstrap-server kafka-a:9092 --add --allow-principal User:analytics --operation Read --topic orders --topic payments
kx kafka-configs.sh --bootstrap-server kafka-a:9092 --alter --add-config 'SCRAM-SHA-512=[iterations=8192,password=banc-billing]' --entity-type users --entity-name billing
kx kafka-configs.sh --bootstrap-server kafka-a:9092 --alter --add-config producer_byte_rate=1048576,consumer_byte_rate=2097152 --entity-type clients --entity-name billing

echo "seed ok"
