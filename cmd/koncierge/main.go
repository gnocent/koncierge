// Command koncierge serves the Kafka management console: the REST API and
// the embedded web interface, over one or several clusters.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/assistant"
	"koncierge/internal/auth"
	"koncierge/internal/buildinfo"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/export"
	"koncierge/internal/logging"
	"koncierge/internal/masking"
	"koncierge/internal/selfwatch"
	"koncierge/internal/store"
	"koncierge/web"
)

const usage = `Usage:
  koncierge serve [-config koncierge.yaml] [-log-level info] [-log-format text] [-settings-from-yaml]
      start the API and the web interface; -settings-from-yaml takes the configuration file as the
      whole configuration of an installation whose settings were never migrated; over a database that
      holds settings it takes only the bootstrap and the sections the file keeps for a secret, and
      closes the messages and the actions when the masking is the database's
  koncierge check [-config koncierge.yaml] [-cluster id]
      say what each cluster lets Koncierge read and what a cycle costs, and whether each
      target of the export answers; writes nothing
  koncierge healthcheck [-config koncierge.yaml] [-url url]
      ask the running server for /healthz (address from server.listen and server.tls) and
      exit 0 when it answers ok, 1 otherwise; the HEALTHCHECK of the image
  koncierge user add <name> -role reader|operator|none [-cluster id=role,id=role] [-config koncierge.yaml]
      create a local account; the password comes from KONCIERGE_PASSWORD or stdin.
      -role is its role on the clusters that -cluster does not name: none sees
      nothing there
  koncierge user role <name> [-role reader|operator|none] [-cluster id=role,id=role] [-config koncierge.yaml]
      change the roles of a local account (default as the role on a cluster takes
      its own role away there); its sessions end
  koncierge user passwd <name> [-config koncierge.yaml]
      change the password of a local account (KONCIERGE_PASSWORD or stdin)
  koncierge user revoke <name> [-config koncierge.yaml]
      end the sessions and personal tokens of an account, such as a directory
      account whose owner left
  koncierge user list [-config koncierge.yaml]
      list the accounts
  koncierge backup [-config koncierge.yaml] <folder>
      copy the whole database of data_dir into an empty folder while the server runs,
      one line per file, and check each copy; restoring is replacing data_dir by it
  koncierge version

In local mode, KONCIERGE_BOOTSTRAP_PASSWORD creates the operator "admin" at
the first start, when no account exists. In ldap mode it opens, at each start
that has it, the rescue account: the local account "admin" signs in with that
password, without the directory (a super administrator only if auth.super_admins
names admin); restart without the variable once the directory is repaired.
`

func main() {
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, rs := withRestart(sigCtx)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	// A restart asked by the server, with no signal received meanwhile: the same binary, the same
	// arguments, in the same process.
	if rs.asked.Load() && sigCtx.Err() == nil && code == 0 {
		restartSelf()
	}
	stop()
	os.Exit(code)
}

// run executes the command line and returns the exit code: 0 on success,
// 1 on error, 2 on a usage error.
func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, buildinfo.String("koncierge"))
		return 0
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
		return 0
	case "serve":
		return serveCmd(ctx, args[1:], getenv, stdout, stderr)
	case "check":
		return checkCmd(ctx, args[1:], stdout, stderr)
	case "healthcheck":
		return healthcheckCmd(ctx, args[1:], stdout, stderr)
	case "backup":
		return backupCmd(ctx, args[1:], stdout, stderr)
	case "user":
		return userCmd(ctx, args[1:], getenv, stdin, stdout, stderr)
	}
	fmt.Fprintf(stderr, "koncierge: unknown command %q\n%s", args[0], usage)
	return 2
}

// flags returns a flag set reporting to stderr, with the -config flag.
func flags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfg := fs.String("config", "koncierge.yaml", "configuration file")
	return fs, cfg
}

