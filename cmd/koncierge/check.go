package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/connect"
	"koncierge/internal/export"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/registry"
	"koncierge/internal/source"
)

// checkBudget bounds the check of one cluster, targetBudget that of one target
// of the export.
const (
	checkBudget  = 3 * time.Minute
	targetBudget = 30 * time.Second
)

// checkCmd says, cluster by cluster, what Koncierge can read and what a cycle
// costs, before it is left to run: on a network nobody can reach from outside,
// the first contact has to explain itself. It writes nothing on a cluster, and
// when the configuration has an export section it tries each target too,
// without sending any figure.
func checkCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs, cfgPath := flags("check", stderr)
	only := fs.String("cluster", "", "check this cluster only")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "koncierge check: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	// The configuration that serve would start with: the file and the settings of the database.
	cfg, source, err := readMergedConfig(ctx, *cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "koncierge: invalid configuration: %v\n", err)
		return 1
	}
	source.say(stdout)
	code, seen := 0, false
	if cfg.OpenToNetwork() {
		if cfg.Auth.AllowUnauthenticatedNetwork {
			fmt.Fprintf(stdout, "warning: %s\n", openNetworkWarning(cfg.Server.Listen))
		} else {
			fmt.Fprintf(stderr, "koncierge: %s\n", openNetworkRefusal(cfg.Server.Listen))
			code = 1
		}
	}
	checkSuper(cfg.Auth, *only, stdout)
	for _, c := range cfg.Clusters {
		if *only != "" && c.ID != *only {
			continue
		}
		seen = true
		// A warning, not a failure: the configuration is valid, but nothing can be approved.
		if len(c.Actions.Approval) > 0 && cfg.Auth.Mode == "none" {
			fmt.Fprintf(stdout, "%s: warning: actions.approval with auth.mode none: nobody is told apart, so no request can be approved\n", c.ID)
		}
		if c.Sim != "" {
			fmt.Fprintf(stdout, "%s: simulated, nothing to check\n", c.ID)
			continue
		}
		if !checkCluster(ctx, c, cfg.Alerts.Certificates, cfg.Teams, stdout) {
			code = 1
		}
	}
	if !seen {
		fmt.Fprintf(stderr, "koncierge check: no cluster %q\n", *only)
		return 1
	}
	// -cluster asks for one cluster: the certificate of the server and the targets are left alone.
	if *only == "" && !checkServerCertificate(cfg.Server, cfg.Alerts.Certificates, stdout) {
		code = 1
	}
	if *only == "" && !checkMail(ctx, cfg.Alerts.Mail, stdout) {
		code = 1
	}
	if *only == "" && cfg.Export != nil && !checkExport(ctx, cfg.Export, stdout) {
		code = 1
	}
	return code
}

// checkMail reaches the relay of alerts.mail up to STARTTLS, and sends no mail. Without STARTTLS it is a warning, a failure when
// alerts.mail.require_tls or a username would refuse the relay. Nothing is written when no mail is set.
func checkMail(ctx context.Context, m config.AlertMail, w io.Writer) bool {
	if m.Addr == "" {
		return true
	}
	fmt.Fprintln(w, "mail")
	secure, err := alerts.CheckRelay(ctx, m)
	switch {
	case err != nil:
		fmt.Fprintf(w, "  %-7s %-7s %s: %v\n", kafkaclient.CheckFailed, "relay", m.Addr, err)
		return false
	case !secure:
		fmt.Fprintf(w, "  %-7s %-7s %s offers no STARTTLS: mails leave in clear\n", checkWarn, "relay", m.Addr)
	default:
		fmt.Fprintf(w, "  %-7s %-7s %s, STARTTLS\n", kafkaclient.CheckOK, "relay", m.Addr)
	}
	return true
}

// checkExport tries each target of the export: it reaches it and authenticates,
// and sends no figure. A line holds the name of the target, the kind of the
// failure and the sentence the sink vouches for, never an address (a token may
// sit in its query) or a secret.
func checkExport(ctx context.Context, cfg *config.Export, w io.Writer) bool {
	fmt.Fprintln(w, "export")
	sinks, err := export.Sinks(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		fmt.Fprintf(w, "  %-7s %v\n", kafkaclient.CheckFailed, err)
		return false
	}
	ok := true
	for _, s := range sinks {
		tctx, cancel := context.WithTimeout(ctx, targetBudget)
		start := time.Now()
		err := s.Check(tctx)
		took := time.Since(start).Round(time.Millisecond)
		cancel()
		if err != nil {
			ok = false
			fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", kafkaclient.CheckFailed, s.Name(), failure(err), took)
			continue
		}
		fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", kafkaclient.CheckOK, s.Name(), "reached and accepted", took)
	}
	return ok
}

