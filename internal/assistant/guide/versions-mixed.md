# Brokers that do not run the same version
tags: issue:brokers_versions_mixed, mixed versions, upgrade, rolling upgrade, broker version, patch version, version line, 3.9, 4.0, app-info, version left behind

brokers_versions_mixed (info; warn after 24 hours without a break): at least two brokers run a different version, either two lines (3.9 and 4.0) or two patches (3.9.0 and 3.9.1), among the versions that are known. A broker whose version is not read counts for nothing. The objects are the brokers, the total is the number of brokers with a known version.

How the version is read: the patch comes from the agent, if it exports the rule on app-info; the line is deduced from the protocol (ApiVersions carries no software version). When the protocol and the agent disagree, the protocol wins. Without an agent, or with an agent that does not export the version, a mixture of patches stays invisible and the screen says it.

It is expected during an upgrade, broker after broker, and Koncierge does not raise it as a problem while an operation of kind version_upgrade is active. It lasts when an upgrade was left unfinished, or one broker was forgotten.

What to do: finish the upgrade or put the broker left behind back on the version of the others, outside Koncierge. Before restarting a host, ask whether it is ready to restart.
