# Settings

This page answers: what can I change from the interface, and what stays in the file?

## What it holds

The screen is for super administrators only. A list of **Sections** on the left, each with the state of what it holds
(empty, number of items) and when a change applies, hot or at restart: **Clusters**, **Teams**, **Masking**, **Alerts**,
**Directory**, **Assistant**, **Export**. Below, **Bootstrap (YAML file)** is read only, and **Platform access** says whether
it is available. **History** lists the saved versions; **Export and import** moves a whole configuration.

## How to edit

Each section has a **Form** and a **YAML (expert)** tab. A cluster is added with **Add a cluster** (identifier, bootstrap
brokers, transport; the rest is set afterwards) or changed with **Edit**. Settings the form does not carry are kept as they
are when you save. **See the diff** shows what will change; **Discard the changes** drops it. Every save is a new version.

Where the file ends and the database begins, what applies when, and what asks for confirmation are in
[YAML and database](../3-configure/yaml-and-database.md).

## See also

- [YAML and database](../3-configure/yaml-and-database.md)
- [Teams and catalogue](../3-configure/teams-and-catalogue.md)
- [Cluster fleet](home.md)