// failure words the error of a target: kind and sentence when the sink vouches
// for one, the kind alone for the errors of the network layer, whose text names
// the address.
func failure(err error) string {
	var e *export.Error
	if errors.As(err, &e) {
		return e.Error()
	}
	return export.KindOf(err)
}

// checkCluster prints what a cluster gives and says whether all of it came.
func checkCluster(ctx context.Context, c config.Cluster, certs config.Certificates, teams []config.Team, w io.Writer) bool {
	ctx, cancel := context.WithTimeout(ctx, checkBudget)
	defer cancel()
	fmt.Fprintf(w, "%s (%s)\n", c.ID, strings.Join(c.Bootstrap, ", "))
	principalOK := checkPrincipal(c, w)
	cl, err := kafkaclient.New(c)
	if err != nil {
		fmt.Fprintf(w, "  failed  %v\n", err)
		return false
	}
	src := source.NewKafka(cl, source.KafkaOptions{ConfigInterval: c.Collect.ConfigInterval, LogDirInterval: c.Collect.LogDirInterval})
	defer src.Close()
	lines := src.Check(ctx)
	ok := principalOK
	var rights []string
	// The line of the metadata log comes under that of the quorum, as in the mockup (or last, when the
	// connection failed before the quorum was asked).
	controllerDone := false
	controller := func() {
		controllerDone = true
		if okController, controllerRights := checkController(ctx, c, w); !okController {
			ok = false
			rights = append(rights, controllerRights...)
		}
	}
	for _, l := range lines {
		fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", l.State, l.Step, l.Detail, l.Took.Round(time.Millisecond))
		switch l.State {
		case kafkaclient.CheckDenied:
			ok = false
			rights = append(rights, l.Right)
		case kafkaclient.CheckFailed:
			ok = false
		}
		if l.Step == "quorum" {
			controller()
		}
	}
	if !controllerDone {
		controller()
	}
	checkFunctions(lines, w)
	// The certificates come before the early return below: a certificate that ended is the reason why
	// the connection fails, and the line says it.
	if !checkCertificates(ctx, c, brokerAddresses(ctx, c, cl, lines), certs, w) {
		ok = false
	}
	if len(lines) == 1 && lines[0].State != kafkaclient.CheckOK {
		return false
	}
	if !checkEcosystem(ctx, c, w) {
		ok = false
	}
	topo, costOK := cost(ctx, src, w)
	if !costOK {
		ok = false
	}
	checkTeams(teams, topo, w)
	if topo != nil && !checkAgents(ctx, c, topo, w) {
		ok = false
	}
	if okOffsets, right := checkOffsets(ctx, c, topo, w); !okOffsets {
		ok = false
	} else if right != "" {
		rights = append(rights, right)
	}
	if len(rights) > 0 {
		slices.Sort(rights)
		fmt.Fprintln(w, "  rights missing:")
		for _, r := range slices.Compact(rights) {
			fmt.Fprintf(w, "    %s\n", r)
		}
	}
	return ok
}

// ecosystemBudget bounds the check of the registry, and of each Connect cluster.
const ecosystemBudget = 30 * time.Second

// checkEcosystem tries the Schema Registry and the Kafka Connect clusters that a cluster
// declares, one line each in the form of the others: whether it answers, its version and
// how many subjects or connectors it holds. A simulated one lives in the process, and has
// nothing to try. It says whether all of them answered.
func checkEcosystem(ctx context.Context, c config.Cluster, w io.Writer) bool {
	ok := true
	line := func(state, step, detail string, start time.Time) {
		fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", state, step, detail, time.Since(start).Round(time.Millisecond))
		if state != kafkaclient.CheckOK {
			ok = false
		}
	}
	if sr := c.SchemaRegistry; sr != nil && !sr.Sim {
		start := time.Now()
		detail, err := checkRegistry(ctx, *sr)
		if err != nil {
			line(kafkaclient.CheckFailed, "schema registry", err.Error(), start)
		} else {
			line(kafkaclient.CheckOK, "schema registry", detail, start)
		}
	}
	for _, cn := range c.Connect {
		if cn.Sim {
			continue
		}
		start := time.Now()
		detail, err := checkConnect(ctx, cn)
		if err != nil {
			line(kafkaclient.CheckFailed, "connect "+cn.Name, err.Error(), start)
		} else {
			line(kafkaclient.CheckOK, "connect "+cn.Name, detail, start)
		}
	}
	return ok
}

