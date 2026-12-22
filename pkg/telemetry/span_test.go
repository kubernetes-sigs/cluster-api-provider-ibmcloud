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
	"fmt"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// setupSpanRecorder creates an in-process span recorder, installs it as the
// global OTel provider, and returns the recorder plus a cleanup function that
// restores the previous global provider.
func setupSpanRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() {
		otel.SetTracerProvider(prev)
	})
	return rec
}

// TestStartAPICall_Span verifies that StartAPICall emits a child span named
// after the service and operation, and marks it as an error when end gets one.
func TestStartAPICall_Span(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	StartAPICall(context.Background(), "powervs", "ListInstances")(nil)
	StartAPICall(context.Background(), "powervs", "CreateInstance")(errors.New("boom"))

	spans := rec.Ended()
	g.Expect(spans).To(HaveLen(2))

	g.Expect(spans[0].Name()).To(Equal("ibmcloud.powervs.ListInstances"))
	g.Expect(spans[0].Status().Code).To(Equal(codes.Unset))
	g.Expect(spans[0].Attributes()).To(ContainElement(attribute.String("ibmcloud.operation", "ListInstances")))

	g.Expect(spans[1].Name()).To(Equal("ibmcloud.powervs.CreateInstance"))
	g.Expect(spans[1].Status().Code).To(Equal(codes.Error))
}

// TestStartSpanWithLogger_ReturnsCompositeLogger verifies that a log.Info call
// on the returned logger is forwarded to the span as an event.
func TestStartSpanWithLogger_ReturnsCompositeLogger(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	ctx := context.Background()
	// Inject a discard logger so ctrl.LoggerFrom doesn't panic.
	ctx = logr.NewContext(ctx, logr.Discard())

	_, log, done := StartSpanWithLogger(ctx, "test-span")
	log.Info("hello world", "key", "val")
	done(nil)

	spans := rec.Ended()
	g.Expect(spans).To(HaveLen(1))

	events := spans[0].Events()
	g.Expect(events).NotTo(BeEmpty())

	// At least one event should contain "hello world".
	found := false
	for _, e := range events {
		if strings.Contains(e.Name, "hello world") {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "expected span event containing 'hello world'")
}

// TestStartSpanWithLogger_DoneFuncEndsSpan verifies that calling done() ends
// exactly one span.
func TestStartSpanWithLogger_DoneFuncEndsSpan(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	ctx := context.Background()
	ctx = logr.NewContext(ctx, logr.Discard())

	_, _, done := StartSpanWithLogger(ctx, "end-test-span")
	g.Expect(rec.Ended()).To(BeEmpty())
	done(nil)
	g.Expect(rec.Ended()).To(HaveLen(1))
}

// TestRecordError_SetsErrorStatus verifies that RecordError sets the span
// status to Error and records an error event.
func TestRecordError_SetsErrorStatus(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	// Start a span directly via the global tracer so we get a live trace.Span.
	ctx := context.Background()
	_, liveSpan := otel.Tracer("test").Start(ctx, "error-span")
	RecordError(liveSpan, errors.New("test error"))
	liveSpan.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))
	g.Expect(ended[0].Status().Code).To(Equal(codes.Error))
	g.Expect(ended[0].Events()).NotTo(BeEmpty())
}

// TestRecordError_NoOp_NilError verifies that RecordError with a nil error is
// a no-op and does not set the span status to Error.
func TestRecordError_NoOp_NilError(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	ctx := context.Background()
	_, liveSpan := otel.Tracer("test").Start(ctx, "noop-error-span")
	RecordError(liveSpan, nil) // must be a no-op
	liveSpan.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))
	g.Expect(ended[0].Status().Code).NotTo(Equal(codes.Error))
}

// TestSpanLogSink_InfoBecomesEvent verifies that Info calls on spanLogSink
// produce span events with the correct message and key-value attributes.
func TestSpanLogSink_InfoBecomesEvent(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "sink-span")
	sink := newSpanLogSink(span)
	sink.Info(0, "hello", "mykey", "myval")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	events := ended[0].Events()
	g.Expect(events).NotTo(BeEmpty())

	found := false
	for _, e := range events {
		if strings.Contains(e.Name, "hello") {
			found = true
			// Verify the key attribute exists.
			for _, attr := range e.Attributes {
				if string(attr.Key) == "mykey" {
					g.Expect(attr.Value.AsString()).To(Equal("myval"))
				}
			}
			break
		}
	}
	g.Expect(found).To(BeTrue(), "expected span event containing 'hello'")
}

// TestSpanLogSink_ErrorBecomesEvent verifies that Error calls on spanLogSink
// produce span events with the error message as an attribute.
func TestSpanLogSink_ErrorBecomesEvent(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "sink-error-span")
	sink := newSpanLogSink(span)
	sink.Error(errors.New("test-error"), "failed operation")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	events := ended[0].Events()
	g.Expect(events).NotTo(BeEmpty())

	found := false
	for _, e := range events {
		if strings.Contains(e.Name, "failed operation") {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "expected span event containing 'failed operation'")
}

