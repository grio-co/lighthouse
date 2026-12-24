package cmd

import (
	"errors"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/grio-co/lighthouse/v2/internal/actions"
	"github.com/grio-co/lighthouse/v2/internal/flags"
	"github.com/grio-co/lighthouse/v2/internal/meta"
	"github.com/grio-co/lighthouse/v2/pkg/api"
	apiMetrics "github.com/grio-co/lighthouse/v2/pkg/api/metrics"
	"github.com/grio-co/lighthouse/v2/pkg/api/rest"
	"github.com/grio-co/lighthouse/v2/pkg/api/store"
	"github.com/grio-co/lighthouse/v2/pkg/api/update"
	"github.com/grio-co/lighthouse/v2/pkg/config"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	"github.com/grio-co/lighthouse/v2/pkg/filters"
	"github.com/grio-co/lighthouse/v2/pkg/hostenv"
	"github.com/grio-co/lighthouse/v2/pkg/metrics"
	"github.com/grio-co/lighthouse/v2/pkg/notifications"
	t "github.com/grio-co/lighthouse/v2/pkg/types"
	"github.com/grio-co/lighthouse/v2/pkg/window"
	"github.com/robfig/cron"
	log "github.com/sirupsen/logrus"

	"github.com/spf13/cobra"
)

var (
	client            container.Client
	scheduleSpec      string
	cleanup           bool
	noRestart         bool
	noPull            bool
	monitorOnly       bool
	enableLabel       bool
	disableContainers []string
	notifier          t.Notifier
	timeout           time.Duration
	lifecycleHooks    bool
	rollingRestart    bool
	scope             string
	labelPrecedence   bool
	healthGated       bool
	healthTimeout     time.Duration
	sessionStore      *store.Store
	settingsStore     *config.Store
	updateWindow      window.Windows
)

var rootCmd = NewRootCommand()

// NewRootCommand creates the root command for lighthouse
func NewRootCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "lighthouse",
		Short: "Automatically updates running Docker containers",
		Long: `
	Lighthouse automatically updates running Docker containers whenever a new image is released.
	Lighthouse is a maintained fork of containrrr/watchtower.
	More information available at https://github.com/grio-co/lighthouse/.
	`,
		Version: meta.Version,
		Run:     Run,
		PreRun:  PreRun,
		Args:    cobra.ArbitraryArgs,
	}
}

func init() {
	flags.SetDefaults()
	flags.RegisterDockerFlags(rootCmd)
	flags.RegisterSystemFlags(rootCmd)
	flags.RegisterNotificationFlags(rootCmd)
}

// Execute the root func and exit in case of errors
func Execute() {
	rootCmd.AddCommand(notifyUpgradeCommand)
	rootCmd.AddCommand(proxmoxCommand)
	rootCmd.AddCommand(agentCommand)
	rootCmd.AddCommand(providersCommand)
	if err := rootCmd.Execute(); err != nil {
		log.Fatal(err)
	}
}

