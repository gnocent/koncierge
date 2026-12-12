package diag

import "strconv"

// KindRegistryUnreachable is the problem of a Schema Registry that Koncierge does not hear (the Subject is empty) or
// hears and cannot use (the Subject is the HTTP code it answers, 401, 403, 5xx): medium, one for each cluster that
// declares a registry. A light request every minute decides it (clusters/registry_probe.go); the detail is what the
// system says.
const KindRegistryUnreachable = "registry_unreachable"

// RegistryUnreachableIssue says that the registry fails: status is the HTTP code it answered, 0 when no address
// answered. since is when the probe first failed, Unix ms.
func RegistryUnreachableIssue(status int, detail string, since int64) Issue {
	subject := ""
	if status > 0 {
		subject = strconv.Itoa(status)
	}
	return Issue{ID: KindRegistryUnreachable, Kind: KindRegistryUnreachable, Severity: Warn, Subject: subject, Total: 1, Detail: detail, Since: since}
}

// RegistryNotStarted is the Subject of a registry whose client Koncierge could not build (a CA file, a certificate that
// does not load): the probe cannot even ask, and the Detail says why.
const RegistryNotStarted = "not_started"

// RegistryNotStartedIssue says that the client of the registry was not built, with the cause.
func RegistryNotStartedIssue(detail string) Issue {
	return Issue{ID: KindRegistryUnreachable, Kind: KindRegistryUnreachable, Severity: Warn, Subject: RegistryNotStarted, Total: 1, Detail: detail}
}
