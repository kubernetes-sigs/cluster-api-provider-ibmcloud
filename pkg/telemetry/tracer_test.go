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
	"testing"

	. "github.com/onsi/gomega"

	"go.opentelemetry.io/otel"
)

func TestInitTracer_NoOp(t *testing.T) {
	g := NewWithT(t)

	tp, err := InitTracer(context.Background(), 1.0, "")

	g.Expect(err).To(BeNil())
	g.Expect(tp).To(BeNil())

	// Global tracer must still be usable (no-op) — creating a span must not panic.
	tracer := otel.Tracer("test")
	_, span := tracer.Start(context.Background(), "test-span")
	g.Expect(func() { span.End() }).NotTo(Panic())
}

func TestInitTracer_WithEndpoint(t *testing.T) {
	g := NewWithT(t)

	// Use a short-timeout context so the dial doesn't block tests.
	ctx, cancel := context.WithTimeout(context.Background(), 5)
	defer cancel()

	tp, err := InitTracer(ctx, 0.5, "localhost:4317")

	// We expect either success (tp != nil) or a connection-refused error from
	// the gRPC dial, but never a nil tp with a nil err (that's the no-op path).
	// When there is no live collector the SDK may still return a provider
	// (lazy connect) — accept both outcomes.
	if err == nil {
		g.Expect(tp).NotTo(BeNil())
		// Graceful shutdown must not panic.
		_ = tp.Shutdown(context.Background())
	}
	// If err != nil the provider is nil — that is acceptable too.
}

func TestTracer_ReturnsNamedTracer(t *testing.T) {
	g := NewWithT(t)

	// Tracer() wraps the global provider — must always return a non-nil value.
	tr := Tracer()
	g.Expect(tr).NotTo(BeNil())

	// Starting a span via the returned tracer must not panic.
	_, span := tr.Start(context.Background(), "unit-test-span")
	g.Expect(func() { span.End() }).NotTo(Panic())
}