// PreRun is a lifecycle hook that runs before the command is executed.
func PreRun(cmd *cobra.Command, _ []string) {
	f := cmd.PersistentFlags()
	flags.ProcessFlagAliases(f)
	if err := flags.SetupLogging(f); err != nil {
		log.Fatalf("Failed to initialize logging: %s", err.Error())
	}

	scheduleSpec, _ = f.GetString("schedule")

	flags.GetSecretsFromFiles(cmd)
	cleanup, noRestart, monitorOnly, timeout = flags.ReadFlags(cmd)

	if timeout < 0 {
		log.Fatal("Please specify a positive value for timeout value.")
	}

	enableLabel, _ = f.GetBool("label-enable")
	disableContainers, _ = f.GetStringSlice("disable-containers")
	lifecycleHooks, _ = f.GetBool("enable-lifecycle-hooks")
	rollingRestart, _ = f.GetBool("rolling-restart")
	scope, _ = f.GetString("scope")
	labelPrecedence, _ = f.GetBool("label-take-precedence")
	healthGated, _ = f.GetBool("health-gated")
	healthTimeout, _ = f.GetDuration("health-timeout")

	windowText, _ := f.GetString("update-window")
	var windowErr error
	if updateWindow, windowErr = window.Parse(windowText); windowErr != nil {
		log.Fatal(windowErr)
	}

	if scope != "" {
		log.Debugf(`Using scope %q`, scope)
	}

	// configure environment vars for client
	err := flags.EnvConfig(cmd)
	if err != nil {
		log.Fatal(err)
	}

	noPull, _ = f.GetBool("no-pull")
	includeStopped, _ := f.GetBool("include-stopped")
	includeRestarting, _ := f.GetBool("include-restarting")
	reviveStopped, _ := f.GetBool("revive-stopped")
	removeVolumes, _ := f.GetBool("remove-volumes")
	warnOnHeadPullFailed, _ := f.GetString("warn-on-head-failure")

	if monitorOnly && noPull {
		log.Warn("Using `WATCHTOWER_NO_PULL` and `WATCHTOWER_MONITOR_ONLY` simultaneously might lead to no action being taken at all. If this is intentional, you may safely ignore this message.")
	}

	client = container.NewClient(container.ClientOptions{
		IncludeStopped:    includeStopped,
		ReviveStopped:     reviveStopped,
		RemoveVolumes:     removeVolumes,
		IncludeRestarting: includeRestarting,
		WarnOnHeadFailed:  container.WarningStrategy(warnOnHeadPullFailed),
	})

	notifier = notifications.NewNotifier(cmd)
	if dry, _ := f.GetBool("dry-run"); !dry {
		// A dry run is for whoever started it, so it notifies nobody.
		notifier.AddLogHook()
	}
}

// prepareSubcommand does for a subcommand what PreRun does for the root command
// before it starts: logging, secrets read from files, and the Docker connection.
// Cobra doesn't run the PreRun of a parent.
func prepareSubcommand(cmd *cobra.Command) error {
	root := cmd.Root()
	flags.ProcessFlagAliases(root.PersistentFlags())
	if err := flags.SetupLogging(root.PersistentFlags()); err != nil {
		return err
	}
	flags.GetSecretsFromFiles(root)
	return flags.EnvConfig(root)
}

