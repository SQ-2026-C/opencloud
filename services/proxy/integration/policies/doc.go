// Package policiesit holds the integration tests of the sub-structure
// proxy -> policies (bottom-up).
//
// Test object: the connector K = gRPC (go-micro) call policiesProvider.Evaluate
// between the policies middleware of the proxy and the policies service.
//
// Both components are real: the middleware is the one in
// services/proxy/pkg/middleware and the provider is the real policies gRPC
// service with the real OPA engine and real rego files. The only substitutes
// are outside the sub-structure (the gateway used by the middleware for
// Stat is never reached by these tests).
//
// Strategy (bottom-up): the provider (lowest component, no dependency on the
// proxy) is started first and is complete; the driver plays the role of the
// callers above the proxy: it sends HTTP requests to the real middleware.
//
// Environment: ephemeral and in process. Every test starts its own policies
// service on a random port (127.0.0.1:0) with its own rego files in a
// temporary directory and its own metrics registry, and removes it at the end.
// The proxy finds it through the go-micro registry (in memory), never through
// a hard-coded address.
//
// Run the whole suite with one command, from the repository root:
//
//	go test -count=1 -v ./services/proxy/integration/policies/
//
// The test with the 35 s delay (P10b) only runs with SQ_SLOW_TESTS=1.
//
// Every test name starts with the ID of its test case (P1 ... P11).
package policiesit