func checkRegistry(ctx context.Context, cfg config.SchemaRegistry) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ecosystemBudget)
	defer cancel()
	cl, err := registry.New(cfg, nil)
	if err != nil {
		return "", err
	}
	version, err := cl.ServerVersion(ctx)
	if err != nil {
		return "", err
	}
	subjects, err := cl.Subjects(ctx)
	if err != nil {
		return "", err
	}
	detail := fmt.Sprintf("%d subjects", len(subjects))
	if version != "" {
		detail = "version " + version + ", " + detail
	}
	return detail, nil
}

func checkConnect(ctx context.Context, cfg config.Connect) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ecosystemBudget)
	defer cancel()
	cl, err := connect.New(cfg, nil)
	if err != nil {
		return "", err
	}
	info, err := cl.Info(ctx)
	if err != nil {
		return "", err
	}
	list, err := cl.Connectors(ctx)
	if err != nil {
		return "", err
	}
	failed := 0
	for _, cn := range list {
		if cn.Failed() {
			failed++
		}
	}
	detail := fmt.Sprintf("version %s, %d connectors", info.Version, len(list))
	if failed > 0 {
		detail += fmt.Sprintf(", %d failed", failed)
	}
	return detail, nil
}

// cost reads one cycle, as the collection would, says what it took and whether
// all of it came: the check reads a sample of the objects, the cycle all of them.
func cost(ctx context.Context, src *source.Kafka, w io.Writer) (*source.Topology, bool) {
	ctx = kafkaclient.Cycle(ctx) // a mute broker set aside, as the collection does
	start := time.Now()
	topo, err := src.Topology(ctx)
	if err != nil {
		fmt.Fprintf(w, "  a capture failed: %v\n", err)
		return nil, false
	}
	capture := time.Since(start)
	start = time.Now()
	s, err := src.Offsets(ctx, topo.Readable(), topo.GroupNames())
	if err != nil {
		fmt.Fprintf(w, "  an offsets cycle failed: %v\n", err)
		return topo, false
	}
	cycle := time.Since(start)
	counts := topo.Counts()
	var requests, read int64
	for _, b := range src.Load() {
		requests += b.Requests
		read += b.Read
	}
	fmt.Fprintf(w, "  size: %d brokers, %d topics, %d partitions, %d groups\n", counts.Brokers, counts.Topics, counts.Partitions, counts.Groups)
	fmt.Fprintf(w, "  one cycle: capture %s, offsets %s; %d requests and %d KiB since the start of this check\n",
		capture.Round(time.Millisecond), cycle.Round(time.Millisecond), requests, read>>10)
	fmt.Fprintf(w, "  pace: configurations every %s, log dirs every %s\n", source.ConfigAdvice(counts.Topics), source.LogDirAdvice(counts.Partitions))
	missing := slices.Concat(topo.Errors, s.Errors)
	if len(s.GroupErrors) > 0 {
		missing = append(missing, fmt.Sprintf("commits of %d groups not read", len(s.GroupErrors)))
	}
	blocking := 0
	for _, m := range missing {
		fmt.Fprintf(w, "  partial: %s\n", m)
		if !silent(m) {
			blocking++
		}
	}
	return topo, blocking == 0
}

// silent says that a gap of the cycle is a broker that did not answer within the
// delay of a step: no right is missing, the line says so and the check goes on
// well, as for the lines of its first part. A broker set aside for the rest of the cycle, after it
// fell silent, is one too. The cycle gives its gaps as text.
func silent(gap string) bool {
	return strings.Contains(gap, context.DeadlineExceeded.Error()) || strings.Contains(gap, kafkaclient.ErrAside.Error())
}