// Run is the main execution flow of the command
func Run(c *cobra.Command, names []string) {
	filter, filterDesc := filters.BuildFilter(names, disableContainers, enableLabel, scope)
	runOnce, _ := c.PersistentFlags().GetBool("run-once")
	enableUpdateAPI, _ := c.PersistentFlags().GetBool("http-api-update")
	enableMetricsAPI, _ := c.PersistentFlags().GetBool("http-api-metrics")
	unblockHTTPAPI, _ := c.PersistentFlags().GetBool("http-api-periodic-polls")
	apiToken, _ := c.PersistentFlags().GetString("http-api-token")
	healthCheck, _ := c.PersistentFlags().GetBool("health-check")

	if healthCheck {
		// health check should not have pid 1
		if os.Getpid() == 1 {
			time.Sleep(1 * time.Second)
			log.Fatal("The health check flag should never be passed to the main lighthouse container process")
		}
		os.Exit(0)
	}

	if rollingRestart && monitorOnly {
		log.Fatal("Rolling restarts is not compatible with the global monitor only flag")
	}

	awaitDockerClient()

	// Records recent scan sessions for the web UI / history API.
	sessionStore = store.New(50)

	// Runtime-adjustable settings (editable via the web console), seeded from the
	// startup flags and optionally persisted to --config-file.
	configFile, _ := c.PersistentFlags().GetString("config-file")
	var cfgErr error
	settingsStore, cfgErr = config.NewStore(configFile, config.Settings{
		Cleanup:              cleanup,
		NoRestart:            noRestart,
		MonitorOnly:          monitorOnly,
		NoPull:               noPull,
		LifecycleHooks:       lifecycleHooks,
		RollingRestart:       rollingRestart,
		HealthGated:          healthGated,
		HealthTimeoutSeconds: int(healthTimeout.Seconds()),
	})
	if cfgErr != nil {
		log.Fatalf("Failed to load config file %q: %v", configFile, cfgErr)
	}

	if dry, _ := c.PersistentFlags().GetBool("dry-run"); dry {
		if err := dryRun(os.Stdout, client, currentUpdateParams(filter), updateWindow); err != nil {
			logNotifyExit(err)
		}
		os.Exit(0)
	}

	if err := actions.CheckForSanity(client, filter, rollingRestart); err != nil {
		logNotifyExit(err)
	}

	// Only one instance of a scope is left once the excess ones are stopped, so
	// recovery comes after that.
	recoverInterrupted := func() {
		if settingsStore.Get().MonitorOnly {
			return
		}
		actions.RecoverInterrupted(client, filter, scope, hostenv.InDockerContainer())
	}

	if runOnce {
		recoverInterrupted()
		writeStartupMessage(c, time.Time{}, filterDesc)
		metric := runUpdatesWithNotifications(filter, store.TriggerStartup)
		notifier.Close()
		if metric == nil {
			os.Exit(1)
		}
		os.Exit(0)
		return
	}

	if err := actions.CheckForMultipleWatchtowerInstances(client, cleanup, scope); err != nil {
		logNotifyExit(err)
	}
	recoverInterrupted()

	// The lock is shared between the scheduler and the HTTP API. It only allows one update to run at a time.
	updateLock := make(chan bool, 1)
	updateLock <- true

	enableWeb, _ := c.PersistentFlags().GetBool("web")
	webAddress, _ := c.PersistentFlags().GetString("web-address")
	sessionSecret, _ := c.PersistentFlags().GetString("session-secret")

	httpAPI := api.New(apiToken)
	if webAddress != "" {
		httpAPI.Address = webAddress
	}
	httpAPI.TLSCert, _ = c.PersistentFlags().GetString("tls-cert")
	httpAPI.TLSKey, _ = c.PersistentFlags().GetString("tls-key")

	// triggerUpdate runs an update for the given images (empty = all watched
	// containers). Shared by the legacy /v1/update endpoint and the web UI's
	// scan actions; the caller is responsible for holding the update lock.
	triggerUpdate := func(images []string) {
		metric := runUpdatesWithNotifications(filters.FilterByImage(images, filter), store.TriggerAPI)
		metrics.RegisterScan(metric)
	}

	if enableUpdateAPI {
		updateHandler := update.New(triggerUpdate, updateLock)
		httpAPI.RegisterFunc(updateHandler.Path, updateHandler.Handle)
		// If polling isn't enabled the scheduler is never started, and
		// we need to trigger the startup messages manually.
		if !unblockHTTPAPI && !enableWeb {
			writeStartupMessage(c, time.Time{}, filterDesc)
		}
	}

	if enableMetricsAPI {
		metricsHandler := apiMetrics.New()
		httpAPI.RegisterHandler(metricsHandler.Path, metricsHandler.Handle)
	}

	if enableWeb {
		hub := rest.NewHub()
		log.AddHook(hub)
		if err := httpAPI.EnableWeb(rest.Deps{
			Version:  meta.Version,
			Client:   client,
			Store:    sessionStore,
			Filter:   filter,
			Trigger:  triggerUpdate,
			Lock:     updateLock,
			Config:   buildConfigInfo(filterDesc),
			Settings: settingsStore,
			Hub:      hub,
		}, sessionSecret, httpAPI.TLSEnabled()); err != nil {
			log.Errorf("Failed to enable web UI: %v", err)
		}
	}

	// Block on the HTTP server only when it is the sole long-running task
	// (update API enabled, no periodic polls, and no web UI keeping the
	// scheduler alive).
	blockOnAPI := enableUpdateAPI && !unblockHTTPAPI && !enableWeb
	if err := httpAPI.Start(blockOnAPI); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("failed to start API", err)
	}

	if err := runUpgradesOnSchedule(c, filter, filterDesc, updateLock); err != nil {
		log.Error(err)
	}

	os.Exit(1)
}

func logNotifyExit(err error) {
	log.Error(err)
	notifier.Close()
	os.Exit(1)
}

