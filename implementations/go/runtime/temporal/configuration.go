// Package temporal delivers admitted runtime references through Temporal.
package temporal

import (
	"context"
	"crypto/tls"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	sdkclient "go.temporal.io/sdk/client"
	sdklog "go.temporal.io/sdk/log"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/delivery"
)

const maxWorkerMilliseconds = math.MaxInt32

// Configuration binds one namespace, distinct queues, and a scoped worker identity.
type Configuration struct {
	Namespace, WorkflowQueue, EffectQueue, ControlQueue, WorkerIdentity string
	RPCBudget                                                           time.Duration
}

// DefaultConfiguration returns the existing runtime Temporal defaults.
func DefaultConfiguration() Configuration {
	return Configuration{Namespace: "default", WorkflowQueue: "raes.operations", EffectQueue: "raes.effects",
		ControlQueue: "raes.control", WorkerIdentity: "rae-effect-worker", RPCBudget: 2 * time.Second}
}

// Validate checks bounded names, independent queues, and the RPC allowance.
func (config Configuration) Validate() error {
	for _, value := range []string{config.Namespace, config.WorkflowQueue, config.EffectQueue, config.ControlQueue, config.WorkerIdentity} {
		if !configuredName(value) {
			return invalidConfig()
		}
	}
	if config.WorkflowQueue == config.EffectQueue || config.WorkflowQueue == config.ControlQueue || config.EffectQueue == config.ControlQueue ||
		!delivery.ValidOperationQueue(config.EffectQueue) || !delivery.ValidOperationQueue(config.ControlQueue) || !validWorkerBudget(config.RPCBudget) {
		return invalidConfig()
	}
	return nil
}

func (config Configuration) admitsStateQueue(queue string) bool {
	return configuredName(queue) && queue != config.WorkflowQueue && queue != config.EffectQueue && queue != config.ControlQueue
}

func validWorkerBudget(value time.Duration) bool {
	return value >= time.Millisecond && value <= maxWorkerMilliseconds*time.Millisecond && value%time.Millisecond == 0
}

func validText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}
func configuredName(value string) bool {
	return validText(value, 128) && strings.IndexFunc(value, func(character rune) bool { return character < 32 || unicode.IsSpace(character) }) < 0
}

func invalidConfig() error {
	return fault.New(fault.InvalidInput, "temporal-configuration-invalid", nil)
}
func unavailable() error { return fault.New(fault.Operational, "temporal-delivery-unavailable", nil) }

// ClientOptions holds the host-selected Temporal endpoint and transport credentials.
type ClientOptions struct {
	Endpoint, Namespace string
	TLS                 *tls.Config
	Authorization       func(context.Context) (map[string]string, error)
}

// Client is a host-owned connection to one Temporal namespace.
type Client interface {
	Namespace() string
	Close() error
	temporalClient()
}

type temporalClient struct {
	sdk       sdkclient.Client
	namespace string
	closeOnce sync.Once
}

func (*temporalClient) temporalClient() {
	// This marker reserves Client implementations for this package.
}

func (c *temporalClient) Namespace() string { return c.namespace }
func (c *temporalClient) Close() error      { c.closeOnce.Do(c.sdk.Close); return nil }

// Dial connects to the configured endpoint with verified TLS or loopback fixture transport.
//
//nolint:ireturn // Only this package mints the declared client interface.
func Dial(ctx context.Context, options ClientOptions) (Client, error) {
	if options.Namespace == "" {
		options.Namespace = DefaultConfiguration().Namespace
	}
	if !configuredName(options.Namespace) || !endpointAllowed(options) {
		return nil, invalidConfig()
	}
	configuration := sdkclient.Options{HostPort: options.Endpoint, Namespace: options.Namespace,
		Logger: safeSDKLogger{Logger: sdklog.NewStructuredLogger(slog.New(slog.DiscardHandler))}}
	if options.TLS != nil {
		configuration.ConnectionOptions.TLS = options.TLS.Clone()
	}
	if options.Authorization != nil {
		configuration.HeadersProvider = authorizationHeaders(options.Authorization)
	}
	connection, err := sdkclient.DialContext(ctx, configuration)
	if err != nil {
		return nil, unavailable()
	}
	return &temporalClient{sdk: connection, namespace: options.Namespace}, nil
}

func endpointAllowed(options ClientOptions) bool {
	host, port, err := net.SplitHostPort(options.Endpoint)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || number == 0 || !configuredName(host) || strings.ContainsAny(host, "/@\\") {
		return false
	}
	if options.TLS != nil {
		return !options.TLS.InsecureSkipVerify
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback() && options.Authorization == nil
}

type authorizationHeaders func(context.Context) (map[string]string, error)

func (provider authorizationHeaders) GetHeaders(ctx context.Context) (map[string]string, error) {
	headers, err := provider(ctx)
	if err != nil {
		return nil, unavailable()
	}
	return headers, nil
}

func admittedClient(client Client, namespace string) (*temporalClient, error) {
	connection, ok := client.(*temporalClient)
	if !ok || connection == nil || connection.sdk == nil || namespace != connection.Namespace() {
		return nil, invalidConfig()
	}
	return connection, nil
}

// The only application warning contains no payload, endpoint, or provider data.
type safeSDKLogger struct{ sdklog.Logger }

func (safeSDKLogger) Warn(message string, _ ...any) {
	if message == operationDeliveryWarning {
		slog.Warn(operationDeliveryWarning)
	}
}
