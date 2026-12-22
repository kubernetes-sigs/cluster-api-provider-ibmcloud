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
	"fmt"
	"time"

	"github.com/go-logr/logr"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	ctrl "sigs.k8s.io/controller-runtime"
)

// spanConfig holds key-value pairs to attach to a span as attributes.
type spanConfig struct {
	kvps map[string]string
}

// SpanOption is a modifier applied to a span at start time.
type SpanOption func(*spanConfig)

// KVP returns a SpanOption that attaches the given key-value pair as a span
// attribute and as a key-value pair on the returned logger.
func KVP(key, value string) SpanOption {
	return func(cfg *spanConfig) {
		cfg.kvps[key] = value
	}
}

func (c *spanConfig) attrs() []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(c.kvps))
	for k, v := range c.kvps {
		out = append(out, attribute.String(k, v))
	}
	return out
}

func (c *spanConfig) logKVs() []any {
	out := make([]any, 0, 2*len(c.kvps))
	for k, v := range c.kvps {
		out = append(out, k, v)
	}
	return out
}

// StartSpanWithLogger starts a new OpenTelemetry span and returns:
//   - a new context carrying the span,
//   - a composite logr.Logger that writes to both the context logger and the
//     span (all log.Info / log.Error calls become span events automatically),
//   - a done function that must be called to end the span (typically deferred).
//     done(err) records err on the span (when non-nil) and sets the span status
//     to Error before ending it.
func StartSpanWithLogger(ctx context.Context, spanName string, opts ...SpanOption) (context.Context, logr.Logger, func(err error)) {
	cfg := &spanConfig{kvps: make(map[string]string)}
	for _, o := range opts {
		o(cfg)
	}

	ctx, span := Tracer().Start(
		ctx,
		spanName,
		trace.WithAttributes(cfg.attrs()...),
	)

	done := func(err error) {
		RecordError(span, err)
		span.End()
	}

	// The logger in ctx may be a parent span's composite logger (callers put it
	// back with ctrl.LoggerInto). Strip the parent's span sink and trace values
	// so this span's logs are not duplicated onto the parent span and traceID
	// and spanID are not emitted twice.
	//
	// Inject traceID and spanID into the base logger so that every log line
	// emitted inside this span carries both fields in its JSON output.
	// Grafana Alloy's pipeline promotes these as Loki labels, and the
	// derivedField regex in the Grafana datasource config turns them into a
	// clickable "Trace" button next to every matching log line.
	baseLogger := withoutSpan(ctrl.LoggerFrom(ctx)).WithValues(cfg.logKVs()...)
	if spanCtx := span.SpanContext(); spanCtx.IsValid() && baseLogger.GetSink() != nil {
		clean := baseLogger.GetSink()
		baseLogger = baseLogger.WithValues(
			"traceID", spanCtx.TraceID().String(),
			"spanID", spanCtx.SpanID().String(),
		)
		baseLogger = baseLogger.WithSink(&traceLogSink{LogSink: baseLogger.GetSink(), clean: clean})
	}
	baseLogger = baseLogger.WithName(spanName)
	compositeLogger := logr.New(newCompositeLogSink(
		baseLogger.GetSink(),
		newSpanLogSink(span),
	))

	return ctx, compositeLogger, done
}

// StartSpan starts a new OpenTelemetry span without replacing the logger,
// returning the enriched context and the active span.
func StartSpan(ctx context.Context, spanName string, opts ...SpanOption) (context.Context, trace.Span) {
	cfg := &spanConfig{kvps: make(map[string]string)}
	for _, o := range opts {
		o(cfg)
	}

	return Tracer().Start(
		ctx,
		spanName,
		trace.WithAttributes(cfg.attrs()...),
	)
}

// StartAPICall starts a child span named "ibmcloud.<service>.<operation>" for
// an IBM Cloud API call and returns an end function. Calling end(err) ends the
// span (recording err when non-nil) and records the call's latency and result
// on the ibmcloud_api_call metrics, so the trace and the metrics always
// describe the same call.
func StartAPICall(ctx context.Context, service, operation string) func(err error) {
	_, span := StartSpan(ctx, "ibmcloud."+service+"."+operation,
		KVP("ibmcloud.service", service),
		KVP("ibmcloud.operation", operation),
	)
	start := time.Now()
	return func(err error) {
		ObserveAPICall(service, operation, start, err)
		RecordError(span, err)
		span.End()
	}
}