// discardSink is a minimal no-op logr.LogSink that does nothing.  It is used
// as an embedded base for capturingLogSink because logr.Discard().GetSink()
// returns nil (which panics when passed to logr.New).
type discardSink struct{}

func (*discardSink) Init(_ logr.RuntimeInfo)            {}
func (*discardSink) Enabled(_ int) bool                 { return false }
func (*discardSink) Info(_ int, _ string, _ ...any)     {}
func (*discardSink) Error(_ error, _ string, _ ...any)  {}
func (d *discardSink) WithValues(_ ...any) logr.LogSink { return d }
func (d *discardSink) WithName(_ string) logr.LogSink   { return d }

// capturingLogSink is a logr.LogSink that records all key-value pairs passed
// to WithValues so tests can assert on them.  It preserves the full chain
// across WithValues and WithName calls so the assertions survive the name
// annotation applied inside StartSpanWithLogger.
type capturingLogSink struct {
	logr.LogSink
	vals []any
}

func (c *capturingLogSink) WithValues(kvs ...any) logr.LogSink {
	all := make([]any, len(c.vals)+len(kvs))
	copy(all, c.vals)
	copy(all[len(c.vals):], kvs)
	return &capturingLogSink{LogSink: c.LogSink, vals: all}
}

// WithName must be overridden so that the result is still a *capturingLogSink;
// otherwise the embedded logr.LogSink.WithName would return a different type
// and the test's type assertion would fail.
func (c *capturingLogSink) WithName(_ string) logr.LogSink {
	return &capturingLogSink{LogSink: c.LogSink, vals: c.vals}
}

func (c *capturingLogSink) hasKey(key string) bool {
	return c.count(key) > 0
}

// count returns how many times key was passed to WithValues.
func (c *capturingLogSink) count(key string) int {
	n := 0
	for i := 0; i+1 < len(c.vals); i += 2 {
		if fmt.Sprintf("%v", c.vals[i]) == key {
			n++
		}
	}
	return n
}

// TestStartSpanWithLogger_InjectsTraceIDIntoLogger verifies that when an active
// (recording) span exists, StartSpanWithLogger injects "traceID" and "spanID"
// into the returned logger's key-value set.  This is the mechanism that allows
// Grafana Alloy to promote traceID as a Loki label and display the "Trace"
// jump button next to every log line emitted inside the span.
func TestStartSpanWithLogger_InjectsTraceIDIntoLogger(t *testing.T) {
	g := NewWithT(t)
	setupSpanRecorder(t)

	// Use a capturing sink so we can inspect the key-value pairs without a
	// real logger backend.  logr.Discard().GetSink() returns nil, so we
	// implement a trivially no-op embedded sink via discardSink instead.
	capturingSink := &capturingLogSink{LogSink: &discardSink{}}
	ctx := logr.NewContext(context.Background(), logr.New(capturingSink))

	_, returnedLog, done := StartSpanWithLogger(ctx, "trace-id-injection-test")
	defer done(nil)

	// Extract the sink from the returned composite logger to walk its values.
	// The composite sink fans out; we only need to confirm that the capturing
	// sink branch received the traceID/spanID injection via WithValues.
	// We do this by logging through the returned logger and examining whether
	// the span event carries the expected attribute keys.
	returnedLog.Info("probe")

	// The easiest way to assert: retrieve the sink from returnedLog and check
	// whether any sink in the chain is a *capturingLogSink that saw the kvs.
	// Since the composite sink calls WithValues on every child sink, our
	// capturingLogSink.WithValues will have been called with "traceID"/"spanID"
	// if the span context was valid.
	sink := returnedLog.GetSink()
	composite, ok := sink.(*compositeLogSink)
	g.Expect(ok).To(BeTrue(), "expected compositeLogSink")

	// The base sink is wrapped in a traceLogSink; unwrap it to reach the
	// capturing sink.
	base, ok := composite.sinks[0].(*traceLogSink)
	g.Expect(ok).To(BeTrue(), "expected traceLogSink as the base sink")
	found, ok := base.LogSink.(*capturingLogSink)
	g.Expect(ok).To(BeTrue(), "capturingLogSink should be wrapped by traceLogSink")
	g.Expect(found.hasKey("traceID")).To(BeTrue(), "traceID must be injected when span is recording")
	g.Expect(found.hasKey("spanID")).To(BeTrue(), "spanID must be injected when span is recording")
}

