package errorx

// Error codes for the external-service adapters under ./adapter. They live in
// the root package because the registry in domain_codes.go must see every code.
//
// Which family a new adapter belongs to:
//
//   - It stores data the application owns (database, cache, object store) —
//     use the REPO_* codes in repository.go. They are what MapRepoToServiceError
//     translates, so a repository built on the adapter maps upward for free.
//   - It is somebody else's service (broker, push provider, third-party API) —
//     use an EXT_* code from the 7xxx blocks below.
//
// Numeric blocks, reserved so two adapters never collide:
//
//	7001-7010  Firebase          7041-7050  Kafka
//	7011-7020  Telegram          7051-7060  RabbitMQ
//	7021-7030  Asynq             7061-7070  NATS / JetStream
//	7031-7040  EventBus          7071-7080  outbound HTTP
//	                             7081-7090  gRPC client

// External Asynq error codes
const (
	ErrExtAsynqEnqueueFailed  = "EXT_ASYNQ_ENQUEUE_FAILED"
	CodeExtAsynqEnqueueFailed = "7021"

	ErrExtAsynqConnection  = "EXT_ASYNQ_CONNECTION"
	CodeExtAsynqConnection = "7022"

	ErrExtAsynqTimeout  = "EXT_ASYNQ_TIMEOUT"
	CodeExtAsynqTimeout = "7023"

	ErrExtAsynqPayloadError  = "EXT_ASYNQ_PAYLOAD_ERROR"
	CodeExtAsynqPayloadError = "7024"
)

// External EventBus error codes
const (
	ErrExtEventBusPublishFailed  = "EXT_EVENTBUS_PUBLISH_FAILED"
	CodeExtEventBusPublishFailed = "7031"

	ErrExtEventBusConnection  = "EXT_EVENTBUS_CONNECTION"
	CodeExtEventBusConnection = "7032"

	ErrExtEventBusTimeout  = "EXT_EVENTBUS_TIMEOUT"
	CodeExtEventBusTimeout = "7033"

	ErrExtEventBusSubscribeFailed  = "EXT_EVENTBUS_SUBSCRIBE_FAILED"
	CodeExtEventBusSubscribeFailed = "7034"
)

// External Firebase error codes
const (
	ErrExtFirebaseSendFailed  = "EXT_FIREBASE_SEND_FAILED"
	CodeExtFirebaseSendFailed = "7001"

	ErrExtFirebaseInvalidToken  = "EXT_FIREBASE_INVALID_TOKEN"
	CodeExtFirebaseInvalidToken = "7002"

	ErrExtFirebaseQuotaExceeded  = "EXT_FIREBASE_QUOTA_EXCEEDED"
	CodeExtFirebaseQuotaExceeded = "7003"

	ErrExtFirebaseUnavailable  = "EXT_FIREBASE_UNAVAILABLE"
	CodeExtFirebaseUnavailable = "7004"
)

// External Telegram error codes
const (
	ErrExtTelegramAPIError  = "EXT_TELEGRAM_API_ERROR"
	CodeExtTelegramAPIError = "7011"

	ErrExtTelegramTimeout  = "EXT_TELEGRAM_TIMEOUT"
	CodeExtTelegramTimeout = "7012"

	ErrExtTelegramConnection  = "EXT_TELEGRAM_CONNECTION"
	CodeExtTelegramConnection = "7013"

	ErrExtTelegramRateLimit  = "EXT_TELEGRAM_RATE_LIMIT"
	CodeExtTelegramRateLimit = "7014"
)

// External Kafka error codes
const (
	ErrExtKafkaConnection  = "EXT_KAFKA_CONNECTION"
	CodeExtKafkaConnection = "7041"

	ErrExtKafkaUnavailable  = "EXT_KAFKA_UNAVAILABLE"
	CodeExtKafkaUnavailable = "7042"

	ErrExtKafkaTimeout  = "EXT_KAFKA_TIMEOUT"
	CodeExtKafkaTimeout = "7043"

	ErrExtKafkaTopicMissing  = "EXT_KAFKA_TOPIC_MISSING"
	CodeExtKafkaTopicMissing = "7044"

	ErrExtKafkaPayload  = "EXT_KAFKA_PAYLOAD"
	CodeExtKafkaPayload = "7045"

	ErrExtKafkaAuth  = "EXT_KAFKA_AUTH"
	CodeExtKafkaAuth = "7046"

	ErrExtKafkaRebalance  = "EXT_KAFKA_REBALANCE"
	CodeExtKafkaRebalance = "7047"

	ErrExtKafkaOffset  = "EXT_KAFKA_OFFSET"
	CodeExtKafkaOffset = "7048"

	ErrExtKafkaUnknown  = "EXT_KAFKA_UNKNOWN"
	CodeExtKafkaUnknown = "7049"
)

// External RabbitMQ error codes
const (
	ErrExtRabbitConnection  = "EXT_RABBIT_CONNECTION"
	CodeExtRabbitConnection = "7051"

	ErrExtRabbitUnavailable  = "EXT_RABBIT_UNAVAILABLE"
	CodeExtRabbitUnavailable = "7052"

	ErrExtRabbitAuth  = "EXT_RABBIT_AUTH"
	CodeExtRabbitAuth = "7053"

	ErrExtRabbitNotFound  = "EXT_RABBIT_NOT_FOUND"
	CodeExtRabbitNotFound = "7054"

	ErrExtRabbitNoRoute  = "EXT_RABBIT_NO_ROUTE"
	CodeExtRabbitNoRoute = "7055"

	ErrExtRabbitPrecondition  = "EXT_RABBIT_PRECONDITION"
	CodeExtRabbitPrecondition = "7056"

	ErrExtRabbitNack  = "EXT_RABBIT_NACK"
	CodeExtRabbitNack = "7057"

	ErrExtRabbitTimeout  = "EXT_RABBIT_TIMEOUT"
	CodeExtRabbitTimeout = "7058"

	ErrExtRabbitUnknown  = "EXT_RABBIT_UNKNOWN"
	CodeExtRabbitUnknown = "7059"
)

// External NATS / JetStream error codes
const (
	ErrExtNatsConnection  = "EXT_NATS_CONNECTION"
	CodeExtNatsConnection = "7061"

	ErrExtNatsNoResponders  = "EXT_NATS_NO_RESPONDERS"
	CodeExtNatsNoResponders = "7062"

	ErrExtNatsTimeout  = "EXT_NATS_TIMEOUT"
	CodeExtNatsTimeout = "7063"

	ErrExtNatsMaxPayload  = "EXT_NATS_MAX_PAYLOAD"
	CodeExtNatsMaxPayload = "7064"

	ErrExtNatsNotFound  = "EXT_NATS_NOT_FOUND"
	CodeExtNatsNotFound = "7065"

	ErrExtNatsAuth  = "EXT_NATS_AUTH"
	CodeExtNatsAuth = "7066"

	ErrExtNatsUnknown  = "EXT_NATS_UNKNOWN"
	CodeExtNatsUnknown = "7069"
)
