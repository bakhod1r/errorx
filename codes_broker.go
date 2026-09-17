package errorx

// Registry entries for the message-broker adapters. They are separated from
// registerExternalCodes only so neither table grows past the point of being
// readable; registerCode treats them identically.
//
// A note on the HTTP statuses below: a broker failure rarely reaches a client
// directly, and when it does the client cannot act on the distinction between
// "no leader" and "rebalance in progress". So the statuses collapse to the two
// answers that mean something at the edge — 503 for "try later" and 500 for
// "this will not work until we fix something" — while the code keeps the detail
// for logs, metrics, and the retry decision.

//nolint:funlen // static data table: broker error codes
func registerBrokerCodes() {
	codes := []domainCodeEntry{
		// ================================================================
		// Kafka (7041-7050)
		// ================================================================
		{ErrExtKafkaConnection, CodeExtKafkaConnection, 503, SeverityCritical, CategoryNetwork,
			RetryPolicy{true, 5, 5}, ErrServiceDependency, LayerExternal,
			"Message broker is unreachable.",
			"Xabar brokeriga ulanib bo'lmadi.",
			"Брокер сообщений недоступен."},
		{ErrExtKafkaUnavailable, CodeExtKafkaUnavailable, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 3, 5}, ErrServiceDependency, LayerExternal,
			"Message broker is temporarily unavailable.",
			"Xabar brokeri vaqtincha mavjud emas.",
			"Брокер сообщений временно недоступен."},
		{ErrExtKafkaTimeout, CodeExtKafkaTimeout, 504, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Message broker request timed out.",
			"Xabar brokeri so'rovi vaqti tugadi.",
			"Время ожидания запроса к брокеру истекло."},
		// Not retryable on purpose: the topic will not appear because we asked
		// again. Retrying burns the whole backoff budget before surfacing what
		// is really a deployment or configuration mistake.
		{ErrExtKafkaTopicMissing, CodeExtKafkaTopicMissing, 500, SeverityCritical, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message topic is not available.",
			"Xabar mavzusi mavjud emas.",
			"Тема сообщений недоступна."},
		{ErrExtKafkaPayload, CodeExtKafkaPayload, 400, SeverityLow, CategoryValidation,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerExternal,
			"Message rejected by the broker.",
			"Xabar broker tomonidan rad etildi.",
			"Сообщение отклонено брокером."},
		{ErrExtKafkaAuth, CodeExtKafkaAuth, 500, SeverityCritical, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker authentication failed.",
			"Xabar brokerida autentifikatsiya xatosi.",
			"Ошибка аутентификации брокера сообщений."},
		{ErrExtKafkaRebalance, CodeExtKafkaRebalance, 503, SeverityMedium, CategoryExternal,
			RetryPolicy{true, 5, 5}, ErrServiceDependency, LayerExternal,
			"Consumer group is rebalancing.",
			"Iste'molchilar guruhi qayta taqsimlanmoqda.",
			"Группа потребителей перебалансируется."},
		{ErrExtKafkaOffset, CodeExtKafkaOffset, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Requested message offset is not available.",
			"So'ralgan xabar o'rni mavjud emas.",
			"Запрошенное смещение сообщения недоступно."},
		{ErrExtKafkaUnknown, CodeExtKafkaUnknown, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker error.",
			"Xabar brokeri xatosi.",
			"Ошибка брокера сообщений."},

		// ================================================================
		// RabbitMQ (7051-7060)
		// ================================================================
		{ErrExtRabbitConnection, CodeExtRabbitConnection, 503, SeverityCritical, CategoryNetwork,
			RetryPolicy{true, 5, 5}, ErrServiceDependency, LayerExternal,
			"Message broker is unreachable.",
			"Xabar brokeriga ulanib bo'lmadi.",
			"Брокер сообщений недоступен."},
		{ErrExtRabbitUnavailable, CodeExtRabbitUnavailable, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 5}, ErrServiceDependency, LayerExternal,
			"Message broker is temporarily unavailable.",
			"Xabar brokeri vaqtincha mavjud emas.",
			"Брокер сообщений временно недоступен."},
		{ErrExtRabbitAuth, CodeExtRabbitAuth, 500, SeverityCritical, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker access was refused.",
			"Xabar brokeriga kirish rad etildi.",
			"Доступ к брокеру сообщений запрещен."},
		{ErrExtRabbitNotFound, CodeExtRabbitNotFound, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message queue or exchange does not exist.",
			"Xabar navbati yoki almashuvi mavjud emas.",
			"Очередь или обменник сообщений не существует."},
		// A message that routed nowhere will route nowhere next time too:
		// the binding is wrong, not the moment.
		{ErrExtRabbitNoRoute, CodeExtRabbitNoRoute, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message could not be routed.",
			"Xabarni yo'naltirib bo'lmadi.",
			"Не удалось маршрутизировать сообщение."},
		{ErrExtRabbitPrecondition, CodeExtRabbitPrecondition, 500, SeverityCritical, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker rejected the request configuration.",
			"Broker so'rov konfiguratsiyasini rad etdi.",
			"Брокер отклонил конфигурацию запроса."},
		{ErrExtRabbitNack, CodeExtRabbitNack, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Message was not confirmed by the broker.",
			"Xabar broker tomonidan tasdiqlanmadi.",
			"Сообщение не подтверждено брокером."},
		{ErrExtRabbitTimeout, CodeExtRabbitTimeout, 504, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Message broker request timed out.",
			"Xabar brokeri so'rovi vaqti tugadi.",
			"Время ожидания запроса к брокеру истекло."},
		{ErrExtRabbitUnknown, CodeExtRabbitUnknown, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker error.",
			"Xabar brokeri xatosi.",
			"Ошибка брокера сообщений."},

		// ================================================================
		// NATS / JetStream (7061-7070)
		// ================================================================
		{ErrExtNatsConnection, CodeExtNatsConnection, 503, SeverityCritical, CategoryNetwork,
			RetryPolicy{true, 5, 5}, ErrServiceDependency, LayerExternal,
			"Message broker is unreachable.",
			"Xabar brokeriga ulanib bo'lmadi.",
			"Брокер сообщений недоступен."},
		// No responders means nothing is subscribed yet — usually a service
		// still starting up, which is exactly what a retry is for.
		{ErrExtNatsNoResponders, CodeExtNatsNoResponders, 503, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 2, 5}, ErrServiceDependency, LayerExternal,
			"No service is available to handle the request.",
			"So'rovni bajaradigan xizmat mavjud emas.",
			"Нет доступной службы для обработки запроса."},
		{ErrExtNatsTimeout, CodeExtNatsTimeout, 504, SeverityHigh, CategoryExternal,
			RetryPolicy{true, 5, 3}, ErrServiceDependency, LayerExternal,
			"Message broker request timed out.",
			"Xabar brokeri so'rovi vaqti tugadi.",
			"Время ожидания запроса к брокеру истекло."},
		{ErrExtNatsMaxPayload, CodeExtNatsMaxPayload, 400, SeverityLow, CategoryValidation,
			RetryPolicy{false, 0, 0}, ErrServiceValidation, LayerExternal,
			"Message is too large.",
			"Xabar hajmi juda katta.",
			"Сообщение слишком большое."},
		{ErrExtNatsNotFound, CodeExtNatsNotFound, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message stream or consumer does not exist.",
			"Xabar oqimi yoki iste'molchisi mavjud emas.",
			"Поток или потребитель сообщений не существует."},
		{ErrExtNatsAuth, CodeExtNatsAuth, 500, SeverityCritical, CategorySecurity,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker authorization failed.",
			"Xabar brokerida avtorizatsiya xatosi.",
			"Ошибка авторизации брокера сообщений."},
		{ErrExtNatsUnknown, CodeExtNatsUnknown, 500, SeverityHigh, CategoryExternal,
			RetryPolicy{false, 0, 0}, ErrServiceDependency, LayerExternal,
			"Message broker error.",
			"Xabar brokeri xatosi.",
			"Ошибка брокера сообщений."},
	}

	for _, c := range codes {
		registerCode(c)
	}
}