// TestStartSpanWithLogger_NestedSpan verifies that a child span started from a
// context holding the parent's logger does not forward its logs to the parent
// span and does not repeat traceID/spanID, while still keeping values added to
// the parent logger after the parent span started.
func TestStartSpanWithLogger_NestedSpan(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	capturingSink := &capturingLogSink{LogSink: &discardSink{}}
	ctx := logr.NewContext(context.Background(), logr.New(capturingSink))

	ctx, parentLog, parentDone := StartSpanWithLogger(ctx, "parent")
	// Mirror what controllers do: add values and put the logger back in ctx.
	parentLog = parentLog.WithValues("Machine", "m1")
	ctx = logr.NewContext(ctx, parentLog)

	childCtx, childLog, childDone := StartSpanWithLogger(ctx, "child")
	childLog.Info("child message")
	childSpan := trace.SpanFromContext(childCtx)
	childDone(nil)

	parentLog.Info("parent message")
	parentDone(nil)

	var parentSpan, childRecorded sdktrace.ReadOnlySpan
	for _, s := range rec.Ended() {
		switch s.Name() {
		case "parent":
			parentSpan = s
		case "child":
			childRecorded = s
		}
	}
	g.Expect(parentSpan).NotTo(BeNil())
	g.Expect(childRecorded).NotTo(BeNil())

	eventNames := func(s sdktrace.ReadOnlySpan) string {
		names := make([]string, 0, len(s.Events()))
		for _, e := range s.Events() {
			names = append(names, e.Name)
		}
		return strings.Join(names, "\n")
	}
	g.Expect(eventNames(childRecorded)).To(ContainSubstring("child message"))
	g.Expect(eventNames(parentSpan)).NotTo(ContainSubstring("child message"))
	g.Expect(eventNames(parentSpan)).To(ContainSubstring("parent message"))

	base, ok := childLog.GetSink().(*compositeLogSink).sinks[0].(*traceLogSink)
	g.Expect(ok).To(BeTrue())
	childSink, ok := base.LogSink.(*capturingLogSink)
	g.Expect(ok).To(BeTrue())
	g.Expect(childSink.count("traceID")).To(Equal(1))
	g.Expect(childSink.count("spanID")).To(Equal(1))
	g.Expect(childSink.vals).To(ContainElements(
		"spanID", childSpan.SpanContext().SpanID().String(),
		"Machine", "m1",
	))
}

// TestKVP_AttachesAttributeToSpan verifies that KVP() produces a SpanOption
// that attaches the key-value pair as a span attribute.
func TestKVP_AttachesAttributeToSpan(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	ctx := logr.NewContext(context.Background(), logr.Discard())

	_, _, done := StartSpanWithLogger(ctx, "kvp-test-span", KVP("env", "test"))
	done(nil)

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	found := false
	for _, attr := range ended[0].Attributes() {
		if string(attr.Key) == "env" && attr.Value.AsString() == "test" {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "expected span attribute env=test from KVP option")
}

// TestStartSpanWithLogger_NoOp_WithNoSpanContext verifies that
// StartSpanWithLogger still returns a valid logger when the global provider
// is a no-op (no span context is valid) — the traceID/spanID injection branch
// is skipped and the call must not panic.
func TestStartSpanWithLogger_NoOp_WithNoSpanContext(t *testing.T) {
	g := NewWithT(t)

	// Deliberately use the no-op global provider (no setupSpanRecorder call)
	// by restoring it after any previous test modification.
	prev := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	otel.SetTracerProvider(otel.GetTracerProvider()) // use current global (no-op safe)

	ctx := logr.NewContext(context.Background(), logr.Discard())

	g.Expect(func() {
		_, log, done := StartSpanWithLogger(ctx, "noop-span")
		log.Info("should not panic")
		done(nil)
	}).NotTo(Panic())
}

// TestSpanLogSink_WithName_EventNamePrefix verifies that setting a name on the
// sink produces events whose names include the "[LEVEL | name]" prefix.
func TestSpanLogSink_WithName_EventNamePrefix(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "named-sink-span")
	sink := newSpanLogSink(span).WithName("myname").(*spanLogSink)
	sink.Info(0, "test msg")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	found := false
	for _, e := range ended[0].Events() {
		if strings.Contains(e.Name, "myname") && strings.Contains(e.Name, "test msg") {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "expected event name to include sink name")
}

// TestSpanLogSink_WithValues_PreservesAccumulatedKVs verifies that calling
// WithValues on the sink accumulates pairs and includes them in event attributes.
func TestSpanLogSink_WithValues_PreservesAccumulatedKVs(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "withvals-span")
	s1 := newSpanLogSink(span).WithValues("k1", "v1")
	s2 := s1.WithValues("k2", "v2").(*spanLogSink)
	s2.Info(0, "with vals msg")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	attrs := ended[0].Events()[0].Attributes
	keys := make(map[string]string, len(attrs))
	for _, a := range attrs {
		keys[string(a.Key)] = a.Value.AsString()
	}
	g.Expect(keys).To(HaveKeyWithValue("k1", "v1"), "accumulated k1 must appear in attributes")
	g.Expect(keys).To(HaveKeyWithValue("k2", "v2"), "accumulated k2 must appear in attributes")
}

