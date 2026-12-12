package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// backupCmd copies the whole database of data_dir into a folder, while the server
// runs. The line of each file is written as soon as the file is copied and checked:
// a database of several Gio takes minutes, and a silent command looks stuck.
func backupCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs, cfgPath := flags("backup", stderr)
	// The folder may come before or after the flags, as the account name of "user".
	var target string
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		target, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	extra := fs.NArg()
	if target == "" && extra > 0 {
		target, extra = fs.Arg(0), extra-1
	}
	if target == "" {
		fmt.Fprintln(stderr, "koncierge backup: the folder to write is required")
		return 2
	}
	if extra > 0 {
		fmt.Fprintf(stderr, "koncierge backup: unexpected argument %q\n", fs.Arg(fs.NArg()-extra))
		return 2
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "koncierge: invalid configuration: %v\n", err)
		return 1
	}
	rep, err := store.Backup(ctx, cfg.Server.DataDir, target, func(f store.BackupFile) {
		fmt.Fprintf(stdout, "ok  %-44s %10s %8s\n", f.Path, formatBytes(f.Size), formatSeconds(f.Duration))
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrBackupTargetNotEmpty), errors.Is(err, store.ErrBackupNoSpace):
			fmt.Fprintf(stderr, "koncierge backup: %v\n", err)
		default:
			fmt.Fprintf(stderr, "koncierge: backup: %v\n", err)
		}
		return 1
	}
	for _, p := range rep.Skipped {
		fmt.Fprintf(stdout, "--  %-44s deleted by the retention during the copy, not kept\n", p)
	}
	fmt.Fprintf(stdout, "total   %s, %s in %s\n", countFiles(len(rep.Files)), formatBytes(rep.Size), formatSeconds(rep.Duration))
	fmt.Fprintf(stdout, "integrity verified (%s)\n", countFiles(rep.Verified))
	fmt.Fprintln(stdout, "To restore: stop Koncierge, replace the content of data_dir by this folder,")
	fmt.Fprintln(stdout, "            then start Koncierge again.")
	return 0
}

func countFiles(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func formatSeconds(d time.Duration) string {
	return fmt.Sprintf("%.1f s", d.Seconds())
}