func serveCmd(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs, cfgPath := flags("serve", stderr)
	level := fs.String("log-level", "info", "debug, info, warn or error")
	format := fs.String("log-format", "text", "text or json")
	fromYAML := fs.Bool("settings-from-yaml", false, "use the configuration file as the whole configuration (never migrated), or only its bootstrap and the sections it keeps for a secret (a database holds settings)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "koncierge serve: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if !slices.Contains(logging.Levels, *level) {
		fmt.Fprintf(stderr, "koncierge serve: -log-level %q: expected %s\n", *level, strings.Join(logging.Levels, ", "))
		return 2
	}
	if !slices.Contains(logging.Formats, *format) {
		fmt.Fprintf(stderr, "koncierge serve: -log-format %q: expected %s\n", *format, strings.Join(logging.Formats, " or "))
		return 2
	}
	log := logging.New(stdout, *level, *format)
	cfg, started, err := loadServeConfig(ctx, *cfgPath, *fromYAML, getenv("KONCIERGE_BOOTSTRAP_PASSWORD"), log)
	if err != nil {
		fmt.Fprintf(stderr, "koncierge: %v\n", err)
		return 1
	}
	if cfg.OpenToNetwork() && !cfg.Auth.AllowUnauthenticatedNetwork {
		fmt.Fprintf(stderr, "koncierge: %s\n", openNetworkRefusal(cfg.Server.Listen))
		return 1
	}
	if abs, err := filepath.Abs(*cfgPath); err == nil {
		cfg.Settings.Path = abs
	} else {
		cfg.Settings.Path = *cfgPath
	}
	if err := serveWith(ctx, cfg, log, getenv("KONCIERGE_BOOTSTRAP_PASSWORD"), web.Handler(), started); err != nil {
		log.Error("fatal", "err", err)
		return 1
	}
	return 0
}

// freeSpaceOf measures the room of the data directory; a seam of the tests.
var freeSpaceOf = store.FreeSpace

// lowRoom is the room under which a database that does not open is taken for a full disk: the opening writes
// the journals of the three files it needs, and 64 KiB free were not enough for it (a trial of the full disk).
const lowRoom = store.LowRoom

// openFailure says, when a database of data_dir does not open on a disk that has almost no room left, that the
// disk is full and what to do; otherwise the error stands as it is. Koncierge does not start without its
// history: the message is what the operator can act on.
func openFailure(dataDir string, err error) error {
	if free, ok := freeSpaceOf(dataDir); ok && free < lowRoom {
		return fmt.Errorf("the disk of data_dir (%s) is full, %s left: free some space and start again (%w)", dataDir, store.HumanBytes(int64(free)), err)
	}
	return err
}

// defaultShutdownGrace is how long a stop waits for the requests in progress: at least the time a send to the relay may take (alerts.RelayTimeout),
// else a mail handed to the relay is cut from its answer and recorded unknown; five seconds more to write its end.
const defaultShutdownGrace = alerts.RelayTimeout + 5*time.Second

// shutdownGrace is how long a stop waits for the requests in progress.
var shutdownGrace = defaultShutdownGrace

// beforeListen is a seam of the tests: called with the store at the very moment before the port is taken (nil in production).
var beforeListen func(context.Context, *store.Store)

// serve runs the server until ctx is cancelled. ui is the embedded web
// interface (nil: API only).
func serve(ctx context.Context, cfg *config.Config, log *slog.Logger, bootstrapPassword string, ui http.Handler) error {
	return serveWith(ctx, cfg, log, bootstrapPassword, ui, nil)
}

// serveWith is serve, calling started with the store once the server listens: it is where the
// version of the settings that was applied is confirmed (nil: nothing to do).
func serveWith(ctx context.Context, cfg *config.Config, log *slog.Logger, bootstrapPassword string, ui http.Handler, started func(context.Context, *store.Store)) error {
	clk := clock.Real{}
	tls := cfg.Server.TLS.CertFile != ""
	log.Info("starting", "version", buildinfo.Version, "listen", cfg.Server.Listen, "data_dir", cfg.Server.DataDir,
		"tls", tls, "auth", cfg.Auth.Mode, "clusters", len(cfg.Clusters))
	st, err := store.Open(ctx, cfg.Server.DataDir, clk)
	if err != nil {
		return openFailure(cfg.Server.DataDir, err)
	}
	defer st.Close()
	// The default folder of the secrets is made once the data folder is known to be writable.
	if err := cfg.EnsureSecretsDir(); err != nil {
		return err
	}
	svc := auth.New(cfg.Auth, st, clk, log, tls)
	svc.SetClusters(cfg.Clusters)
	svc.SetLocalListen(config.LoopbackListen(cfg.Server.Listen))
	svc.SetMasking(cfg.Masking)
	if err := svc.Bootstrap(ctx, bootstrapPassword); err != nil {
		return err
	}
	if cfg.OpenToNetwork() {
		log.Warn(openNetworkWarning(cfg.Server.Listen))
	}
	if cfg.Auth.Mode != auth.ModeNone && !tls && !config.LoopbackListen(cfg.Server.Listen) {
		log.Warn("passwords and session cookies travel in clear: configure server.tls or listen on a loopback address")
	}
	if cfg.Auth.Mode == auth.ModeLDAP && auth.PlainLDAP(cfg.Auth.LDAP) {
		log.Warn("the directory is reached over plain LDAP: passwords travel in clear, use ldaps:// or start_tls")
	}
	var models []api.ModelInfo
	for _, m := range cfg.Assistant.Choices() {
		models = append(models, api.ModelInfo{Name: m.Name, Label: m.Label})
	}
	srv := api.New(api.Options{Log: log, Clock: clk, Store: st, Auth: svc, TLS: tls, UI: ui, DataDir: cfg.Server.DataDir,
		Assistant: api.AssistantInfo{Panel: cfg.Assistant.Panel(), MCP: cfg.Assistant.MCP, Dictation: cfg.Assistant.Dictation(), Speech: cfg.Assistant.SpeechOn(), Models: models}})
	srv.SetSettingsBase(cfg.Settings.File, cfg.Settings.Applied, cfg.Settings.FromYAML)
	srv.SetSettingsFallback(cfg.Settings.Fallback)
	srv.SetBootstrap(cfg, bootstrapPassword != "")
	srv.SetMaskingClosed(cfg.Settings.MaskingClosed)
	// A stop ends the long flows (a live tail) at once; the other requests keep the grace period.
	srv.StopWith(ctx)
	if rs := restartOf(ctx); rs != nil && restartSupported {
		srv.SetRestart(rs.request)
	}
	reg := clusters.New(cfg.Clusters)
	defer reg.Close()
	reg.HoldReplays() // the replays of the simulated clusters start with the collection, not while the server is still being set up
	if err := reg.Open(ctx, cfg.Server.DataDir, clk, log); err != nil {
		return openFailure(cfg.Server.DataDir, err)
	}
	// The assistant reads for the alerts as it does for the panel: a diagnosis from its
	// diagnostic tools when an alert is confirmed, then its comment when it has a model,
	// both in assistant.language.
	cat := assistant.New(srv)
	if w := alerts.MailInClear(cfg.Alerts.Mail); w != "" {
		log.Warn(w)
	}
	engine := alerts.New(cfg.Alerts, st, clk, log)
	if cfg.Settings.Fallback != nil || cfg.Settings.FromYAML {
		engine.KeepRemoved() // the channels in force are not those of the settings: what waits for the others stays
	}
	engine.SetDiagnoser(cat.AlertDiagnoser(clk.Now).In(cfg.Assistant.Language))
	if writer := cat.AlertCommenter(cfg.Assistant, clk.Now, st.Audit); writer != nil {
		engine.SetCommenter(writer, cfg.Assistant.MaxAlertComments())
	}
	engine.SetTeams(cfg.Teams)
	envs := make(map[string]string, len(cfg.Clusters))
	for _, cl := range cfg.Clusters {
		envs[cl.ID] = cl.Environment
	}
	engine.SetEnvironments(envs)
	// The lines of the notifications of events are in the language of the diagnosis (there is no
	// other setting of language for what the alerts say).
	engine.SetLanguage(cfg.Assistant.Language)
	reg.SetAlerts(engine)
	reg.SetTeams(cfg.Teams)
	reg.SetMasking(cfg.Masking.Rules, masking.HashKey([]byte(cfg.Masking.HashKey)))
	reg.SetSaturation(cfg.Alerts.Saturation())
	reg.SetDiskTarget(cfg.Alerts)
	reg.SetAbandoned(cfg.Alerts.Abandoned())
	reg.SetProducerSilent(cfg.Alerts.ProducerSilent)
	reg.SetPartitioning(cfg.Alerts.Partitioning)
	reg.SetFutureAhead(cfg.Alerts.FutureTimestamp.Ahead())
	reg.SetProcedures(cfg.Alerts.Procedures)
	reg.SetCertificates(cfg.Alerts.Certificates)
	if err := reg.SetRules(cfg.Alerts.RuleSpecs()); err != nil {
		return err
	}
	reg.SetEventRules(st, cfg.Alerts.Events)
	// Without an export section there is no runner: nothing starts, nothing connects.
	sender, err := export.FromConfig(cfg.Export, reg, clk, log)
	if err != nil {
		return err
	}
	if sender != nil {
		feed := reg.EventFeed(st)
		sender.SetEvents(feed, feed)
		// Before the server takes any action: what happens from now on is sent.
		sender.PlaceEvents(ctx)
	}
	reg.SetExport(sender)
	// The settings that a save puts in force without a restart (teams, masking, thresholds of alerts).
	srv.SetHot(cfg, hotApplier(reg, engine, svc))
	reg.SetMetricsToken(cfg.Server.MetricsToken)
	clusters.Register(srv, reg)
	assistant.Register(srv, cat, cfg.Assistant)
	// The health of Koncierge: what the collection says of itself, sampled from memory, no call to a cluster.
	watch := selfwatch.New(clk, reg.SelfInputs)
	watch.SetStorage(selfwatch.StorageSource{DataDir: cfg.Server.DataDir, Storage: reg.SelfStorage})
	watch.SetRights(reg.RightsTargets)
	selfwatch.Register(srv, watch)
	// The diagnostic bundle, for the super administrators: values computed by the health of Koncierge and the configuration reduced by its list of
	// authorizations; it has neither a source of cluster nor the database.
	selfwatch.RegisterDiagnostic(srv, selfwatch.NewDiagnostic(watch, selfwatch.DiagnosticSource{Static: func() selfwatch.BundleInput {
		// The configuration in force at this moment: the hot sections (teams, masking, thresholds of the alerts) as the last saves put them,
		// with the version of each; not the one that was read at the start.
		live := *cfg
		settings := fmt.Sprintf("version %d, from %s", cfg.Settings.Applied, map[bool]string{true: "the file alone", false: "the settings of the database"}[cfg.Settings.Applied == 0 || cfg.Settings.FromYAML])
		if f, ok := srv.InForce(); ok {
			live = f.Config
			settings += hotVersions(f.Hot)
		}
		return selfwatch.BundleInput{
			Version: buildinfo.Version, GoVersion: runtime.Version(), OS: runtime.GOOS + "/" + runtime.GOARCH, AuthMode: cfg.Auth.Mode,
			Settings: settings,
			Rescue:   bootstrapPassword != "", Assistant: cfg.Assistant.Panel() || cfg.Assistant.MCP, Export: cfg.Export != nil,
			Config: config.ForBundle(live), Facts: reg.SelfFacts(),
		}
	}}, clk.Now))
	// What a stop cut between the journal and the relay is told before anything listens: a send made at once would be turned unknown.
	reg.RecoverSends(ctx)
	// Whatever ends serve ends the loops: a port already taken must not hang it.
	rctx, stopLoops := context.WithCancel(ctx)
	collectors := make(chan struct{})
	go func() {
		defer close(collectors)
		reg.Run(rctx)
	}()
	// The loops that read the registry or write the base are waited for before the deferred reg.Close and st.Close (last in, first out).
	var bg sync.WaitGroup
	bg.Go(func() { watch.Run(rctx) })
	bg.Go(func() { watch.RunRights(rctx) })
	bg.Go(func() { srv.RunHabits(rctx) })
	defer func() {
		stopLoops()
		<-collectors
		bg.Wait() // the janitor below is stopped by its own defer, which runs before this one
	}()

	if beforeListen != nil {
		beforeListen(ctx, st)
	}
	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      10 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	jctx, stopJanitor := context.WithCancel(ctx)
	defer stopJanitor()
	bg.Go(func() { svc.Janitor(jctx) })
	errc := make(chan error, 1)
	go func() {
		if tls {
			errc <- hs.ServeTLS(ln, cfg.Server.TLS.CertFile, cfg.Server.TLS.KeyFile)
		} else {
			errc <- hs.Serve(ln)
		}
	}()
	log.Info("listening", "addr", ln.Addr().String())
	if started != nil {
		started(ctx, st)
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	if err := hs.Shutdown(sctx); errors.Is(err, context.DeadlineExceeded) {
		// A request still running (a long answer of the assistant, a slow
		// download) is cut rather than failing the stop: the stores close
		// after it.
		log.Warn("requests still running at the end of the grace period: closed", "grace", shutdownGrace)
		hs.Close()
	} else if err != nil {
		return err
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// openNetworkRefusal is what serve and check say when auth.mode none listens outside this
// machine without auth.allow_unauthenticated_network.
func openNetworkRefusal(listen string) string {
	return fmt.Sprintf("auth.mode none listens on %s, outside this machine: everyone who reaches it would be an operator and could read the messages; "+
		"set auth.mode local or ldap, listen on 127.0.0.1, or set auth.allow_unauthenticated_network: true to accept it knowingly", listen)
}

// openNetworkWarning is what serve and check say when the key is set.
func openNetworkWarning(listen string) string {
	return fmt.Sprintf("auth.mode none listens on %s, outside this machine (auth.allow_unauthenticated_network is set): everyone who reaches it is an operator and can read the messages", listen)
}

func userCmd(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	sub, args := args[0], args[1:]
	// The account name may come before or after the flags.
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	fs, cfgPath := flags("user "+sub, stderr)
	role := fs.String("role", "", "reader, operator or none (user add, user role)")
	clusterRoles := fs.String("cluster", "", "id=role,id=role: roles on clusters (user add, user role)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if name == "" {
		name = fs.Arg(0)
	}
	switch sub {
	case "add", "role", "passwd", "revoke":
		if name == "" {
			fmt.Fprintf(stderr, "koncierge user %s: the account name is required\n", sub)
			return 2
		}
	case "list":
	default:
		fmt.Fprintf(stderr, "koncierge user: unknown command %q\n%s", sub, usage)
		return 2
	}
	global, validRole := auth.ParseRole(*role)
	switch {
	case sub == "add" && !validRole:
		fmt.Fprintln(stderr, "koncierge user add: -role reader, operator or none is required")
		return 2
	case sub == "role" && *role != "" && !validRole:
		fmt.Fprintln(stderr, "koncierge user role: -role is reader, operator or none")
		return 2
	case sub == "role" && *role == "" && *clusterRoles == "":
		fmt.Fprintln(stderr, "koncierge user role: -role or -cluster is required")
		return 2
	}
	// The clusters of -cluster may be in the settings of the database, not in the file.
	cfg, _, err := readMergedConfig(ctx, *cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "koncierge: invalid configuration: %v\n", err)
		return 1
	}
	st, err := store.Open(ctx, cfg.Server.DataDir, clock.Real{})
	if err != nil {
		fmt.Fprintf(stderr, "koncierge: %v\n", err)
		return 1
	}
	defer st.Close()
	var cmdErr error
	var onClusters map[string]string
	if sub == "add" || sub == "role" {
		onClusters, cmdErr = parseClusterRoles(*clusterRoles, cfg.Clusters, sub == "role")
	}
	if cmdErr == nil {
		switch sub {
		case "add":
			cmdErr = userAdd(ctx, st, name, global, onClusters, getenv, stdin, stderr)
		case "role":
			cmdErr = userRole(ctx, st, name, *role, onClusters, stdout)
		case "passwd":
			cmdErr = userPasswd(ctx, st, name, getenv, stdin, stderr)
		case "revoke":
			cmdErr = userRevoke(ctx, st, name, stdout)
		case "list":
			cmdErr = userList(ctx, st, stdout)
		}
	}
	if cmdErr != nil {
		fmt.Fprintf(stderr, "koncierge user %s: %v\n", sub, cmdErr)
		return 1
	}
	return 0
}

// readPassword takes the password from KONCIERGE_PASSWORD, else from the
// first line of stdin (prompting when it is a terminal).
func readPassword(getenv func(string) string, stdin io.Reader, stderr io.Writer) (string, error) {
	if p := getenv("KONCIERGE_PASSWORD"); p != "" {
		return p, nil
	}
	if f, ok := stdin.(*os.File); ok {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			fmt.Fprint(stderr, "Password (echoed): ")
		}
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	p := strings.TrimRight(line, "\r\n")
	if p == "" {
		return "", errors.New("no password: set KONCIERGE_PASSWORD or give it on stdin")
	}
	return p, nil
}

func hashedPassword(getenv func(string) string, stdin io.Reader, stderr io.Writer) (string, error) {
	p, err := readPassword(getenv, stdin, stderr)
	if err != nil {
		return "", err
	}
	if err := auth.ValidPassword(p); err != nil {
		return "", err
	}
	return auth.HashPassword(p)
}

func userAdd(ctx context.Context, st *store.Store, name string, role auth.Role, onClusters map[string]string, getenv func(string) string, stdin io.Reader, stderr io.Writer) error {
	if strings.TrimSpace(name) != name || name == "" || strings.ContainsAny(name, " /\\") {
		return fmt.Errorf("invalid account name %q", name)
	}
	if auth.ReservedName(name) {
		return fmt.Errorf("invalid account name %q: it is one that Koncierge writes in the audit trail for what it does by itself", name)
	}
	h, err := hashedPassword(getenv, stdin, stderr)
	if err != nil {
		return err
	}
	u := store.User{Name: name, Role: auth.RoleName(role), Source: auth.SourceLocal, Password: h}
	details := map[string]any{"role": u.Role}
	if len(onClusters) > 0 {
		u.Clusters, details["clusters"] = onClusters, onClusters
	}
	if err := st.CreateUser(ctx, u); err != nil {
		if errors.Is(err, store.ErrExists) {
			return fmt.Errorf("account %s %w", name, err)
		}
		return err
	}
	return st.Audit(ctx, "cli", "user.add", name, details)
}

// defaultRole, as the role on a cluster, takes its own role away there.
const defaultRole = "default"

// parseClusterRoles reads -cluster: id=role pairs, role being reader, operator
// or none (and default, when asked for) and id a cluster of the configuration.
// It gives cluster to the spelling of the role.
func parseClusterRoles(spec string, clusters []config.Cluster, withDefault bool) (map[string]string, error) {
	out := map[string]string{}
	if spec == "" {
		return out, nil
	}
	for _, pair := range strings.Split(spec, ",") {
		id, word, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok {
			return nil, fmt.Errorf("-cluster %q: expected id=role", pair)
		}
		if !slices.ContainsFunc(clusters, func(c config.Cluster) bool { return c.ID == id }) {
			return nil, fmt.Errorf("-cluster: %q is not a cluster of the configuration", id)
		}
		if _, ok := auth.ParseRole(word); !ok && !(withDefault && word == defaultRole) {
			want := "reader, operator or none"
			if withDefault {
				want = "reader, operator, none or default"
			}
			return nil, fmt.Errorf("-cluster %s=%s: expected %s", id, word, want)
		}
		if _, twice := out[id]; twice {
			return nil, fmt.Errorf("-cluster: %q given twice", id)
		}
		out[id] = word
	}
	return out, nil
}

// userRole changes the roles of a local account: its role on the clusters
// without one of their own (global, when not empty), and the roles that
// onClusters sets or, with default, takes away. A change ends its sessions; its
// personal tokens follow the roles it has when they are used.
func userRole(ctx context.Context, st *store.Store, name, global string, onClusters map[string]string, stdout io.Writer) error {
	u, err := st.User(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("account %s not found", name)
	} else if err != nil {
		return err
	}
	if u.Source != auth.SourceLocal {
		return fmt.Errorf("account %s is not a local account: its groups give it its roles at each login", name)
	}
	before, err := st.UserClusterRoles(ctx, name)
	if err != nil {
		return err
	}
	roles, role := maps.Clone(before), u.Role
	if global != "" {
		role = global
	}
	for id, word := range onClusters {
		if word == defaultRole {
			delete(roles, id)
		} else {
			roles[id] = word
		}
	}
	if err := st.UpdateUserRoles(ctx, name, role, roles); err != nil {
		return err
	}
	if role != u.Role || !maps.Equal(before, roles) {
		if err := st.DeleteUserSessions(ctx, name, ""); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "%s: %s", name, role)
	if len(roles) > 0 {
		fmt.Fprintf(stdout, ", %s", ownRoles(roles))
	}
	fmt.Fprintln(stdout)
	return st.Audit(ctx, "cli", "user.role", name, map[string]any{"role": role, "clusters": roles,
		"before": map[string]any{"role": u.Role, "clusters": before}})
}

// ownRoles writes the roles on the clusters that have their own, by cluster:
// banc=operator,demo=reader.
func ownRoles(onClusters map[string]string) string {
	pairs := make([]string, 0, len(onClusters))
	for _, id := range slices.Sorted(maps.Keys(onClusters)) {
		pairs = append(pairs, id+"="+onClusters[id])
	}
	return strings.Join(pairs, ",")
}

func userPasswd(ctx context.Context, st *store.Store, name string, getenv func(string) string, stdin io.Reader, stderr io.Writer) error {
	u, err := st.User(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("account %s not found", name)
	} else if err != nil {
		return err
	}
	if u.Source != auth.SourceLocal {
		return fmt.Errorf("account %s is not a local account", name)
	}
	h, err := hashedPassword(getenv, stdin, stderr)
	if err != nil {
		return err
	}
	// Whoever knew the old password is out, with the tokens it made.
	if err := st.ChangePassword(ctx, name, h, ""); err != nil {
		return err
	}
	return st.Audit(ctx, "cli", "user.passwd", name, nil)
}

// userRevoke ends the sessions and the personal tokens of an account at once.
// A directory account is asked about in the directory again at most once an
// hour; this does not wait for that.
// The account itself stays (a local one can still log in).
func userRevoke(ctx context.Context, st *store.Store, name string, stdout io.Writer) error {
	if _, err := st.User(ctx, name); errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("account %s not found", name)
	} else if err != nil {
		return err
	}
	if err := st.DeleteUserSessions(ctx, name, ""); err != nil {
		return err
	}
	if err := st.DeleteUserTokens(ctx, name); err != nil {
		return err
	}
	if err := st.Audit(ctx, "cli", "user.revoke", name, nil); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "sessions and personal tokens of %s revoked\n", name)
	return nil
}

func userList(ctx context.Context, st *store.Store, stdout io.Writer) error {
	users, err := st.Users(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tROLE\tSOURCE\tCREATED\tLAST LOGIN\tCLUSTERS")
	for _, u := range users {
		last := "never"
		if u.LastLoginMs != 0 {
			last = time.UnixMilli(u.LastLoginMs).UTC().Format(time.RFC3339)
		}
		// The roles of the clusters that have their own, if any.
		onClusters, err := st.UserClusterRoles(ctx, u.Name)
		if err != nil {
			return err
		}
		own := "-"
		if len(onClusters) > 0 {
			own = ownRoles(onClusters)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", u.Name, u.Role, u.Source, time.UnixMilli(u.CreatedMs).UTC().Format(time.RFC3339), last, own)
	}
	return tw.Flush()
}

// hotVersions words the version of each hot section that a save put in force since the start: "; in force since the start: alerts version 5
// (partial), teams version 3 (applied)"; empty when none was touched.
func hotVersions(hot map[string]api.HotSection) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(hot)) {
		parts = append(parts, fmt.Sprintf("%s version %d (%s)", k, hot[k].Version, hot[k].State))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; hot sections put in force since the start: " + strings.Join(parts, ", ")
}
