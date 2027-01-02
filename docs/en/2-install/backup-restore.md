# Backup and restore

This page answers: how do I copy the database while Koncierge runs, get it back, and move to a newer version?

```bash
koncierge backup [-config koncierge.yaml] <folder>
```

## What it copies

`meta.db` (settings versions, accounts, audit trail, platform accesses), then for each cluster `marks.db` and one file per week of
history. Each file is copied by `VACUUM INTO` from a reading connection (a consistent snapshot, writing goes on), checked by
`PRAGMA integrity_check`, then synced. The target reproduces the tree of `data_dir`. On disk, `data_dir` and the folders of the clusters and of the backups are 0700, and `meta.db` (with `-wal` and `-shm`) and the backup copies are 0600; Koncierge tightens them at start if they were more open.

## The target

The command refuses a folder that is not empty, a folder inside `data_dir`, a `data_dir` with no `meta.db`, and (on Linux) a disk whose
free space is below the size of the database.
- A target that does not exist is written beside it as `<folder>.partial`, then renamed.
- An empty target (a mounted volume) is filled from `<target>/.partial`, then moved up.
- A failure leaves nothing behind. A target holding only `.partial` stays refused: remove it by hand.

## The output

One line `ok <path> <size> <duration>` per file, then `total` and `integrity verified (N files)`. A file that the retention deleted during the copy is listed as `--` and not kept. Exit codes: 0; 1 (invalid
configuration, bad target, disk too small, copy or check failed); 2 (usage).

## Restore

Stop Koncierge, replace the content of `data_dir` with the backup folder, start Koncierge. The history resumes at the date of the
backup; the collection says the hole (`collection_gap`).

## Upgrade

Back up with the version that runs, stop it, replace the binary, start. The first command of the newer version that opens the database, `serve`
but also `check` or `user`, brings it to its schema, even while the older one runs. If the schema changed, the older version then refuses to start
(`database written by a newer version`): going back means restoring the backup.

## Limits

- It reads each file whole: on a large database it weighs on the disk while it lasts (not measured on large ones).
- Files are consistent each, but taken at different moments (tens of seconds apart).
- No incremental, compressed or scheduled backup: schedule the command yourself.

See also: [full disk](full-disk.md), [deploy](deploy.md), [yaml and database](../3-configure/yaml-and-database.md).
