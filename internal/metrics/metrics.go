// Package metrics exposes Caravan's Prometheus metrics.
package metrics

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/CaravanOss/caravan/internal/version"
)

// Registry holds every Caravan metric. A dedicated registry keeps tests
// independent and avoids collisions with libraries that register globally.
var Registry = prometheus.NewRegistry()

var (
	syncs = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "caravan_sync_total",
		Help: "Syncs that finished, by application and result (succeeded or failed). Dry runs are not counted.",
	}, []string{"application", "result"})

	syncDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "caravan_sync_duration_seconds",
		Help:    "Duration of syncs, including the wait for the jobs to become healthy.",
		Buckets: []float64{1, 5, 15, 30, 60, 120, 300, 600, 1200},
	}, []string{"application"})

	refreshDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "caravan_refresh_duration_seconds",
		Help:    "Duration of a comparison of Git with Nomad.",
		Buckets: prometheus.DefBuckets,
	}, []string{"application"})

	refreshErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "caravan_refresh_errors_total",
		Help: "Comparisons that failed because Git or Nomad could not be read.",
	}, []string{"application"})

	notifications = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "caravan_notifications_total",
		Help: "Notifications and commit statuses sent, by kind and result (sent or failed).",
	}, []string{"kind", "result"})

	buildInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "caravan_build_info",
		Help: "Version of the Caravan agent.",
	}, []string{"version", "commit"})
)

func init() {
	Registry.MustRegister(syncs, syncDuration, refreshDuration, refreshErrors, notifications, buildInfo,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	buildInfo.WithLabelValues(version.Version, version.Commit).Set(1)
}

// SyncFinished records the outcome of a sync.
func SyncFinished(app string, ok bool, d time.Duration) {
	result := "succeeded"
	if !ok {
		result = "failed"
	}
	syncs.WithLabelValues(app, result).Inc()
	syncDuration.WithLabelValues(app).Observe(d.Seconds())
}

// RefreshFinished records a comparison of Git with Nomad.
func RefreshFinished(app string, ok bool, d time.Duration) {
	refreshDuration.WithLabelValues(app).Observe(d.Seconds())
	if !ok {
		refreshErrors.WithLabelValues(app).Inc()
	}
}

// NotificationSent records a delivery attempt.
func NotificationSent(kind string, ok bool) {
	result := "sent"
	if !ok {
		result = "failed"
	}
	notifications.WithLabelValues(kind, result).Inc()
}

// AppState is the state of an application, for the caravan_app_* gauges.
type AppState struct {
	Name, Project, Namespace string
	Sync, Health             string
	OutOfSync                int
}

var (
	appInfo = prometheus.NewDesc("caravan_app_info",
		"Always 1; the labels give the sync and health status of each application.",
		[]string{"application", "project", "namespace", "sync_status", "health_status"}, nil)
	appOutOfSync = prometheus.NewDesc("caravan_app_out_of_sync_resources",
		"Number of jobs of an application that differ from Git.",
		[]string{"application"}, nil)
	nomadUp = prometheus.NewDesc("caravan_nomad_up",
		"1 when the Nomad cluster answered the last check, 0 otherwise.", nil, nil)
)

// Source gives the live state collected at each scrape.
type Source interface {
	AppStates() []AppState
	NomadUp() bool
}

type collector struct{ src Source }

func (c collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- appInfo
	ch <- appOutOfSync
	ch <- nomadUp
}

func (c collector) Collect(ch chan<- prometheus.Metric) {
	for _, a := range c.src.AppStates() {
		ch <- prometheus.MustNewConstMetric(appInfo, prometheus.GaugeValue, 1, a.Name, a.Project, a.Namespace, a.Sync, a.Health)
		ch <- prometheus.MustNewConstMetric(appOutOfSync, prometheus.GaugeValue, float64(a.OutOfSync), a.Name)
	}
	up := 0.0
	if c.src.NomadUp() {
		up = 1
	}
	ch <- prometheus.MustNewConstMetric(nomadUp, prometheus.GaugeValue, up)
}

// Watch registers the live state source. Call it once.
func Watch(src Source) {
	Registry.MustRegister(collector{src})
}

// Handler serves the metrics in the Prometheus text format.
func Handler() http.Handler {
	return promhttp.HandlerFor(Registry, promhttp.HandlerOpts{})
}
