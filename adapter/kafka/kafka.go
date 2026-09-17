// Package kafka converts segmentio/kafka-go failures into an errorx.AppError.
//
// Classification is driven by the Kafka protocol error code, never by error
// text. kafka.Error is an integer type whose values are fixed by the protocol
// specification, so matching on them stays correct across driver releases in a
// way that matching on messages does not.
//
//	import kafkax "github.com/bakhod1r/errorx/adapter/kafka"
//
//	if err := writer.WriteMessages(ctx, msg); err != nil {
//		return kafkax.HandleError(err, "orders", map[string]any{"order_id": id})
//	}
package kafka

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"

	kafkago "github.com/segmentio/kafka-go"
)

var spec = adapter.Spec{
	ResourceKey: "topic",
	Classify: []adapter.ClassifyFunc{
		classifyContext,
		classifyProtocol,
		classifyGroup,
		classifyNetwork,
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrExtKafkaUnknown,
		Message: "kafka operation failed",
	},
}

// HandleError converts a kafka-go error into an *errorx.AppError, or returns
// nil if err is nil. topic may be empty.
func HandleError(err error, topic string, extraFields map[string]any) *errorx.AppError {
	return spec.Handle(err, topic, extraFields)
}

// classifyContext catches cancellation before anything else. A cancelled
// context is our own doing, and classifying it as a broker fault would blame
// Kafka for a client that walked away — and, worse, mark it retryable.
func classifyContext(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaTimeout,
			Message: "kafka operation deadline exceeded",
			Details: "The broker did not answer before the deadline",
			Fields:  map[string]any{"error_type": "timeout"},
		}, true
	case errors.Is(err, context.Canceled):
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaTimeout,
			Message: "kafka operation cancelled",
			Details: "The operation was cancelled before it completed",
			Fields:  map[string]any{"error_type": "cancelled"},
		}, true
	}
	return adapter.Classification{}, false
}

// classifyProtocol maps the broker's own error code.
func classifyProtocol(err error) (adapter.Classification, bool) {
	var kerr kafkago.Error
	if !errors.As(err, &kerr) {
		return adapter.Classification{}, false
	}

	c := protocolClassification(kerr)
	if c.Fields == nil {
		c.Fields = map[string]any{}
	}
	// The numeric code and the broker's own description are what makes a Kafka
	// incident searchable; keep both.
	c.Fields["kafka_error_code"] = int(kerr)
	c.Fields["kafka_error_title"] = kerr.Title()
	if c.Details == "" {
		c.Details = kerr.Description()
	}
	return c, true
}

//nolint:funlen // a protocol code table; splitting it hides the mapping
func protocolClassification(kerr kafkago.Error) adapter.Classification {
	switch kerr {
	// The cluster cannot serve this partition right now. Leadership moves on
	// its own, so these clear without intervention.
	case kafkago.LeaderNotAvailable,
		kafkago.NotLeaderForPartition,
		kafkago.BrokerNotAvailable,
		kafkago.ReplicaNotAvailable,
		kafkago.NotEnoughReplicas,
		kafkago.NotEnoughReplicasAfterAppend,
		kafkago.KafkaStorageError,
		kafkago.NotController,
		kafkago.FencedLeaderEpoch,
		kafkago.UnknownLeaderEpoch,
		kafkago.PreferredLeaderNotAvailable,
		kafkago.EligibleLeadersNotAvailable,
		kafkago.GroupLoadInProgress,
		kafkago.GroupCoordinatorNotAvailable,
		kafkago.NotCoordinatorForGroup:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaUnavailable,
			Message: "kafka cluster cannot serve the request",
			Fields:  map[string]any{"error_type": "unavailable"},
		}

	case kafkago.RequestTimedOut:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaTimeout,
			Message: "kafka request timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}

	// The topic is missing or malformed. No amount of retrying creates it.
	case kafkago.UnknownTopicOrPartition, kafkago.InvalidTopic:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaTopicMissing,
			Message: "kafka topic or partition does not exist",
			Fields:  map[string]any{"error_type": "topic_missing"},
		}

	// The message itself is unacceptable. Resending the same bytes reproduces
	// the same rejection.
	case kafkago.MessageSizeTooLarge,
		kafkago.RecordListTooLarge,
		kafkago.InvalidMessage,
		kafkago.InvalidMessageSize,
		kafkago.InvalidTimestamp,
		kafkago.UnsupportedForMessageFormat,
		kafkago.UnsupportedCompressionType,
		kafkago.OffsetMetadataTooLarge:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaPayload,
			Message: "kafka rejected the message",
			Fields:  map[string]any{"error_type": "payload"},
		}

	case kafkago.TopicAuthorizationFailed,
		kafkago.GroupAuthorizationFailed,
		kafkago.ClusterAuthorizationFailed,
		kafkago.TransactionalIDAuthorizationFailed,
		kafkago.DelegationTokenAuthorizationFailed,
		kafkago.BrokerAuthorizationFailed,
		kafkago.SASLAuthenticationFailed,
		kafkago.UnsupportedSASLMechanism,
		kafkago.IllegalSASLState,
		kafkago.SecurityDisabled:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaAuth,
			Message: "kafka authentication or authorization failed",
			Fields:  map[string]any{"error_type": "auth"},
		}

	// Group membership is in flux. Rejoining is the normal, expected response.
	case kafkago.RebalanceInProgress,
		kafkago.IllegalGeneration,
		kafkago.UnknownMemberId,
		kafkago.MemberIDRequired,
		kafkago.InconsistentGroupProtocol,
		kafkago.FencedInstanceID:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaRebalance,
			Message: "kafka consumer group is rebalancing",
			Fields:  map[string]any{"error_type": "rebalance"},
		}

	case kafkago.OffsetOutOfRange, kafkago.OffsetNotAvailable:
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaOffset,
			Message: "kafka offset is out of range",
			Fields:  map[string]any{"error_type": "offset"},
		}
	}

	return unlistedProtocolClassification(kerr)
}

