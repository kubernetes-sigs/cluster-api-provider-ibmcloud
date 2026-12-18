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

// Package telemetry provides OpenTelemetry tracing and Prometheus metrics
// primitives for the PowerVS controllers and scope layer.
// All controllers and scope files import this package rather than using the
// OTel SDK or Prometheus client directly.
package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"

	"sigs.k8s.io/cluster-api-provider-ibmcloud/version"
)

const tracerName = "powervs"

// InitTracer initialises the OpenTelemetry tracer provider.
// When endpoint is empty, no provider is created and the function returns
// nil, nil — the global SDK no-op provider remains active, so span creation
// throughout the binary incurs zero observable overhead.
//
// When endpoint is non-empty an OTLP gRPC exporter is created, a resource
// with service name and version is attached, and a
// ParentBased(TraceIDRatioBased(samplingRatio)) sampler is configured.
// The caller is responsible for deferring tp.Shutdown(context.Background()).
func InitTracer(ctx context.Context, samplingRatio float64, endpoint string) (*sdktrace.TracerProvider, error) {
	if endpoint == "" {
		return nil, nil
	}

	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}

	res := resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceNameKey.String("capibm-powervs"),
		semconv.ServiceVersionKey.String(version.Get().String()),
	)

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(
			sdktrace.ParentBased(
				sdktrace.TraceIDRatioBased(samplingRatio),
			),
		),
	)

	otel.SetTracerProvider(tp)
	// Enable W3C TraceContext propagation so trace IDs can flow into outbound HTTP calls.
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return tp, nil
}

// Tracer returns the named OpenTelemetry tracer for the powervs instrumentation.
// When no provider has been initialised this returns the global no-op tracer.
func Tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}
