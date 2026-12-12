# Full disk

This page answers: what does Koncierge do when the disk of `data_dir` is full, and how does it recover?

Koncierge writes its history and `meta.db` in `data_dir`. When there is no room left, the process stays alive and the screens that only read
keep answering.

## While the disk is full

- A write of the database refused for lack of room answers 503 `storage_full` ("the disk is full"). Signing in, creating a token and
  preferences answer `storage_full`; reading screens go on.
- A valid session whose activity cannot be written is not refused; the failure is logged once a minute. If the failure outlasts the idle
  delay (`auth.session.idle`, 12 h by default), even an active operator is signed out.
- `/healthz` stays 200.

## What the operator sees

The severe problem `storage_failed` appears within two cycles, with `since` (the first failure) and `cause: "disk_full"`. The card of the
home screen says "disk full", with `data_dir` and the bytes still free there.

## After the disk is freed

- The collection resumes at the next reading; a `collection_gap` event gives the bounds of the hole.
- The history held in memory is written (retried each offsets cycle), and `storage_failed` falls one cycle later.
- The retention resumes; a failed purge is retried after 5 minutes, then the wait doubles up to one hour.

## Starting on a full disk

Koncierge does not start with only a few KiB free (it needs to create the `-wal` and `-shm` files; 64 KiB fails, 1 MiB starts). The
error says what to do: free some space and start again. Under a restart policy the process loops as long as the disk is full.

## Limits

The trial used a small `tmpfs` volume and a simulated cluster, not a real disk. A write failure that lasts drops the oldest blocks of
the series buffer (64 MiB at most per buffer): curves keep a gap.

See also: [backup and restore](backup-restore.md), [footprint](../1-understand/footprint.md), [deploy](deploy.md).
