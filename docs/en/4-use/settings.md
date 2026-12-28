# Settings

This page answers: what can I change from the interface, and what stays in the file?

## What it holds

The screen is for super administrators only. At the top, the state (what is applied, what is waiting) and five figures. On
the left, the sections in three groups: what is **set**, what is **still at its default**, what is **in the file**; each
says when a change applies, at once or at restart. The sections: **Clusters**, **Teams**, **Alerts**, **Masking**,
**Directory**, **Assistant**, **Export**, then **Bootstrap** (the configuration file, read only) and **Platform access**.
The right column says what to do, details what is chosen, and holds **Photo** and **Export**.

**History** sets the saved versions side by side, with what each one changed, and lets you go back to one of them.
**Export and import** moves a whole configuration; an import is tried before it is saved.

## How to edit

Each section opens on its **Drawing**; the **YAML** tab gives its text. A cluster is added with **Add a cluster**, which
opens the [assistant](../2-install/add-a-cluster.md), or changed with **Edit**. A section still at its default is set with
**Start**. Settings the form does not carry are kept as they are when you save. **See the differences** shows what will
change, and it has to be seen before saving; **Discard the changes** drops the draft. Every save is a new version.

Where the file ends and the database begins, what applies when, and what asks for confirmation are in
[YAML and database](../3-configure/yaml-and-database.md).

## See also

- [YAML and database](../3-configure/yaml-and-database.md)
- [Teams and catalogue](../3-configure/teams-and-catalogue.md)
- [Cluster fleet](home.md)