// TestSpanLogSink_Init verifies that Init is callable without panicking
// (it is a deliberate no-op on spanLogSink).
func TestSpanLogSink_Init(t *testing.T) {
	g := NewWithT(t)
	setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "init-span")
	sink := newSpanLogSink(span)

	g.Expect(func() { sink.Init(logr.RuntimeInfo{CallDepth: 1}) }).NotTo(Panic())
	span.End()
}

// TestCompositeLogSink_Error fans the Error call to all child sinks.
func TestCompositeLogSink_Error(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "composite-error-span")
	spanSink := newSpanLogSink(span)
	composite := newCompositeLogSink(spanSink)

	composite.Error(errors.New("composite-err"), "composite error msg")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	found := false
	for _, e := range ended[0].Events() {
		if strings.Contains(e.Name, "composite error msg") {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "Error must fan out to the spanLogSink child")
}

// TestCompositeLogSink_WithValues propagates WithValues to all child sinks and
// returns a new compositeLogSink with the updated children.
func TestCompositeLogSink_WithValues(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "composite-withvals-span")
	spanSink := newSpanLogSink(span)
	composite := newCompositeLogSink(spanSink)

	updated := composite.WithValues("ck", "cv").(*compositeLogSink)
	// Must return a new composite (not modify in place).
	g.Expect(updated).NotTo(BeNil())
	g.Expect(updated.sinks).To(HaveLen(1))

	// Log via the updated composite so the attribute appears on the span.
	updated.Info(0, "vals-msg")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	found := false
	for _, e := range ended[0].Events() {
		if strings.Contains(e.Name, "vals-msg") {
			for _, a := range e.Attributes {
				if string(a.Key) == "ck" && a.Value.AsString() == "cv" {
					found = true
				}
			}
		}
	}
	g.Expect(found).To(BeTrue(), "WithValues must propagate to child sinks")
}

// TestCompositeLogSink_WithName propagates WithName to all child sinks and
// returns a new compositeLogSink.
func TestCompositeLogSink_WithName(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	_, span := otel.Tracer("test").Start(context.Background(), "composite-withname-span")
	spanSink := newSpanLogSink(span)
	composite := newCompositeLogSink(spanSink)

	named := composite.WithName("mycomp").(*compositeLogSink)
	g.Expect(named).NotTo(BeNil())
	g.Expect(named.sinks).To(HaveLen(1))

	named.Info(0, "named msg")
	span.End()

	ended := rec.Ended()
	g.Expect(ended).To(HaveLen(1))

	found := false
	for _, e := range ended[0].Events() {
		if strings.Contains(e.Name, "mycomp") && strings.Contains(e.Name, "named msg") {
			found = true
			break
		}
	}
	g.Expect(found).To(BeTrue(), "WithName must propagate to child sinks")
}

// TestCompositeLogSink_Enabled_NilSink verifies that Enabled returns false
// when all child sinks are nil.
func TestCompositeLogSink_Enabled_NilSink(t *testing.T) {
	g := NewWithT(t)

	composite := newCompositeLogSink(nil, nil)
	g.Expect(composite.Enabled(0)).To(BeFalse(), "all-nil composite must return false for Enabled")
}

// TestAttrs_EmptyConfig verifies that attrs() on an empty spanConfig returns
// an empty slice (not nil).
func TestAttrs_EmptyConfig(t *testing.T) {
	g := NewWithT(t)
	cfg := &spanConfig{kvps: make(map[string]string)}
	g.Expect(cfg.attrs()).To(BeEmpty())
}

// TestLogKVs_EmptyConfig verifies that logKVs() on an empty spanConfig returns
// an empty slice.
func TestLogKVs_EmptyConfig(t *testing.T) {
	g := NewWithT(t)
	cfg := &spanConfig{kvps: make(map[string]string)}
	g.Expect(cfg.logKVs()).To(BeEmpty())
}

func TestStartSpan(t *testing.T) {
	g := NewWithT(t)
	rec := setupSpanRecorder(t)

	ctx, span := StartSpan(context.Background(), "test.StartSpan", KVP("env", "unit-test"))
	g.Expect(ctx).NotTo(BeNil())
	g.Expect(span).NotTo(BeNil())

	span.End()

	spans := rec.Ended()
	g.Expect(spans).To(HaveLen(1))
	g.Expect(spans[0].Name()).To(Equal("test.StartSpan"))
	g.Expect(spans[0].Attributes()).To(ContainElement(attribute.String("env", "unit-test")))
}