func awaitDockerClient() {
	log.Debug("Sleeping for a second to ensure the docker api client has been properly initialized.")
	time.Sleep(1 * time.Second)
}

func formatDuration(d time.Duration) string {
	sb := strings.Builder{}

	hours := int64(d.Hours())
	minutes := int64(math.Mod(d.Minutes(), 60))
	seconds := int64(math.Mod(d.Seconds(), 60))

	if hours == 1 {
		sb.WriteString("1 hour")
	} else if hours != 0 {
		sb.WriteString(strconv.FormatInt(hours, 10))
		sb.WriteString(" hours")
	}

	if hours != 0 && (seconds != 0 || minutes != 0) {
		sb.WriteString(", ")
	}

	if minutes == 1 {
		sb.WriteString("1 minute")
	} else if minutes != 0 {
		sb.WriteString(strconv.FormatInt(minutes, 10))
		sb.WriteString(" minutes")
	}

	if minutes != 0 && (seconds != 0) {
		sb.WriteString(", ")
	}

	if seconds == 1 {
		sb.WriteString("1 second")
	} else if seconds != 0 || (hours == 0 && minutes == 0) {
		sb.WriteString(strconv.FormatInt(seconds, 10))
		sb.WriteString(" seconds")
	}

	return sb.String()
}

func writeStartupMessage(c *cobra.Command, sched time.Time, filtering string) {
	noStartupMessage, _ := c.PersistentFlags().GetBool("no-startup-message")
	enableUpdateAPI, _ := c.PersistentFlags().GetBool("http-api-update")

	var startupLog *log.Entry
	if noStartupMessage {
		startupLog = notifications.LocalLog
	} else {
		startupLog = log.NewEntry(log.StandardLogger())
		// Batch up startup messages to send them as a single notification
		notifier.StartNotification()
	}

	startupLog.Info("Lighthouse ", meta.Version)

	notifierNames := notifier.GetNames()
	if len(notifierNames) > 0 {
		startupLog.Info("Using notifications: " + strings.Join(notifierNames, ", "))
	} else {
		startupLog.Info("Using no notifications")
	}

	startupLog.Info(filtering)
	if !updateWindow.Always() {
		startupLog.Infof("Only installing updates during %q (now %s)", updateWindow, time.Now().Format("Mon 15:04 MST"))
	}

	if !sched.IsZero() {
		until := formatDuration(time.Until(sched))
		startupLog.Info("Scheduling first run: " + sched.Format("2006-01-02 15:04:05 -0700 MST"))
		startupLog.Info("Note that the first check will be performed in " + until)
	} else if runOnce, _ := c.PersistentFlags().GetBool("run-once"); runOnce {
		startupLog.Info("Running a one time update.")
	} else {
		startupLog.Info("Periodic runs are not enabled.")
	}

	if enableUpdateAPI {
		// TODO: make listen port configurable
		startupLog.Info("The HTTP API is enabled at :8080.")
	}

	if !noStartupMessage {
		// Send the queued up startup messages, not including the trace warning below (to make sure it's noticed)
		notifier.SendNotification(nil)
	}

	if log.IsLevelEnabled(log.TraceLevel) {
		startupLog.Warn("Trace level enabled: log will include sensitive information as credentials and tokens")
	}
}

func runUpgradesOnSchedule(c *cobra.Command, filter t.Filter, filtering string, lock chan bool) error {
	if lock == nil {
		lock = make(chan bool, 1)
		lock <- true
	}

	scheduler := cron.New()
	err := scheduler.AddFunc(
		scheduleSpec,
		func() {
			select {
			case v := <-lock:
				defer func() { lock <- v }()
				metric := runUpdatesWithNotifications(filter, store.TriggerSchedule)
				metrics.RegisterScan(metric)
			default:
				// Update was skipped
				metrics.RegisterScan(nil)
				log.Debug("Skipped another update already running.")
			}

			nextRuns := scheduler.Entries()
			if len(nextRuns) > 0 {
				log.Debug("Scheduled next run: " + nextRuns[0].Next.String())
			}
		})

	if err != nil {
		return err
	}

	schedule := scheduler.Entries()[0].Schedule
	writeStartupMessage(c, schedule.Next(time.Now()), filtering)
	warnIfNeverInWindow(updateWindow, schedule)

	scheduler.Start()

	// Graceful shut-down on SIGINT/SIGTERM
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	signal.Notify(interrupt, syscall.SIGTERM)

	<-interrupt
	scheduler.Stop()
	log.Info("Waiting for running update to be finished...")
	<-lock
	return nil
}

