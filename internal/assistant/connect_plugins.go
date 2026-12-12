package assistant

// connectPluginsTools is the tool on the plugins of the Kafka Connect clusters side by side. It asks the API as the person, so the
// right is the route's: operators only, and only the Connect clusters of the clusters they operate.
func connectPluginsTools() []*Tool {
	return []*Tool{{
		Name: "connect_plugins",
		Description: "The connector plugins of the Kafka Connect clusters compared by class, from Koncierge's last readings (the call asks Connect for nothing): " +
			"the plugins whose versions differ between Connect clusters, those that a Connect cluster lacks, how many are at one version everywhere, " +
			"and the plugins that a cluster gives without a version (not said, never counted as different). Only the Connect clusters of the clusters the " +
			"person operates are compared; a person who operates none gets a refusal. Read-only.",
		Params: object(nil, map[string]any{}),
		run:    connectPlugins,
	}}
}

func connectPlugins(x *exec, a args) (any, error) {
	var out map[string]any
	if err := x.get("/connect-plugins", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
