package worker

import (
	"context"
	"log"

	"github.com/darkrain/message-delivery/internal/delivery"
	amqp "github.com/rabbitmq/amqp091-go"
)

type Worker struct {
	orchestrator *delivery.Orchestrator
	deliveries   <-chan amqp.Delivery
	logger       *log.Logger
	authExchange string
}

func New(orchestrator *delivery.Orchestrator, deliveries <-chan amqp.Delivery, authExchange string, logger *log.Logger) *Worker {
	return &Worker{orchestrator: orchestrator, deliveries: deliveries, authExchange: authExchange, logger: logger}
}

func (w *Worker) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-w.deliveries:
			if !ok {
				return
			}
			w.handle(ctx, msg)
		}
	}
}

func (w *Worker) handle(ctx context.Context, msg amqp.Delivery) {
	event, err := delivery.DecodeRequest(msg.Body)
	if err != nil {
		w.logger.Printf("delivery request rejected: %v", err)
		_ = msg.Nack(false, false)
		return
	}
	if w.authExchange != "" && msg.Exchange == w.authExchange && !scopeAuthRequest(event) {
		w.logger.Printf("delivery request rejected: outside auth exchange scope")
		_ = msg.Nack(false, false)
		return
	}
	result, err := w.orchestrator.Handle(ctx, event)
	if err != nil {
		w.logger.Printf("delivery request %s failed: %v", event.EventID, err)
		_ = msg.Nack(false, true)
		return
	}
	w.logger.Printf("delivery request %s result=%s provider=%s", event.EventID, result.Status, result.Provider)
	_ = msg.Ack(false)
}

// The exchange comes from RabbitMQ. Scope is independent of the body's source
// field, and presentation controls are reserved for the application producer.
func scopeAuthRequest(event *delivery.RequestEvent) bool {
	if event.RecipientType != delivery.RecipientTypeEmail && event.RecipientType != delivery.RecipientTypePhone {
		return false
	}
	switch event.Template {
	case "auth_verification_code":
		if event.Purpose != "registration_verification" && event.Purpose != "verification" {
			return false
		}
	case "auth_password_reset":
		if event.Purpose != "password_reset" {
			return false
		}
	case "auth_contact_changed":
		if event.Purpose != "security_notice" || event.RecipientType != delivery.RecipientTypeEmail {
			return false
		}
	default:
		return false
	}
	event.Metadata = map[string]string{
		"brand":  event.Metadata["brand"],
		"locale": event.Metadata["locale"],
	}
	return true
}
