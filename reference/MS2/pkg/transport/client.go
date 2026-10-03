package transport

import (
	"ms2/pkg/resilience"

	"connectrpc.com/connect"
)

// NewConnectClient creates a new Connect client with standard configuration.
// It applies:
// 1. http.DefaultClient
// 2. Connect protocol (connect.WithConnect)
// 3. Circuit Breaker Interceptor
//
// T is the client interface type (e.g. billingv1connect.BillingServiceClient)
// However, since Go generics don't support return type inference for function interfaces perfectly in this way
// (the generated New...Client functions return a specific interface),
// we can't easily make a SINGLE generic function that calls the specific NewClient constructors
// because they are different functions.
//
// Instead, we will provide a helper for Validating and creating the Options.
// OR, we can use a functional pattern if we really want to wrap the constructor.
//
// Let's stick to a simpler approach: A helper that returns the Standard Client Options.
// This reduces the boilerplate in every service.

func StandardClientOptions(serviceName string) []connect.ClientOption {
	return []connect.ClientOption{
		connect.WithCodec(JSONEncoder{}),
		connect.WithInterceptors(resilience.NewCircuitBreakerInterceptor(serviceName)),
	}
}

// NOTE: Creating a fully generic "NewClient[T]" is hard because generated code
// has distinct "NewXClient" functions.
// For now, StandardClientOptions is a huge win.


