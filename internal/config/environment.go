package config

import (
	"fmt"
	"slices"
	"strings"

	"koncierge/internal/rules"
)

// Environments are the environments a cluster may declare, from the most to the least
// important: the order is the priority.
var Environments = rules.Environments

// UndeclaredRank is the rank of a cluster that declares no environment: after every other.
const UndeclaredRank = 7

// EnvironmentRank gives the priority of an environment, 1 (production) to 6 (development);
// an empty or unknown one takes UndeclaredRank.
func EnvironmentRank(env string) int {
	if i := slices.Index(Environments, env); i >= 0 {
		return i + 1
	}
	return UndeclaredRank
}

// validateEnvironment accepts an empty environment or one of Environments.
func validateEnvironment(where, env string) error {
	if env == "" || slices.Contains(Environments, env) {
		return nil
	}
	return fmt.Errorf("%s.environment %q: expected one of %s, or nothing", where, env, strings.Join(Environments, ", "))
}
