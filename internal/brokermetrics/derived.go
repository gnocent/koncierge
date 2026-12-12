package brokermetrics

// The derived metrics are worked out by the collector from the values of one reading
// of a broker (the rates of the counters and the gauges): they have no source in an
// agent, so they are not in Catalog. The alert rules read them like the others.
const (
	// ProduceFailedRatio is the share of the produce requests that failed.
	ProduceFailedRatio Metric = "produce_failed_ratio"
	// FetchFailedRatio is the share of the fetch requests that failed.
	FetchFailedRatio Metric = "fetch_failed_ratio"
	// FDUsedRatio is the share of the file descriptors that the broker's JVM has open.
	FDUsedRatio Metric = "fd_used_ratio"
)

// RatioFloor is the total, per second, under which a share of failures has no value: one
// failure in a total of 0.4 a second says nothing. The total counts a produce or a fetch
// by partition written or read, hence "beyond one partition write a second".
const RatioFloor = 1.0

// DerivedDef describes a derived metric.
type DerivedDef struct {
	Metric Metric
	Unit   string
	Doc    string
}

var derivedCatalog = []DerivedDef{
	{ProduceFailedRatio, "ratio", "Share of the produce requests that failed. No value under one request a second."},
	{FetchFailedRatio, "ratio", "Share of the fetch requests that failed. No value under one request a second."},
	{FDUsedRatio, "ratio", "Share of the file descriptors of the broker's JVM that are open. No value without the maximum."},
}

// DerivedCatalog lists the derived metrics, in a stable order.
func DerivedCatalog() []DerivedDef { return append([]DerivedDef(nil), derivedCatalog...) }

// Derived works out the derived metrics from the values of a reading (as Rates and the
// gauges give them). A metric whose inputs are missing, or whose total is under
// RatioFloor, is not in the answer.
func Derived(values map[Metric]float64) map[Metric]float64 {
	out := map[Metric]float64{}
	share := func(m, failed, total Metric) {
		t, ok := values[total]
		f, okf := values[failed]
		if ok && okf && t >= RatioFloor {
			out[m] = min(max(f/t, 0), 1)
		}
	}
	share(ProduceFailedRatio, ProduceFailed, ProduceRequests)
	share(FetchFailedRatio, FetchFailed, FetchRequests)
	if used, ok := values[OpenFDs]; ok {
		if limit, ok := values[MaxFDs]; ok && limit > 0 {
			out[FDUsedRatio] = max(used/limit, 0)
		}
	}
	return out
}