// currentUpdateParams returns the settings for an update that starts now.
func currentUpdateParams(filter t.Filter) t.UpdateParams {
	// Behavior toggles come from the runtime settings store (web-console editable),
	// falling back to the startup flag values if the store isn't initialized.
	s := config.Settings{
		Cleanup:              cleanup,
		NoRestart:            noRestart,
		MonitorOnly:          monitorOnly,
		NoPull:               noPull,
		LifecycleHooks:       lifecycleHooks,
		RollingRestart:       rollingRestart,
		HealthGated:          healthGated,
		HealthTimeoutSeconds: int(healthTimeout.Seconds()),
	}
	if settingsStore != nil {
		s = settingsStore.Get()
	}
	return t.UpdateParams{
		Filter:          filter,
		Cleanup:         s.Cleanup,
		NoRestart:       s.NoRestart,
		Timeout:         timeout,
		MonitorOnly:     s.MonitorOnly,
		LifecycleHooks:  s.LifecycleHooks,
		RollingRestart:  s.RollingRestart,
		LabelPrecedence: labelPrecedence,
		NoPull:          s.NoPull,
		HealthGated:     s.HealthGated,
		HealthTimeout:   time.Duration(s.HealthTimeoutSeconds) * time.Second,
	}
}

// runUpdatesWithNotifications runs one check. It returns nil if there is no
// result, because the containers couldn't be listed.
func runUpdatesWithNotifications(filter t.Filter, trigger string) *metrics.Metric {
	notifier.StartNotification()
	updateParams := currentUpdateParams(filter)
	start := time.Now()
	if reason := updateWindow.Closed(start); reason != "" {
		notifications.LocalLog.Infof("Only checking for updates: %s.", reason)
		updateParams.Held = true
	}
	result, err := actions.Update(client, updateParams)
	if err != nil {
		log.Error(err)
	}
	if sessionStore != nil {
		sessionStore.Record(result, start, time.Since(start), trigger)
	}
	notifier.SendNotification(result)
	if result == nil {
		return nil
	}
	metricResults := metrics.NewMetric(result)
	// The metric counts updates that were only found as updated, to stay
	// compatible with Watchtower. The log says what happened.
	notifications.LocalLog.WithFields(log.Fields{
		"Scanned":   metricResults.Scanned,
		"Updated":   len(result.Updated()),
		"Available": len(result.Stale()),
		"Failed":    metricResults.Failed,
	}).Info("Session done")
	return metricResults
}

// warnIfNeverInWindow warns when the schedule and the update window don't meet,
// because then nothing is ever updated.
func warnIfNeverInWindow(w window.Windows, s cron.Schedule) {
	if !w.Reaches(s, time.Now()) {
		log.Warnf("No scheduled run starts inside the update window %q, so nothing will be updated. Change --schedule or --interval.", w)
	}
}

// buildConfigInfo returns a redacted, read-only snapshot of the running
// configuration for the web UI / config API. It intentionally contains no
// secrets (API token, notification URLs/passwords).
func buildConfigInfo(filtering string) rest.ConfigInfo {
	return rest.ConfigInfo{
		Schedule:       scheduleSpec,
		UpdateWindow:   updateWindow.String(),
		Filtering:      filtering,
		Cleanup:        cleanup,
		NoRestart:      noRestart,
		NoPull:         noPull,
		MonitorOnly:    monitorOnly,
		LabelEnable:    enableLabel,
		RollingRestart: rollingRestart,
		LifecycleHooks: lifecycleHooks,
		HealthGated:    healthGated,
		HealthTimeout:  healthTimeout.String(),
		Scope:          scope,
		Notifiers:      notifier.GetNames(),
	}
}
