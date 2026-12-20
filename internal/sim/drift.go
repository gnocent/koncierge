package sim

// driftSpec is the preset drift: small whose brokers do not all hold the same configuration, what the checks broker_config_differs
// and listeners_differ find. Broker 7 keeps its logs 3 days instead of 7, broker 2 runs 16 I/O threads instead of 8, and broker 11
// announces a third listener (EXTERNAL) that the others do not have. Everything is read from the brokers' configuration by the
// collection: nothing is written by hand in an answer.
func driftSpec() Spec {
	s := smallSpec()
	s.BrokerOverrides = map[int32]map[string]string{
		7: {"log.retention.hours": "72"},
		2: {"num.io.threads": "16"},
		11: {
			"listeners":                      "CLIENT://:9094,REPLICATION://:19094,EXTERNAL://:29094",
			"advertised.listeners":           "CLIENT://kafka-c:9094,REPLICATION://kafka-c:19094,EXTERNAL://kafka.example.com:29094",
			"listener.security.protocol.map": "CLIENT:PLAINTEXT,REPLICATION:PLAINTEXT,EXTERNAL:SSL",
		},
	}
	return s
}
