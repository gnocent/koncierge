# Metrics agents: silent agent, saturated threads, full or filling host disk
tags: issue:agent_silent, issue:host_agent_silent, issue:request_threads_saturated, issue:host_disk_full, issue:host_disk_saturation, metrics, jmx, jmx_exporter, jolokia, node_exporter, agent, cpu, memory, network, request handler, idle, host

Some clusters declare where the agents of metrics listen: the jmx_exporter or Jolokia in the JVM of each broker (metrics section), the node_exporter of each host (hosts section). Koncierge reads them every minute and keeps the values like its other series.

agent_silent: the agent of some brokers does not answer. host_agent_silent: the node_exporter of some hosts does not answer. The values shown are the last ones read. Causes: the broker or the host is down (then broker_lost or machine_lost comes first), the agent was not started (the -javaagent option of the broker, the node_exporter service), a firewall, a wrong port in the configuration, a refused login (401 or 403 in the reason). `koncierge check` tries every agent and names the ones that fail.

request_threads_saturated: the request handler threads of a broker are idle less than 20% of the time (warn), less than 10% (severe), over the last five minutes. Requests queue up: produce and fetch latencies grow (broker_metrics: request_handler_idle, request_queue_size, produce_p99_ms). Causes: too many requests or partitions for the threads (num.io.threads), heavy requests (large fetches, SSL, compression), a slow disk. Remedies: spread the load (placement.rebalance), more brokers, raise num.io.threads if the CPU allows it.
On Kafka 3.9 in combined mode (broker and controller in one JVM) the broker counter adds both pools; Koncierge halves it. Kafka 4.x counts the broker's own pool.

host_disk_full: a file system of a host is more than 85% used (warn), more than 95% (severe). See the disk sheet for the remedies; a host often holds several brokers, each with its own mount point.
host_disk_saturation: the trend of the last 7 days (a line of least squares, at least 24 hours of readings) fills a file system of a host in fewer days than alerts.saturation_days (7 by default): warn, severe under 2 days. The objects are the host and the mount point, with the hours left. The zoom on a host says "full in N days" next to the share used. See the disk sheet (disk_saturation) for how the line is drawn and its limits.

Read in Koncierge: broker_metrics (the latest value and the trend of each metric of a broker or of a host), the page of a broker (internal metrics) and the zoom on a host.
