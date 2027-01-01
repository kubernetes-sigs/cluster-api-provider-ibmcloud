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
	"context"
	"errors"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// TestRegisterMetrics_Idempotent verifies that calling RegisterMetrics multiple
// times does not panic (the sync.Once guard prevents double-registration).
func TestRegisterMetrics_Idempotent(t *testing.T) {
	g := NewWithT(t)
	g.Expect(func() {
		RegisterMetrics()
		RegisterMetrics()
		RegisterMetrics()
	}).NotTo(Panic())
}

func TestObserveReconcile(t *testing.T) {
	g := NewWithT(t)
	const controller = "test-observe-reconcile"

	ObserveReconcile(controller, time.Now(), nil)
	ObserveReconcile(controller, time.Now(), errors.New("boom"))
	ObserveReconcile(controller, time.Now(), errors.New("boom"))

	g.Expect(testutil.ToFloat64(reconcileTotal.WithLabelValues(controller, "success"))).To(Equal(1.0))
	g.Expect(testutil.ToFloat64(reconcileTotal.WithLabelValues(controller, "error"))).To(Equal(2.0))
	g.Expect(testutil.CollectAndCount(reconcileDuration)).To(BeNumerically(">=", 1))
}

func TestRecordRequeue(t *testing.T) {
	g := NewWithT(t)
	const controller = "test-record-requeue"

	RecordRequeue(controller, "some_reason")
	RecordRequeue(controller, "some_reason")

	g.Expect(testutil.ToFloat64(requeueTotal.WithLabelValues(controller, "some_reason"))).To(Equal(2.0))
}

func TestSetAndDeleteMachineState(t *testing.T) {
	g := NewWithT(t)
	const ns, name = "test-ns", "test-state-machine"

	SetMachineState(ns, name, "BUILD")
	g.Expect(testutil.ToFloat64(machineState.WithLabelValues(ns, name, "BUILD"))).To(Equal(1.0))

	// Moving to a new state must drop the previous series so only one is ever set.
	SetMachineState(ns, name, "ACTIVE")
	g.Expect(testutil.ToFloat64(machineState.WithLabelValues(ns, name, "ACTIVE"))).To(Equal(1.0))
	g.Expect(machineState.DeleteLabelValues(ns, name, "BUILD")).To(BeFalse())

	DeleteMachineState(ns, name)
	g.Expect(machineState.DeleteLabelValues(ns, name, "ACTIVE")).To(BeFalse())
}

func TestSetAndDeleteImageState(t *testing.T) {
	g := NewWithT(t)
	const ns, name = "test-ns", "test-state-image"

	SetImageState(ns, name, "queued")
	g.Expect(testutil.ToFloat64(imageState.WithLabelValues(ns, name, "queued"))).To(Equal(1.0))

	// Moving to a new state must drop the previous series so only one is ever set.
	SetImageState(ns, name, "ACTIVE")
	g.Expect(testutil.ToFloat64(imageState.WithLabelValues(ns, name, "ACTIVE"))).To(Equal(1.0))
	g.Expect(imageState.DeleteLabelValues(ns, name, "queued")).To(BeFalse())

	DeleteImageState(ns, name)
	g.Expect(imageState.DeleteLabelValues(ns, name, "ACTIVE")).To(BeFalse())
}

func TestRecordImageImport(t *testing.T) {
	g := NewWithT(t)

	before := testutil.ToFloat64(imageImportTotal.WithLabelValues("completed"))
	RecordImageImport("completed")
	g.Expect(testutil.ToFloat64(imageImportTotal.WithLabelValues("completed"))).To(Equal(before + 1))
}

func TestSetAndDeleteClusterReady(t *testing.T) {
	g := NewWithT(t)
	const ns, name = "test-ns", "test-ready-cluster"

	SetClusterReady(ns, name, false)
	g.Expect(testutil.ToFloat64(clusterReady.WithLabelValues(ns, name))).To(Equal(0.0))

	SetClusterReady(ns, name, true)
	g.Expect(testutil.ToFloat64(clusterReady.WithLabelValues(ns, name))).To(Equal(1.0))

	DeleteClusterReady(ns, name)
	g.Expect(clusterReady.DeleteLabelValues(ns, name)).To(BeFalse())
}

func TestObserveAPICall(t *testing.T) {
	g := NewWithT(t)
	const service, operation = "test-service", "TestOperation"

	ObserveAPICall(service, operation, time.Now(), nil)
	ObserveAPICall(service, operation, time.Now(), errors.New("boom"))

	g.Expect(testutil.ToFloat64(ibmcloudAPICallTotal.WithLabelValues(service, operation, "success"))).To(Equal(1.0))
	g.Expect(testutil.ToFloat64(ibmcloudAPICallTotal.WithLabelValues(service, operation, "error"))).To(Equal(1.0))
	g.Expect(testutil.CollectAndCount(ibmcloudAPICallDuration)).To(BeNumerically(">=", 1))
}

func TestStartAPICall(t *testing.T) {
	g := NewWithT(t)
	const service, operation = "test-start-api-call", "TestOp"

	endOK := StartAPICall(context.Background(), service, operation)
	endOK(nil)
	endErr := StartAPICall(context.Background(), service, operation)
	endErr(errors.New("boom"))

	g.Expect(testutil.ToFloat64(ibmcloudAPICallTotal.WithLabelValues(service, operation, "success"))).To(Equal(1.0))
	g.Expect(testutil.ToFloat64(ibmcloudAPICallTotal.WithLabelValues(service, operation, "error"))).To(Equal(1.0))
}

func TestRecordCache(t *testing.T) {
	g := NewWithT(t)
	const cache = "test-cache"

	RecordCacheHit(cache)
	RecordCacheHit(cache)
	RecordCacheMiss(cache)

	g.Expect(testutil.ToFloat64(cacheHitsTotal.WithLabelValues(cache))).To(Equal(2.0))
	g.Expect(testutil.ToFloat64(cacheMissesTotal.WithLabelValues(cache))).To(Equal(1.0))
}

func TestResultFor(t *testing.T) {
	g := NewWithT(t)
	g.Expect(resultFor(nil)).To(Equal("success"))
	g.Expect(resultFor(errors.New("boom"))).To(Equal("error"))
}
