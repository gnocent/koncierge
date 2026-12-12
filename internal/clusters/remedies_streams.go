package clusters

func init() {
	// The only gesture ready is the copies (arbitrage 10): the type of a store is not readable, so none for compact.
	builders["streams_single_copy.replication"] = perItem(moreCopies)
}
