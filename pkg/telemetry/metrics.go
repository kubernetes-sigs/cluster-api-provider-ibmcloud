/*
Copyright 2026 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package telemetry

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
)

// Metric namespace used for all PowerVS metrics.
const namespace = "capi_ibmcloud_powervs"

const (
	controllerLabel = "controller"
	resultLabel     = "result"
	namespaceLabel  = "namespace"
	nameLabel       = "name"
	stateLabel      = "state"
)

// Reconcile metrics track the overall reconcile loop invocations, latencies, and requeues.

var reconcileTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "reconcile_total",
		Help:      "Total number of reconcile invocations per PowerVS controller, labelled by result (success/error).",
	},
	[]string{controllerLabel, resultLabel},
)

var reconcileDuration = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "reconcile_duration_seconds",
		Help:      "Wall-clock duration of a PowerVS reconcile cycle in seconds.",
		Buckets:   prometheus.DefBuckets,
	},
	[]string{controllerLabel},
)

var requeueTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "requeue_total",
		Help:      "Total number of early-exit requeue events per controller, labelled by reason.",
	},
	[]string{controllerLabel, "reason"},
)

// machineState is the resource state gauge for IBMPowerVSMachine.

var machineState = prometheus.NewGaugeVec(
	prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "machine_state",
		Help:      "1 if an IBMPowerVSMachine is in the given PowerVS instance state (BUILD/ACTIVE/ERROR/SHUTOFF), 0 otherwise.",
	},
	[]string{namespaceLabel, nameLabel, stateLabel},
)

// imageState is the resource state gauge for IBMPowerVSImage.

var imageState = prometheus.NewGaugeVec(
	prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "image_state",
		Help:      "1 if an IBMPowerVSImage is in the given image state, 0 otherwise.",
	},
	[]string{namespaceLabel, nameLabel, stateLabel},
)

var imageImportTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "image_import_total",
		Help:      "Total number of IBMPowerVSImage import jobs that reached a terminal state, labelled by result (completed/failed).",
	},
	[]string{resultLabel},
)

// clusterReady is the readiness gauge for IBMPowerVSCluster.

var clusterReady = prometheus.NewGaugeVec(
	prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "cluster_ready",
		Help:      "1 if the IBMPowerVSCluster infrastructure is fully provisioned, 0 otherwise.",
	},
	[]string{namespaceLabel, nameLabel},
)

// IBM Cloud API call metrics record latencies and counts for client operations.

var ibmcloudAPICallTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "ibmcloud_api_call_total",
		Help:      "Total number of IBM Cloud API calls, labelled by service, operation, and result (success/error).",
	},
	[]string{"service", "operation", resultLabel},
)

var ibmcloudAPICallDuration = prometheus.NewHistogramVec(
	prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "ibmcloud_api_call_duration_seconds",
		Help:      "Latency of IBM Cloud API calls in seconds, labelled by service and operation.",
		Buckets:   []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30},
	},
	[]string{"service", "operation"},
)

// Cache metrics count hit/miss operations on in-memory caches.

var cacheHitsTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "cache_hits_total",
		Help:      "Total number of in-memory cache hits that avoided an IBM Cloud API call.",
	},
	[]string{"cache"},
)

var cacheMissesTotal = prometheus.NewCounterVec(
	prometheus.CounterOpts{
		Namespace: namespace,
		Name:      "cache_misses_total",
		Help:      "Total number of in-memory cache misses that triggered an IBM Cloud API call.",
	},
	[]string{"cache"},
)

// Metric registration.

var registerOnce sync.Once

func init() {
	RegisterMetrics()
}

// RegisterMetrics registers all PowerVS Prometheus metrics with the
// controller-runtime metrics registry. It is safe to call multiple times;
// subsequent calls are no-ops (guarded by sync.Once).
//
// Metrics are registered against controller-runtime's metrics.Registry (not
// prometheus.DefaultRegisterer) so they are served on the /metrics endpoint
// managed by the controller-runtime manager.
func RegisterMetrics() {
	registerOnce.Do(func() {
		ctrlmetrics.Registry.MustRegister(
			reconcileTotal,
			reconcileDuration,
			requeueTotal,
			machineState,
			imageState,
			imageImportTotal,
			clusterReady,
			ibmcloudAPICallTotal,
			ibmcloudAPICallDuration,
			cacheHitsTotal,
			cacheMissesTotal,
		)
	})
}

// Recording helpers.

// ObserveReconcile records the duration and result of a reconcile cycle that started at start.
func ObserveReconcile(controller string, start time.Time, err error) {
	reconcileDuration.WithLabelValues(controller).Observe(time.Since(start).Seconds())
	reconcileTotal.WithLabelValues(controller, resultFor(err)).Inc()
}

// RecordRequeue increments the requeue counter for the given controller and reason.
func RecordRequeue(controller, reason string) {
	requeueTotal.WithLabelValues(controller, reason).Inc()
}

// SetMachineState marks state as the current state of the given IBMPowerVSMachine,
// removing any previously recorded state series for that machine.
func SetMachineState(ns, name, state string) {
	machineState.DeletePartialMatch(prometheus.Labels{namespaceLabel: ns, nameLabel: name})
	machineState.WithLabelValues(ns, name, state).Set(1)
}

// DeleteMachineState removes all state series for the given IBMPowerVSMachine.
func DeleteMachineState(ns, name string) {
	machineState.DeletePartialMatch(prometheus.Labels{namespaceLabel: ns, nameLabel: name})
}

// SetImageState marks state as the current state of the given IBMPowerVSImage,
// removing any previously recorded state series for that image.
func SetImageState(ns, name, state string) {
	imageState.DeletePartialMatch(prometheus.Labels{namespaceLabel: ns, nameLabel: name})
	imageState.WithLabelValues(ns, name, state).Set(1)
}

// DeleteImageState removes all state series for the given IBMPowerVSImage.
func DeleteImageState(ns, name string) {
	imageState.DeletePartialMatch(prometheus.Labels{namespaceLabel: ns, nameLabel: name})
}

// RecordImageImport increments the image import counter for the given terminal result
// ("completed" or "failed").
func RecordImageImport(result string) {
	imageImportTotal.WithLabelValues(result).Inc()
}

// SetClusterReady records whether the given IBMPowerVSCluster is fully provisioned.
func SetClusterReady(ns, name string, ready bool) {
	v := 0.0
	if ready {
		v = 1.0
	}
	clusterReady.WithLabelValues(ns, name).Set(v)
}

// DeleteClusterReady removes the readiness series for the given IBMPowerVSCluster.
func DeleteClusterReady(ns, name string) {
	clusterReady.DeleteLabelValues(ns, name)
}

// ObserveAPICall records the latency and result of an IBM Cloud API call that started at start.
func ObserveAPICall(service, operation string, start time.Time, err error) {
	ibmcloudAPICallDuration.WithLabelValues(service, operation).Observe(time.Since(start).Seconds())
	ibmcloudAPICallTotal.WithLabelValues(service, operation, resultFor(err)).Inc()
}

// RecordCacheHit increments the hit counter for the named cache.
func RecordCacheHit(cache string) {
	cacheHitsTotal.WithLabelValues(cache).Inc()
}

// RecordCacheMiss increments the miss counter for the named cache.
func RecordCacheMiss(cache string) {
	cacheMissesTotal.WithLabelValues(cache).Inc()
}

// resultFor returns "success" when err is nil, "error" otherwise.
func resultFor(err error) string {
	if err == nil {
		return "success"
	}
	return "error"
}