// unlistedProtocolClassification handles codes the table above does not name.
//
// New protocol codes appear with new Kafka versions, so the driver's own
// Temporary() verdict decides whether we treat an unrecognized code as
// retryable — guessing "permanent" would strand failures that clear by
// themselves.
func unlistedProtocolClassification(kerr kafkago.Error) adapter.Classification {
	if kerr.Timeout() {
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaTimeout,
			Message: "kafka request timed out",
			Fields:  map[string]any{"error_type": "timeout"},
		}
	}
	if kerr.Temporary() {
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaUnavailable,
			Message: "kafka reported a temporary failure",
			Fields:  map[string]any{"error_type": "temporary"},
		}
	}
	return adapter.Classification{
		Code:    errorx.ErrExtKafkaUnknown,
		Message: "kafka returned an error",
		Fields:  map[string]any{"error_type": "protocol"},
	}
}

// classifyGroup covers the consumer-group sentinels kafka-go defines itself,
// which are plain errors rather than protocol codes.
func classifyGroup(err error) (adapter.Classification, bool) {
	switch {
	case errors.Is(err, kafkago.ErrGenerationEnded):
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaRebalance,
			Message: "kafka consumer group generation ended",
			Details: "The consumer group generation ended; rejoin and continue",
			Fields:  map[string]any{"error_type": "rebalance"},
		}, true
	case errors.Is(err, kafkago.ErrGroupClosed):
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaConnection,
			Message: "kafka consumer group is closed",
			Details: "The consumer group was closed",
			Fields:  map[string]any{"error_type": "closed"},
		}, true
	}
	return adapter.Classification{}, false
}

// classifyNetwork covers failures below the protocol: the connection never got
// far enough for the broker to answer with a code of its own.
func classifyNetwork(err error) (adapter.Classification, bool) {
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return adapter.Classification{
				Code:    errorx.ErrExtKafkaTimeout,
				Message: "kafka network timeout",
				Details: "The connection to the broker timed out",
				Fields:  map[string]any{"error_type": "timeout"},
			}, true
		}
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaConnection,
			Message: "kafka network error",
			Details: "Could not reach the broker",
			Fields:  map[string]any{"error_type": "connection"},
		}, true
	}

	// A broker that closes mid-conversation surfaces as EOF, with no net.Error
	// wrapper to identify it.
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return adapter.Classification{
			Code:    errorx.ErrExtKafkaConnection,
			Message: "kafka connection closed",
			Details: "The broker closed the connection",
			Fields:  map[string]any{"error_type": "connection"},
		}, true
	}

	return adapter.Classification{}, false
}

// ============================================================================
// Predicates
// ============================================================================

// IsRebalance reports whether err is a consumer-group rebalance, the one Kafka
// failure a consumer loop is expected to absorb silently rather than log.
func IsRebalance(err error) bool {
	return hasCode(err, errorx.ErrExtKafkaRebalance)
}

// IsTopicMissing reports whether err is a missing topic or partition — a
// configuration fault, not a transient one.
func IsTopicMissing(err error) bool {
	return hasCode(err, errorx.ErrExtKafkaTopicMissing)
}

// IsRetryable reports whether err is worth retrying, according to the registry
// policy of the code it classifies into.
func IsRetryable(err error) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.IsRetryable()
}

// hasCode classifies err and compares. It exists so the predicates never hand
// a typed-nil *AppError to the errorx helpers, which a plain
// errorx.HasCode(HandleError(...)) would do whenever err is nil.
func hasCode(err error, code string) bool {
	appErr := HandleError(err, "", nil)
	return appErr != nil && appErr.Type == code
}
