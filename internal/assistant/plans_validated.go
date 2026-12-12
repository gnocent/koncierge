package assistant

import "encoding/json"

// validatedNote tells the model what the cluster accepted at the preview, by the write that was tried (validated.what:
// "" for a reassignment, a cancel or an unthrottle, else "config", "quota", "create" or "partitions").
func validatedNote(what string) string {
	const never = "If unjudged is present, the cluster could not judge that part: say it is not validated, never that the plan is validated."
	switch what {
	case "config":
		return "The cluster accepted this configuration at the preview without writing it (ValidateOnly): the keys, the values and the policy of the cluster for them. " +
			"It is no promise for what follows the write (a size, a rate). " + never
	case "quota":
		return "The cluster accepted this quota at the preview without writing it (ValidateOnly). It is no promise for what the quota does to the clients after. " + never
	case "create":
		return "The cluster accepted this creation at the preview without making it (ValidateOnly): the name, the partitions, the replication, the configuration and the creation policy of the cluster. " + never
	case "partitions":
		return "The cluster accepted the number of partitions and the brokers at the preview without adding them (ValidateOnly). " +
			"The creation policy of the cluster is NOT judged on an addition of partitions: never say that the policy accepts it. " + never
	}
	return "What the cluster accepted at the preview without writing it (ValidateOnly): the throttle of the first lot, the right to alter the cluster. " +
		"Kafka does not validate the move itself (not): an accepted preview is no promise that the move will succeed. " +
		"If unjudged is present, the cluster could not judge that part (alter, throttle): say it is not validated, never that the plan is validated."
}

// notValidatedNote tells what a warning not_validated means, by its reason: the cluster was not asked or did not judge.
// It is a warning, never a refusal and never a green light.
func notValidatedNote(reasons []string) map[string]string {
	words := map[string]string{
		"mutation_quota": "a quota of mutations applies to the account of Koncierge: the try would have spent it, so none was made",
		"quotas_unread":  "the quotas of the cluster could not be read, so no creation or addition of partitions was tried (a quota of mutations could apply)",
		"throttled":      "the cluster answered that a quota of mutations was exceeded: it did not judge",
		"":               "the cluster did not judge: it gave no answer, an answer without a verdict, or not in time",
	}
	out := map[string]string{}
	for _, r := range reasons {
		w, ok := words[r]
		if !ok {
			w = words[""]
		}
		out[r] = w
	}
	return out
}

// whatOf reads validated.what.
func whatOf(validated json.RawMessage) string {
	var v struct {
		What string `json:"what"`
	}
	_ = json.Unmarshal(validated, &v)
	return v.What
}