// RecordError records err on span and sets the span status to Error.
// It is a no-op when err is nil or when the span is not recording.
func RecordError(span trace.Span, err error) {
	if err == nil || !span.IsRecording() {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

// traceLogSink wraps a sink that carries traceID/spanID values and keeps the
// same sink without them, so a child span can start from a logger that has
// neither the parent's trace values nor the parent's span sink.
type traceLogSink struct {
	logr.LogSink
	clean logr.LogSink
}

var _ logr.LogSink = (*traceLogSink)(nil)

func (t *traceLogSink) WithValues(keysAndValues ...any) logr.LogSink {
	return &traceLogSink{LogSink: t.LogSink.WithValues(keysAndValues...), clean: t.clean.WithValues(keysAndValues...)}
}

func (t *traceLogSink) WithName(name string) logr.LogSink {
	return &traceLogSink{LogSink: t.LogSink.WithName(name), clean: t.clean.WithName(name)}
}

// withoutSpan returns l without the span sink and trace values added by
// StartSpanWithLogger. Loggers not created by StartSpanWithLogger are returned
// unchanged.
func withoutSpan(l logr.Logger) logr.Logger {
	c, ok := l.GetSink().(*compositeLogSink)
	if !ok || len(c.sinks) == 0 {
		return l
	}
	base := c.sinks[0]
	if t, ok := base.(*traceLogSink); ok {
		base = t.clean
	}
	return l.WithSink(base)
}

// spanLogSink is a logr.LogSink that records log messages as span events,
// allowing all existing log.Info / log.Error calls inside an instrumented
// function to automatically appear in the trace without any extra code.
type spanLogSink struct {
	span trace.Span
	name string
	vals []any
}

var _ logr.LogSink = (*spanLogSink)(nil)

func newSpanLogSink(s trace.Span) *spanLogSink {
	return &spanLogSink{span: s}
}

func (*spanLogSink) Init(_ logr.RuntimeInfo) {}

func (*spanLogSink) Enabled(_ int) bool { return true }

func (s *spanLogSink) kvsToAttrs(keysAndValues ...any) []attribute.KeyValue {
	var attrs []attribute.KeyValue
	for i := 0; i+1 < len(keysAndValues); i += 2 {
		k := fmt.Sprintf("%v", keysAndValues[i])
		v := fmt.Sprintf("%v", keysAndValues[i+1])
		attrs = append(attrs, attribute.String(k, v))
	}
	// Include WithValues pairs stored on this sink.
	for i := 0; i+1 < len(s.vals); i += 2 {
		k := fmt.Sprintf("%v", s.vals[i])
		v := fmt.Sprintf("%v", s.vals[i+1])
		attrs = append(attrs, attribute.String(k, v))
	}
	return attrs
}

func (s *spanLogSink) eventName(level, msg string) string {
	if s.name != "" {
		return fmt.Sprintf("[%s | %s] %s", level, s.name, msg)
	}
	return fmt.Sprintf("[%s] %s", level, msg)
}

func (s *spanLogSink) Info(_ int, msg string, keysAndValues ...any) {
	s.span.AddEvent(
		s.eventName("INFO", msg),
		trace.WithTimestamp(time.Now()),
		trace.WithAttributes(s.kvsToAttrs(keysAndValues...)...),
	)
}

func (s *spanLogSink) Error(err error, msg string, keysAndValues ...any) {
	attrs := s.kvsToAttrs(keysAndValues...)
	if err != nil {
		attrs = append(attrs, attribute.String("error", err.Error()))
	}
	s.span.AddEvent(
		s.eventName("ERROR", msg),
		trace.WithTimestamp(time.Now()),
		trace.WithAttributes(attrs...),
	)
}

func (s spanLogSink) WithValues(keysAndValues ...any) logr.LogSink {
	vals := make([]any, len(s.vals)+len(keysAndValues))
	copy(vals, s.vals)
	copy(vals[len(s.vals):], keysAndValues)
	s.vals = vals
	return &s
}

func (s spanLogSink) WithName(name string) logr.LogSink {
	s.name = name
	return &s
}

// compositeLogSink fans out to multiple logr.LogSink implementations.
type compositeLogSink struct {
	sinks []logr.LogSink
}

var _ logr.LogSink = (*compositeLogSink)(nil)

func newCompositeLogSink(sinks ...logr.LogSink) *compositeLogSink {
	return &compositeLogSink{sinks: sinks}
}

func (c *compositeLogSink) Init(info logr.RuntimeInfo) {
	for _, s := range c.sinks {
		if s != nil {
			s.Init(info)
		}
	}
}

func (c *compositeLogSink) Enabled(level int) bool {
	for _, s := range c.sinks {
		if s != nil && s.Enabled(level) {
			return true
		}
	}
	return false
}

func (c *compositeLogSink) Info(level int, msg string, keysAndValues ...any) {
	for _, s := range c.sinks {
		if s != nil {
			s.Info(level, msg, keysAndValues...)
		}
	}
}

func (c *compositeLogSink) Error(err error, msg string, keysAndValues ...any) {
	for _, s := range c.sinks {
		if s != nil {
			s.Error(err, msg, keysAndValues...)
		}
	}
}

func (c *compositeLogSink) WithValues(keysAndValues ...any) logr.LogSink {
	out := make([]logr.LogSink, len(c.sinks))
	for i, s := range c.sinks {
		if s != nil {
			out[i] = s.WithValues(keysAndValues...)
		}
	}
	return &compositeLogSink{sinks: out}
}

func (c *compositeLogSink) WithName(name string) logr.LogSink {
	out := make([]logr.LogSink, len(c.sinks))
	for i, s := range c.sinks {
		if s != nil {
			out[i] = s.WithName(name)
		}
	}
	return &compositeLogSink{sinks: out}
}
